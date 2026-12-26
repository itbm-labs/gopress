package feature_test

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/factory"
	"go.laravel.com/hash"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"go.laravel.com/storage"
	"go.laravel.com/webtest"

	"github.com/itbm-labs/gopress/actions"
	"github.com/itbm-labs/gopress/database/factories"
	"github.com/itbm-labs/gopress/internal/wxr"
	"github.com/itbm-labs/gopress/models"
	"github.com/itbm-labs/gopress/tests"
)

// apiClientFor returns a guest client that authenticates to /api/v1 as user.
func apiClientFor(t *testing.T, client *laraveltest.Client, user models.User) *laraveltest.Client {
	t.Helper()
	return scopedClientFor(t, client, user, "*")
}

// scopedClientFor is apiClientFor with an Application Password that has only these scopes.
func scopedClientFor(t *testing.T, client *laraveltest.Client, user models.User, scopes ...string) *laraveltest.Client {
	t.Helper()
	token := fmt.Sprintf("gp_test_token_%d_%s", user.ID, strings.Join(scopes, "_"))
	sum := sha256.Sum256([]byte(token))
	record := models.ApplicationPassword{
		UserID:      user.ID,
		Label:       "test",
		TokenPrefix: token[:11],
		TokenHash:   hex.EncodeToString(sum[:]),
		Scopes:      db.JSON[[]string]{V: scopes},
	}
	if err := model.Create(client.Context(), &record); err != nil {
		t.Fatalf("create application password: %v", err)
	}
	return client.WithToken(token)
}

func seededSite(t *testing.T, client *laraveltest.Client) models.Site {
	t.Helper()
	site, err := model.Query[models.Site]().OrderBy("id").First(client.Context())
	if err != nil {
		t.Fatalf("find seeded site: %v", err)
	}
	return site
}

func createPost(client *laraveltest.Client, site models.Site, author models.User, change func(p *models.Post)) models.Post {
	return client.Create(factories.Post.For("site", site).For("author", author).State(func(_ *factory.Faker, p *models.Post) {
		change(p)
	}))
}

func reloadPost(t *testing.T, client *laraveltest.Client, id int64) models.Post {
	t.Helper()
	post, err := model.Find[models.Post](client.Context(), id)
	if err != nil {
		t.Fatalf("reload post %d: %v", id, err)
	}
	return post
}

func TestWXRImportDoesNotGiveAuthorsAGuessablePassword(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")
	site := seededSite(t, client)

	doc := &wxr.Document{Authors: []wxr.Author{{Login: "imported", Email: "imported@example.com"}}}
	if _, err := actions.ImportWXRDocument(client.Context(), site, doc); err != nil {
		t.Fatalf("import: %v", err)
	}
	user, err := model.Query[models.User]().WhereEq("email", "imported@example.com").First(client.Context())
	if err != nil {
		t.Fatalf("find imported user: %v", err)
	}
	if hash.Check("imported-change-me-imported", user.Password) {
		t.Fatal("imported author can sign in with a password derived from their login")
	}
}

func TestPublicAPIDoesNotExposePersonalData(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")
	site := seededSite(t, client)
	author := client.Create(factories.User.State(func(_ *factory.Faker, u *models.User) {
		u.Name = "Public Name"
		u.Email = "private-author@example.com"
	}))
	now := date.Now(client.Context())
	post := createPost(client, site, author, func(p *models.Post) {
		p.Title = "Findable headline"
		p.Status = models.PostStatusPublish
		p.PublishedAt = &now
	})
	page := createPost(client, site, author, func(p *models.Post) {
		p.PostType = "page"
		p.Status = models.PostStatusPublish
		p.PublishedAt = &now
	})
	comment := models.Comment{
		SiteID: site.ID, PostID: post.ID, AuthorName: "Commenter", AuthorEmail: "private-commenter@example.com",
		AuthorIP: "203.0.113.9", UserAgent: "PrivateAgent/1.0", Content: "Visible words", Status: models.CommentStatusApproved,
		Meta: db.JSON[map[string]any]{V: map[string]any{}},
	}
	if err := model.Create(client.Context(), &comment); err != nil {
		t.Fatalf("create comment: %v", err)
	}

	for path, want := range map[string]string{
		"/api/v1/posts":                          "Public Name",
		fmt.Sprintf("/api/v1/posts/%d", post.ID): "Public Name",
		"/api/v1/pages":                          page.Slug,
		"/api/v1/search?q=Findable":              "Public Name",
		"/api/v1/comments":                       "Visible words",
	} {
		body := client.GetJSON(path).AssertOK().Body
		if !strings.Contains(body, want) {
			t.Errorf("GET %s: missing %q in %s", path, want, body)
		}
		for _, secret := range []string{"private-author@", "private-commenter@", "203.0.113.9", "PrivateAgent", "totp_enabled", "capabilities"} {
			if strings.Contains(body, secret) {
				t.Errorf("GET %s exposes %q to anonymous callers", path, secret)
			}
		}
	}
}

