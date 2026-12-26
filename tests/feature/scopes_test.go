package feature_test

import (
	"fmt"
	"net/http"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"

	"github.com/itbm-labs/gopress/database/factories"
	"github.com/itbm-labs/gopress/models"
	"github.com/itbm-labs/gopress/tests"
)

func TestManagementEndpointsNeedTheirScope(t *testing.T) {
	// Nothing has the ID 999999, so a request that passes the scope check changes nothing.
	endpoints := []struct{ method, path, scope string }{
		{"POST", "/posts", models.ScopePostsWrite},
		{"PATCH", "/posts/999999", models.ScopePostsWrite},
		{"DELETE", "/posts/999999", models.ScopePostsWrite},
		{"POST", "/terms", models.ScopeTermsWrite},
		{"DELETE", "/terms/999999", models.ScopeTermsWrite},
		{"POST", "/media", models.ScopeMediaWrite},
		{"DELETE", "/media/999999", models.ScopeMediaWrite},
		{"POST", "/comments", models.ScopeCommentsWrite},
		{"PATCH", "/comments/999999", models.ScopeCommentsWrite},
		{"DELETE", "/comments/999999", models.ScopeCommentsWrite},
		{"GET", "/users", models.ScopeUsersRead},
		{"GET", "/settings", models.ScopeSettingsRead},
		{"PATCH", "/settings", models.ScopeSettingsWrite},
	}
	send := func(api *laraveltest.Client, method, path string) int {
		path = "/api/v1" + path
		switch method {
		case "POST":
			return api.PostJSON(path, map[string]any{}).Status
		case "PATCH":
			return api.PatchJSON(path, map[string]any{}).Status
		case "DELETE":
			return api.DeleteJSON(path).Status
		}
		return api.GetJSON(path).Status
	}

	// Each scope gets a new application, because the API limits the number of requests.
	for _, scope := range append(models.ScopeNames(), "unknown") {
		t.Run(scope, func(t *testing.T) {
			client := tests.New(t)
			client.Seed("database")
			api := scopedClientFor(t, client, seededAdmin(t, client), scope)
			api.GetJSON("/api/v1/users/me").AssertOK().AssertJSONPath("scopes.0", scope)
			for _, e := range endpoints {
				allowed := scope == models.ScopeAll || scope == e.scope ||
					(scope == models.ScopeSettingsWrite && e.scope == models.ScopeSettingsRead)
				status := send(api, e.method, e.path)
				if refused := status == http.StatusForbidden; refused == allowed || status == http.StatusTooManyRequests {
					t.Errorf("%s %s: status %d", e.method, e.path, status)
				}
			}
		})
	}
}

func TestAPasswordWithoutScopesAllowsNothing(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")
	none := scopedClientFor(t, client, seededAdmin(t, client))
	none.PostJSON("/api/v1/posts", map[string]any{"title": "No"}).AssertForbidden()
}

func TestAScopeDoesNotExceedTheRoleOfTheOwner(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")
	author := client.Create(factories.User.State(factories.Author))
	scopedClientFor(t, client, author, models.ScopeSettingsWrite).GetJSON("/api/v1/settings").AssertForbidden()
}

func TestDraftsNeedAPostsScope(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")
	site, admin := seededSite(t, client), seededAdmin(t, client)
	draft := createPost(client, site, admin, func(p *models.Post) { p.Status = models.PostStatusDraft })
	path := fmt.Sprintf("/api/v1/posts/%d", draft.ID)

	scopedClientFor(t, client, admin, models.ScopeMediaWrite).GetJSON(path).AssertNotFound()
	scopedClientFor(t, client, admin, models.ScopePostsRead).GetJSON(path).AssertOK()
	scopedClientFor(t, client, admin, models.ScopePostsWrite).GetJSON(path).AssertOK()
}

func TestThePostsScopeDoesNotGiveAccessToMedia(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")
	site, admin := seededSite(t, client), seededAdmin(t, client)
	media := createPost(client, site, admin, func(p *models.Post) {
		p.PostType = "attachment"
		p.Status = models.PostStatusPublish
	})
	path := fmt.Sprintf("/api/v1/posts/%d", media.ID)

	posts := scopedClientFor(t, client, admin, models.ScopePostsWrite)
	posts.PatchJSON(path, map[string]any{"title": "Changed"}).AssertForbidden()
	posts.DeleteJSON(path).AssertForbidden()
	client.AssertDatabaseHas("posts", db.Values{"id": media.ID, "title": media.Title})

	both := scopedClientFor(t, client, admin, models.ScopePostsWrite, models.ScopeMediaWrite)
	both.PatchJSON(path, map[string]any{"title": "Changed"}).AssertOK()
}

func TestNewApplicationPasswordsNeedKnownScopes(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")
	admin := seededAdmin(t, client)
	signedIn := client.ActingAs(&admin)

	for _, scopes := range [][]string{nil, {}, {"posts:everything"}, {models.ScopePostsRead, "admin"}} {
		signedIn.PostJSON("/admin/users/tokens", map[string]any{"label": "Bad", "scopes": scopes}).
			AssertStatus(http.StatusUnprocessableEntity)
	}
	client.AssertDatabaseMissing("application_passwords", db.Values{"label": "Bad"})

	signedIn.PostJSON("/admin/users/tokens", map[string]any{
		"label": "Build", "scopes": []string{models.ScopePostsRead, models.ScopePostsRead},
	}).AssertStatus(http.StatusCreated).AssertJSONPath("scopes", []string{models.ScopePostsRead})
}
