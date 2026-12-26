package actions

import (
	"context"
	"errors"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"github.com/itbm-labs/gopress/internal/multisite"
	"github.com/itbm-labs/gopress/internal/options"
	"github.com/itbm-labs/gopress/internal/plugins"
	"github.com/itbm-labs/gopress/internal/themes"
	"github.com/itbm-labs/gopress/models"
	"github.com/itbm-labs/gopress/services"
)

// CreateSite provisions a multisite tenant with its default taxonomies. When site is
// marked as primary, it takes over from the current primary site.
func CreateSite(ctx context.Context, site *models.Site) error {
	err := db.Transaction(ctx, func(ctx context.Context) error {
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
