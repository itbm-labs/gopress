package feature_test

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"go.laravel.com/db"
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

// secondSite creates a site that the test client can reach at http://second.test.
func secondSite(t *testing.T, client *laraveltest.Client) models.Site {
	t.Helper()
	site := client.Create(factories.Site)
	if err := model.Update(client.Context(), &site, db.Values{"domain": "second.test"}); err != nil {
		t.Fatal(err)
	}
	return site
}

func siteRole(t *testing.T, client *laraveltest.Client, siteID, userID int64) models.Role {
	t.Helper()
	user, err := model.Find[models.User](client.Context(), userID)
	if err != nil {
		t.Fatal(err)
	}
	return models.OnSite(client.Context(), &user, siteID).Role
}

func TestRolesApplyToOneSite(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")
	first, super := seededSite(t, client), seededAdmin(t, client)
	second := secondSite(t, client)
	admin := client.Create(factories.User.State(factories.Administrator)) // on the first site
	member := client.Create(factories.User.State(factories.Editor))
	if err := actions.SetRole(client.Context(), second.ID, &member, models.RoleAuthor); err != nil {
		t.Fatal(err)
	}
	outsider := client.Create(factories.User.State(factories.Editor))
	if _, err := db.Table("site_users").WhereEq("user_id", outsider.ID).Update(client.Context(), db.Values{"site_id": second.ID}); err != nil {
		t.Fatal(err)
	}

	client.ActingAs(&admin).Get("/admin/settings").AssertOK()
	client.ActingAs(&admin).Get("http://second.test/admin/settings").AssertForbidden()
	client.ActingAs(&admin).Get("http://second.test/admin").AssertForbidden()
	client.ActingAs(&super).Get("http://second.test/admin/settings").AssertOK()
	client.ActingAs(&member).Get("http://second.test/admin/comments").AssertForbidden()
	client.ActingAs(&member).Get("/admin/comments").AssertOK()

	apiClientFor(t, client, member).GetJSON("http://second.test/api/v1/users").AssertForbidden()
	draft := createPost(client, second, super, func(p *models.Post) { p.Status = models.PostStatusDraft })
	apiClientFor(t, client, admin).GetJSON(fmt.Sprintf("http://second.test/api/v1/posts/%d", draft.ID)).AssertNotFound()
	apiClientFor(t, client, super).GetJSON(fmt.Sprintf("http://second.test/api/v1/posts/%d", draft.ID)).AssertOK()

	// An administrator sees and changes only the members of their own site.
	client.ActingAs(&admin).Get("/admin/users").AssertProp("users.0.id", super.ID).AssertProp("users.1.role", "administrator").AssertProp("users.2.id", member.ID).AssertPropMissing("users.3")
	path := fmt.Sprintf("/admin/users/%d", outsider.ID)
	client.ActingAs(&admin).PatchJSON(path, map[string]any{"role": "author"}).AssertNotFound()
	client.ActingAs(&admin).DeleteJSON(path).AssertNotFound()

	client.ActingAs(&admin).WithoutRedirects().
		PatchJSON(fmt.Sprintf("/admin/users/%d", member.ID), map[string]any{"role": "contributor", "name": "Renamed"}).
		AssertStatus(http.StatusFound)
	if got := siteRole(t, client, first.ID, member.ID); got != models.RoleContributor {
		t.Errorf("role on the first site = %q", got)
	}
	if got := siteRole(t, client, second.ID, member.ID); got != models.RoleAuthor {
		t.Errorf("role on the second site = %q", got)
	}
	client.AssertDatabaseHas("users", db.Values{"id": member.ID, "name": member.Name})
}

func TestRemovingAMemberKeepsTheirOtherSites(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")
	first, admin := seededSite(t, client), seededAdmin(t, client)
	second := secondSite(t, client)
	member := client.Create(factories.User.State(factories.Author))
	if err := actions.SetRole(client.Context(), second.ID, &member, models.RoleAuthor); err != nil {
		t.Fatal(err)
	}
	here := createPost(client, first, member, func(*models.Post) {})
	there := createPost(client, second, member, func(*models.Post) {})

	path := fmt.Sprintf("/admin/users/%d", member.ID)
	client.ActingAs(&admin).WithoutRedirects().Delete(path).AssertStatus(http.StatusFound)
	client.AssertDatabaseHas("users", db.Values{"id": member.ID})
	client.AssertDatabaseHas("posts", db.Values{"id": here.ID, "author_id": admin.ID})
	client.AssertDatabaseHas("posts", db.Values{"id": there.ID, "author_id": member.ID})

	client.ActingAs(&admin).WithoutRedirects().Delete("http://second.test" + path).AssertStatus(http.StatusFound)
	client.AssertDatabaseMissing("users", db.Values{"id": member.ID})
	client.AssertDatabaseHas("posts", db.Values{"id": there.ID, "author_id": admin.ID})
}

func TestAnExistingAccountCanJoinAnotherSite(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")
	admin := seededAdmin(t, client)
	second := secondSite(t, client)
	member := client.Create(factories.User.State(factories.Author))
	form := map[string]any{"name": "Other", "username": "other", "email": member.Email, "password": "long-enough", "role": "editor"}

	client.ActingAs(&admin).PostJSON("/admin/users", form).AssertInvalid("email")
	client.ActingAs(&admin).WithoutRedirects().PostJSON("http://second.test/admin/users", form).AssertStatus(http.StatusFound)
	if got := siteRole(t, client, second.ID, member.ID); got != models.RoleEditor {
		t.Errorf("role = %q", got)
	}
	client.AssertDatabaseHas("users", db.Values{"id": member.ID, "name": member.Name, "password": member.Password})
}

