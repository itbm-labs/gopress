package feature_test

import (
	"fmt"
	"net/http"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"github.com/itbm-labs/gopress/models"
	"github.com/itbm-labs/gopress/tests"
)

func TestSettingsRejectValuesThatBreakTheSite(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")
	site, admin := seededSite(t, client), seededAdmin(t, client)
	post := createPost(client, site, admin, func(p *models.Post) { p.Status = models.PostStatusPublish })

	for field, value := range map[string]any{
		"timezone":            "Mars/Olympus",
		"permalink_structure": "/%nothing%/",
		"homepage_mode":       "video",
		"homepage_post_id":    post.ID, // a post, not a page
	} {
		form := map[string]any{"name": "GoPress", "posts_per_page": 10}
		if field == "homepage_post_id" {
			form["homepage_mode"] = "page"
		}
		form[field] = value
		client.ActingAs(&admin).PutJSON("/admin/settings", form).AssertInvalid(field)
	}
	apiClientFor(t, client, admin).
		PatchJSON("/api/v1/settings", map[string]any{"permalink_structure": "/%nothing%/"}).
		AssertInvalid("permalink_structure")
}

func TestNetworkSitesAreValidated(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")
	site, admin := seededSite(t, client), seededAdmin(t, client)
	create := func(domain, path, theme string) map[string]any {
		return map[string]any{"domain": domain, "path": path, "name": "Docs", "active_theme": theme}
	}

	client.ActingAs(&admin).PostJSON("/network/admin/sites", create("https://docs.test", "/", "starter-folio")).AssertInvalid("domain")
	client.ActingAs(&admin).PostJSON("/network/admin/sites", create("docs.test", "/", "missing")).AssertInvalid("active_theme")
	client.ActingAs(&admin).WithoutRedirects().PostJSON("/network/admin/sites", create("docs.test", "blog/", "starter-folio")).AssertStatus(http.StatusFound)
	client.AssertDatabaseHas("sites", db.Values{"domain": "docs.test", "path": "/blog"})
	client.ActingAs(&admin).PostJSON("/network/admin/sites", create("docs.test", "/blog", "starter-folio")).AssertInvalid("domain")

	url := fmt.Sprintf("/network/admin/sites/%d", site.ID)
	client.ActingAs(&admin).PatchJSON(url, map[string]any{"is_archived": true}).AssertInvalid("is_archived")
	client.ActingAs(&admin).WithoutRedirects().PatchJSON(url, map[string]any{"storage_quota_mb": 5}).AssertStatus(http.StatusFound)
	client.AssertDatabaseHas("sites", db.Values{"id": site.ID, "storage_quota_mb": 5, "is_archived": false})
}

func TestMenusWithTheSameNameGetDifferentSlugs(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")
	admin := seededAdmin(t, client)
	for range 2 {
		client.ActingAs(&admin).WithoutRedirects().
			PostJSON("/admin/menus", map[string]any{"name": "Sidebar", "items": []any{}}).
			AssertStatus(http.StatusFound)
	}
	client.AssertDatabaseHas("menus", db.Values{"slug": "sidebar"})
	client.AssertDatabaseHas("menus", db.Values{"slug": "sidebar-2"})
}

func TestSearchReplaceCoversSettingsMenusAndSEO(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")
	site, admin := seededSite(t, client), seededAdmin(t, client)
	post := createPost(client, site, admin, func(p *models.Post) {
		p.SEO = db.JSON[models.PostSEO]{V: models.PostSEO{Canonical: "https://old.test/a"}}
	})
	media := createPost(client, site, admin, func(p *models.Post) {
		p.PostType = "attachment"
		p.Meta = db.JSON[map[string]any]{V: map[string]any{"url": "https://old.test/a.png", "path": "old.test/a.png"}}
	})
	menu := models.Menu{SiteID: site.ID, Name: "M", Slug: "m", Items: db.JSON[[]models.MenuItem]{V: []models.MenuItem{{ID: "1", URL: "https://old.test/"}}}}
	if err := model.Create(client.Context(), &menu); err != nil {
		t.Fatal(err)
	}
	site.Settings.V.DefaultOGImage = "https://old.test/og.png"
	if err := model.Save(client.Context(), &site); err != nil {
		t.Fatal(err)
	}

	client.Command("search-replace old.test new.test").AssertSuccessful()

	if got := reloadPost(t, client, post.ID).SEO.V.Canonical; got != "https://new.test/a" {
		t.Errorf("canonical = %q", got)
	}
	attachment := reloadPost(t, client, media.ID)
	if attachment.MetaString("url") != "https://new.test/a.png" || attachment.MetaString("path") != "old.test/a.png" {
		t.Errorf("attachment metadata = %v", attachment.Meta.V)
	}
	menu, _ = model.Find[models.Menu](client.Context(), menu.ID)
	if got := menu.Items.V[0].URL; got != "https://new.test/" {
		t.Errorf("menu URL = %q", got)
	}
	if got := seededSite(t, client).Settings.V.DefaultOGImage; got != "https://new.test/og.png" {
		t.Errorf("default image = %q", got)
	}
}
