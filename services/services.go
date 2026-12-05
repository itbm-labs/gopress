package services

import (
	"context"
	"log/slog"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/config"

	"github.com/itbm-labs/gopress/internal/plugins"
	"github.com/itbm-labs/gopress/internal/themes"
	"github.com/itbm-labs/gopress/resources"
)

// Services holds GoPress's singleton runtime engines wired once at boot.
type Services struct {
	Themes       *themes.Engine
	Plugins      *plugins.Manager
	Dispatcher   *plugins.Dispatcher
	HostServer   *plugins.HostServer
	PageCacheTTL time.Duration
	DefaultTheme string
}

func New(env *config.Env, app *laravel.App) Services {
	themesDir := env.String("GOPRESS_THEMES_DIR", "themes")
	pluginsDir := env.String("GOPRESS_PLUGINS_DIR", "plugins")
	defaultTheme := env.String("GOPRESS_DEFAULT_THEME", "starter-folio")

	pageCacheTTL := parseDuration(env.String("GOPRESS_PAGE_CACHE_TTL", "5m"), 5*time.Minute)
	blockTimeout := parseDuration(env.String("GOPRESS_PLUGIN_BLOCK_TIMEOUT", "1500ms"), 1500*time.Millisecond)
	filterTimeout := parseDuration(env.String("GOPRESS_PLUGIN_FILTER_TIMEOUT", "1500ms"), 1500*time.Millisecond)

	logger := slog.Default()
	themeEngine := themes.NewEngine(themesDir, resources.ThemeFallbacks)
	dispatcher := plugins.NewDispatcher(logger, blockTimeout, filterTimeout)
	hostServer := plugins.NewHostServer(app.Context(context.Background()), plugins.DBHostBackend{})
	pluginManager := plugins.NewManager(pluginsDir, logger, dispatcher, hostServer)

	return Services{
		Themes:       themeEngine,
		Plugins:      pluginManager,
		Dispatcher:   dispatcher,
		HostServer:   hostServer,
		PageCacheTTL: pageCacheTTL,
		DefaultTheme: defaultTheme,
	}
}

func From(ctx context.Context) *Services {
	return laravel.ServicesOf[*Services](ctx)
}

func parseDuration(raw string, fallback time.Duration) time.Duration {
	if raw == "" {
		return fallback
	}
	if d, err := time.ParseDuration(raw); err == nil {
		return d
	}
	return fallback
}