func TestBlockIdentifiersCannotInjectMarkup(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")
	author := client.Create(factories.User)

	client.ActingAs(&author).WithoutRedirects().PostJSON("/admin/posts", map[string]any{
		"title": "Injected", "status": "publish",
		"content_blocks": []models.BlockNode{{InstanceID: "x --><script>alert(1)</script><!--", BlockType: "evil/<script>alert(2)</script>"}},
	}).AssertStatus(http.StatusFound)

	post, err := model.Query[models.Post]().WhereEq("title", "Injected").First(client.Context())
	if err != nil {
		t.Fatalf("find post: %v", err)
	}
	if strings.Contains(post.ContentHTML, "<script") {
		t.Fatalf("block identifiers reached content_html unescaped: %s", post.ContentHTML)
	}
}

func TestAdministratorSaveDoesNotTrustAnAuthorsRawHTML(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")
	author := client.Create(factories.User)
	admin := client.Create(factories.User.State(factories.Administrator))
	unsafe := []models.BlockNode{
		{InstanceID: "h", BlockType: "core/html", Attributes: map[string]any{"content": "<b>kept</b><script>alert(1)</script>"}},
		{InstanceID: "g", BlockType: "core/group", InnerBlocks: []models.BlockNode{
			{InstanceID: "s", BlockType: "core/shortcode", Attributes: map[string]any{"content": `[callout type="warning"]hi[/callout]<script>alert(2)</script>`}},
		}},
	}

	client.ActingAs(&author).WithoutRedirects().PostJSON("/admin/posts", map[string]any{
		"title": "Authored", "status": "publish", "content_blocks": unsafe,
	}).AssertStatus(http.StatusFound)
	post, err := model.Query[models.Post]().WhereEq("title", "Authored").First(client.Context())
	if err != nil {
		t.Fatalf("find post: %v", err)
	}

	// The administrator opens the post and saves the stored blocks without changing them.
	client.ActingAs(&admin).WithoutRedirects().PutJSON(fmt.Sprintf("/admin/posts/%d", post.ID), map[string]any{
		"title": "Authored", "status": "publish", "content_blocks": post.ContentBlocks.V,
	}).AssertStatus(http.StatusFound)
	saved := reloadPost(t, client, post.ID)
	if strings.Contains(saved.ContentHTML, "<script") {
		t.Errorf("saving as an administrator published the author's script: %s", saved.ContentHTML)
	}
	if !strings.Contains(saved.ContentHTML, "<b>kept</b>") || !strings.Contains(saved.ContentHTML, "gp-callout-warning") {
		t.Errorf("safe markup and shortcode attributes were lost: %s", saved.ContentHTML)
	}

	// The same applies when the administrator restores the author's autosave.
	client.ActingAs(&author).PostJSON(fmt.Sprintf("/admin/posts/%d/autosave", post.ID), map[string]any{
		"title": "Authored", "content_blocks": unsafe,
	}).AssertOK()
	autosave, err := model.Query[models.PostRevision]().WhereEq("post_id", post.ID).WhereEq("is_autosave", true).First(client.Context())
	if err != nil {
		t.Fatalf("find autosave: %v", err)
	}
	client.ActingAs(&admin).WithoutRedirects().
		Post(fmt.Sprintf("/admin/posts/%d/revisions/%d/restore", post.ID, autosave.ID), nil).AssertStatus(http.StatusFound)
	if restored := reloadPost(t, client, post.ID); strings.Contains(restored.ContentHTML, "<script") {
		t.Errorf("restoring as an administrator published the author's script: %s", restored.ContentHTML)
	}

	// Administrators keep the right to add their own raw HTML.
	client.ActingAs(&admin).WithoutRedirects().PutJSON(fmt.Sprintf("/admin/posts/%d", post.ID), map[string]any{
		"title": "Authored", "status": "publish", "content_blocks": unsafe,
	}).AssertStatus(http.StatusFound)
	if own := reloadPost(t, client, post.ID); !strings.Contains(own.ContentHTML, "<script") {
		t.Errorf("an administrator's own raw HTML was removed: %s", own.ContentHTML)
	}
}

