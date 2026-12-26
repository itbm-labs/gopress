package seeders

import (
	"context"
	"crypto/rand"
	"fmt"
	"os"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/hash"
	"go.laravel.com/model"

	"github.com/itbm-labs/gopress/models"
)

var All = []laravel.Seeder{
	{Name: "database", Run: database, WithoutEvents: true},
}

// database seeds an initial GoPress installation: primary site, super admin,
// default taxonomies (category, post_tag), starter content, and menus.
func database(ctx context.Context) error {
	now := date.Now(ctx)

	existingSites, err := model.Query[models.Site]().Count(ctx)
	if err != nil {
		return err
	}
	if existingSites > 0 {
		return nil
	}

	site := models.Site{
		Domain:              "localhost",
		Path:                "/",
		Name:                "GoPress",
		Tagline:             "A modern WordPress-compatible CMS powered by Go",
		Locale:              "en",
		Timezone:            "UTC",
		ActiveTheme:         "starter-folio",
		PermalinkStructure:  "/%postname%/",
		PostsPerPage:        10,
		CommentsEnabled:     true,
		CommentModeration:   false,
		RegistrationEnabled: false,
		IsPrimary:           true,
		StorageQuotaMB:      2048,
		Settings: db.JSON[models.SiteSettings]{V: models.SiteSettings{
			HomepageMode:   "posts",
			SEOTitleSuffix: "GoPress",
		}},
	}
	if err := model.Create(ctx, &site); err != nil {
		return err
	}

	// A fixed password would let anybody sign in to a new site as its Super Admin.
	password := rand.Text()
	pwHash, err := hash.Make(ctx, password)
	if err != nil {
		return err
	}
	bio := "Site founder and lead editor."
	admin := models.User{
		Name:            "Admin",
		Username:        "admin",
		Email:           "admin@gopress.local",
		EmailVerifiedAt: &now,
		Password:        pwHash,
		Role:            models.RoleSuperAdmin,
		Bio:             &bio,
		Locale:          "en",
		Capabilities:    db.JSON[[]string]{V: []string{}},
	}
	if err := model.Create(ctx, &admin); err != nil {
		return err
	}

	siteUser := models.SiteUser{
		SiteID: site.ID,
		UserID: admin.ID,
		Role:   models.RoleAdministrator,
	}
	if err := model.Create(ctx, &siteUser); err != nil {
		return err
	}

	catTax := models.Taxonomy{
		SiteID:       site.ID,
		Slug:         "category",
		Label:        "Categories",
		Hierarchical: true,
		Public:       true,
		PostTypes:    db.JSON[[]string]{V: []string{"post"}},
		RewriteSlug:  "category",
	}
	if err := model.Create(ctx, &catTax); err != nil {
		return err
	}

	tagTax := models.Taxonomy{
		SiteID:       site.ID,
		Slug:         "post_tag",
		Label:        "Tags",
		Hierarchical: false,
		Public:       true,
		PostTypes:    db.JSON[[]string]{V: []string{"post"}},
		RewriteSlug:  "tag",
	}
	if err := model.Create(ctx, &tagTax); err != nil {
		return err
	}

	uncategorized := models.Term{
		SiteID:      site.ID,
		TaxonomyID:  catTax.ID,
		Name:        "Announcements",
		Slug:        "announcements",
		Description: "Release notes, product news, and editorial updates.",
		Meta:        db.JSON[map[string]any]{V: map[string]any{}},
		Count:       1,
	}
	if err := model.Create(ctx, &uncategorized); err != nil {
		return err
	}

	engCat := models.Term{
		SiteID:      site.ID,
		TaxonomyID:  catTax.ID,
		Name:        "Engineering",
		Slug:        "engineering",
		Description: "Deep dives into GoPress architecture and performance.",
		Meta:        db.JSON[map[string]any]{V: map[string]any{}},
	}
	if err := model.Create(ctx, &engCat); err != nil {
		return err
	}

	goTag := models.Term{
		SiteID:      site.ID,
		TaxonomyID:  tagTax.ID,
		Name:        "GoPress",
		Slug:        "gopress",
		Description: "Built with Go and Laravel Go.",
		Meta:        db.JSON[map[string]any]{V: map[string]any{}},
		Count:       1,
	}
	if err := model.Create(ctx, &goTag); err != nil {
		return err
	}

	welcomeBlocks := []models.BlockNode{
		{
			InstanceID: "welcome-p-1",
			BlockType:  "core/paragraph",
			Attributes: map[string]any{
				"content": "Welcome to GoPress. This is your first post—edit or delete it in the visual Block Editor, then start publishing with sub-millisecond Go speed.",
			},
		},
		{
			InstanceID: "welcome-h-2",
			BlockType:  "core/heading",
			Attributes: map[string]any{
				"level":   2,
				"content": "Why GoPress?",
			},
		},
		{
			InstanceID: "welcome-list-3",
			BlockType:  "core/list",
			Attributes: map[string]any{
				"ordered": false,
				"items": []any{
					"Compiled Go binary with zero per-request PHP bootstrapping",
					"Gutenberg-style Block Editor powered by Inertia v3 and React",
					"WordPress Template Hierarchy with Child Theme inheritance and theme.json",
					"Crash-isolated, hot-reloadable out-of-process gRPC plugins",
					"Native Multisite, Durable Workflows, RSS/Atom feeds, Sitemaps, and /api/v1",
				},
			},
		},
	}

	pubAt := now.Add(-1 * time.Minute)
	welcomePost := models.Post{
		SiteID:        site.ID,
		AuthorID:      admin.ID,
		PostType:      "post",
		Status:        models.PostStatusPublish,
		Slug:          "hello-gopress",
		Title:         "Hello, GoPress!",
		Excerpt:       "Welcome to GoPress—a WordPress-compatible CMS compiled to a single Go binary.",
		ContentBlocks: db.JSON[[]models.BlockNode]{V: welcomeBlocks},
		ContentHTML:   "<p>Welcome to GoPress. This is your first post—edit or delete it in the visual Block Editor, then start publishing with sub-millisecond Go speed.</p><h2>Why GoPress?</h2><ul><li>Compiled Go binary with zero per-request PHP bootstrapping</li><li>Gutenberg-style Block Editor powered by Inertia v3 and React</li><li>WordPress Template Hierarchy with Child Theme inheritance and theme.json</li><li>Crash-isolated, hot-reloadable out-of-process gRPC plugins</li><li>Native Multisite, Durable Workflows, RSS/Atom feeds, Sitemaps, and /api/v1</li></ul>",
		Meta:          db.JSON[map[string]any]{V: map[string]any{}},
		SEO: db.JSON[models.PostSEO]{V: models.PostSEO{
			Title:       "Hello, GoPress!",
			Description: "Welcome to GoPress—a WordPress-compatible CMS compiled to a single Go binary.",
			SchemaType:  "Article",
		}},
		CommentStatus: "open",
		CommentCount:  1,
		PublishedAt:   &pubAt,
	}
	if err := model.Create(ctx, &welcomePost); err != nil {
		return err
	}
	if err := model.Attach(ctx, &welcomePost, "terms", uncategorized.ID, goTag.ID); err != nil {
		return err
	}

	aboutPage := models.Post{
		SiteID:   site.ID,
		AuthorID: admin.ID,
		PostType: "page",
		Status:   models.PostStatusPublish,
		Slug:     "about",
		Title:    "About",
		Excerpt:  "Learn more about this GoPress publication.",
		ContentBlocks: db.JSON[[]models.BlockNode]{V: []models.BlockNode{
			{
				InstanceID: "about-p-1",
				BlockType:  "core/paragraph",
				Attributes: map[string]any{
					"content": "This site runs on GoPress—an open-source Content Management System built on Laravel Go.",
				},
			},
		}},
		ContentHTML:   "<p>This site runs on GoPress—an open-source Content Management System built on Laravel Go.</p>",
		Meta:          db.JSON[map[string]any]{V: map[string]any{}},
		SEO:           db.JSON[models.PostSEO]{V: models.PostSEO{SchemaType: "WebPage"}},
		CommentStatus: "closed",
		PublishedAt:   &pubAt,
	}
	if err := model.Create(ctx, &aboutPage); err != nil {
		return err
	}

	privacyPage := models.Post{
		SiteID:   site.ID,
		AuthorID: admin.ID,
		PostType: "page",
		Status:   models.PostStatusPublish,
		Slug:     "privacy-policy",
		Title:    "Privacy Policy",
		Excerpt:  "How we collect, export, and erase personal data under GDPR.",
		ContentBlocks: db.JSON[[]models.BlockNode]{V: []models.BlockNode{
			{
				InstanceID: "privacy-p-1",
				BlockType:  "core/paragraph",
				Attributes: map[string]any{
					"content": "We respect your privacy. You may request a complete export or permanent erasure of your personal data at any time.",
				},
			},
		}},
		ContentHTML:   "<p>We respect your privacy. You may request a complete export or permanent erasure of your personal data at any time.</p>",
		Meta:          db.JSON[map[string]any]{V: map[string]any{}},
		SEO:           db.JSON[models.PostSEO]{V: models.PostSEO{SchemaType: "WebPage"}},
		CommentStatus: "closed",
		PublishedAt:   &pubAt,
	}
	if err := model.Create(ctx, &privacyPage); err != nil {
		return err
	}

	welcomeComment := models.Comment{
		SiteID:      site.ID,
		PostID:      welcomePost.ID,
		AuthorName:  "A GoPress Reader",
		AuthorEmail: "reader@example.com",
		Content:     "Hi! This is a starter comment. Moderate, reply, or mark comments as spam from /admin/comments.",
		Status:      models.CommentStatusApproved,
		Meta:        db.JSON[map[string]any]{V: map[string]any{}},
	}
	if err := model.Create(ctx, &welcomeComment); err != nil {
		return err
	}

	primaryMenu := models.Menu{
		SiteID:   site.ID,
		Name:     "Primary Navigation",
		Slug:     "primary",
		Location: "primary",
		Items: db.JSON[[]models.MenuItem]{V: []models.MenuItem{
			{ID: "nav-home", Label: "Home", URL: "/", Type: "custom"},
			{ID: "nav-about", Label: "About", URL: "/about/", Type: "page", ObjectID: aboutPage.ID},
			{ID: "nav-cat", Label: "Announcements", URL: "/category/announcements", Type: "taxonomy", ObjectID: uncategorized.ID},
			{ID: "nav-feed", Label: "RSS", URL: "/feed", Type: "custom"},
		}},
	}
	if err := model.Create(ctx, &primaryMenu); err != nil {
		return err
	}

	footerMenu := models.Menu{
		SiteID:   site.ID,
		Name:     "Footer Links",
		Slug:     "footer",
		Location: "footer",
		Items: db.JSON[[]models.MenuItem]{V: []models.MenuItem{
			{ID: "ft-privacy", Label: "Privacy Policy", URL: "/privacy-policy/", Type: "page", ObjectID: privacyPage.ID},
			{ID: "ft-sitemap", Label: "Sitemap", URL: "/sitemap.xml", Type: "custom"},
			{ID: "ft-admin", Label: "Admin", URL: "/admin", Type: "custom"},
		}},
	}
	if err := model.Create(ctx, &footerMenu); err != nil {
		return err
	}

	defaultOptions := []models.Option{
		{SiteID: site.ID, Key: "blogname", Value: db.JSON[any]{V: site.Name}, Autoload: true},
		{SiteID: site.ID, Key: "blogdescription", Value: db.JSON[any]{V: site.Tagline}, Autoload: true},
		{SiteID: site.ID, Key: "posts_per_page", Value: db.JSON[any]{V: 10}, Autoload: true},
		{SiteID: site.ID, Key: "default_category", Value: db.JSON[any]{V: uncategorized.ID}, Autoload: true},
	}
	for i := range defaultOptions {
		if err := model.Create(ctx, &defaultOptions[i]); err != nil {
			return err
		}
	}

	fmt.Fprintf(os.Stdout, "Super Admin: %s, password: %s\nStore the password now. GoPress does not show it again.\n", admin.Email, password)
	return nil
}