func photo(t *testing.T, w, h int, metadata string) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for x := range w {
		for y := range h {
			img.Set(x, y, color.RGBA{uint8(x), uint8(y), 90, 255})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, nil); err != nil {
		t.Fatal(err)
	}
	raw := buf.Bytes()
	if metadata == "" {
		return raw
	}
	size := len(metadata) + 2
	segment := append([]byte{0xFF, 0xE1, byte(size >> 8), byte(size)}, metadata...)
	return bytes.Join([][]byte{raw[:2], segment, raw[2:]}, nil)
}

func TestUploadsLoseTheirLocationAndCountTowardsTheQuota(t *testing.T) {
	client := tests.New(t, laraveltest.FakeDisk("public"))
	client.Seed("database")
	site, admin := seededSite(t, client), seededAdmin(t, client)
	ctx := client.Context()
	// An image that a phone took on its side.
	exif := "Exif\x00\x00MM\x00\x2a\x00\x00\x00\x08\x00\x01\x01\x12\x00\x03\x00\x00\x00\x01\x00\x06\x00\x00\x00\x00\x00\x00GPS 51.5N"
	upload := func() *webtest.Response {
		return client.ActingAs(&admin).WithoutRedirects().Upload("/admin/media", url.Values{"title": {"Photo"}},
			webtest.File{Field: "file", Name: "photo.jpg", Content: photo(t, 600, 300, exif)})
	}
	upload().AssertStatus(http.StatusFound)

	att, err := model.Query[models.Post]().WhereEq("post_type", "attachment").First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	stored, err := storage.Use("public").Get(ctx, att.MetaString("path"))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(stored, []byte("GPS")) {
		t.Error("the stored file has a location")
	}
	if att.Meta.V["width"] != float64(300) || att.Meta.V["height"] != float64(600) {
		t.Errorf("size = %v x %v, want the size of the upright image", att.Meta.V["width"], att.Meta.V["height"])
	}
	if att.StorageBytes <= int64(len(stored)) {
		t.Errorf("storage = %d bytes, want the file (%d) and its copies", att.StorageBytes, len(stored))
	}

	if _, err := db.Table("posts").WhereEq("id", att.ID).Update(ctx, db.Values{"storage_bytes": site.StorageQuotaMB << 20}); err != nil {
		t.Fatal(err)
	}
	client.ActingAs(&admin).WithHeader("Accept", "application/json").Upload("/admin/media", url.Values{},
		webtest.File{Field: "file", Name: "photo.jpg", Content: photo(t, 10, 10, "")}).AssertInvalid("file")
}

func TestWebhooksCannotTargetTheInternalNetwork(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")
	admin := seededAdmin(t, client)
	for _, address := range []string{"http://169.254.169.254/latest/meta-data", "http://10.0.0.5/hook", "ftp://example.com/x"} {
		client.ActingAs(&admin).PostJSON("/admin/settings/webhooks", map[string]any{"name": "Hook", "url": address}).AssertInvalid("url")
	}
}

func TestWXRImportDownloadsMedia(t *testing.T) {
	client := tests.New(t, laraveltest.FakeDisk("public"))
	client.Seed("database")
	site := seededSite(t, client)
	ctx := client.Context()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/wp-content/uploads/cat-scaled.jpg" {
			_, _ = w.Write(photo(t, 20, 10, ""))
			return
		}
		http.NotFound(w, r)
	}))
	defer server.Close()
	uploads := server.URL + "/wp-content/uploads/"
	attachment := func(id, file string) string {
		return `<item><title>` + file + `</title><wp:post_id>` + id + `</wp:post_id><wp:post_type>attachment</wp:post_type><wp:status>inherit</wp:status>
			<wp:attachment_url>` + uploads + file + `</wp:attachment_url>
			<wp:postmeta><wp:meta_key>_wp_attachment_image_alt</wp:meta_key><wp:meta_value>A cat</wp:meta_value></wp:postmeta></item>`
	}
	doc, err := wxr.Parse(strings.NewReader(`<rss xmlns:content="http://purl.org/rss/1.0/modules/content/" xmlns:wp="http://wordpress.org/export/1.2/"><channel>
		<item><title>Cats</title><wp:post_id>7</wp:post_id><wp:post_type>post</wp:post_type><wp:status>publish</wp:status>
			<content:encoded><![CDATA[<p><img src="` + uploads + `cat-300x150.jpg"><a href="` + uploads + `gone.jpg">Gone</a></p>]]></content:encoded>
			<wp:postmeta><wp:meta_key>_thumbnail_id</wp:meta_key><wp:meta_value>5</wp:meta_value></wp:postmeta></item>
		` + attachment("5", "cat-scaled.jpg") + attachment("6", "gone.jpg") + `</channel></rss>`))
	if err != nil {
		t.Fatal(err)
	}

	summary, err := actions.ImportWXRDocument(ctx, site, doc)
	if err != nil {
		t.Fatal(err)
	}
	if summary.Media != 1 || summary.MediaFailed != 1 || summary.Posts != 1 {
		t.Fatalf("summary = %+v", summary)
	}
	post, err := model.Query[models.Post]().WhereEq("title", "Cats").With("featured_media").First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if post.FeaturedMedia == nil || post.FeaturedMedia.MetaString("alt_text") != "A cat" {
		t.Fatalf("featured media = %+v", post.FeaturedMedia)
	}
	if !strings.Contains(post.ContentHTML, post.FeaturedMedia.MetaString("url")) || !strings.Contains(post.ContentHTML, uploads+"gone.jpg") {
		t.Errorf("content = %s", post.ContentHTML)
	}
}
