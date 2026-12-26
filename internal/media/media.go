// Package media stores uploads as attachment posts.
package media

import (
	"cmp"
	"context"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/gabriel-vasile/mimetype"
	"go.laravel.com/db"
	"go.laravel.com/event"
	"go.laravel.com/model"
	"go.laravel.com/storage"
	"go.laravel.com/str"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"github.com/itbm-labs/gopress/events"
	"github.com/itbm-labs/gopress/internal/imagemeta"
	"github.com/itbm-labs/gopress/internal/multisite"
	"github.com/itbm-labs/gopress/internal/permalinks"
	"github.com/itbm-labs/gopress/models"
)

const publicDisk = "public"

// allowedTypes lists the formats that the media library accepts, detected from the
// file contents. Uploads are served from the site's own origin, so formats that can
// run scripts in a browser, such as HTML and SVG, must stay off the list.
var allowedTypes = []string{
	"jpg", "png", "gif", "webp", "avif", "heic", "bmp", "ico",
	"audio/*", "video/*",
	"pdf", "txt", "csv", "rtf", "zip",
	"doc", "docx", "odt", "xls", "xlsx", "ods", "ppt", "pptx", "odp",
}

// UploadForm is the input of an upload to the media library.
type UploadForm struct {
	File    *web.Upload `json:"file"`
	Title   string      `json:"title"`
	AltText string      `json:"alt_text"`
}

func (f *UploadForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.File, rule.Required, rule.Mimes(allowedTypes...), rule.Max(MaxFileSize>>10)),
		rule.Field(&f.Title, rule.Max(255)),
		rule.Field(&f.AltText, rule.Max(255)),
	)
}

// MaxFileSize is the largest file, in bytes, that the media library accepts.
const MaxFileSize = 20480 << 10

// File is a file to add to the media library.
type File struct {
	Name     string // the original file name
	Title    string // by default, the file name without its extension
	AltText  string
	Slug     string // by default, it comes from the title
	Content  []byte
	AuthorID int64
}

// Store saves an uploaded file as an attachment owned by user and queues its processing.
func Store(ctx context.Context, site models.Site, user *models.User, form UploadForm) (models.Post, error) {
	content, err := os.ReadFile(form.File.Path())
	if err != nil {
		return models.Post{}, err
	}
	return Add(ctx, site, File{
		Name:     form.File.Name,
		Title:    form.Title,
		AltText:  form.AltText,
		Content:  content,
		AuthorID: user.ID,
	})
}

// Add saves a file as an attachment without its metadata, such as the location of a
// photo, and queues its processing. It returns a validation error for a file that the
// media library does not accept, or that does not fit in the storage quota of the site.
func Add(ctx context.Context, site models.Site, file File) (models.Post, error) {
	detected := mimetype.Detect(file.Content)
	contentType, _, _ := strings.Cut(detected.String(), ";")
	extension := strings.TrimPrefix(detected.Extension(), ".")
	if len(file.Content) > MaxFileSize {
		return models.Post{}, invalid("The file is larger than 20 MB.")
	}
	if !accepts(contentType, extension) {
		return models.Post{}, invalid("The media library does not accept this type of file.")
	}
	content, err := imagemeta.Strip(file.Content)
	if err != nil {
		return models.Post{}, invalid("The file is damaged.")
	}
	size := int64(len(content))
	used, err := Usage(ctx, site.ID)
	if err != nil {
		return models.Post{}, err
	}
	if quota := site.StorageQuotaMB << 20; used+size > quota {
		return models.Post{}, invalid(fmt.Sprintf("The file does not fit in the storage quota of this site (%d MB). Delete files that you do not need, or ask a Super Admin for more space.", site.StorageQuotaMB))
	}

	title := strings.TrimSpace(file.Title)
	if title == "" {
		title = strings.TrimSuffix(file.Name, filepath.Ext(file.Name))
	}
	title = str.LimitWith(title, 255, "")
	slug, err := permalinks.UniquePostSlug(ctx, site.ID, "attachment", cmp.Or(file.Slug, title), 0)
	if err != nil {
		return models.Post{}, err
	}
	disk := storage.Use(publicDisk)
	storedPath := path.Join(multisite.MediaPrefix(site.ID), str.Random(40)+"."+extension)
	if err := disk.Put(ctx, storedPath, content); err != nil {
		return models.Post{}, err
	}
	fileURL, _ := disk.URL(ctx, storedPath)

	att := models.Post{
		SiteID:        site.ID,
		AuthorID:      file.AuthorID,
		PostType:      "attachment",
		Status:        models.PostStatusPublish,
		Slug:          slug,
		Title:         title,
		MimeType:      contentType,
		StorageBytes:  size,
		ContentBlocks: db.JSON[[]models.BlockNode]{V: []models.BlockNode{}},
		Meta: db.JSON[map[string]any]{V: map[string]any{
			"disk":          publicDisk,
			"path":          storedPath,
			"url":           fileURL,
			"original_name": file.Name,
			"size_bytes":    size,
			"alt_text":      file.AltText,
			"processed":     false,
		}},
		SEO:           db.JSON[models.PostSEO]{V: models.PostSEO{}},
		CommentStatus: "closed",
	}
	if err := model.Create(ctx, &att); err != nil {
		_ = disk.Delete(ctx, storedPath)
		return models.Post{}, err
	}
	_ = event.Dispatch(ctx, events.AttachmentStored{SiteID: site.ID, AttachmentID: att.ID})
	return att, nil
}

// Usage returns the number of bytes that the media library of a site uses, with the
// resized copies of its images.
func Usage(ctx context.Context, siteID int64) (int64, error) {
	return model.Query[models.Post]().
		WhereEq("site_id", siteID).
		WhereEq("post_type", "attachment").
		Sum[int64](ctx, "storage_bytes")
}

// accepts applies the rules of allowedTypes to a file that is not a form upload.
func accepts(contentType, extension string) bool {
	return slices.ContainsFunc(allowedTypes, func(allowed string) bool {
		if family, ok := strings.CutSuffix(allowed, "*"); ok {
			return strings.HasPrefix(contentType, family)
		}
		return allowed == extension
	})
}

func invalid(message string) error {
	return &web.InputError{Fields: validation.Errors{{Field: "file", Messages: []string{message}}}}
}
