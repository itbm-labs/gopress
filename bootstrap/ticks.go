package bootstrap

import (
	"context"
	"time"

	laravel "go.laravel.com"

	"github.com/itbm-labs/gopress/actions"
	"github.com/itbm-labs/gopress/services"
)

// ticks keep the plugin processes of each server and queue worker in step with the
// database, and stop them when the process ends.
func ticks() []laravel.Tick {
	return []laravel.Tick{
		{
			Name:        "gopress-sync-plugins",
			Every:       15 * time.Second,
			Immediately: true,
			Run:         actions.SyncPlugins,
		},
		{
			Name:          "gopress-stop-plugins",
			Every:         365 * 24 * time.Hour,
			RunOnShutdown: true,
			Run: func(ctx context.Context) error {
				services.From(ctx).Plugins.Shutdown()
				return nil
			},
		},
	}
}
