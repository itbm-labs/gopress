package feature_test

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/mail"
	"go.laravel.com/mailtest"
	"go.laravel.com/model"
	"go.laravel.com/storage"
	"go.laravel.com/workflowtest"

	"github.com/itbm-labs/gopress/actions"
	"github.com/itbm-labs/gopress/internal/wxr"
	"github.com/itbm-labs/gopress/jobs"
	"github.com/itbm-labs/gopress/mails"
	"github.com/itbm-labs/gopress/models"
	"github.com/itbm-labs/gopress/tests"
	"github.com/itbm-labs/gopress/workflows"
)

func TestWebhookDeliveryFailsWhenTheReceiverReportsAnError(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")
	site := seededSite(t, client)
	code := http.StatusInternalServerError
	var signature string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		signature = r.Header.Get("X-GoPress-Signature-256")
		w.WriteHeader(code)
	}))
	defer server.Close()
	hook := models.Webhook{SiteID: site.ID, Name: "Deploy", URL: server.URL, Secret: "s", Active: true, Events: db.JSON[[]string]{V: []string{"*"}}}
	if err := model.Create(client.Context(), &hook); err != nil {
		t.Fatal(err)
	}
	triggered := func() bool {
		saved, err := model.Find[models.Webhook](client.Context(), hook.ID)
		if err != nil {
			t.Fatal(err)
		}
		return saved.LastTriggeredAt != nil
	}

	delivery := jobs.DeliverWebhook{Webhook: hook, EventName: "post.published", PayloadJSON: []byte(`{}`)}
	client.Attempt(delivery).AssertFailed()
	if triggered() {
		t.Error("a failed delivery counts as a delivery")
	}
	code = http.StatusNoContent
	client.Attempt(delivery).AssertSucceeded()
	if !triggered() || !strings.HasPrefix(signature, "sha256=") {
		t.Errorf("delivery not recorded, or not signed: %q", signature)
	}
}

func TestDuePostsArePublishedWithoutAWorkflow(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")
	site, admin := seededSite(t, client), seededAdmin(t, client)
	now := date.Now(client.Context())
	past, future := now.Add(-time.Minute), now.Add(time.Hour)
	due := createPost(client, site, admin, func(p *models.Post) { p.Status, p.PublishedAt = models.PostStatusFuture, &past })
	later := createPost(client, site, admin, func(p *models.Post) { p.Status, p.PublishedAt = models.PostStatusFuture, &future })

	client.Attempt(jobs.PublishDuePosts{}).AssertSucceeded()
	client.AssertDatabaseHas("posts", db.Values{"id": due.ID, "status": string(models.PostStatusPublish)})
	client.AssertDatabaseHas("posts", db.Values{"id": later.ID, "status": string(models.PostStatusFuture)})
}

func TestThumbnailsKeepTransparencyAndSize(t *testing.T) {
	client := tests.New(t, laraveltest.FakeDisk("public"))
	client.Seed("database")
	site, admin := seededSite(t, client), seededAdmin(t, client)
	ctx := client.Context()

	img := image.NewNRGBA(image.Rect(0, 0, 60, 40))
	img.Set(5, 5, color.NRGBA{R: 255, A: 255})
	var raw bytes.Buffer
	if err := png.Encode(&raw, img); err != nil {
		t.Fatal(err)
	}
	if err := storage.Use("public").Put(ctx, "a.png", raw.Bytes()); err != nil {
		t.Fatal(err)
	}
	att := createPost(client, site, admin, func(p *models.Post) {
		p.PostType, p.MimeType = "attachment", "image/png"
		p.Meta = db.JSON[map[string]any]{V: map[string]any{"disk": "public", "path": "a.png"}}
	})
	client.Attempt(jobs.ProcessMediaAttachment{Attachment: att}).AssertSucceeded()

	sizes, _ := reloadPost(t, client, att.ID).Meta.V["sizes"].(map[string]any)
	thumb, _ := sizes["thumbnail"].(map[string]any)
	if thumb["path"] != "a-thumbnail.png" || fmt.Sprint(thumb["width"], "x", thumb["height"]) != fmt.Sprint(40, "x", 40) {
		t.Fatalf("thumbnail = %v, want a 40 pixel PNG", thumb)
	}
}

