package feature_test

import (
	"testing"

	"go.laravel.com/model"

	"github.com/itbm-labs/gopress/models"
	"github.com/itbm-labs/gopress/tests"
)

func TestMigrationsAndDatabaseSeeder(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")

	posts, err := model.Query[models.Post]().
		WhereEq("post_type", "post").
		WhereEq("status", models.PostStatusPublish).
		With("author", "terms", "comments").
		Get(client.Context())
	if err != nil {
		t.Fatalf("query seeded posts: %v", err)
	}
	if len(posts) != 1 {
		t.Fatalf("expected 1 seeded post, got %d", len(posts))
	}
	if posts[0].Author == nil || posts[0].Author.Role != models.RoleSuperAdmin {
		t.Fatalf("expected eager-loaded super_admin author, got %+v", posts[0].Author)
	}
	if len(posts[0].Terms) != 2 {
		t.Fatalf("expected 2 eager-loaded terms, got %d", len(posts[0].Terms))
	}
	if len(posts[0].Comments) != 1 {
		t.Fatalf("expected 1 eager-loaded comment, got %d", len(posts[0].Comments))
	}
}

func TestRoleCapabilityMatrix(t *testing.T) {
	admin := &models.User{Role: models.RoleAdministrator}
	editor := &models.User{Role: models.RoleEditor}
	contributor := &models.User{Role: models.RoleContributor}
	subscriber := &models.User{Role: models.RoleSubscriber}

	if !admin.Can(models.CapManageOptions) || !admin.Can(models.CapActivatePlugins) {
		t.Fatal("administrator should manage options and activate plugins")
	}
	if admin.Can(models.CapManageNetwork) {
		t.Fatal("administrator should not manage multisite network")
	}
	if !editor.Can(models.CapPublishPosts) || !editor.Can(models.CapModerateComments) || editor.Can(models.CapManageOptions) {
		t.Fatal("editor capabilities mismatch")
	}
	if !contributor.Can(models.CapEditPosts) || contributor.Can(models.CapPublishPosts) || contributor.Can(models.CapUploadFiles) {
		t.Fatal("contributor should edit posts but not publish or upload files")
	}
	if !subscriber.Can(models.CapRead) || subscriber.Can(models.CapEditPosts) {
		t.Fatal("subscriber should only hold read capability")
	}
}
