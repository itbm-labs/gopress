package feature_test

import (
	"bytes"
	"net/http"
	"strings"
	"testing"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/factory"
	"go.laravel.com/laraveltest"
	"go.laravel.com/mail"
	"go.laravel.com/mailtest"
	"go.laravel.com/model"
	"go.laravel.com/storage"
	"go.laravel.com/workflowtest"

	"github.com/itbm-labs/gopress/actions"
	"github.com/itbm-labs/gopress/database/factories"
	"github.com/itbm-labs/gopress/internal/wxr"
	"github.com/itbm-labs/gopress/jobs"
	"github.com/itbm-labs/gopress/mails"
	"github.com/itbm-labs/gopress/models"
	"github.com/itbm-labs/gopress/tests"
	"github.com/itbm-labs/gopress/workflows"
)

func TestPublishScheduledPostDurableWorkflow(t *testing.T) {
	client := tests.New(t)
	client.Freeze()
	client.Seed("database")

	site, _ := model.Query[models.Site]().OrderBy("id").First(client.Context())
	admin, _ := model.Query[models.User]().OrderBy("id").First(client.Context())
	publishAt := date.Now(client.Context()).Add(72 * time.Hour)

	post := client.Create(
		factories.Post.
			For("site", site).
			For("author", admin).
			State(func(_ *factory.Faker, p *models.Post) {
				p.Status = models.PostStatusFuture
				p.Title = "Scheduled Launch Announcement"
				p.PublishedAt = &publishAt
			}),
	)

	run := workflowtest.Start(client, workflows.PublishScheduledPost{
		SiteID:    site.ID,
		PostID:    post.ID,
		PublishAt: publishAt,
	})
	run.Advance().AssertSleeping()

	// Still scheduled before 72 hours elapse.
	before, _ := model.Find[models.Post](client.Context(), post.ID)
	if before.Status != models.PostStatusFuture {
		t.Fatalf("expected post still future while sleeping, got %q", before.Status)
	}

	// Time-travel past PublishAt and advance workflow to completion.
	client.Travel(73 * time.Hour)
	run.Advance().AssertCompleted()

	after, _ := model.Find[models.Post](client.Context(), post.ID)
	if after.Status != models.PostStatusPublish {
		t.Fatalf("expected post published after scheduled sleep, got %q", after.Status)
	}
}

func TestEditorialApprovalWorkflowApproveAndReject(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")

	site, _ := model.Query[models.Site]().OrderBy("id").First(client.Context())
	author := client.Create(factories.User.State(factories.Contributor))
	reviewer := client.Create(factories.User.State(factories.Editor))

	// Approve branch.
	approvedPost := client.Create(
		factories.Post.For("site", site).For("author", author).State(func(_ *factory.Faker, p *models.Post) {
			p.Status = models.PostStatusPending
			p.Title = "Pending Approval Post"
		}),
	)
	runApprove := workflowtest.Start(client, workflows.EditorialApproval{
		SiteID: site.ID,
		PostID: approvedPost.ID,
	})
	runApprove.Advance().AssertWaitingFor(workflows.ApprovalToken(approvedPost.ID))
	runApprove.Resume(workflows.ApprovalToken(approvedPost.ID), workflows.ApprovalDecision{
		Approved:   true,
		ReviewerID: reviewer.ID,
		Notes:      "Looks great!",
	}).AssertCompleted()

	reloadedApproved, _ := model.Find[models.Post](client.Context(), approvedPost.ID)
	if reloadedApproved.Status != models.PostStatusPublish {
		t.Fatalf("expected approved post to be published, got %q", reloadedApproved.Status)
	}

	// Reject branch.
	rejectedPost := client.Create(
		factories.Post.For("site", site).For("author", author).State(func(_ *factory.Faker, p *models.Post) {
			p.Status = models.PostStatusPending
			p.Title = "Needs Revision Post"
		}),
	)
	runReject := workflowtest.Start(client, workflows.EditorialApproval{
		SiteID: site.ID,
		PostID: rejectedPost.ID,
	})
	runReject.Advance().AssertWaitingFor(workflows.ApprovalToken(rejectedPost.ID))
	runReject.Resume(workflows.ApprovalToken(rejectedPost.ID), workflows.ApprovalDecision{
		Approved:   false,
		ReviewerID: reviewer.ID,
		Notes:      "Please add citations.",
	}).AssertCompleted()

	reloadedRejected, _ := model.Find[models.Post](client.Context(), rejectedPost.ID)
	if reloadedRejected.Status != models.PostStatusDraft {
		t.Fatalf("expected rejected post returned to draft, got %q", reloadedRejected.Status)
	}
}

