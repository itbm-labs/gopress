package admin

import (
	"go.laravel.com/auth"
	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"github.com/itbm-labs/gopress/internal/options"
	"github.com/itbm-labs/gopress/internal/permalinks"
	"github.com/itbm-labs/gopress/models"
)

func TaxonomiesIndex(r *web.Request) *web.Response {
	if err := auth.Authorize(r, models.ManageTaxonomies()); err != nil {
		return web.Fail(err)
	}
	site := activeSite(r)
	taxonomies, err := model.Query[models.Taxonomy]().
		WhereEq("site_id", site.ID).
		With("terms").
		OrderBy("id").
		Get(r)
	if err != nil {
		return web.Fail(err)
	}

	return inertia.Render("Admin/Taxonomies/Index", inertia.Props{
		"taxonomies": taxonomies,
	})
}

type StoreTermForm struct {
	TaxonomyID  int64  `json:"taxonomy_id"`
	ParentID    *int64 `json:"parent_id"`
	Name        string `json:"name"`
	Slug        string `json:"slug"`
	Description string `json:"description"`
}

func (f *StoreTermForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.TaxonomyID, rule.Required, model.Exists[models.Taxonomy]()),
		rule.Field(&f.Name, rule.Required, rule.Max(120)),
		rule.Field(&f.Slug, rule.Max(120)),
	)
}

func TermsStore(r *web.Request) *web.Response {
	if err := auth.Authorize(r, models.ManageTaxonomies()); err != nil {
		return web.Fail(err)
	}
	form, err := r.Validate[StoreTermForm]()
	if err != nil {
		return web.Fail(err)
	}
	site := activeSite(r)
	slug := form.Slug
	if slug == "" {
		slug = permalinks.Slugify(form.Name)
	} else {
		slug = permalinks.Slugify(slug)
	}

	term := models.Term{
		SiteID:      site.ID,
		TaxonomyID:  form.TaxonomyID,
		ParentID:    form.ParentID,
		Name:        form.Name,
		Slug:        slug,
		Description: form.Description,
		Meta:        db.JSON[map[string]any]{V: map[string]any{}},
	}
	if err := model.Create(r, &term); err != nil {
		return web.Fail(err)
	}
	_ = options.PurgePageCache(r, site.ID)
	inertia.Flash(r, "toast", "Term created.")
	return web.Redirect("/admin/taxonomies")
}

func TermsDestroy(r *web.Request) *web.Response {
	if err := auth.Authorize(r, models.ManageTaxonomies()); err != nil {
		return web.Fail(err)
	}
	site := activeSite(r)
	id, err := r.PathInt("term")
	if err != nil {
		return web.Fail(err)
	}
	term, err := model.Query[models.Term]().WhereEq("site_id", site.ID).Find(r, id)
	if err != nil {
		return web.Fail(err)
	}
	if err := model.Delete(r, &term); err != nil {
		return web.Fail(err)
	}
	_ = options.PurgePageCache(r, site.ID)
	inertia.Flash(r, "toast", "Term deleted.")
	return web.Redirect("/admin/taxonomies")
}

func MenusIndex(r *web.Request) *web.Response {
	if err := auth.Authorize(r, models.ManageMenus()); err != nil {
		return web.Fail(err)
	}
	site := activeSite(r)
	menus, err := model.Query[models.Menu]().WhereEq("site_id", site.ID).OrderBy("id").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	pages, _ := model.Query[models.Post]().WhereEq("site_id", site.ID).WhereEq("post_type", "page").WhereEq("status", models.PostStatusPublish).OrderBy("title").Get(r)

	return inertia.Render("Admin/Menus/Index", inertia.Props{
		"menus":     menus,
		"pages":     pages,
		"locations": []string{"primary", "footer", "mobile"},
	})
}

type SaveMenuForm struct {
	Name     string            `json:"name"`
	Location string            `json:"location"`
	Items    []models.MenuItem `json:"items"`
}

func (f *SaveMenuForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Name, rule.Required, rule.Max(120)),
		rule.Field(&f.Location, rule.Max(80)),
	)
}

func MenusStore(r *web.Request) *web.Response {
	if err := auth.Authorize(r, models.ManageMenus()); err != nil {
		return web.Fail(err)
	}
	form, err := r.Validate[SaveMenuForm]()
	if err != nil {
		return web.Fail(err)
	}
	site := activeSite(r)
	menu := models.Menu{
		SiteID:   site.ID,
		Name:     form.Name,
		Slug:     permalinks.Slugify(form.Name),
		Location: form.Location,
		Items:    db.JSON[[]models.MenuItem]{V: form.Items},
	}
	if err := model.Create(r, &menu); err != nil {
		return web.Fail(err)
	}
	_ = options.PurgePageCache(r, site.ID)
	inertia.Flash(r, "toast", "Menu created.")
	return web.Redirect("/admin/menus")
}

func MenusUpdate(r *web.Request) *web.Response {
	if err := auth.Authorize(r, models.ManageMenus()); err != nil {
		return web.Fail(err)
	}
	site := activeSite(r)
	id, err := r.PathInt("menu")
	if err != nil {
		return web.Fail(err)
	}
	menu, err := model.Query[models.Menu]().WhereEq("site_id", site.ID).Find(r, id)
	if err != nil {
		return web.Fail(err)
	}
	form, err := r.Validate[SaveMenuForm]()
	if err != nil {
		return web.Fail(err)
	}
	menu.Name = form.Name
	menu.Location = form.Location
	menu.Items = db.JSON[[]models.MenuItem]{V: form.Items}
	if err := model.Save(r, &menu); err != nil {
		return web.Fail(err)
	}
	_ = options.PurgePageCache(r, site.ID)
	inertia.Flash(r, "toast", "Menu updated.")
	return web.Redirect("/admin/menus")
}

func MenusDestroy(r *web.Request) *web.Response {
	if err := auth.Authorize(r, models.ManageMenus()); err != nil {
		return web.Fail(err)
	}
	site := activeSite(r)
	id, err := r.PathInt("menu")
	if err != nil {
		return web.Fail(err)
	}
	menu, err := model.Query[models.Menu]().WhereEq("site_id", site.ID).Find(r, id)
	if err != nil {
		return web.Fail(err)
	}
	if err := model.Delete(r, &menu); err != nil {
		return web.Fail(err)
	}
	_ = options.PurgePageCache(r, site.ID)
	inertia.Flash(r, "toast", "Menu deleted.")
	return web.Redirect("/admin/menus")
}
