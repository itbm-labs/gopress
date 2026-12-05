package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createCommentsTable(ctx context.Context) error {
	return schema.Create(ctx, "comments", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("site_id").Constrained().CascadeOnDelete()
		table.ForeignID("post_id").Constrained().CascadeOnDelete()
		table.ForeignID("parent_id").Nullable().References("comments").NullOnDelete()
		table.ForeignID("user_id").Nullable().Constrained().NullOnDelete()
		table.String("author_name").Length(191)
		table.String("author_email").Length(191)
		table.String("author_url").Length(255).Default("")
		table.String("author_ip").Length(64).Default("")
		table.String("user_agent").Length(255).Default("")
		table.Text("content")
		table.String("status").Length(32).Default("pending")
		table.JSONB("meta").Nullable()
		table.Timestamps()

		table.Index("site_id", "post_id", "status", "created_at")
		table.Index("site_id", "status")
	})
}
