package services

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/config"

	"github.com/itbm-labs/gopress/internal/outbound"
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
	Outbound     *outbound.Policy
	OutboundHTTP *http.Transport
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
	dispatcher := plugins.NewDispatcher(logger, blockTimeout, filterTimeout)
	themeEngine := themes.NewEngine(themesDir, resources.ThemeFallbacks, dispatcher.RewriteSlug)
	pluginDataDir := env.String("GOPRESS_PLUGIN_STORAGE_DIR", "storage/plugins")
	sandbox, err := plugins.ParseSandboxMode(env.String("GOPRESS_PLUGIN_SANDBOX", ""))
	if err != nil {
		logger.Error("GOPRESS_PLUGIN_SANDBOX is not valid, so plugins start only in a sandbox", "err", err)
	}
	hostServer := plugins.NewHostServer(app.Context(context.Background()), plugins.DBHostBackend{})
	pluginManager := plugins.NewManager(pluginsDir, pluginDataDir, sandbox, logger, dispatcher, hostServer)

	policy, err := outbound.NewPolicy(env.String("GOPRESS_OUTBOUND_ALLOWED_NETWORKS", ""))
	if err != nil {
		logger.Error("GOPRESS_OUTBOUND_ALLOWED_NETWORKS is not valid, so GoPress permits only public addresses", "err", err)
		policy = &outbound.Policy{}
	}

	return Services{
		Themes:       themeEngine,
		Plugins:      pluginManager,
		Dispatcher:   dispatcher,
		HostServer:   hostServer,
		Outbound:     policy,
		OutboundHTTP: policy.Transport(),
		PageCacheTTL: pageCacheTTL,
		DefaultTheme: defaultTheme,
	}
}

func From(ctx context.Context) *Services {
	return laravel.ServicesOf[*Services](ctx)
}

func parseDuration(raw string, fallback time.Duration) time.Duration {
	if d, err := time.ParseDuration(raw); err == nil {
		return d
	}
	return fallback
}
