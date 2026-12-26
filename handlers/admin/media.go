package admin

import (
	"maps"

	"go.laravel.com/auth"
	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"github.com/itbm-labs/gopress/actions"
	"github.com/itbm-labs/gopress/internal/media"
	"github.com/itbm-labs/gopress/internal/multisite"
	"github.com/itbm-labs/gopress/models"
)

func MediaIndex(r *web.Request) *web.Response {
	if err := auth.Authorize(r, models.RequireCapability(models.CapUploadFiles)); err != nil {
		return web.Fail(err)
	}
	site := multisite.Current(r)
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

	used, err := media.Usage(r, site.ID)
	if err != nil {
		return web.Fail(err)
	}

	return inertia.Render("Admin/Media/Index", inertia.Props{
		"media":   items,
		"storage": map[string]int64{"used_bytes": used, "quota_mb": site.StorageQuotaMB},
	})
}

func MediaStore(r *web.Request) *web.Response {
	if err := auth.Authorize(r, models.RequireCapability(models.CapUploadFiles)); err != nil {
		return web.Fail(err)
	}
	form, err := r.Validate[media.UploadForm]()
	if err != nil {
		return web.Fail(err)
	}
	att, err := media.Store(r, multisite.Current(r), models.CurrentUser(r), form)
	if err != nil {
		return web.Fail(err)
	}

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

func (f *UpdateMediaForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Title, rule.Max(255)),
		rule.Field(&f.AltText, rule.Max(255)),
	)
}

func MediaUpdate(r *web.Request) *web.Response {
	site := multisite.Current(r)
	id, err := r.PathInt("media")
	if err != nil {
		return web.Fail(err)
	}
	att, err := model.Query[models.Post]().WhereEq("site_id", site.ID).WhereEq("post_type", "attachment").Find(r, id)
	if err != nil {
		return web.Fail(err)
	}
	if err := auth.Authorize(r, models.UpdateMedia(&att)); err != nil {
		return web.Fail(err)
	}
	form, err := r.Validate[UpdateMediaForm]()
	if err != nil {
		return web.Fail(err)
	}

	meta := map[string]any{}
	maps.Copy(meta, att.Meta.V)
	meta["alt_text"] = form.AltText
	values := db.Values{"excerpt": form.Excerpt, "meta": db.JSON[map[string]any]{V: meta}}
	if form.Title != "" {
		values["title"] = form.Title
	}
	if err := model.Update(r, &att, values); err != nil {
		return web.Fail(err)
	}

	inertia.Flash(r, "toast", "Attachment metadata updated.")
	return web.Back()
}

func MediaDestroy(r *web.Request) *web.Response {
	site := multisite.Current(r)
	id, err := r.PathInt("media")
	if err != nil {
		return web.Fail(err)
	}
	att, err := model.Query[models.Post]().WhereEq("site_id", site.ID).WhereEq("post_type", "attachment").Find(r, id)
	if err != nil {
		return web.Fail(err)
	}
	if err := auth.Authorize(r, models.DeleteMedia(&att)); err != nil {
		return web.Fail(err)
	}
	if err := actions.DeleteAttachment(r, &att); err != nil {
		return web.Fail(err)
	}

	inertia.Flash(r, "toast", "Attachment deleted.")
	return web.Redirect("/admin/media")
}
