package actions

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"github.com/itbm-labs/gopress/internal/multisite"
	"github.com/itbm-labs/gopress/internal/options"
	"github.com/itbm-labs/gopress/internal/permalinks"
	"github.com/itbm-labs/gopress/internal/plugins"
	"github.com/itbm-labs/gopress/internal/themes"
	"github.com/itbm-labs/gopress/models"
	"github.com/itbm-labs/gopress/services"
)

// maxSitePathLength is the size of the path column.
const maxSitePathLength = 191

// SaveSiteSettings checks and stores the settings that a site administrator changed.
func SaveSiteSettings(ctx context.Context, site *models.Site) error {
	if _, err := time.LoadLocation(site.Timezone); err != nil {
		return invalid("timezone", "The time zone is not valid.")
	}
	if !slices.Contains(permalinks.Structures, site.PermalinkStructure) {
		return invalid("permalink_structure", "The selected permalink structure is not supported.")
	}
	settings := site.Settings.V
	switch settings.HomepageMode {
	case "", "posts":
	case "page":
		found, err := model.Query[models.Post]().
			WhereEq("site_id", site.ID).
			WhereEq("post_type", "page").
			WhereEq("status", models.PostStatusPublish).
			WhereEq("id", settings.HomepagePostID).
			Exists(ctx)
		if err != nil {
			return err
		}
		if !found {
			return invalid("homepage_post_id", "Select a published page of this site as the homepage.")
		}
	default:
		return invalid("homepage_mode", "The homepage must show posts or a page.")
	}
	if err := model.Save(ctx, site); err != nil {
		return err
	}
	_ = options.Set(ctx, site.ID, "blogname", site.Name, true)
	_ = options.Set(ctx, site.ID, "blogdescription", site.Tagline, true)
	_ = multisite.InvalidateSitesCache(ctx)
	return options.PurgePageCache(ctx, site.ID)
}

// CreateSite provisions a multisite tenant with its default taxonomies. When site is
// marked as primary, it takes over from the current primary site.
func CreateSite(ctx context.Context, site *models.Site) error {
	site.Domain = strings.ToLower(strings.TrimSpace(site.Domain))
	site.Path = multisite.NormalizePath(site.Path)
	if site.Domain == "" || strings.ContainsAny(site.Domain, "/:@?# ") {
		return invalid("domain", "Enter only a host name, such as docs.example.com, without a scheme or a port.")
	}
	if len(site.Path) > maxSitePathLength || strings.ContainsAny(site.Path, "?# ") {
		return invalid("path", "Enter a path of at most 191 characters, such as / or /blog.")
	}
	if _, err := services.From(ctx).Themes.LoadTheme(site.ActiveTheme); err != nil {
		return invalid("active_theme", "The selected theme is not installed.")
	}
	taken, err := model.Query[models.Site]().WhereEq("domain", site.Domain).WhereEq("path", site.Path).Exists(ctx)
	if err != nil {
		return err
	}
	if taken {
		return invalid("domain", "A site with this domain and path already exists.")
	}
	err = db.Transaction(ctx, func(ctx context.Context) error {
		if site.IsPrimary {
			if _, err := db.Table("sites").WhereEq("is_primary", true).Update(ctx, db.Values{"is_primary": false}); err != nil {
				return err
			}
		}
		if err := model.Create(ctx, site); err != nil {
			return err
		}
		_, _, err := ensureDefaultTaxonomies(ctx, site.ID)
		return err
	})
	if err != nil {
		return err
	}
	return multisite.InvalidateSitesCache(ctx)
}

// ActivateTheme switches a site to an installed theme.
func ActivateTheme(ctx context.Context, site *models.Site, theme themes.ThemeJSON) error {
	if err := model.Update(ctx, site, db.Values{"active_theme": theme.Slug}); err != nil {
		return err
	}
	services.From(ctx).Themes.ClearCache()
	_ = multisite.InvalidateSitesCache(ctx)
	_ = options.PurgePageCache(ctx, site.ID)
	return nil
}

// RecordPluginActivation stores that a plugin is active on a site.
func RecordPluginActivation(ctx context.Context, siteID int64, manifest *plugins.Manifest) error {
	manifestMap, err := manifest.Map()
	if err != nil {
		return err
	}
	rec, err := model.Query[models.PluginRecord]().
		WhereEq("site_id", siteID).
		WhereEq("plugin_id", manifest.ID).
		First(ctx)
	var notFound *db.NotFoundError
	isNew := errors.As(err, &notFound)
	if err != nil && !isNew {
		return err
	}

	now := date.Now(ctx)
	rec.Name = manifest.Name
	rec.Version = manifest.Version
	rec.Manifest = db.JSON[map[string]any]{V: manifestMap}
	rec.Active = true
	rec.ActivatedAt = &now
	if isNew {
		rec.SiteID = siteID
		rec.PluginID = manifest.ID
		rec.Settings = db.JSON[map[string]any]{V: map[string]any{}}
		err = model.Create(ctx, &rec)
	} else {
		err = model.Save(ctx, &rec)
	}
	if err != nil {
		return err
	}
	_ = options.PurgePageCache(ctx, siteID)
	return nil
}

// RecordPluginDeactivation stores that a plugin is not active on a site.
func RecordPluginDeactivation(ctx context.Context, siteID int64, pluginID string) error {
	_, err := model.Query[models.PluginRecord]().
		WhereEq("site_id", siteID).
		WhereEq("plugin_id", pluginID).
		Update(ctx, db.Values{"active": false})
	if err != nil {
		return err
	}
	_ = options.PurgePageCache(ctx, siteID)
	return nil
}

// SyncPlugins makes this process run exactly the plugins that are active in the
// database. Servers and queue workers call it regularly, so a change that another
// process made reaches them too.
func SyncPlugins(ctx context.Context) error {
	records, err := model.Query[models.PluginRecord]().WhereEq("active", true).Get(ctx)
	if err != nil {
		return err
	}
	sites := map[string][]int64{}
	for _, rec := range records {
		sites[rec.PluginID] = append(sites[rec.PluginID], rec.SiteID)
	}
	return services.From(ctx).Plugins.Sync(ctx, sites)
}
