package feature_test

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/mail"
	"go.laravel.com/mailtest"
	"go.laravel.com/model"

	"github.com/itbm-labs/gopress/mails"
	"github.com/itbm-labs/gopress/models"
	"github.com/itbm-labs/gopress/tests"
)

func TestPublicStorefrontPermalinksRedirectsAndFeeds(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")

	post, err := model.Query[models.Post]().
		WhereEq("post_type", "post").
		WhereEq("status", models.PostStatusPublish).
		First(client.Context())
	if err != nil {
		t.Fatalf("find seeded post: %v", err)
	}

	// 1. Homepage renders via starter-folio theme and caches anonymous response.
	res := client.Get("/")
	res.AssertOK()
	res.AssertSee(post.Title)
	if tpl := res.Header.Get("X-GoPress-Template"); tpl == "" {
		t.Fatal("expected X-GoPress-Template header on storefront render")
	}

	// Second guest request hits anonymous page cache.
	cached := client.Get("/")
	cached.AssertOK()
	if got := cached.Header.Get("X-GoPress-Cache"); got != "HIT" {
		t.Fatalf("expected X-GoPress-Cache=HIT on second guest request, got %q", got)
	}

	// 2. Pretty permalink resolves single post.
	client.Get("/" + post.Slug + "/").
		AssertOK().
		AssertSee(post.Title)

	// 3. Plain permalink (/?p=<id>) redirects 301 to canonical pretty URL.
	plain := client.WithoutRedirects().Get(fmt.Sprintf("/?p=%d", post.ID))
	plain.AssertStatus(http.StatusMovedPermanently)
	if loc := plain.Header.Get("Location"); loc != "/"+post.Slug+"/" {
		t.Fatalf("expected 301 Location /%s/, got %q", post.Slug, loc)
	}

	// 4. Old slug triggers 301 canonical redirect.
	if post.Meta.V == nil {
		post.Meta.V = map[string]any{}
	}
	post.Meta.V["_old_slugs"] = []string{"legacy-welcome-slug"}
	if err := model.Save(client.Context(), &post); err != nil {
		t.Fatalf("save old slug meta: %v", err)
	}
	oldRes := client.WithoutRedirects().Get("/legacy-welcome-slug/")
	oldRes.AssertStatus(http.StatusMovedPermanently)
	if loc := oldRes.Header.Get("Location"); loc != "/"+post.Slug+"/" {
		t.Fatalf("expected 301 from old slug to /%s/, got %q", post.Slug, loc)
	}

	// 5. Unknown slug renders themed 404.
	client.Get("/does-not-exist-anywhere/").
		AssertStatus(http.StatusNotFound).
		AssertSee("404")

	// 6. Archives & search.
	client.Get("/category/announcements").AssertOK().AssertSee(post.Title)
	client.Get("/author/admin").AssertOK().AssertSee(post.Title)
	client.Get("/search?q=GoPress").AssertOK().AssertSee(post.Title)

	// 7. Syndication & SEO endpoints.
	rss := client.Get("/feed")
	rss.AssertOK().AssertSee("<rss").AssertSee(post.Title)

	atom := client.Get("/feed/atom")
	atom.AssertOK().AssertSee("<feed").AssertSee(post.Title)

	smIdx := client.Get("/sitemap.xml")
	smIdx.AssertOK().AssertSee("sitemap-post-1.xml")

	smChunk := client.Get("/sitemap-post-1.xml")
	smChunk.AssertOK().AssertSee("/" + post.Slug + "/")

	robots := client.Get("/robots.txt")
	robots.AssertOK().AssertSee("Sitemap:").AssertSee("Disallow: /admin/")
}

func TestChildThemeInheritanceAndSafeAssetServing(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")

	site, err := model.Query[models.Site]().OrderBy("id").First(client.Context())
	if err != nil {
		t.Fatalf("find site: %v", err)
	}
	site.ActiveTheme = "starter-folio-dark"
	if err := model.Save(client.Context(), &site); err != nil {
		t.Fatalf("switch to child theme: %v", err)
	}

	// Child theme inherits parent templates and injects dark tokens.
	res := client.Get("/")
	res.AssertOK()
	if !strings.Contains(res.Body, "#0b1120") && !strings.Contains(res.Body, "starter-folio") {
		t.Fatalf("expected child theme styling in response")
	}

	// Static theme asset serves safely.
	client.Get("/themes/starter-folio/assets/style.css").
		AssertOK().
		AssertSee("--gp-")

	// Path traversal is rejected.
	client.Get("/themes/starter-folio/assets/../../go.mod").
		AssertStatus(http.StatusNotFound)
}

func TestPublicCommentSubmissionSanitizesHTMLAndEmailsAuthor(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")
	emails := mailtest.New(client)

	post, err := model.Query[models.Post]().
		WhereEq("post_type", "post").
		WhereEq("status", models.PostStatusPublish).
		First(client.Context())
	if err != nil {
		t.Fatalf("find post: %v", err)
	}

	res := client.WithoutRedirects().Post(fmt.Sprintf("/posts/%d/comments", post.ID), url.Values{
		"author_name":  {"Grace Hopper"},
		"author_email": {"grace@example.com"},
		"content":      {"Great post! <script>alert('xss')</script><strong>Love GoPress</strong>"},
	})
	res.AssertStatus(http.StatusFound)

	comments, err := model.Query[models.Comment]().
		WhereEq("post_id", post.ID).
		WhereEq("author_email", "grace@example.com").
		Get(client.Context())
	if err != nil || len(comments) != 1 {
		t.Fatalf("expected 1 created comment, got %d (err=%v)", len(comments), err)
	}
	if strings.Contains(comments[0].Content, "<script") {
		t.Fatalf("expected script tag to be stripped, got: %s", comments[0].Content)
	}
	if !strings.Contains(comments[0].Content, "<strong>Love GoPress</strong>") {
		t.Fatalf("expected safe formatting tag to be preserved, got: %s", comments[0].Content)
	}

	emails.AssertSent(func(m mails.CommentNotification, e *mail.Email) bool {
		return m.AuthorName == "Grace Hopper" && e.HasTo("admin@gopress.local")
	})

	// Database should reflect the comment record.
	client.AssertDatabaseHas("comments", db.Values{
		"post_id":      post.ID,
		"author_email": "grace@example.com",
	})
}
