package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createWebhooksTable(ctx context.Context) error {
	return schema.Create(ctx, "webhooks", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("site_id").Constrained().CascadeOnDelete()
		table.String("name").Length(120)
		table.String("url").Length(512)
		table.String("secret").Length(191).Default("")
		table.JSONB("events").Nullable()
		table.Boolean("active").Default(true)
		table.Timestamp("last_triggered_at").Nullable()
		table.Timestamps()

		table.Index("site_id", "active")
	})
}

func createPrivacyRequestsTable(ctx context.Context) error {
	return schema.Create(ctx, "privacy_requests", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("site_id").Constrained().CascadeOnDelete()
		table.ForeignID("user_id").Nullable().Constrained().NullOnDelete()
		table.String("email").Length(191)
		table.String("request_type").Length(24)
		table.String("status").Length(24).Default("pending")
		table.String("artifact_path").Nullable()
		table.String("workflow_run_id").Nullable()
		table.Timestamp("completed_at").Nullable()
		table.Timestamps()

		table.Index("site_id", "status")
	})
}
