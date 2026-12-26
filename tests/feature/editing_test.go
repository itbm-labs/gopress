package feature_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"github.com/itbm-labs/gopress/actions"
	"github.com/itbm-labs/gopress/database/factories"
	"github.com/itbm-labs/gopress/models"
	"github.com/itbm-labs/gopress/tests"
)

func TestContributorsSeeOnlyTheirOwnEntries(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")
	site, admin := seededSite(t, client), seededAdmin(t, client)
	contributor := client.Create(factories.User.State(factories.Contributor))
	createPost(client, site, admin, func(p *models.Post) { p.Title, p.Status = "Secret plan", models.PostStatusDraft })
	own := createPost(client, site, contributor, func(p *models.Post) { p.Title, p.Status = "My draft", models.PostStatusDraft })

	client.ActingAs(&contributor).Get("/admin/posts?type=post").AssertProp("posts.total", 1).AssertProp("posts.data.0.id", own.ID)
	client.ActingAs(&contributor).Get("/admin").LoadDeferredProps().AssertProp("recentPosts.0.id", own.ID).AssertProp("recentComments", []any{})
}

func TestContributorsCannotEditAPublishedPost(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")
	site := seededSite(t, client)
	contributor := client.Create(factories.User.State(factories.Contributor))
	post := createPost(client, site, contributor, func(p *models.Post) { p.Status = models.PostStatusPublish })
	apiClientFor(t, client, contributor).
		PatchJSON(fmt.Sprintf("/api/v1/posts/%d", post.ID), map[string]any{"title": "Changed"}).
		AssertStatus(http.StatusForbidden)
}

func TestReviewDecisionsApplyOnlyToPendingPosts(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")
	site, admin := seededSite(t, client), seededAdmin(t, client)
	post := createPost(client, site, admin, func(p *models.Post) { p.Status = models.PostStatusTrash })
	client.ActingAs(&admin).
		PostJSON(fmt.Sprintf("/admin/posts/%d/approval", post.ID), map[string]any{"approved": true}).
		AssertInvalid("approved")
	client.AssertDatabaseHas("posts", db.Values{"id": post.ID, "status": string(models.PostStatusTrash)})
}

func TestPostsAreCheckedBeforeTheyAreStored(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")
	site, admin := seededSite(t, client), seededAdmin(t, client)
	page := createPost(client, site, admin, func(p *models.Post) { p.PostType = "page" })
	base := func(change map[string]any) map[string]any {
		form := map[string]any{"title": "T", "post_type": "post", "status": "draft"}
		for k, v := range change {
			form[k] = v
		}
		return form
	}
	client.ActingAs(&admin).PostJSON("/admin/posts", base(map[string]any{"post_type": "attachment"})).AssertInvalid("post_type")
	client.ActingAs(&admin).PostJSON("/admin/posts", base(map[string]any{"featured_media_id": page.ID})).AssertInvalid("featured_media_id")
	client.ActingAs(&admin).PostJSON("/admin/posts", base(map[string]any{"comment_status": "maybe"})).AssertInvalid("comment_status")

	// A future date schedules the post, and a very long title gives a slug that fits.
	tomorrow := date.Now(client.Context()).Add(24 * time.Hour).Format(time.RFC3339)
	client.ActingAs(&admin).WithoutRedirects().
		PostJSON("/admin/posts", base(map[string]any{"title": strings.Repeat("long ", 50), "status": "publish", "published_at": tomorrow})).
		AssertStatus(http.StatusFound)
	client.AssertDatabaseHas("posts", db.Values{"status": string(models.PostStatusFuture)})
}

func TestTermCountsIncludeOnlyPublishedPosts(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")
	site, admin := seededSite(t, client), seededAdmin(t, client)
	category, err := model.Query[models.Taxonomy]().WhereEq("site_id", site.ID).WhereEq("slug", "category").First(client.Context())
	if err != nil {
		t.Fatal(err)
	}
	term, err := actions.CreateTerm(client.Context(), site, actions.TermInput{TaxonomyID: category.ID, Name: "Counted"})
	if err != nil {
		t.Fatal(err)
	}
	post := createPost(client, site, admin, func(p *models.Post) { p.Status = models.PostStatusDraft })
	if err := actions.SyncPostTerms(client.Context(), &post, []int64{term.ID}); err != nil {
		t.Fatal(err)
	}
	client.AssertDatabaseHas("terms", db.Values{"id": term.ID, "count": 0})
	if err := actions.PublishPostByID(client.Context(), site.ID, post.ID); err != nil {
		t.Fatal(err)
	}
	client.AssertDatabaseHas("terms", db.Values{"id": term.ID, "count": 1})
}

func TestCommentsNeedTextAndAWebAddress(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")
	site, admin := seededSite(t, client), seededAdmin(t, client)
	post := createPost(client, site, admin, func(p *models.Post) { p.Status, p.CommentStatus = models.PostStatusPublish, "open" })
	send := func(content, url string) map[string]any {
		return map[string]any{"author_name": "Ada", "author_email": "ada@example.com", "content": content, "author_url": url}
	}
	path := fmt.Sprintf("/posts/%d/comments", post.ID)
	client.PostJSON(path, send("<script>evil()</script>", "")).AssertInvalid("content")
	client.PostJSON(path, send("Hello", "javascript:evil()")).AssertInvalid("author_url")
	client.WithoutRedirects().PostJSON(path, send("Hello", "")).AssertStatus(http.StatusFound)
}

func TestSearchEnginesDoNotGetHiddenPages(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")
	site, admin := seededSite(t, client), seededAdmin(t, client)
	createPost(client, site, admin, func(p *models.Post) {
		p.Slug, p.Status, p.SEO.V.NoIndex = "hidden-page", models.PostStatusPublish, true
	})
	client.Get("/sitemap-post-1.xml").AssertOK().AssertSee("hello-gopress").AssertDontSee("hidden-page")
	client.Get("/sitemap-post-9223372036854775807.xml").AssertNotFound()
	client.Get("/search?q=hello").AssertSee("noindex, follow")
}
