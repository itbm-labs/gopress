package feature_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"go.laravel.com/model"

	"github.com/itbm-labs/gopress/models"
	"github.com/itbm-labs/gopress/tests"
)

func TestRestAPIV1PublicReadsAndBearerAuthCRUD(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")
	admin, _ := model.Query[models.User]().WhereEq("role", models.RoleSuperAdmin).First(client.Context())

	// Public read endpoints return 200 JSON without authentication.
	client.GetJSON("/api/v1/site").AssertOK().AssertJSONPath("site.name", "GoPress")
	client.GetJSON("/api/v1/posts").AssertOK()
	client.GetJSON("/api/v1/pages").AssertOK()
	client.GetJSON("/api/v1/types").AssertOK()
	client.GetJSON("/api/v1/taxonomies").AssertOK()
	client.GetJSON("/api/v1/terms").AssertOK()
	client.GetJSON("/api/v1/menus").AssertOK()
	client.GetJSON("/api/v1/search?q=GoPress").AssertOK()

	// Unauthenticated writes and /users/me return 401.
	client.GetJSON("/api/v1/users/me").AssertStatus(http.StatusUnauthorized)
	client.PostJSON("/api/v1/posts", map[string]any{"title": "Blocked"}).AssertStatus(http.StatusUnauthorized)

	// Mint an Application Password as the signed-in admin.
	tokRes := client.ActingAs(&admin).PostJSON("/admin/users/tokens", map[string]any{
		"label":  "Headless CI Client",
		"scopes": []string{"*"},
	})
	tokRes.AssertStatus(http.StatusCreated)
	var tokPayload struct {
		PlainToken string `json:"plain_token"`
	}
	if err := json.Unmarshal([]byte(tokRes.Body), &tokPayload); err != nil || tokPayload.PlainToken == "" {
		t.Fatalf("expected plain_token from /admin/users/tokens, got %s", tokRes.Body)
	}

	// Authenticate headless requests purely with Bearer Application Password (fresh guest client).
	apiClient := client.WithToken(tokPayload.PlainToken)

	apiClient.GetJSON("/api/v1/users/me").
		AssertOK().
		AssertJSONPath("user.email", admin.Email)

	// POST /api/v1/posts creates a new entry.
	createRes := apiClient.PostJSON("/api/v1/posts", map[string]any{
		"title":   "Headless API Article",
		"excerpt": "Keep this excerpt intact on partial PATCH",
		"status":  "publish",
		"content_blocks": []models.BlockNode{
			{InstanceID: "api1", BlockType: "core/paragraph", Attributes: map[string]any{"content": "Body from API."}},
		},
	})
	createRes.AssertStatus(http.StatusCreated)

	var created models.Post
	if err := json.Unmarshal([]byte(createRes.Body), &created); err != nil || created.ID == 0 {
		t.Fatalf("decode created API post: %v (%s)", err, createRes.Body)
	}

	// Partial PATCH using validation.Sometimes[T] updates only title and leaves excerpt & blocks untouched.
	patchRes := apiClient.PatchJSON(fmt.Sprintf("/api/v1/posts/%d", created.ID), map[string]any{
		"title": "Headless API Article (Patched)",
	})
	patchRes.AssertOK().
		AssertJSONPath("title", "Headless API Article (Patched)").
		AssertJSONPath("excerpt", "Keep this excerpt intact on partial PATCH")

	reloaded, err := model.Find[models.Post](client.Context(), created.ID)
	if err != nil {
		t.Fatalf("reload patched post: %v", err)
	}
	if len(reloaded.ContentBlocks.V) != 1 {
		t.Fatalf("expected omitted content_blocks preserved on PATCH, got %d", len(reloaded.ContentBlocks.V))
	}

	// DELETE /api/v1/posts/{id} moves to trash / removes cleanly.
	apiClient.DeleteJSON(fmt.Sprintf("/api/v1/posts/%d", created.ID)).AssertStatus(http.StatusNoContent)
}
