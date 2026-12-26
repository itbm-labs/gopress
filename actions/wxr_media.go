package actions

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"strings"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/httpclient"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"github.com/itbm-labs/gopress/internal/media"
	"github.com/itbm-labs/gopress/internal/wxr"
	"github.com/itbm-labs/gopress/models"
	"github.com/itbm-labs/gopress/services"
)

// maxHostFailures is the number of requests in a row that can get no reply before an
// import stops asking a host, which is probably gone.
const maxHostFailures = 5

// mediaImport downloads the uploads of a WordPress site, because its export holds only
// their addresses.
type mediaImport struct {
	site     models.Site
	ids      map[string]int64  // WordPress ID to GoPress ID
	urls     map[string]string // key of a WordPress address to the new address
	failures map[string]int    // by host
}

func newMediaImport(site models.Site) *mediaImport {
	return &mediaImport{site: site, ids: map[string]int64{}, urls: map[string]string{}, failures: map[string]int{}}
}

// add downloads the file of an attachment item into the media library. It reports false
// when it cannot, and then the content keeps the old address of the file.
func (m *mediaImport) add(ctx context.Context, item wxr.Item, authorID int64) (bool, error) {
	content, err := m.download(ctx, item.AttachmentURL)
	if err == nil {
		var att models.Post
		att, err = media.Add(ctx, m.site, media.File{
			Name:     path.Base(urlPath(item.AttachmentURL)),
			Title:    item.Title,
			AltText:  item.Meta["_wp_attachment_image_alt"],
			Slug:     item.Slug,
			Content:  content,
			AuthorID: authorID,
		})
		if err == nil {
			if item.Excerpt != "" {
				err = model.Update(ctx, &att, db.Values{"excerpt": item.Excerpt})
			}
			m.ids[item.ID] = att.ID
			m.urls[mediaKey(item.AttachmentURL)] = att.MetaString("url")
			return true, err
		}
		var refused *web.InputError
		if !errors.As(err, &refused) {
			return false, err
		}
	}
	if ctx.Err() != nil {
		return false, ctx.Err()
	}
	slog.WarnContext(ctx, "cannot import a media file", "site_id", m.site.ID, "url", item.AttachmentURL, "err", err)
	return false, nil
}

func (m *mediaImport) download(ctx context.Context, address string) ([]byte, error) {
	svc := services.From(ctx)
	if err := svc.Outbound.CheckURL(address); err != nil {
		return nil, err
	}
	u, err := url.Parse(address)
	if err != nil {
		return nil, err
	}
	if m.failures[u.Host] >= maxHostFailures {
		return nil, fmt.Errorf("%[2]s did not reply to the last %[1]d requests", maxHostFailures, u.Host)
	}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	res, err := httpclient.Transport(svc.OutboundHTTP).Stream(ctx, http.MethodGet, address)
	if err != nil {
		m.failures[u.Host]++
		return nil, err
	}
	m.failures[u.Host] = 0
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("the server replied with status %d", res.StatusCode)
	}
	// One more byte than the limit makes media.Add refuse a larger file.
	return io.ReadAll(io.LimitReader(res.Body, media.MaxFileSize+1))
}

var (
	addressPattern = regexp.MustCompile(`https?://[^\s"'<>()\\]+`)
	// sizeSuffix matches what WordPress adds to the names of resized copies.
	sizeSuffix = regexp.MustCompile(`(-\d+x\d+|-scaled)$`)
)

// rewrite replaces the addresses of imported files, and of the resized copies that
// WordPress made of them, with the new addresses.
func (m *mediaImport) rewrite(content string) string {
	if len(m.urls) == 0 {
		return content
	}
	return addressPattern.ReplaceAllStringFunc(content, func(address string) string {
		if imported, ok := m.urls[mediaKey(address)]; ok {
			return imported
		}
		return address
	})
}

// mediaKey returns the part of an address that is the same for all copies of a file.
func mediaKey(address string) string {
	u, err := url.Parse(address)
	if err != nil {
		return address
	}
	ext := path.Ext(u.Path)
	return strings.ToLower(u.Host) + sizeSuffix.ReplaceAllString(strings.TrimSuffix(u.Path, ext), "") + ext
}

func urlPath(address string) string {
	u, err := url.Parse(address)
	if err != nil {
		return address
	}
	return u.Path
}
