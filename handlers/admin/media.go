package admin

import (
	"path/filepath"
	"strings"

	"go.laravel.com/auth"
	"go.laravel.com/db"
	"go.laravel.com/inertia"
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

func MediaIndex(r *web.Request) *web.Response {
	if err := auth.Authorize(r, models.RequireCapability(models.CapUploadFiles)); err != nil {
		return web.Fail(err)
	}
	site := activeSite(r)
	items, err := model.Query[models.Post]().
		WhereEq("site_id", site.ID).
		WhereEq("post_type", "attachment").
		With("author").
		OrderByDesc("created_at").
		OrderByDesc("id").
		Paginate(r, r.Page(24))
	if err != nil {
		return web.Fail(err)
	}

	return inertia.Render("Admin/Media/Index", inertia.Props{
		"media": items,
	})
}

type UploadMediaForm struct {
	File    *web.Upload `json:"file"`
	Title   string      `json:"title"`
	AltText string      `json:"alt_text"`
}

func (f *UploadMediaForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.File, rule.Required, rule.Max(20480)),
		rule.Field(&f.Title, rule.Max(255)),
		rule.Field(&f.AltText, rule.Max(255)),
	)
}

func MediaStore(r *web.Request) *web.Response {
	if err := auth.Authorize(r, models.RequireCapability(models.CapUploadFiles)); err != nil {
		return web.Fail(err)
	}
	form, err := r.Validate[UploadMediaForm]()
	if err != nil {
		return web.Fail(err)
	}

	site := activeSite(r)
	user := models.CurrentUser(r)

	diskName := "public"
	disk := storage.Use(diskName)
	storedPath, err := form.File.Store(r, disk, multisite.MediaPrefix(site.ID))
	if err != nil {
		return web.Fail(err)
	}
	fileURL, _ := disk.URL(r, storedPath)

	title := strings.TrimSpace(form.Title)
	if title == "" {
		title = strings.TrimSuffix(form.File.Name, filepath.Ext(form.File.Name))
	}
	slug, err := actions.EnsureUniqueSlug(r, site.ID, "attachment", title, 0)
	if err != nil {
		return web.Fail(err)
	}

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
			"disk":          diskName,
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
	if err := model.Create(r, &att); err != nil {
		return web.Fail(err)
	}

	_, _ = queue.Dispatch(r, jobs.ProcessMediaAttachment{Attachment: att})

	if r.ExpectsJSON() {
		return web.Created(att)
	}
	inertia.Flash(r, "toast", "Media uploaded and queued for processing.")
	return web.Redirect("/admin/media")
}

type UpdateMediaForm struct {
	Title   string `json:"title"`
	AltText string `json:"alt_text"`
	Excerpt string `json:"excerpt"`
}

func MediaUpdate(r *web.Request) *web.Response {
	if err := auth.Authorize(r, models.RequireCapability(models.CapUploadFiles)); err != nil {
		return web.Fail(err)
	}
	site := activeSite(r)
	id, err := r.PathInt("media")
	if err != nil {
		return web.Fail(err)
	}
	att, err := model.Query[models.Post]().WhereEq("site_id", site.ID).WhereEq("post_type", "attachment").Find(r, id)
	if err != nil {
		return web.Fail(err)
	}
	form, err := r.Bind[UpdateMediaForm]()
	if err != nil {
		return web.Fail(err)
	}

	if form.Title != "" {
		att.Title = form.Title
	}
	att.Excerpt = form.Excerpt
	if att.Meta.V == nil {
		att.Meta.V = map[string]any{}
	}
	att.Meta.V["alt_text"] = form.AltText
	if err := model.Save(r, &att); err != nil {
		return web.Fail(err)
	}

	inertia.Flash(r, "toast", "Attachment metadata updated.")
	return web.Back()
}

func MediaDestroy(r *web.Request) *web.Response {
	if err := auth.Authorize(r, models.RequireCapability(models.CapUploadFiles)); err != nil {
		return web.Fail(err)
	}
	site := activeSite(r)
	id, err := r.PathInt("media")
	if err != nil {
		return web.Fail(err)
	}
	att, err := model.Query[models.Post]().WhereEq("site_id", site.ID).WhereEq("post_type", "attachment").Find(r, id)
	if err != nil {
		return web.Fail(err)
	}

	if p := att.MetaString("path"); p != "" {
		diskName := att.MetaString("disk")
		if diskName == "" {
			diskName = "public"
		}
		_ = storage.Use(diskName).Delete(r, p)
	}
	if err := model.Delete(r, &att); err != nil {
		return web.Fail(err)
	}

	inertia.Flash(r, "toast", "Attachment deleted.")
	return web.Redirect("/admin/media")
}
