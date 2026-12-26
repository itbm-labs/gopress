package admin

import (
	"go.laravel.com/auth"
	"go.laravel.com/event"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"github.com/itbm-labs/gopress/actions"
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
	site := multisite.Current(r)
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
	theme, err := services.From(r).Themes.LoadTheme(form.Slug)
	if err != nil {
		return web.Invalid("slug", "Theme not found on disk: "+form.Slug)
	}

	site := multisite.Current(r)
	if err := actions.ActivateTheme(r, &site, theme); err != nil {
		return web.Fail(err)
	}

	inertia.Flash(r, "toast", "Theme activated: "+theme.Name)
	return web.Redirect("/admin/themes")
}

type CustomizeThemeForm struct {
	Overrides map[string]string `json:"overrides"`
	CustomCSS string            `json:"custom_css"`
}

func (f *CustomizeThemeForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Overrides, rule.Max(100)),
		rule.Field(&f.CustomCSS, rule.Max(65536)),
	)
}

func ThemesCustomize(r *web.Request) *web.Response {
	if err := auth.Authorize(r, models.SwitchThemes()); err != nil {
		return web.Fail(err)
	}
	form, err := r.Validate[CustomizeThemeForm]()
	if err != nil {
		return web.Fail(err)
	}

	site := multisite.Current(r)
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
	site := multisite.Current(r)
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
			"active":      activeMap[m.ID],
			"running":     activeMap[m.ID] && mgr.IsRunning(m.ID),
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
	site := multisite.Current(r)

	manifest, err := services.From(r).Plugins.Activate(r, form.PluginID)
	if err != nil {
		return web.Invalid("plugin_id", err.Error())
	}

	if err := actions.RecordPluginActivation(r, site.ID, manifest); err != nil {
		return web.Fail(err)
	}
	if err := actions.SyncPlugins(r); err != nil {
		return web.Fail(err)
	}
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
	site := multisite.Current(r)

	if err := actions.RecordPluginDeactivation(r, site.ID, form.PluginID); err != nil {
		return web.Fail(err)
	}
	// Other sites can still use the plugin, so let the sync decide if its process stops.
	if err := actions.SyncPlugins(r); err != nil {
		return web.Fail(err)
	}
	_ = event.Dispatch(r, events.PluginStateChanged{SiteID: site.ID, PluginID: form.PluginID, Active: false})

	inertia.Flash(r, "toast", "Plugin deactivated: "+form.PluginID)
	return web.Redirect("/admin/plugins")
}
