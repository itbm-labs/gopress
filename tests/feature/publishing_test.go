package feature_test

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/factory"
	"go.laravel.com/mail"
	"go.laravel.com/mailtest"
	"go.laravel.com/model"
	"go.laravel.com/queuetest"
	"go.laravel.com/workflowtest"

	"github.com/itbm-labs/gopress/actions"
	"github.com/itbm-labs/gopress/database/factories"
	"github.com/itbm-labs/gopress/internal/options"
	"github.com/itbm-labs/gopress/jobs"
	"github.com/itbm-labs/gopress/mails"
	"github.com/itbm-labs/gopress/models"
	"github.com/itbm-labs/gopress/tests"
	"github.com/itbm-labs/gopress/workflows"
)

func TestFirstPurgeInvalidatesThePageCache(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	entry := options.PageCacheEntry{HTML: "stale", Status: http.StatusOK}
	if err := options.PutCachedPage(ctx, 987, "/", entry, time.Minute); err != nil {
		t.Fatalf("put page: %v", err)
	}
	if err := options.PurgePageCache(ctx, 987); err != nil {
		t.Fatalf("purge: %v", err)
	}
	if _, ok := options.GetCachedPage(ctx, 987, "/"); ok {
		t.Fatal("the page is still cached after the first purge")
	}
}

func TestScheduledPostFollowsTheLatestDateAndNotifiesOnce(t *testing.T) {
	client := tests.New(t)
	client.Freeze()
	client.Seed("database")
	queued := queuetest.New(client)
	site := seededSite(t, client)
	author := client.Create(factories.User)
	first := date.Now(client.Context()).Add(24 * time.Hour)
	second := first.Add(24 * time.Hour)
	post := createPost(client, site, author, func(p *models.Post) {
		p.Status, p.PublishedAt = models.PostStatusFuture, &second
	})

	// The run that belongs to the first date must not publish a post that has been moved to a later date.
	stale := workflowtest.Start(client, workflows.PublishScheduledPost{SiteID: site.ID, PostID: post.ID, PublishAt: first})
	stale.Advance().AssertSleeping()
	client.Travel(25 * time.Hour)
	stale.Advance().AssertCompleted()
	if got := reloadPost(t, client, post.ID).Status; got != models.PostStatusFuture {
		t.Fatalf("post was published before its new date, status %q", got)
	}

	current := workflowtest.Start(client, workflows.PublishScheduledPost{SiteID: site.ID, PostID: post.ID, PublishAt: second})
	client.Travel(24 * time.Hour)
	current.Advance().AssertCompleted()
	if got := reloadPost(t, client, post.ID).Status; got != models.PostStatusPublish {
		t.Fatalf("post was not published on its new date, status %q", got)
	}
	events := 0
	queued.AssertPushed(func(j queuetest.Job[jobs.DispatchPluginEvent]) bool {
		if j.Job.EventName == "post.published" {
			events++
		}
		return true
	})
	if events != 1 {
		t.Errorf("expected one post.published event, got %d", events)
	}
}

func TestExpiredApprovalLeavesAPublishedPostAlone(t *testing.T) {
	client := tests.New(t)
	client.Freeze()
	client.Seed("database")
	site := seededSite(t, client)
	author := client.Create(factories.User)
	post := createPost(client, site, author, func(p *models.Post) { p.Status = models.PostStatusPending })

	run := workflowtest.Start(client, workflows.EditorialApproval{SiteID: site.ID, PostID: post.ID})
	run.Advance().AssertWaitingFor(workflows.ApprovalToken(post.ID))
	if err := actions.PublishPostByID(client.Context(), site.ID, post.ID); err != nil {
		t.Fatalf("publish: %v", err)
	}
	client.Travel(8 * 24 * time.Hour)
	run.Advance().AssertCompleted()
	if got := reloadPost(t, client, post.ID).Status; got != models.PostStatusPublish {
		t.Fatalf("the expired approval changed a published post to %q", got)
	}
}

func TestLockingAPostKeepsConcurrentEdits(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")
	site := seededSite(t, client)
	author := client.Create(factories.User)
	stale := createPost(client, site, author, func(p *models.Post) { p.Title = "Old title" })
	if _, err := db.Table("posts").WhereEq("id", stale.ID).Update(client.Context(), db.Values{"title": "New title"}); err != nil {
		t.Fatalf("concurrent edit: %v", err)
	}

	if _, err := actions.AcquirePostLock(client.Context(), &stale, &author, false); err != nil {
		t.Fatalf("acquire lock: %v", err)
	}
	if err := actions.ReleasePostLock(client.Context(), &stale, author.ID); err != nil {
		t.Fatalf("release lock: %v", err)
	}
	got := reloadPost(t, client, stale.ID)
	if got.Title != "New title" {
		t.Errorf("locking the post overwrote its title with %q", got.Title)
	}
	if got.LockedBy != nil {
		t.Errorf("lock was not released")
	}
}

