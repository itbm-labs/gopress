package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createSitesTable(ctx context.Context) error {
	return schema.Create(ctx, "sites", func(table *schema.Blueprint) {
		table.ID()
		table.String("domain").Length(191)
		table.String("path").Length(191).Default("/")
		table.String("name")
		table.String("tagline").Default("")
		table.String("locale").Length(20).Default("en")
		table.String("timezone").Length(64).Default("UTC")
		table.String("active_theme").Length(100).Default("starter-folio")
		table.String("permalink_structure").Length(191).Default("/%postname%/")
		table.Integer("posts_per_page").Default(10)
		table.Boolean("comments_enabled").Default(true)
		table.Boolean("comment_moderation").Default(false)
		table.Boolean("registration_enabled").Default(false)
		table.Boolean("is_primary").Default(false)
		table.Boolean("is_archived").Default(false)
		table.BigInteger("storage_quota_mb").Default(1024)
		table.JSONB("settings").Nullable()
		table.Timestamps()

		table.Unique("domain", "path")
		table.Index("is_primary")
	})
}

func createSiteUsersTable(ctx context.Context) error {
	return schema.Create(ctx, "site_users", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("site_id").Constrained().CascadeOnDelete()
		table.ForeignID("user_id").Constrained().CascadeOnDelete()
		table.String("role").Length(40).Default("subscriber")
		table.Timestamps()

		table.Unique("site_id", "user_id")
	})
}
