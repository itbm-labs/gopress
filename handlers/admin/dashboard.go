package admin

import (
	"context"
	"runtime"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/auth"
	"go.laravel.com/cache"
	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"github.com/itbm-labs/gopress/internal/multisite"
	"github.com/itbm-labs/gopress/models"
	"github.com/itbm-labs/gopress/services"
)

// Dashboard renders /admin with instant first paint and inertia.Defer widgets for analytics & health.
func Dashboard(r *web.Request) *web.Response {
	if err := auth.Authorize(r, models.AccessAdmin()); err != nil {
		return web.Fail(err)
	}
	site := multisite.Current(r)
	user := models.CurrentUser(r)

	return inertia.Render("Admin/Dashboard", inertia.Props{
		"site": site,
		"stats": inertia.Defer(func(ctx context.Context) (map[string]any, error) {
			publishedPosts, _ := model.Query[models.Post]().WhereEq("site_id", site.ID).WhereEq("post_type", "post").WhereEq("status", models.PostStatusPublish).Count(ctx)
			draftPosts, _ := model.Query[models.Post]().WhereEq("site_id", site.ID).WhereEq("post_type", "post").WhereEq("status", models.PostStatusDraft).Count(ctx)
			pagesCount, _ := model.Query[models.Post]().WhereEq("site_id", site.ID).WhereEq("post_type", "page").WhereNe("status", models.PostStatusTrash).Count(ctx)
			mediaCount, _ := model.Query[models.Post]().WhereEq("site_id", site.ID).WhereEq("post_type", "attachment").Count(ctx)
			pendingComments, _ := model.Query[models.Comment]().WhereEq("site_id", site.ID).WhereEq("status", models.CommentStatusPending).Count(ctx)
			usersCount, _ := model.Query[models.SiteUser]().WhereEq("site_id", site.ID).Count(ctx)
			activePlugins := len(services.From(ctx).Plugins.Health())

			return map[string]any{
				"published_posts":  publishedPosts,
				"draft_posts":      draftPosts,
				"pages":            pagesCount,
				"media":            mediaCount,
				"pending_comments": pendingComments,
				"users":            usersCount,
				"active_plugins":   activePlugins,
			}, nil
		}),
		"recentPosts": inertia.Defer(func(ctx context.Context) ([]models.Post, error) {
			if !user.Can(models.CapEditPosts) {
				return []models.Post{}, nil
			}
			q := model.Query[models.Post]()
			if !user.Can(models.CapEditOthersPosts) {
				q = q.WhereEq("author_id", user.ID)
			}
			return q.
				WhereEq("site_id", site.ID).
				WhereIn("post_type", []string{"post", "page"}).
				WhereNe("status", models.PostStatusTrash).
				With("author").
				OrderByDesc("updated_at").
				Limit(6).
				Get(ctx)
		}),
		"recentComments": inertia.Defer(func(ctx context.Context) ([]models.Comment, error) {
			if !user.Can(models.CapModerateComments) {
				return []models.Comment{}, nil
			}
			return model.Query[models.Comment]().
				WhereEq("site_id", site.ID).
				With("post").
				OrderByDesc("created_at").
				Limit(5).
				Get(ctx)
		}),
	})
}

// Health renders the live Site Health & Observability screen at /admin/health.
func Health(r *web.Request) *web.Response {
	if err := auth.Authorize(r, models.ManageSiteOptions()); err != nil {
		return web.Fail(err)
	}

	return inertia.Render("Admin/Health", inertia.Props{
		"diagnostics": inertia.Defer(func(ctx context.Context) (map[string]any, error) {
			dbStart := time.Now()
			_, dbErr := db.Table("sites").Count(ctx)
			dbLatencyMs := float64(time.Since(dbStart).Microseconds()) / 1000.0

			cacheStart := time.Now()
			_ = cache.Put(ctx, "gopress:health:ping", "ok", 10*time.Second)
			_, cacheOK, _ := cache.Get[string](ctx, "gopress:health:ping")
			cacheLatencyMs := float64(time.Since(cacheStart).Microseconds()) / 1000.0

			queuedJobs, _ := db.Table("jobs").Count(ctx)
			failedJobs, _ := db.Table("failed_jobs").Count(ctx)

			var mem runtime.MemStats
			runtime.ReadMemStats(&mem)

			cfg := config.From(ctx)
			return map[string]any{
				"go_version":       runtime.Version(),
				"laravel_version":  laravel.Version,
				"goroutines":       runtime.NumGoroutine(),
				"memory_alloc_mb":  float64(mem.Alloc) / (1024 * 1024),
				"db_ok":            dbErr == nil,
				"db_latency_ms":    dbLatencyMs,
				"cache_store":      cfg.Cache.Store,
				"cache_ok":         cacheOK,
				"cache_latency_ms": cacheLatencyMs,
				"queue_connection": cfg.Queue.Default,
				"queued_jobs":      queuedJobs,
				"failed_jobs":      failedJobs,
				"plugins":          services.From(ctx).Plugins.Health(),
			}, nil
		}),
	})
}
