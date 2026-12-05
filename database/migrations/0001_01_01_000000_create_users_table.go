package migrations

import (
	"context"

	"go.laravel.com/schema"
	"go.laravel.com/session"
)

func createUsersTable(ctx context.Context) error {
	err := schema.Create(ctx, "users", func(table *schema.Blueprint) {
		table.ID()
		table.String("name")
		table.String("username").Length(100).Unique()
		table.String("email").Unique()
		table.Timestamp("email_verified_at").Nullable()
		table.String("password")
		table.RememberToken()
		table.String("role").Length(40).Default("subscriber")
		table.Text("bio").Nullable()
		table.String("avatar_url").Nullable()
		table.String("website_url").Nullable()
		table.String("locale").Length(20).Default("en")
		table.JSONB("capabilities").Nullable()
		table.Boolean("totp_enabled").Default(false)
		table.String("totp_secret").Nullable()
		table.Timestamps()

		table.Index("role")
	})
	if err != nil {
		return err
	}

	return session.CreateTable(ctx)
}

func createApplicationPasswordsTable(ctx context.Context) error {
	return schema.Create(ctx, "application_passwords", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("user_id").Constrained().CascadeOnDelete()
		table.String("label").Length(120)
		table.String("token_prefix").Length(16)
		table.String("token_hash").Length(64).Unique()
		table.JSONB("scopes").Nullable()
		table.Timestamp("last_used_at").Nullable()
		table.Timestamp("expires_at").Nullable()
		table.Timestamps()

		table.Index("user_id")
	})
}
