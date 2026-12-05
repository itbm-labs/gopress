package commands

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"runtime"
	"strings"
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

// SearchReplace performs JSON-aware search and replace across posts, block ASTs, and options
// (useful when migrating domains, e.g. staging.example.com -> example.com).
type SearchReplace struct {
	siteID int64
	dryRun bool
}

func (*SearchReplace) Name() string { return "search-replace" }
func (*SearchReplace) Description() string {
	return "JSON-aware search and replace across posts, blocks, and options"
}

func (cmd *SearchReplace) Flags(flags *flag.FlagSet) {
	flags.Int64Var(&cmd.siteID, "site", 0, "Restrict replacement to a specific site ID (0 = all sites)")
	flags.BoolVar(&cmd.dryRun, "dry-run", false, "Preview counts without writing changes to the database")
}

func (*SearchReplace) Arguments() []laravel.Argument {
	return []laravel.Argument{
		{Name: "old", Description: "Exact substring to search for", Required: true},
		{Name: "new", Description: "Replacement string", Required: true},
	}
}

func (cmd *SearchReplace) Run(ctx context.Context, c *console.Console) error {
	oldStr := c.Args[0]
	newStr := c.Args[1]
	if oldStr == "" {
		return fmt.Errorf("search string cannot be empty")
	}

	pq := model.Query[models.Post]()
	if cmd.siteID > 0 {
		pq = pq.WhereEq("site_id", cmd.siteID)
	}
	posts, err := pq.Get(ctx)
	if err != nil {
		return err
	}

	postsChanged := 0
	postReplacements := 0
	affectedSites := map[int64]bool{}

	for i := range posts {
		p := posts[i]
		changed := false
		if n := strings.Count(p.Title, oldStr); n > 0 {
			p.Title = strings.ReplaceAll(p.Title, oldStr, newStr)
			postReplacements += n
			changed = true
		}
		if n := strings.Count(p.Excerpt, oldStr); n > 0 {
			p.Excerpt = strings.ReplaceAll(p.Excerpt, oldStr, newStr)
			postReplacements += n
			changed = true
		}
		if n := strings.Count(p.ContentHTML, oldStr); n > 0 {
			p.ContentHTML = strings.ReplaceAll(p.ContentHTML, oldStr, newStr)
			postReplacements += n
			changed = true
		}
		if len(p.ContentBlocks.V) > 0 {
			if raw, err := json.Marshal(p.ContentBlocks.V); err == nil {
				var anyVal any
				if json.Unmarshal(raw, &anyVal) == nil {
					updated, n := replaceInJSON(anyVal, oldStr, newStr)
					if n > 0 {
						if encoded, err := json.Marshal(updated); err == nil {
							var blocksOut []models.BlockNode
							if json.Unmarshal(encoded, &blocksOut) == nil {
								p.ContentBlocks = db.JSON[[]models.BlockNode]{V: blocksOut}
								postReplacements += n
								changed = true
							}
						}
					}
				}
			}
		}
		if changed {
			postsChanged++
			affectedSites[p.SiteID] = true
			if !cmd.dryRun {
				if err := model.Save(ctx, &p); err != nil {
					return err
				}
			}
		}
	}

	oq := model.Query[models.Option]()
	if cmd.siteID > 0 {
		oq = oq.WhereEq("site_id", cmd.siteID)
	}
	optRows, err := oq.Get(ctx)
	if err != nil {
		return err
	}

	optionsChanged := 0
	optionReplacements := 0
	for i := range optRows {
		row := optRows[i]
		updated, n := replaceInJSON(row.Value.V, oldStr, newStr)
		if n > 0 {
			optionsChanged++
			optionReplacements += n
			affectedSites[row.SiteID] = true
			if !cmd.dryRun {
				row.Value = db.JSON[any]{V: updated}
				if err := model.Save(ctx, &row); err != nil {
					return err
				}
			}
		}
	}

	if !cmd.dryRun {
		for sid := range affectedSites {
			_ = options.FlushSite(ctx, sid)
			_ = options.PurgePageCache(ctx, sid)
		}
	}

	mode := "Applied"
	if cmd.dryRun {
		mode = "Dry run"
	}
	c.Table([]string{"Table", "Rows Matched", "Replacements"}, [][]string{
		{"posts", fmt.Sprintf("%d", postsChanged), fmt.Sprintf("%d", postReplacements)},
		{"options", fmt.Sprintf("%d", optionsChanged), fmt.Sprintf("%d", optionReplacements)},
	})
	c.Successf("%s: %d total replacements across %d rows.", mode, postReplacements+optionReplacements, postsChanged+optionsChanged)
	return nil
}

func replaceInJSON(v any, oldStr, newStr string) (any, int) {
	switch val := v.(type) {
	case string:
		n := strings.Count(val, oldStr)
		if n == 0 {
			return val, 0
		}
		return strings.ReplaceAll(val, oldStr, newStr), n
	case []any:
		total := 0
		out := make([]any, len(val))
		for i, item := range val {
			rep, n := replaceInJSON(item, oldStr, newStr)
			out[i] = rep
			total += n
		}
		return out, total
	case map[string]any:
		total := 0
		out := make(map[string]any, len(val))
		for k, item := range val {
			rep, n := replaceInJSON(item, oldStr, newStr)
			out[k] = rep
			total += n
		}
		return out, total
	default:
		return v, 0
	}
}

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
		_ = options.PurgePageCache(ctx, cmd.siteID)
		services.From(ctx).Themes.ClearCache()
		c.Successf("Flushed caches for site %d.", cmd.siteID)
		return nil
	}

	sites, _ := model.Query[models.Site]().Get(ctx)
	for _, s := range sites {
		_ = options.FlushSite(ctx, s.ID)
		_ = options.PurgePageCache(ctx, s.ID)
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
