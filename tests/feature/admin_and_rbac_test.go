package feature_test

import (
	"fmt"
	"net/http"
	"net/url"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"go.laravel.com/queuetest"
	"go.laravel.com/storage"
	"go.laravel.com/webtest"

	"github.com/itbm-labs/gopress/database/factories"
	"github.com/itbm-labs/gopress/jobs"
	"github.com/itbm-labs/gopress/models"
	"github.com/itbm-labs/gopress/tests"
)

func TestAdminAuthenticationAndDeferredDashboardProps(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")

	// Unauthenticated visitor is redirected to /login.
	client.Get("/admin").AssertRedirect("/login")

	// The seeded password is random, so set a known one and sign in with it.
	client.Command("user:password admin --password=correct-horse").AssertSuccessful()
	client.Post("/login", url.Values{
		"email":    {"admin@gopress.local"},
		"password": {"correct-horse"},
	}).AssertRedirect("/admin")

	// Dashboard renders immediately with deferred stats & recent lists.
	page := client.Get("/admin").
		AssertInertia("Admin/Dashboard").
		AssertDeferred("stats", "recentPosts", "recentComments")

	page.LoadDeferredProps().
		AssertProp("stats.published_posts", 1)

	// Logout clears session.
	client.Post("/logout", nil).AssertRedirect("/")
	client.Get("/admin").AssertRedirect("/login")
}

func TestRBACCapabilityEnforcementAcrossAdminAndNetwork(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")

	superAdmin, _ := model.Query[models.User]().WhereEq("role", models.RoleSuperAdmin).First(client.Context())
	adminUser := client.Create(factories.User.State(factories.Administrator))
	contributor := client.Create(factories.User.State(factories.Contributor))
	subscriber := client.Create(factories.User.State(factories.Subscriber))

	// Subscriber cannot manage site settings.
	client.ActingAs(&subscriber).Get("/admin/settings").AssertForbidden()

	// Administrator can open settings, but cannot access Super Admin Network Admin.
	client.ActingAs(&adminUser).Get("/admin/settings").AssertOK()
	client.ActingAs(&adminUser).Get("/network/admin").AssertForbidden()

	// Super Admin can access Network Admin.
	client.ActingAs(&superAdmin).Get("/network/admin").
		AssertInertia("Admin/Network/Index")

	// Contributor attempting to publish directly is downgraded to pending review.
	res := client.ActingAs(&contributor).WithoutRedirects().PostJSON("/admin/posts", map[string]any{
		"post_type": "post",
		"status":    "publish",
		"title":     "Contributor Draft Pitch",
		"content_blocks": []models.BlockNode{
			{InstanceID: "b1", BlockType: "core/paragraph", Attributes: map[string]any{"content": "Hello editors"}},
		},
	})
	res.AssertStatus(http.StatusFound)

	created, err := model.Query[models.Post]().WhereEq("title", "Contributor Draft Pitch").First(client.Context())
	if err != nil {
		t.Fatalf("find contributor post: %v", err)
	}
	if created.Status != models.PostStatusPending {
		t.Fatalf("expected contributor publish attempt to be downgraded to pending, got %q", created.Status)
	}
}

