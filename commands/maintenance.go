package commands

import (
	"context"
	"flag"
	"fmt"
	"runtime"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/cache"
	"go.laravel.com/config"
	"go.laravel.com/console"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"github.com/itbm-labs/gopress/internal/options"
	"github.com/itbm-labs/gopress/models"
	"github.com/itbm-labs/gopress/services"
)

// CacheFlush clears GoPress's autoloaded options cache, anonymous page cache, and compiled theme cache.
type CacheFlush struct {
	siteID int64
}

func (*CacheFlush) Name() string { return "cache:flush" }
func (*CacheFlush) Description() string {
	return "Flush GoPress options cache, anonymous page cache, and compiled theme templates"
}

func (cmd *CacheFlush) Flags(flags *flag.FlagSet) {
	flags.Int64Var(&cmd.siteID, "site", 0, "Flush only a single site ID (0 = all sites)")
}

func (cmd *CacheFlush) Run(ctx context.Context, c *console.Console) error {
	if cmd.siteID > 0 {
		_ = options.FlushSite(ctx, cmd.siteID)
		services.From(ctx).Themes.ClearCache()
		c.Successf("Flushed caches for site %d.", cmd.siteID)
		return nil
	}

	sites, _ := model.Query[models.Site]().Get(ctx)
	for _, s := range sites {
		_ = options.FlushSite(ctx, s.ID)
	}
	services.From(ctx).Themes.ClearCache()
	_ = cache.Flush(ctx)
	c.Successf("Flushed all GoPress caches (%d sites + compiled themes).", len(sites))
	return nil
}

// HealthCheck runs GoPress Site Health diagnostics from the terminal.
type HealthCheck struct{}

func (*HealthCheck) Name() string { return "health:check" }
func (*HealthCheck) Description() string {
	return "Run GoPress runtime, database, cache, queue, and plugin health diagnostics"
}

func (*HealthCheck) Run(ctx context.Context, c *console.Console) error {
	dbStart := time.Now()
	siteCount, dbErr := db.Table("sites").Count(ctx)
	dbMs := float64(time.Since(dbStart).Microseconds()) / 1000.0

	cacheStart := time.Now()
	_ = cache.Put(ctx, "gopress:cli:health", "ok", 15*time.Second)
	_, cacheOK, _ := cache.Get[string](ctx, "gopress:cli:health")
	cacheMs := float64(time.Since(cacheStart).Microseconds()) / 1000.0

	queuedJobs, _ := db.Table("jobs").Count(ctx)
	failedJobs, _ := db.Table("failed_jobs").Count(ctx)
	cfg := config.From(ctx)
	svc := services.From(ctx)

	dbStatus := c.Paint(console.Success, fmt.Sprintf("OK (%.2fms, %d sites)", dbMs, siteCount))
	if dbErr != nil {
		dbStatus = c.Paint(console.Error, dbErr.Error())
	}
	cacheStatus := c.Paint(console.Success, fmt.Sprintf("OK (%.2fms, store=%s)", cacheMs, cfg.Cache.Store))
	if !cacheOK {
		cacheStatus = c.Paint(console.Warning, "unreachable")
	}

	rows := [][]string{
		{"Go Runtime", runtime.Version()},
		{"Laravel Go", laravel.Version},
		{"Database", dbStatus},
		{"Cache", cacheStatus},
		{"Queue", fmt.Sprintf("connection=%s pending=%d failed=%d", cfg.Queue.Default, queuedJobs, failedJobs)},
		{"Active Plugin Processes", fmt.Sprintf("%d", len(svc.Plugins.Health()))},
	}
	c.Table([]string{"Check", "Status"}, rows)

	if dbErr != nil {
		return console.Exit(1)
	}
	return nil
}
