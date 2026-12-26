package routes

import (
	"go.laravel.com/config"
	"go.laravel.com/routing"

	"github.com/itbm-labs/gopress/handlers/api"
	"github.com/itbm-labs/gopress/models"
)

func API(route *routing.Router, cfg *config.Config) {
	// Public read-only Headless CMS endpoints (/api/v1/*).
	route.Get("/version", api.Version)
	route.Get("/site", api.SiteInfo)
	route.Get("/posts", api.PostsIndex)
	route.Get("/posts/{post}", api.PostsShow).Where("post", routing.Number)
	route.Get("/pages", api.PagesIndex)
	route.Get("/types", api.TypesIndex)
	route.Get("/taxonomies", api.TaxonomiesIndex)
	route.Get("/terms", api.TermsIndex)
	route.Get("/media", api.MediaIndex)
	route.Get("/comments", api.CommentsIndex)
	route.Get("/menus", api.MenusIndex)
	route.Get("/search", api.SearchIndex)

	// Authenticated write & management endpoints via Application Passwords (Bearer token).
	// Each group names the scope that the password needs.
	posts := route.Middleware(api.Authenticate(models.ScopePostsWrite))
	posts.Post("/posts", api.PostsStore)
	posts.Patch("/posts/{post}", api.PostsUpdate).Where("post", routing.Number)
	posts.Delete("/posts/{post}", api.PostsDestroy).Where("post", routing.Number)

	terms := route.Middleware(api.Authenticate(models.ScopeTermsWrite))
	terms.Post("/terms", api.TermsStore)
	terms.Delete("/terms/{term}", api.TermsDestroy).Where("term", routing.Number)

	media := route.Middleware(api.Authenticate(models.ScopeMediaWrite))
	media.Post("/media", api.MediaStore)
	media.Delete("/media/{media}", api.MediaDestroy).Where("media", routing.Number)

	comments := route.Middleware(api.Authenticate(models.ScopeCommentsWrite))
	comments.Post("/comments", api.CommentsStore)
	comments.Patch("/comments/{comment}", api.CommentsUpdate).Where("comment", routing.Number)
	comments.Delete("/comments/{comment}", api.CommentsDestroy).Where("comment", routing.Number)

	route.Get("/users/me", api.UsersMe).Middleware(api.Authenticate(api.AnyScope))
	route.Get("/users", api.UsersIndex).Middleware(api.Authenticate(models.ScopeUsersRead))
	route.Get("/settings", api.SettingsShow).Middleware(api.Authenticate(models.ScopeSettingsRead))
	route.Patch("/settings", api.SettingsUpdate).Middleware(api.Authenticate(models.ScopeSettingsWrite))

	// Custom plugin HTTP delegation (/api/v1/plugins/{plugin}/{path...}).
	route.Any("/plugins/{plugin}/{path...}", api.PluginProxy)
}
