package feature_test

import (
	"fmt"
	"net/http"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/hash"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	"github.com/itbm-labs/gopress/database/factories"
	"github.com/itbm-labs/gopress/models"
	"github.com/itbm-labs/gopress/tests"
)

func seededAdmin(t *testing.T, client *laraveltest.Client) models.User {
	t.Helper()
	admin, err := model.Query[models.User]().WhereEq("role", models.RoleSuperAdmin).First(client.Context())
	if err != nil {
		t.Fatalf("find seeded Super Admin: %v", err)
	}
	return admin
}

func TestSeededSuperAdminHasNoWellKnownPassword(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")
	admin := seededAdmin(t, client)
	if hash.Check("password", admin.Password) {
		t.Fatal("anybody can sign in to a new site with the password \"password\"")
	}
}

func TestDeletingAUserKeepsTheirContent(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")
	site, admin := seededSite(t, client), seededAdmin(t, client)
	author := client.Create(factories.User.State(factories.Author))
	post := createPost(client, site, author, func(p *models.Post) { p.Status = models.PostStatusPublish })

	client.ActingAs(&admin).WithoutRedirects().Delete(fmt.Sprintf("/admin/users/%d", author.ID)).AssertStatus(http.StatusFound)

	client.AssertDatabaseMissing("users", db.Values{"id": author.ID})
	client.AssertDatabaseHas("posts", db.Values{"id": post.ID, "author_id": admin.ID})
}

func TestUsersCannotChangeTheirOwnRole(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")
	admin := seededAdmin(t, client)
	client.ActingAs(&admin).WithoutRedirects().
		PatchJSON(fmt.Sprintf("/admin/users/%d", admin.ID), map[string]any{"role": models.RoleSubscriber}).
		AssertStatus(http.StatusForbidden)
	client.AssertDatabaseHas("users", db.Values{"id": admin.ID, "role": string(models.RoleSuperAdmin)})
}

func TestAuthorsManageTheirTokensWithoutSeeingAccounts(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")
	author := client.Create(factories.User.State(factories.Author))
	client.ActingAs(&author).Get("/admin/users").
		AssertInertia("Admin/Users/Index").
		AssertProp("canManageUsers", false).
		AssertProp("users", []any{})
}

func TestUserCreateCommandValidatesItsInput(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")
	client.Command("user:create ann not-an-email").AssertFailed()
	client.Command("user:create ann ann@example.com --password=short").AssertFailed()
	client.Command("user:create ann ann@example.com --password=long-enough").AssertSuccessful()
	client.Command("user:create other ann@example.com --password=long-enough").AssertFailed()
	client.Command("user:create ann other@example.com --password=long-enough").AssertFailed()
}
