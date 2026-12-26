package bootstrap

import (
	laravel "go.laravel.com"
	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/db/mysql"
	"go.laravel.com/db/postgres"
	"go.laravel.com/db/sqlite"
	"go.laravel.com/inertia"
	"go.laravel.com/middleware"
	"go.laravel.com/web"

	"github.com/itbm-labs/gopress/commands"
	"github.com/itbm-labs/gopress/database/migrations"
	"github.com/itbm-labs/gopress/database/schema"
	"github.com/itbm-labs/gopress/database/seeders"
	"github.com/itbm-labs/gopress/internal/multisite"
	"github.com/itbm-labs/gopress/jobs"
	"github.com/itbm-labs/gopress/listeners"
	"github.com/itbm-labs/gopress/models"
	"github.com/itbm-labs/gopress/resources"
	"github.com/itbm-labs/gopress/routes"
	"github.com/itbm-labs/gopress/services"
	"github.com/itbm-labs/gopress/workflows"
)

func Options() laravel.Options {
	return laravel.Options{
		Routes: laravel.Routes{
			Web:       routes.Web,
			API:       routes.API,
			APIPrefix: "/api/v1",
			Channels:  routes.Channels,
			Health:    "/up",
		},
		Middleware: func(m *laravel.Middleware, cfg *config.Config) {
			m.Web.Append(auth.Session[models.User]{})
			m.Web.Append(multisite.ResolveMiddleware{})
			m.Web.Append(inertia.Middleware{
				Share:          share,
				ErrorPage:      "Error",
				EncryptHistory: true,
			})

			m.API.Append(multisite.ResolveMiddleware{})
			m.API.Append(middleware.ThrottlePerMinute(120).WithBucket("api"))
		},
		Views: resources.Views,

		Drivers:    []db.Driver{postgres.Driver, mysql.Driver, sqlite.Driver},
		Migrations: migrations.All,
		Schema:     schema.Dumps,
		Seeders:    seeders.All,

		Commands:   commands.All,
		Schedule:   commands.Schedule,
		Listeners:  listeners.All,
		Jobs:       jobs.All,
		Workflows:  workflows.All,
		Searchable: []any{models.Post{}},

		Ticks:    ticks(),
		Services: laravel.BuildServices(services.New),
	}
}

func share(r *web.Request) (inertia.Props, error) {
	props := inertia.Props{
		"name":   config.From(r).App.Name,
		"status": r.Session().Get("status"),
	}
	if site, ok := multisite.FromContext(r); ok {
		props["site"] = map[string]any{
			"id":           site.ID,
			"name":         site.Name,
			"domain":       site.Domain,
			"active_theme": site.ActiveTheme,
		}
	}
	if user := models.CurrentUser(r); user != nil {
		props["auth"] = map[string]any{
			"user":         user,
			"capabilities": user.EffectiveCapabilities(),
		}
	}
	return props, nil
}