func TestUnpublishedContentIsHiddenFromLowerRoles(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")
	site := seededSite(t, client)
	author := client.Create(factories.User)
	other := client.Create(factories.User)
	editor := client.Create(factories.User.State(factories.Editor))
	subscriber := client.Create(factories.User.State(factories.Subscriber))
	createPost(client, site, author, func(p *models.Post) { p.Title = "Secret draft" })

	client.ActingAs(&subscriber).Get("/admin/posts").AssertForbidden()
	dashboard := client.ActingAs(&subscriber).Get("/admin").LoadDeferredProps()
	if strings.Contains(dashboard.Body, "Secret draft") {
		t.Error("the dashboard shows drafts to subscribers")
	}

	const drafts = "/api/v1/posts?status=draft"
	if body := apiClientFor(t, client, other).GetJSON(drafts).AssertOK().Body; strings.Contains(body, "Secret draft") {
		t.Error("the API lists another author's drafts")
	}
	if body := apiClientFor(t, client, author).GetJSON(drafts).AssertOK().Body; !strings.Contains(body, "Secret draft") {
		t.Error("the API hides an author's own drafts")
	}
	if body := apiClientFor(t, client, editor).GetJSON(drafts).AssertOK().Body; !strings.Contains(body, "Secret draft") {
		t.Error("the API hides drafts from editors")
	}
}

func TestMediaLibraryRejectsActiveContent(t *testing.T) {
	client := tests.New(t, laraveltest.FakeDisk("public"))
	client.Seed("database")
	author := client.Create(factories.User)

	for name, content := range map[string]string{
		"page.html": "<!DOCTYPE html><html><script>alert(1)</script></html>",
		"logo.svg":  `<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`,
	} {
		client.ActingAs(&author).Upload("/admin/media", url.Values{"title": {name}}, webtest.File{Field: "file", Name: name, Content: []byte(content)})
		client.AssertDatabaseMissing("posts", db.Values{"post_type": "attachment", "title": name})
	}
	client.ActingAs(&author).Upload("/admin/media", url.Values{"title": {"notes"}}, webtest.File{Field: "file", Name: "notes.txt", Content: []byte("plain notes")})
	client.AssertDatabaseHas("posts", db.Values{"post_type": "attachment", "title": "notes"})
}

