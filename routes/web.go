package routes

import (
	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/head"
	"go.laravel.com/middleware"
	"go.laravel.com/routing"

	"github.com/itbm-labs/gopress/handlers/admin"
	"github.com/itbm-labs/gopress/handlers/public"
	"github.com/itbm-labs/gopress/handlers/registrations"
	"github.com/itbm-labs/gopress/handlers/sessions"
)

func Web(route *routing.Router, cfg *config.Config) {
	// Syndication, SEO, search, and static theme assets.
	route.Get("/feed", public.RSSFeed).Name("feed.rss")
	route.Get("/feed/atom", public.AtomFeed).Name("feed.atom")
	route.Get("/sitemap.xml", public.SitemapIndex).Name("sitemap.index")
	route.Get("/sitemaps/{kind}/{page}", public.SitemapChunk).Where("page", routing.Number).Name("sitemap.chunk")
	route.Get("/robots.txt", public.RobotsTxt)
	route.Get("/search", public.Search).Name("search")
	route.Get("/themes/{theme}/assets/{path...}", public.ThemeAsset)

	// Taxonomy, author, and date archives.
	route.Get("/category/{slug}", public.TaxonomyArchive).Name("archive.category")
	route.Get("/tag/{slug}", public.TaxonomyArchive).Name("archive.tag")
	route.Get("/taxonomy/{taxonomy}/{slug}", public.TaxonomyArchive).Name("archive.taxonomy")
	route.Get("/author/{username}", public.AuthorArchive).Name("archive.author")
	route.Get("/archive/{year}/{month?}", public.DateArchive).Where("year", routing.Number)

	// Public comment submission (rate-limited).
	route.Post("/posts/{post}/comments", public.PostComment).
		Where("post", routing.Number).
		Middleware(middleware.ThrottlePerMinute(20).WithBucket("comments")).
		Name("comments.store")

	// Personal data archives, from the link in the email to the person who asked for one.
	route.Get("/privacy/exports/{request}", public.PrivacyExport).
		Where("request", routing.Number).
		Middleware(middleware.ValidateSignature{}).
		Name("privacy.export")

	// Authentication routes.
	guest := route.Middleware(auth.RedirectIfAuthenticated{})
	guest.Get("/login", sessions.Create).Name("login")
	guest.Post("/login", sessions.Store).
		Middleware(middleware.ThrottlePerMinute(15).WithBucket("login"))
	guest.Get("/register", registrations.Create).Name("register")
	guest.Post("/register", registrations.Store).
		Middleware(middleware.ThrottlePerMinute(10).WithBucket("register"))
	route.Post("/logout", sessions.Destroy).Middleware(auth.Authenticate{}).Name("logout")

	// GoPress Admin Panel (wp-admin equivalent via Inertia v3).
	adm := route.Prefix("/admin").
		Middleware(auth.Authenticate{}).
		WithHead(head.Head{Robots: "noindex, nofollow"})

	adm.Get("", admin.Dashboard).Name("dashboard")
	adm.Get("/posts", admin.PostsIndex).Name("admin.posts.index")
	adm.Get("/posts/create", admin.PostsCreate).Name("admin.posts.create")
	adm.Post("/posts", admin.PostsStore).Name("admin.posts.store")
	adm.Get("/posts/{post}/edit", admin.PostsEdit).Where("post", routing.Number).Name("admin.posts.edit")
	adm.Put("/posts/{post}", admin.PostsUpdate).Where("post", routing.Number).Name("admin.posts.update")
	adm.Delete("/posts/{post}", admin.PostsDestroy).Where("post", routing.Number).Name("admin.posts.destroy")
	adm.Post("/posts/{post}/autosave", admin.PostsAutosave).Where("post", routing.Number)
	adm.Post("/posts/{post}/lock", admin.PostsLock).Where("post", routing.Number)
	adm.Post("/posts/{post}/revisions/{revision}/restore", admin.PostsRestoreRevision).
		Where("post", routing.Number).Where("revision", routing.Number)
	adm.Post("/posts/{post}/approval", admin.PostsReviewDecision).Where("post", routing.Number)

	adm.Get("/media", admin.MediaIndex).Name("admin.media.index")
	adm.Post("/media", admin.MediaStore).Name("admin.media.store")
	adm.Patch("/media/{media}", admin.MediaUpdate).Where("media", routing.Number)
	adm.Delete("/media/{media}", admin.MediaDestroy).Where("media", routing.Number)

	adm.Get("/taxonomies", admin.TaxonomiesIndex).Name("admin.taxonomies.index")
	adm.Post("/taxonomies/terms", admin.TermsStore).Name("admin.terms.store")
	adm.Delete("/taxonomies/terms/{term}", admin.TermsDestroy).Where("term", routing.Number)

	adm.Get("/comments", admin.CommentsIndex).Name("admin.comments.index")
	adm.Patch("/comments/{comment}", admin.CommentsUpdate).Where("comment", routing.Number)
	adm.Delete("/comments/{comment}", admin.CommentsDestroy).Where("comment", routing.Number)

	adm.Get("/menus", admin.MenusIndex).Name("admin.menus.index")
	adm.Post("/menus", admin.MenusStore)
	adm.Put("/menus/{menu}", admin.MenusUpdate).Where("menu", routing.Number)
	adm.Delete("/menus/{menu}", admin.MenusDestroy).Where("menu", routing.Number)

	adm.Get("/themes", admin.ThemesIndex).Name("admin.themes.index")
	adm.Post("/themes/activate", admin.ThemesActivate)
	adm.Post("/themes/customize", admin.ThemesCustomize)

	adm.Get("/plugins", admin.PluginsIndex).Name("admin.plugins.index")
	adm.Post("/plugins/activate", admin.PluginsActivate)
	adm.Post("/plugins/deactivate", admin.PluginsDeactivate)

	adm.Get("/users", admin.UsersIndex).Name("admin.users.index")
	adm.Post("/users", admin.UsersStore)
	adm.Patch("/users/{user}", admin.UsersUpdate).Where("user", routing.Number)
	adm.Delete("/users/{user}", admin.UsersDestroy).Where("user", routing.Number)
	adm.Post("/users/tokens", admin.AppPasswordsStore)
	adm.Delete("/users/tokens/{token}", admin.AppPasswordsDestroy).Where("token", routing.Number)

	adm.Get("/settings", admin.SettingsShow).Name("admin.settings.index")
	adm.Put("/settings", admin.SettingsUpdate)
	adm.Post("/settings/webhooks", admin.WebhooksStore)
	adm.Delete("/settings/webhooks/{webhook}", admin.WebhooksDestroy).Where("webhook", routing.Number)
	adm.Post("/settings/import-wxr", admin.ImportWXRStore)
	adm.Get("/settings/export-wxr", admin.ExportWXRDownload)
	adm.Post("/settings/privacy", admin.PrivacyRequestStore)

	adm.Get("/health", admin.Health).Name("admin.health")

	// Multisite Network Admin (Super Admin).
	net := route.Prefix("/network/admin").
		Middleware(auth.Authenticate{}).
		WithHead(head.Head{Robots: "noindex, nofollow"})
	net.Get("", admin.NetworkIndex).Name("network.index")
	net.Post("/sites", admin.NetworkSitesStore)
	net.Patch("/sites/{site}", admin.NetworkSitesUpdate).Where("site", routing.Number)

	// Public homepage and dynamic WordPress permalink fallback router.
	route.Get("/", public.Home).Name("home")
	route.Fallback(public.ResolvePermalink)
}