func TestAPIStatusChangesMatchTheAdminPanel(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")
	site := seededSite(t, client)
	author := client.Create(factories.User)
	contributor := client.Create(factories.User.State(factories.Contributor))
	api := apiClientFor(t, client, author)

	api.PostJSON("/api/v1/posts", map[string]any{"title": "Odd", "status": "nonsense"}).AssertStatus(http.StatusUnprocessableEntity)

	apiClientFor(t, client, contributor).PostJSON("/api/v1/posts", map[string]any{
		"title": "Queue jumper", "status": "future", "published_at": "2099-01-01T00:00:00Z",
	}).AssertStatus(http.StatusCreated)
	client.AssertDatabaseHas("posts", db.Values{"title": "Queue jumper", "status": string(models.PostStatusPending)})

	draft := createPost(client, site, author, func(*models.Post) {})
	path := fmt.Sprintf("/api/v1/posts/%d", draft.ID)
	queued := queuetest.New(client)
	api.PatchJSON(path, map[string]any{"status": "publish"}).AssertOK()
	queued.AssertPushed(func(j queuetest.Job[jobs.DispatchPluginEvent]) bool { return j.Job.EventName == "post.published" })

	api.PatchJSON(path, map[string]any{"status": "trash"}).AssertOK()
	if reloadPost(t, client, draft.ID).TrashedAt == nil {
		t.Error("trashing through the API does not record when, so the purge never removes the post")
	}
	api.PatchJSON(path, map[string]any{"status": "draft"}).AssertOK()
	if reloadPost(t, client, draft.ID).TrashedAt != nil {
		t.Error("restoring through the API leaves trashed_at set")
	}

	// As documented, the first DELETE moves the post to the trash and the second removes it.
	api.DeleteJSON(path).AssertStatus(http.StatusNoContent)
	client.AssertDatabaseHas("posts", db.Values{"id": draft.ID, "status": string(models.PostStatusTrash)})
	api.DeleteJSON(path).AssertStatus(http.StatusNoContent)
	client.AssertDatabaseMissing("posts", db.Values{"id": draft.ID})
}

func TestStaticHomepageShowsThePageContent(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")
	site := seededSite(t, client)
	author := client.Create(factories.User)
	now := date.Now(client.Context())
	page := createPost(client, site, author, func(p *models.Post) {
		p.PostType, p.Status, p.PublishedAt = "page", models.PostStatusPublish, &now
		p.ContentHTML = "<p>Welcome to the front page body</p>"
	})
	site.Settings.V.HomepageMode, site.Settings.V.HomepagePostID = "page", page.ID
	if err := model.Save(client.Context(), &site); err != nil {
		t.Fatalf("save site: %v", err)
	}
	client.Get("/").AssertOK().AssertSee("Welcome to the front page body")
}

func TestThemeActivateCommandTakesEffectImmediately(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")
	client.Get("/").AssertOK()
	client.Command("theme:activate starter-folio-dark").AssertSuccessful()
	client.GetJSON("/api/v1/site").AssertOK().AssertJSONPath("site.active_theme", "starter-folio-dark")
}

func TestOnlyOneSiteIsPrimary(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")
	client.Command("site:create main.gopress.test Main --primary").AssertSuccessful()
	count, err := model.Query[models.Site]().WhereEq("is_primary", true).Count(client.Context())
	if err != nil || count != 1 {
		t.Fatalf("expected one primary site, got %d (err=%v)", count, err)
	}
}

func TestUsernameCollisionsAreReportedOrResolved(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")
	site := seededSite(t, client)
	site.RegistrationEnabled = true
	if err := model.Save(client.Context(), &site); err != nil {
		t.Fatalf("enable registration: %v", err)
	}
	client.Create(factories.User.State(func(_ *factory.Faker, u *models.User) { u.Username = "jane-doe" }))
	admin, _ := model.Query[models.User]().WhereEq("role", models.RoleSuperAdmin).First(client.Context())

	client.ActingAs(&admin).PostJSON("/admin/users", map[string]any{
		"name": "Jane", "username": "jane doe", "email": "j1@example.com", "password": "long-password", "role": "author",
	}).AssertStatus(http.StatusUnprocessableEntity)
	client.PostJSON("/register", map[string]any{
		"name": "Jane", "username": "jane-doe", "email": "j2@example.com", "password": "long-password",
	}).AssertStatus(http.StatusUnprocessableEntity)
	client.WithoutRedirects().Post("/register", url.Values{
		"name": {"Jane"}, "email": {"jane-doe@example.com"}, "password": {"long-password"},
	}).AssertStatus(http.StatusFound)
	client.AssertDatabaseHas("users", db.Values{"email": "jane-doe@example.com", "username": "jane-doe-2"})
}

func TestCommentNotificationKeepsCharactersWhole(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")
	emails := mailtest.New(client)
	post, _ := model.Query[models.Post]().WhereEq("post_type", "post").First(client.Context())

	client.WithoutRedirects().Post(fmt.Sprintf("/posts/%d/comments", post.ID), url.Values{
		"author_name": {"Zoë"}, "author_email": {"zoe@example.com"}, "content": {"a" + strings.Repeat("é", 300)},
	}).AssertStatus(http.StatusFound)
	emails.AssertSent(func(m mails.CommentNotification, _ *mail.Email) bool {
		return utf8.ValidString(m.Excerpt)
	})
}

func TestAdminLeavingAPostKeepsAnotherEditorsLock(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")
	site := seededSite(t, client)
	author := client.Create(factories.User)
	admin := client.Create(factories.User.State(factories.Administrator))
	post := createPost(client, site, author, func(p *models.Post) { p.LockedBy, p.LockedAt = &author.ID, new(time.Now()) })

	client.ActingAs(&admin).PostJSON(fmt.Sprintf("/admin/posts/%d/lock", post.ID), map[string]any{"release": true}).AssertNoContent()
	if got := reloadPost(t, client, post.ID).LockedBy; got == nil || *got != author.ID {
		t.Errorf("the lock belongs to %v, want the author", got)
	}
}

func TestHomepageCacheSharesOnlyPlainPages(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")

	client.Get("/").AssertOK()
	client.Get("/").AssertOK().AssertHeader("X-GoPress-Cache", "HIT")
	client.Get("/?utm_source=x").AssertOK()
	client.Get("/?utm_source=x").AssertOK().AssertHeaderMissing("X-GoPress-Cache")
}
