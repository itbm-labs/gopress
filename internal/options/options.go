package options

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"time"

	"go.laravel.com/cache"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"github.com/itbm-labs/gopress/internal/multisite"
	"github.com/itbm-labs/gopress/models"
)

const autoloadTTL = 10 * time.Minute

// Autoload loads all autoloaded wp_options for a site into a single cached map.
func Autoload(ctx context.Context, siteID int64) (map[string]any, error) {
	key := multisite.CacheKey(siteID, "options:autoload")
	return cache.Remember(ctx, key, autoloadTTL, func(ctx context.Context) (map[string]any, error) {
		rows, err := model.Query[models.Option]().
			WhereEq("site_id", siteID).
			WhereEq("autoload", true).
			Get(ctx)
		if err != nil {
			return nil, err
		}
		out := make(map[string]any, len(rows))
		for _, row := range rows {
			out[row.Key] = row.Value.V
		}
		return out, nil
	})
}

// Get retrieves an option value for a site, checking autoload cache first.
func Get(ctx context.Context, siteID int64, key string) (any, bool, error) {
	loaded, err := Autoload(ctx, siteID)
	if err == nil {
		if val, ok := loaded[key]; ok {
			return val, true, nil
		}
	}

	opt, err := model.Query[models.Option]().
		WhereEq("site_id", siteID).
		WhereEq("key", key).
		First(ctx)
	if err != nil {
		var notFound *db.NotFoundError
		if errors.As(err, &notFound) {
			return nil, false, nil
		}
		return nil, false, err
	}
	return opt.Value.V, true, nil
}

// Set creates or updates a site option and refreshes the autoload cache.
func Set(ctx context.Context, siteID int64, key string, value any, autoload bool) error {
	existing, err := model.Query[models.Option]().
		WhereEq("site_id", siteID).
		WhereEq("key", key).
		First(ctx)
	if err != nil {
		var notFound *db.NotFoundError
		if !errors.As(err, &notFound) {
			return err
		}
		opt := models.Option{
			SiteID:   siteID,
			Key:      key,
			Value:    db.JSON[any]{V: value},
			Autoload: autoload,
		}
		if err := model.Create(ctx, &opt); err != nil {
			return err
		}
	} else {
		existing.Value = db.JSON[any]{V: value}
		existing.Autoload = autoload
		if err := model.Save(ctx, &existing); err != nil {
			return err
		}
	}

	return FlushSite(ctx, siteID)
}

// Delete removes an option and invalidates the site's autoload cache.
func Delete(ctx context.Context, siteID int64, key string) error {
	_, err := model.Query[models.Option]().
		WhereEq("site_id", siteID).
		WhereEq("key", key).
		Delete(ctx)
	if err != nil {
		return err
	}
	return FlushSite(ctx, siteID)
}

// FlushSite clears the site's autoloaded options cache and bumps its page cache generation.
func FlushSite(ctx context.Context, siteID int64) error {
	_ = cache.Forget(ctx, multisite.CacheKey(siteID, "options:autoload"))
	return PurgePageCache(ctx, siteID)
}

// GetTransient retrieves an expiring transient value backed by Laravel Go Cache.
func GetTransient[T any](ctx context.Context, siteID int64, name string) (T, bool, error) {
	return cache.Get[T](ctx, multisite.CacheKey(siteID, "transient:"+name))
}

// SetTransient stores a temporary expiring value for a site.
func SetTransient(ctx context.Context, siteID int64, name string, value any, ttl time.Duration) error {
	return cache.Put(ctx, multisite.CacheKey(siteID, "transient:"+name), value, ttl)
}

// DeleteTransient deletes a transient key.
func DeleteTransient(ctx context.Context, siteID int64, name string) error {
	return cache.Forget(ctx, multisite.CacheKey(siteID, "transient:"+name))
}

// PageCacheEntry holds a cached rendered HTML page for anonymous visitors.
type PageCacheEntry struct {
	HTML        string `json:"html"`
	ContentType string `json:"content_type"`
	Status      int    `json:"status"`
}

func pageVersionKey(siteID int64) string {
	return multisite.CacheKey(siteID, "pagecache:version")
}

func pageVersion(ctx context.Context, siteID int64) int64 {
	v, ok, err := cache.Get[int64](ctx, pageVersionKey(siteID))
	if err != nil || !ok {
		return 1
	}
	return v
}

func pageKey(siteID, version int64, reqURI string) string {
	sum := sha256.Sum256([]byte(reqURI))
	return fmt.Sprintf("site:%d:page:v%d:%s", siteID, version, hex.EncodeToString(sum[:12]))
}

// GetCachedPage retrieves an anonymous full-page cache entry if present.
func GetCachedPage(ctx context.Context, siteID int64, reqURI string) (PageCacheEntry, bool) {
	ver := pageVersion(ctx, siteID)
	entry, ok, err := cache.Get[PageCacheEntry](ctx, pageKey(siteID, ver, reqURI))
	if err != nil || !ok {
		return PageCacheEntry{}, false
	}
	return entry, true
}

// PutCachedPage stores an anonymous full-page cache entry.
func PutCachedPage(ctx context.Context, siteID int64, reqURI string, entry PageCacheEntry, ttl time.Duration) error {
	if ttl <= 0 {
		return nil
	}
	ver := pageVersion(ctx, siteID)
	return cache.Put(ctx, pageKey(siteID, ver, reqURI), entry, ttl)
}

// PurgePageCache atomically invalidates all cached pages for a site by bumping its generation token.
func PurgePageCache(ctx context.Context, siteID int64) error {
	_, err := cache.IncrementOrAdd(ctx, pageVersionKey(siteID), 1, 30*24*time.Hour)
	return err
}

// IntValue converts an arbitrary option value to an int with fallback.
func IntValue(val any, fallback int) int {
	switch v := val.(type) {
	case int:
		return v
	case int64:
		return int(v)
	case float64:
		return int(v)
	case string:
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return fallback
}
