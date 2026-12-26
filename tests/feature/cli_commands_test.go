package feature_test

import (
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"github.com/itbm-labs/gopress/models"
	"github.com/itbm-labs/gopress/tests"
)

func TestCLICommandsUserSiteThemeSearchReplaceAndWXR(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")

	// 1. user:create provisions a new user with explicit role.
	client.Command("user:create jdoe jdoe@example.com --role=editor --name=\"Jane Doe\" --password=secretpass").
		AssertSuccessful()
	client.AssertDatabaseHas("users", db.Values{
		"username": "jdoe",
		"email":    "jdoe@example.com",
		"role":     string(models.RoleSubscriber), // the account has no role on the network
	})
	client.AssertDatabaseHas("site_users", db.Values{"site_id": seededSite(t, client).ID, "role": string(models.RoleEditor)})

	// 2. site:create and site:list manage multisite tenants.
	client.Command("site:create docs.gopress.test \"GoPress Docs\" --theme=starter-folio-dark").
		AssertSuccessful()
	client.AssertDatabaseHas("sites", db.Values{
		"domain":       "docs.gopress.test",
		"name":         "GoPress Docs",
		"active_theme": "starter-folio-dark",
	})
	client.Command("site:list").AssertSuccessful()

	// 3. theme:list and theme:activate switch active site theme.
	client.Command("theme:list").AssertSuccessful()
	client.Command("theme:activate starter-folio-dark").AssertSuccessful()
	primary, _ := model.Query[models.Site]().WhereEq("is_primary", true).First(client.Context())
	if primary.ActiveTheme != "starter-folio-dark" {
		t.Fatalf("expected theme:activate to set starter-folio-dark, got %q", primary.ActiveTheme)
	}

	// 4. search-replace --dry-run does not mutate database, live run updates HTML and JSONB blocks.
	post, _ := model.Query[models.Post]().WhereEq("post_type", "post").First(client.Context())
	post.ContentHTML = "<p>Visit https://staging.example.test now</p>"
	post.ContentBlocks = db.JSON[[]models.BlockNode]{V: []models.BlockNode{
		{InstanceID: "sr1", BlockType: "core/paragraph", Attributes: map[string]any{"content": "Visit https://staging.example.test now"}},
	}}
	_ = model.Save(client.Context(), &post)

	client.Command("search-replace https://staging.example.test https://prod.example.test --dry-run").
		AssertSuccessful()
	afterDryRun, _ := model.Find[models.Post](client.Context(), post.ID)
	if !strings.Contains(afterDryRun.ContentHTML, "staging.example.test") {
		t.Fatal("dry-run should not modify database rows")
	}

	client.Command("search-replace https://staging.example.test https://prod.example.test").
		AssertSuccessful()
	afterLive, _ := model.Find[models.Post](client.Context(), post.ID)
	if !strings.Contains(afterLive.ContentHTML, "https://prod.example.test") {
		t.Fatalf("expected live search-replace in ContentHTML, got %q", afterLive.ContentHTML)
	}
	if len(afterLive.ContentBlocks.V) != 1 || afterLive.ContentBlocks.V[0].Attributes["content"] != "Visit https://prod.example.test now" {
		t.Fatalf("expected JSON-aware search-replace in ContentBlocks, got %+v", afterLive.ContentBlocks.V)
	}

	// 5. export:wxr & import:wxr round-trip through a temp file into site 2.
	wxrFile := filepath.Join(t.TempDir(), "site-export.xml")
	client.CommandArgs([]string{"export:wxr", wxrFile}).AssertSuccessful()

	docsSite, _ := model.Query[models.Site]().WhereEq("domain", "docs.gopress.test").First(client.Context())
	client.CommandArgs([]string{"import:wxr", wxrFile, "--site=" + strconv.FormatInt(docsSite.ID, 10)}).AssertSuccessful()

	docsPosts, _ := model.Query[models.Post]().WhereEq("site_id", docsSite.ID).Get(client.Context())
	if len(docsPosts) == 0 {
		t.Fatal("expected imported posts in docs.gopress.test from CLI import:wxr")
	}

	// 6. cache:flush and health:check run cleanly.
	client.Command("cache:flush").AssertSuccessful()
	client.Command("health:check").AssertSuccessful()
}