func TestMediaCanOnlyBeChangedByItsOwnerOrAnEditor(t *testing.T) {
	client := tests.New(t, laraveltest.FakeDisk("public"), laraveltest.FakeDisk("local"))
	client.Seed("database")
	owner := client.Create(factories.User)
	other := client.Create(factories.User)

	client.ActingAs(&owner).Upload("/admin/media", url.Values{"title": {"Photo"}}, webtest.FakeImage("file", "photo.png", 20, 20))
	media, err := model.Query[models.Post]().WhereEq("title", "Photo").First(client.Context())
	if err != nil {
		t.Fatalf("find upload: %v", err)
	}
	path := fmt.Sprintf("/admin/media/%d", media.ID)
	client.ActingAs(&other).PatchJSON(path, map[string]any{"title": "Defaced"}).AssertForbidden()
	client.ActingAs(&other).DeleteJSON(path).AssertForbidden()
	apiClientFor(t, client, other).DeleteJSON(fmt.Sprintf("/api/v1/media/%d", media.ID)).AssertForbidden()

	// The owner cannot point the attachment at another file and then delete that file.
	if err := storage.Use("local").Put(client.Context(), "privacy/export.zip", []byte("private")); err != nil {
		t.Fatalf("store private file: %v", err)
	}
	apiClientFor(t, client, owner).PatchJSON(fmt.Sprintf("/api/v1/posts/%d", media.ID), map[string]any{
		"meta": map[string]any{"disk": "local", "path": "privacy/export.zip", "alt_text": "ok"},
	}).AssertOK()
	client.ActingAs(&owner).WithoutRedirects().Delete(path).AssertStatus(http.StatusFound)
	if exists, _ := storage.Use("local").Exists(client.Context(), "privacy/export.zip"); !exists {
		t.Error("deleting an attachment removed a file that does not belong to it")
	}
	if exists, _ := storage.Use("public").Exists(client.Context(), media.MetaString("path")); exists {
		t.Error("deleting an attachment left its own file behind")
	}
}

func TestAdministratorCannotChangeASuperAdmin(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")
	admin := client.Create(factories.User.State(factories.Administrator))
	super, _ := model.Query[models.User]().WhereEq("role", models.RoleSuperAdmin).First(client.Context())

	client.ActingAs(&admin).PatchJSON(fmt.Sprintf("/admin/users/%d", super.ID), map[string]any{"role": "subscriber"}).AssertForbidden()
	client.AssertDatabaseHas("users", db.Values{"id": super.ID, "role": string(models.RoleSuperAdmin)})
}

func TestAPICommentsFollowTheSameRulesAsTheSite(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")
	site := seededSite(t, client)
	author := client.Create(factories.User)
	subscriber := client.Create(factories.User.State(factories.Subscriber))
	now := date.Now(client.Context())
	publish := func(p *models.Post) { p.Status, p.PublishedAt = models.PostStatusPublish, &now }

	open := createPost(client, site, author, publish)
	draft := createPost(client, site, author, func(*models.Post) {})
	closed := createPost(client, site, author, func(p *models.Post) { publish(p); p.CommentStatus = "closed" })
	elsewhere := createPost(client, client.Create(factories.Site), author, publish)

	api := apiClientFor(t, client, subscriber)
	send := func(postID int64) *webtest.Response {
		return api.PostJSON("/api/v1/comments", map[string]any{
			"post_id": postID, "author_name": "Sub", "author_email": "sub@example.com", "content": "Hello there",
		})
	}
	send(open.ID).AssertStatus(http.StatusCreated)
	send(draft.ID).AssertStatus(http.StatusNotFound)
	send(elsewhere.ID).AssertStatus(http.StatusNotFound)
	send(closed.ID).AssertForbidden()
}

func TestTermsStayWithinTheirSite(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")
	site := seededSite(t, client)
	admin, _ := model.Query[models.User]().WhereEq("role", models.RoleSuperAdmin).First(client.Context())
	otherSite := client.Create(factories.Site)
	otherTax := client.Create(factories.Taxonomy.For("site", otherSite))
	otherTerm := client.Create(factories.Term.For("site", otherSite).For("taxonomy", otherTax))

	client.ActingAs(&admin).PostJSON("/admin/taxonomies/terms", map[string]any{"taxonomy_id": otherTax.ID, "name": "Stray"})
	client.AssertDatabaseMissing("terms", db.Values{"name": "Stray"})

	post := createPost(client, site, admin, func(*models.Post) {})
	if err := actions.SyncPostTerms(client.Context(), &post, []int64{otherTerm.ID}); err != nil {
		t.Fatalf("sync terms: %v", err)
	}
	client.AssertDatabaseMissing("term_relationships", db.Values{"post_id": post.ID, "term_id": otherTerm.ID})
}
