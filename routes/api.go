package routes

import (
	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/routing"

	"github.com/itbm-labs/gopress/handlers/api"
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
	authed := route.Middleware(auth.Via(api.AuthenticateToken))
	authed.Post("/posts", api.PostsStore)
	authed.Patch("/posts/{post}", api.PostsUpdate).Where("post", routing.Number)
	authed.Delete("/posts/{post}", api.PostsDestroy).Where("post", routing.Number)

	authed.Post("/terms", api.TermsStore)
	authed.Delete("/terms/{term}", api.TermsDestroy).Where("term", routing.Number)

	authed.Post("/media", api.MediaStore)
	authed.Delete("/media/{media}", api.MediaDestroy).Where("media", routing.Number)

	authed.Post("/comments", api.CommentsStore)
	authed.Patch("/comments/{comment}", api.CommentsUpdate).Where("comment", routing.Number)
	authed.Delete("/comments/{comment}", api.CommentsDestroy).Where("comment", routing.Number)

	authed.Get("/users/me", api.UsersMe)
	authed.Get("/users", api.UsersIndex)
	authed.Get("/settings", api.SettingsShow)
	authed.Patch("/settings", api.SettingsUpdate)

	// Custom plugin HTTP delegation (/api/v1/plugins/{plugin}/{path...}).
	route.Any("/plugins/{plugin}/{path...}", api.PluginProxy)
}
