package multisite

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"strings"
	"time"

	"go.laravel.com/cache"
	"go.laravel.com/log"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"github.com/itbm-labs/gopress/models"
)

type siteContextKey struct{}

// WithSite attaches a resolved site, and the roles of its users, to ctx.
func WithSite(ctx context.Context, site models.Site) context.Context {
	return context.WithValue(models.WithSiteRoles(ctx, site.ID), siteContextKey{}, site)
}

// FromContext retrieves the current site from ctx.
func FromContext(ctx context.Context) (models.Site, bool) {
	site, ok := ctx.Value(siteContextKey{}).(models.Site)
	return site, ok
}

// Current returns the site attached to ctx, or the primary site when the request
// did not pass through [ResolveMiddleware]. It returns a zero Site when no site exists.
func Current(ctx context.Context) models.Site {
	if site, ok := FromContext(ctx); ok && site.ID > 0 {
		return site
	}
	site, _ := Primary(ctx)
	return site
}

// Primary loads the primary site, or the oldest site when none is marked as primary.
func Primary(ctx context.Context) (models.Site, error) {
	return model.Query[models.Site]().OrderByDesc("is_primary").OrderBy("id").First(ctx)
}

// MediaPrefix returns the object storage prefix isolated to a site.
func MediaPrefix(siteID int64) string {
	return fmt.Sprintf("sites/%d/uploads", siteID)
}

// CacheKey namespaces a cache key by site_id.
func CacheKey(siteID int64, suffix string) string {
	return fmt.Sprintf("site:%d:%s", siteID, suffix)
}

// ResolveMiddleware resolves the active multisite tenant from Host and path
// and injects it into the request context and structured log attributes.
type ResolveMiddleware struct{}

func (ResolveMiddleware) Handle(r *web.Request, next web.Next) *web.Response {
	site, found, err := Resolve(r, r.Hostname(), r.URL.Path)
	if err != nil {
		return web.Fail(err)
	}
	if !found {
		return next(r)
	}
	if site.IsArchived && !strings.HasPrefix(r.URL.Path, "/network") && !strings.HasPrefix(r.URL.Path, "/login") {
		return web.HTML("<h1>Site Archived</h1><p>This site is currently archived by the network administrator.</p>").
			WithStatus(http.StatusServiceUnavailable)
	}

	ctx := WithSite(r.Context(), site)
	ctx = log.With(ctx, "site_id", site.ID)
	return next(r.WithContext(ctx))
}

// Resolve looks up the matching Site by host + subdirectory path, falling back to
// the primary site (or first non-archived site). Results are cached briefly.
func Resolve(ctx context.Context, host, reqPath string) (models.Site, bool, error) {
	host = strings.ToLower(strings.TrimSpace(host))
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}

	sites, err := loadSites(ctx)
	if err != nil {
		return models.Site{}, false, err
	}
	if len(sites) == 0 {
		return models.Site{}, false, nil
	}

	// 1. Exact domain + longest subdirectory path match.
	var best *models.Site
	bestLen := -1
	for i := range sites {
		s := &sites[i]
		if !strings.EqualFold(s.Domain, host) {
			continue
		}
		p := NormalizePath(s.Path)
		if p == "/" {
			if bestLen < 1 {
				best = s
				bestLen = 1
			}
			continue
		}
		if reqPath == p || strings.HasPrefix(reqPath, p+"/") {
			if len(p) > bestLen {
				best = s
				bestLen = len(p)
			}
		}
	}
	if best != nil {
		return *best, true, nil
	}

	// 2. Fallback to primary site.
	for i := range sites {
		if sites[i].IsPrimary {
			return sites[i], true, nil
		}
	}

	return sites[0], true, nil
}

// InvalidateSitesCache clears the cached multisite directory after site changes.
func InvalidateSitesCache(ctx context.Context) error {
	return cache.Forget(ctx, "gopress:sites:all")
}

func loadSites(ctx context.Context) ([]models.Site, error) {
	return cache.Remember(ctx, "gopress:sites:all", 2*time.Minute, func(ctx context.Context) ([]models.Site, error) {
		return model.Query[models.Site]().OrderBy("id").Get(ctx)
	})
}

// NormalizePath returns the stored form of a site's mount path, such as "/" or "/blog".
func NormalizePath(p string) string {
	p = strings.TrimSpace(p)
	if p == "" || p == "/" {
		return "/"
	}
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	return strings.TrimRight(p, "/")
}
