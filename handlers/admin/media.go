package admin

import (
	"go.laravel.com/auth"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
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

	return inertia.Render("Admin/Media/Index", inertia.Props{
		"media": items,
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
	form, err := r.Bind[UpdateMediaForm]()
	if err != nil {
		return web.Fail(err)
	}

	if form.Title != "" {
		att.Title = form.Title
	}
	att.Excerpt = form.Excerpt
	actions.MergePostMeta(&att, map[string]any{"alt_text": form.AltText})
	if err := model.Save(r, &att); err != nil {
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
	if err := media.Delete(r, &att); err != nil {
		return web.Fail(err)
	}

	inertia.Flash(r, "toast", "Attachment deleted.")
	return web.Redirect("/admin/media")
}