func TestGDPRPrivacyExportAndErasureWorkflows(t *testing.T) {
	client := tests.New(t, laraveltest.FakeDisk("local"))
	client.Seed("database")
	emails := mailtest.New(client)

	site, _ := model.Query[models.Site]().OrderBy("id").First(client.Context())
	post, _ := model.Query[models.Post]().WhereEq("post_type", "post").First(client.Context())

	comment := models.Comment{
		SiteID:      site.ID,
		PostID:      post.ID,
		AuthorName:  "Ada Lovelace",
		AuthorEmail: "ada@example.com",
		Content:     "<p>Privacy test comment</p>",
		Status:      models.CommentStatusApproved,
	}
	if err := model.Create(client.Context(), &comment); err != nil {
		t.Fatalf("create comment: %v", err)
	}

	// 1. Export workflow produces ZIP archive and emails user.
	exportReq := models.PrivacyRequest{
		SiteID:      site.ID,
		Email:       "ada@example.com",
		RequestType: "export",
		Status:      "pending",
	}
	_ = model.Create(client.Context(), &exportReq)

	workflowtest.Start(client, workflows.GDPRPrivacyWorkflow{
		SiteID:    site.ID,
		RequestID: exportReq.ID,
	}).Advance().AssertCompleted()

	updatedExport, _ := model.Find[models.PrivacyRequest](client.Context(), exportReq.ID)
	if updatedExport.Status != "completed" || updatedExport.ArtifactPath == nil || *updatedExport.ArtifactPath == "" {
		t.Fatalf("expected completed export with artifact_path, got %+v", updatedExport)
	}
	exists, _ := storage.Use("local").Exists(client.Context(), *updatedExport.ArtifactPath)
	if !exists {
		t.Fatalf("expected GDPR zip archive at %s on local disk", *updatedExport.ArtifactPath)
	}
	emails.AssertSent(func(m mails.PrivacyExportReady, e *mail.Email) bool {
		return e.HasTo("ada@example.com")
	})

	// 2. Erasure workflow anonymizes comments for that email.
	eraseReq := models.PrivacyRequest{
		SiteID:      site.ID,
		Email:       "ada@example.com",
		RequestType: "erase",
		Status:      "pending",
	}
	_ = model.Create(client.Context(), &eraseReq)

	workflowtest.Start(client, workflows.GDPRPrivacyWorkflow{
		SiteID:    site.ID,
		RequestID: eraseReq.ID,
	}).Advance().AssertCompleted()

	anonymized, _ := model.Find[models.Comment](client.Context(), comment.ID)
	if anonymized.AuthorName != "Anonymous" || anonymized.AuthorEmail != "erased@anonymous.invalid" {
		t.Fatalf("expected comment anonymized, got %+v", anonymized)
	}
}

