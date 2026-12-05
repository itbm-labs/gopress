package admin

import (
	"encoding/json"
	"errors"

	"go.laravel.com/auth"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/event"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"github.com/itbm-labs/gopress/events"
	"github.com/itbm-labs/gopress/internal/multisite"
	"github.com/itbm-labs/gopress/internal/options"
	"github.com/itbm-labs/gopress/models"
	"github.com/itbm-labs/gopress/services"
)

func ThemesIndex(r *web.Request) *web.Response {
	if err := auth.Authorize(r, models.SwitchThemes()); err != nil {
		return web.Fail(err)
	}
	site := activeSite(r)
	installed, err := services.From(r).Themes.ListThemes()
	if err != nil {
		return web.Fail(err)
	}

	return inertia.Render("Admin/Themes/Index", inertia.Props{
		"themes":      installed,
		"activeTheme": site.ActiveTheme,
		"overrides":   site.Settings.V.ThemeOverrides,
		"customCSS":   site.Settings.V.CustomCSS,
	})
}

type ActivateThemeForm struct {
	Slug string `json:"slug"`
}

func (f *ActivateThemeForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Slug, rule.Required, rule.Max(100)),
	)
}

func ThemesActivate(r *web.Request) *web.Response {
	if err := auth.Authorize(r, models.SwitchThemes()); err != nil {
		return web.Fail(err)
	}
	form, err := r.Validate[ActivateThemeForm]()
	if err != nil {
		return web.Fail(err)
	}
	if _, err := services.From(r).Themes.LoadTheme(form.Slug); err != nil {
		return web.Invalid("slug", "Theme not found on disk: "+form.Slug)
	}

	site := activeSite(r)
	site.ActiveTheme = form.Slug
	if err := model.Save(r, &site); err != nil {
		return web.Fail(err)
	}
	services.From(r).Themes.ClearCache()
	_ = multisite.InvalidateSitesCache(r)
	_ = options.PurgePageCache(r, site.ID)

	inertia.Flash(r, "toast", "Theme activated: "+form.Slug)
	return web.Redirect("/admin/themes")
}

type CustomizeThemeForm struct {
	Overrides map[string]string `json:"overrides"`
	CustomCSS string            `json:"custom_css"`
}

func ThemesCustomize(r *web.Request) *web.Response {
	if err := auth.Authorize(r, models.SwitchThemes()); err != nil {
		return web.Fail(err)
	}
	form, err := r.Bind[CustomizeThemeForm]()
	if err != nil {
		return web.Fail(err)
	}

	site := activeSite(r)
	site.Settings.V.ThemeOverrides = form.Overrides
	site.Settings.V.CustomCSS = form.CustomCSS
	if err := model.Save(r, &site); err != nil {
		return web.Fail(err)
	}
	_ = multisite.InvalidateSitesCache(r)
	_ = options.PurgePageCache(r, site.ID)

	inertia.Flash(r, "toast", "Theme customizer settings saved.")
	return web.Redirect("/admin/themes")
}

func PluginsIndex(r *web.Request) *web.Response {
	if err := auth.Authorize(r, models.ManagePlugins()); err != nil {
		return web.Fail(err)
	}
	site := activeSite(r)
	mgr := services.From(r).Plugins
	discovered, _ := mgr.Discover()
	records, _ := model.Query[models.PluginRecord]().WhereEq("site_id", site.ID).Get(r)
	activeMap := map[string]bool{}
	for _, rec := range records {
		activeMap[rec.PluginID] = rec.Active
	}
	healthMap := map[string]any{}
	for _, h := range mgr.Health() {
		healthMap[h.ID] = h
	}

	items := make([]map[string]any, 0, len(discovered))
	for _, m := range discovered {
		items = append(items, map[string]any{
			"id":          m.ID,
			"name":        m.Name,
			"version":     m.Version,
			"author":      m.Author,
			"description": m.Description,
			"permissions": m.Permissions,
			"hooks":       m.Hooks,
			"post_types":  m.PostTypes,
			"active":      activeMap[m.ID] || mgr.IsRunning(m.ID),
			"running":     mgr.IsRunning(m.ID),
			"health":      healthMap[m.ID],
		})
	}

	return inertia.Render("Admin/Plugins/Index", inertia.Props{
		"plugins": items,
	})
}

type PluginActionForm struct {
	PluginID string `json:"plugin_id"`
}

func (f *PluginActionForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.PluginID, rule.Required, rule.Max(120)),
	)
}

func PluginsActivate(r *web.Request) *web.Response {
	if err := auth.Authorize(r, models.ManagePlugins()); err != nil {
		return web.Fail(err)
	}
	form, err := r.Validate[PluginActionForm]()
	if err != nil {
		return web.Fail(err)
	}
	site := activeSite(r)

	manifest, err := services.From(r).Plugins.Activate(r, form.PluginID)
	if err != nil {
		return web.Invalid("plugin_id", err.Error())
	}

	now := date.Now(r)
	manifestMap := map[string]any{}
	rawManifest, _ := json.Marshal(manifest)
	_ = json.Unmarshal(rawManifest, &manifestMap)

	rec, err := model.Query[models.PluginRecord]().
		WhereEq("site_id", site.ID).
		WhereEq("plugin_id", manifest.ID).
		First(r)
	if err != nil {
		var notFound *db.NotFoundError
		if !errors.As(err, &notFound) {
			return web.Fail(err)
		}
		rec = models.PluginRecord{
			SiteID:      site.ID,
			PluginID:    manifest.ID,
			Name:        manifest.Name,
			Version:     manifest.Version,
			Active:      true,
			Manifest:    db.JSON[map[string]any]{V: manifestMap},
			Settings:    db.JSON[map[string]any]{V: map[string]any{}},
			ActivatedAt: &now,
		}
		if err := model.Create(r, &rec); err != nil {
			return web.Fail(err)
		}
	} else {
		rec.Active = true
		rec.Version = manifest.Version
		rec.Manifest = db.JSON[map[string]any]{V: manifestMap}
		rec.ActivatedAt = &now
		if err := model.Save(r, &rec); err != nil {
			return web.Fail(err)
		}
	}

	_ = options.PurgePageCache(r, site.ID)
	_ = event.Dispatch(r, events.PluginStateChanged{SiteID: site.ID, PluginID: manifest.ID, Active: true})

	inertia.Flash(r, "toast", "Plugin activated: "+manifest.Name)
	return web.Redirect("/admin/plugins")
}

func PluginsDeactivate(r *web.Request) *web.Response {
	if err := auth.Authorize(r, models.ManagePlugins()); err != nil {
		return web.Fail(err)
	}
	form, err := r.Validate[PluginActionForm]()
	if err != nil {
		return web.Fail(err)
	}
	site := activeSite(r)

	services.From(r).Plugins.Deactivate(form.PluginID)
	_, _ = db.Table("plugins").
		WhereEq("site_id", site.ID).
		WhereEq("plugin_id", form.PluginID).
		Update(r, db.Values{"active": false})

	_ = options.PurgePageCache(r, site.ID)
	_ = event.Dispatch(r, events.PluginStateChanged{SiteID: site.ID, PluginID: form.PluginID, Active: false})

	inertia.Flash(r, "toast", "Plugin deactivated: "+form.PluginID)
	return web.Redirect("/admin/plugins")
}
