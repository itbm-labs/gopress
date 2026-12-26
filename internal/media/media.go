// Package media stores and deletes the files behind attachment posts.
package media

import (
	"context"
	"path/filepath"
	"strings"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/queue"
	"go.laravel.com/storage"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"github.com/itbm-labs/gopress/actions"
	"github.com/itbm-labs/gopress/internal/multisite"
	"github.com/itbm-labs/gopress/jobs"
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
		rule.Field(&f.File, rule.Required, rule.Mimes(allowedTypes...), rule.Max(20480)),
		rule.Field(&f.Title, rule.Max(255)),
		rule.Field(&f.AltText, rule.Max(255)),
	)
}

// Store saves an uploaded file as an attachment owned by user and queues its processing.
func Store(ctx context.Context, site models.Site, user *models.User, form UploadForm) (models.Post, error) {
	title := strings.TrimSpace(form.Title)
	if title == "" {
		title = strings.TrimSuffix(form.File.Name, filepath.Ext(form.File.Name))
	}
	slug, err := actions.EnsureUniqueSlug(ctx, site.ID, "attachment", title, 0)
	if err != nil {
		return models.Post{}, err
	}
	disk := storage.Use(publicDisk)
	storedPath, err := form.File.Store(ctx, disk, multisite.MediaPrefix(site.ID))
	if err != nil {
		return models.Post{}, err
	}
	fileURL, _ := disk.URL(ctx, storedPath)

	att := models.Post{
		SiteID:        site.ID,
		AuthorID:      user.ID,
		PostType:      "attachment",
		Status:        models.PostStatusPublish,
		Slug:          slug,
		Title:         title,
		MimeType:      form.File.ContentType(),
		ContentBlocks: db.JSON[[]models.BlockNode]{V: []models.BlockNode{}},
		Meta: db.JSON[map[string]any]{V: map[string]any{
			"disk":          publicDisk,
			"path":          storedPath,
			"url":           fileURL,
			"original_name": form.File.Name,
			"size_bytes":    form.File.Size,
			"alt_text":      form.AltText,
			"processed":     false,
		}},
		SEO:           db.JSON[models.PostSEO]{V: models.PostSEO{}},
		CommentStatus: "closed",
	}
	if err := model.Create(ctx, &att); err != nil {
		return models.Post{}, err
	}
	_, _ = queue.Dispatch(ctx, jobs.ProcessMediaAttachment{Attachment: att})
	return att, nil
}

// Delete removes an attachment, its file, and the resized copies of that file.
func Delete(ctx context.Context, att *models.Post) error {
	if err := model.Delete(ctx, att); err != nil {
		return err
	}
	diskName := att.MetaString("disk")
	if diskName == "" {
		diskName = publicDisk
	}
	paths := []string{att.MetaString("path")}
	sizes, _ := att.Meta.V["sizes"].(map[string]any)
	for _, size := range sizes {
		if variant, ok := size.(map[string]any); ok {
			variantPath, _ := variant["path"].(string)
			paths = append(paths, variantPath)
		}
	}
	for _, path := range paths {
		if path != "" {
			_ = storage.Use(diskName).Delete(ctx, path)
		}
	}
	return nil
}