func TestPersonalDataArchiveNeedsASignedLink(t *testing.T) {
	client := tests.New(t, laraveltest.FakeDisk("local"))
	client.Seed("database")
	emails := mailtest.New(client)
	site, admin := seededSite(t, client), seededAdmin(t, client)
	post := createPost(client, site, admin, func(*models.Post) {})
	comment := models.Comment{SiteID: site.ID, PostID: post.ID, AuthorName: "Ada", AuthorEmail: "Ada@Example.com", Content: "x"}
	if err := model.Create(client.Context(), &comment); err != nil {
		t.Fatal(err)
	}
	run := func(kind string) models.PrivacyRequest {
		req := models.PrivacyRequest{SiteID: site.ID, Email: "ada@example.com", RequestType: kind, Status: "pending"}
		if err := model.Create(client.Context(), &req); err != nil {
			t.Fatal(err)
		}
		workflowtest.Start(client, workflows.GDPRPrivacyWorkflow{SiteID: site.ID, RequestID: req.ID}).Advance().AssertCompleted()
		return req
	}

	req := run("export")
	var link string
	emails.AssertSent(func(m mails.PrivacyExportReady, _ *mail.Email) bool {
		link = m.DownloadURL
		return true
	})
	path := fmt.Sprintf("/privacy/exports/%d", req.ID)
	client.Get(path).AssertStatus(http.StatusForbidden)
	client.Get(link).AssertOK()

	run("erase")
	client.AssertDatabaseMissing("comments", db.Values{"author_email": "Ada@Example.com"})

	client.Travel(8 * 24 * time.Hour)
	client.Attempt(jobs.PurgePrivacyExports{}).AssertSucceeded()
	client.AssertDatabaseHas("privacy_requests", db.Values{"id": req.ID, "artifact_path": nil})
	client.Get(link).AssertStatus(http.StatusForbidden)
}

func TestWXRImportKeepsPrivateContentPrivate(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")
	site := seededSite(t, client)
	doc, err := wxr.Parse(strings.NewReader(`<rss xmlns:wp="http://wordpress.org/export/1.2/"><channel>
<wp:category><wp:category_nicename>child</wp:category_nicename><wp:category_parent>parent</wp:category_parent><wp:cat_name>Child</wp:cat_name></wp:category>
<wp:category><wp:category_nicename>parent</wp:category_nicename><wp:cat_name>Parent</wp:cat_name></wp:category>
<wp:term><wp:term_taxonomy>genre</wp:term_taxonomy><wp:term_slug>jazz</wp:term_slug><wp:term_name>Jazz</wp:term_name></wp:term>
<item><title>Members</title><wp:post_type>post</wp:post_type><wp:status>publish</wp:status><wp:post_password>x</wp:post_password><wp:comment_status>closed</wp:comment_status></item>
<item><title>Menu entry</title><wp:post_type>nav_menu_item</wp:post_type><wp:status>publish</wp:status></item>
<item><title>Upload</title><wp:post_type>attachment</wp:post_type><wp:status>inherit</wp:status>
<wp:postmeta><wp:meta_key>path</wp:meta_key><wp:meta_value>sites/1/other.png</wp:meta_value></wp:postmeta></item>
</channel></rss>`))
	if err != nil {
		t.Fatal(err)
	}
	summary, err := actions.ImportWXRDocument(client.Context(), site, doc)
	if err != nil || summary.Posts != 1 {
		t.Fatalf("summary = %+v, %v; want 1 post", summary, err)
	}
	client.AssertDatabaseHas("posts", db.Values{"title": "Members", "status": string(models.PostStatusPrivate), "comment_status": "closed"})
	client.AssertDatabaseHas("terms", db.Values{"slug": "jazz"})
	parent, _ := model.Query[models.Term]().WhereEq("slug", "parent").First(client.Context())
	client.AssertDatabaseHas("terms", db.Values{"slug": "child", "parent_id": parent.ID})
}