func TestPurgeTrashedPostsJobAndWXRImportExportJob(t *testing.T) {
	client := tests.New(t, laraveltest.FakeDisk("local"))
	client.Freeze()
	client.Seed("database")

	site, _ := model.Query[models.Site]().OrderBy("id").First(client.Context())
	admin, _ := model.Query[models.User]().OrderBy("id").First(client.Context())

	oldTrashTime := date.Now(client.Context()).AddDate(0, 0, -45)
	recentTrashTime := date.Now(client.Context()).AddDate(0, 0, -5)

	oldTrashed := client.Create(factories.Post.For("site", site).For("author", admin).State(func(_ *factory.Faker, p *models.Post) {
		p.Status = models.PostStatusTrash
		p.TrashedAt = &oldTrashTime
	}))
	recentTrashed := client.Create(factories.Post.For("site", site).For("author", admin).State(func(_ *factory.Faker, p *models.Post) {
		p.Status = models.PostStatusTrash
		p.TrashedAt = &recentTrashTime
	}))

	client.Attempt(jobs.PurgeTrashedPosts{RetentionDays: 30}).AssertSucceeded()
	client.AssertDatabaseMissing("posts", db.Values{"id": oldTrashed.ID})
	client.AssertDatabaseHas("posts", db.Values{"id": recentTrashed.ID})

	// Export site 1 to WXR XML and import via ImportWXR job into a brand-new site 2.
	doc, err := actions.ExportWXRDocument(client.Context(), site, "http://localhost")
	if err != nil {
		t.Fatalf("export wxr: %v", err)
	}
	var buf bytes.Buffer
	if err := wxr.Export(&buf, doc); err != nil {
		t.Fatalf("marshal wxr: %v", err)
	}
	if err := storage.Use("local").Put(client.Context(), "imports/test.xml", buf.Bytes()); err != nil {
		t.Fatalf("store wxr on fake disk: %v", err)
	}

	site2 := client.Create(factories.Site)
	client.Attempt(jobs.ImportWXR{
		SiteID:      site2.ID,
		Disk:        "local",
		StoragePath: "imports/test.xml",
	}).AssertSucceeded()

	importedPosts, _ := model.Query[models.Post]().WhereEq("site_id", site2.ID).Get(client.Context())
	if len(importedPosts) == 0 {
		t.Fatal("expected imported posts in site 2 from WXR job")
	}
}

func TestMultisiteHostTenantIsolation(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")
	admin, _ := model.Query[models.User]().OrderBy("id").First(client.Context())

	tenantB := models.Site{
		Domain:             "alpha.gopress.test",
		Path:               "/",
		Name:               "Alpha Magazine",
		Tagline:            "Independent tenant publication",
		ActiveTheme:        "starter-folio-dark",
		PermalinkStructure: "/%postname%/",
		PostsPerPage:       10,
		Locale:             "en",
		Timezone:           "UTC",
		CommentsEnabled:    true,
		Settings:           db.JSON[models.SiteSettings]{V: models.SiteSettings{HomepageMode: "posts"}},
	}
	if err := model.Create(client.Context(), &tenantB); err != nil {
		t.Fatalf("create tenant B: %v", err)
	}

	now := date.Now(client.Context())
	tenantPost := models.Post{
		SiteID:        tenantB.ID,
		AuthorID:      admin.ID,
		PostType:      "post",
		Status:        models.PostStatusPublish,
		Slug:          "alpha-exclusive-story",
		Title:         "Alpha Exclusive Story",
		ContentBlocks: db.JSON[[]models.BlockNode]{V: []models.BlockNode{{InstanceID: "a1", BlockType: "core/paragraph", Attributes: map[string]any{"content": "Only on Alpha."}}}},
		ContentHTML:   "<p>Only on Alpha.</p>",
		Meta:          db.JSON[map[string]any]{V: map[string]any{}},
		SEO:           db.JSON[models.PostSEO]{V: models.PostSEO{}},
		CommentStatus: "open",
		PublishedAt:   &now,
	}
	if err := model.Create(client.Context(), &tenantPost); err != nil {
		t.Fatalf("create tenant post: %v", err)
	}

	// Request to alpha.gopress.test sees Alpha Magazine & its post.
	resAlpha := client.Get("http://alpha.gopress.test/")
	resAlpha.AssertOK().AssertSee("Alpha Magazine").AssertSee("Alpha Exclusive Story")

	// Request to primary site does NOT leak Alpha Exclusive Story.
	resPrimary := client.Get("http://localhost/")
	resPrimary.AssertOK()
	if strings.Contains(resPrimary.Body, "Alpha Exclusive Story") {
		t.Fatal("primary site leaked tenant B post")
	}

	// API isolation also scopes to resolved Host tenant.
	client.GetJSON("http://alpha.gopress.test/api/v1/site").
		AssertStatus(http.StatusOK).
		AssertJSONPath("site.name", "Alpha Magazine")
}