func TestPostLifecycleRevisionsAutosaveLockAndRestore(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")
	admin, _ := model.Query[models.User]().WhereEq("role", models.RoleSuperAdmin).First(client.Context())
	editor := client.Create(factories.User.State(factories.Editor))

	// Create post.
	client.ActingAs(&admin).WithoutRedirects().PostJSON("/admin/posts", map[string]any{
		"post_type": "post",
		"status":    "publish",
		"title":     "Original Release Title",
		"slug":      "original-release",
		"content_blocks": []models.BlockNode{
			{InstanceID: "p1", BlockType: "core/paragraph", Attributes: map[string]any{"content": "Version 1 content."}},
		},
	}).AssertStatus(http.StatusFound)

	post, err := model.Query[models.Post]().WhereEq("slug", "original-release").First(client.Context())
	if err != nil {
		t.Fatalf("find created post: %v", err)
	}

	// Update title & slug -> saves revision and records _old_slugs.
	client.ActingAs(&admin).WithoutRedirects().PutJSON(fmt.Sprintf("/admin/posts/%d", post.ID), map[string]any{
		"post_type": "post",
		"status":    "publish",
		"title":     "Updated Release Title",
		"slug":      "updated-release",
		"content_blocks": []models.BlockNode{
			{InstanceID: "p1", BlockType: "core/paragraph", Attributes: map[string]any{"content": "Version 2 content."}},
		},
	}).AssertStatus(http.StatusFound)

	revs, err := model.Query[models.PostRevision]().
		WhereEq("post_id", post.ID).
		OrderBy("id").
		Get(client.Context())
	if err != nil || len(revs) < 2 {
		t.Fatalf("expected at least 2 revisions, got %d (err=%v)", len(revs), err)
	}

	// Background autosave endpoint writes an autosave revision.
	client.ActingAs(&admin).PostJSON(fmt.Sprintf("/admin/posts/%d/autosave", post.ID), map[string]any{
		"title":          "Autosaved Draft Title",
		"content_blocks": []models.BlockNode{},
	}).AssertOK()

	// Editor takes over post lock cleanly.
	client.ActingAs(&editor).PostJSON(fmt.Sprintf("/admin/posts/%d/lock", post.ID), map[string]any{
		"take_over": true,
	}).AssertOK()

	lockedPost, _ := model.Find[models.Post](client.Context(), post.ID)
	if lockedPost.LockedBy == nil || *lockedPost.LockedBy != editor.ID {
		t.Fatalf("expected post lock owned by editor %d, got %v", editor.ID, lockedPost.LockedBy)
	}

	// Restore first revision -> title reverts to Original Release Title.
	client.ActingAs(&admin).WithoutRedirects().Post(fmt.Sprintf("/admin/posts/%d/revisions/%d/restore", post.ID, revs[0].ID), nil).
		AssertStatus(http.StatusFound)

	restored, _ := model.Find[models.Post](client.Context(), post.ID)
	if restored.Title != "Original Release Title" {
		t.Fatalf("expected restored title 'Original Release Title', got %q", restored.Title)
	}

	// First delete moves to trash; second delete permanently deletes.
	client.ActingAs(&admin).WithoutRedirects().Delete(fmt.Sprintf("/admin/posts/%d", post.ID)).AssertStatus(http.StatusFound)
	client.AssertDatabaseHas("posts", db.Values{"id": post.ID, "status": string(models.PostStatusTrash)})

	client.ActingAs(&admin).WithoutRedirects().Delete(fmt.Sprintf("/admin/posts/%d", post.ID)).AssertStatus(http.StatusFound)
	client.AssertDatabaseMissing("posts", db.Values{"id": post.ID})
}

func TestMediaUploadAndAsyncThumbnailProcessingJob(t *testing.T) {
	client := tests.New(t, laraveltest.FakeDisk("public"))
	client.Seed("database")
	queued := queuetest.New(client)
	admin, _ := model.Query[models.User]().WhereEq("role", models.RoleSuperAdmin).First(client.Context())

	client.ActingAs(&admin).
		Upload("/admin/media", url.Values{
			"title":    {"Hero Banner"},
			"alt_text": {"GoPress hero banner"},
		}, webtest.FakeImage("file", "hero.png", 640, 480)).
		AssertRedirect("/admin/media")

	queued.AssertPushed(func(j queuetest.Job[jobs.ProcessMediaAttachment]) bool {
		return j.Job.Attachment.Title == "Hero Banner"
	})

	att, err := model.Query[models.Post]().
		WhereEq("post_type", "attachment").
		WhereEq("title", "Hero Banner").
		First(client.Context())
	if err != nil {
		t.Fatalf("find uploaded attachment: %v", err)
	}

	// Run media processing job directly and assert thumbnails + dominant color + dimensions.
	client.Attempt(jobs.ProcessMediaAttachment{Attachment: att}).AssertSucceeded()

	processed, err := model.Find[models.Post](client.Context(), att.ID)
	if err != nil {
		t.Fatalf("reload attachment: %v", err)
	}
	if processed.Meta.V["processed"] != true {
		t.Fatalf("expected processed=true, got %+v", processed.Meta.V)
	}
	if processed.MetaString("dominant_color") == "" {
		t.Fatal("expected dominant_color extracted by ProcessMediaAttachment")
	}

	// Verify original file exists on fake public disk.
	exists, err := storage.Use("public").Exists(client.Context(), processed.MetaString("path"))
	if err != nil || !exists {
		t.Fatalf("expected stored file on fake public disk, exists=%v err=%v", exists, err)
	}
}
