package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createPostsTable(ctx context.Context) error {
	return schema.Create(ctx, "posts", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("site_id").Constrained().CascadeOnDelete()
		table.ForeignID("author_id").References("users").CascadeOnDelete()
		table.ForeignID("parent_id").Nullable().References("posts").NullOnDelete()
		table.ForeignID("featured_media_id").Nullable().References("posts").NullOnDelete()
		table.String("post_type").Length(64).Default("post")
		table.String("status").Length(32).Default("draft")
		table.String("slug").Length(191)
		table.String("title")
		table.Text("excerpt")
		table.JSONB("content_blocks").Nullable()
		table.LongText("content_html")
		table.JSONB("meta").Nullable()
		table.JSONB("seo").Nullable()
		table.String("template").Length(120).Default("")
		table.String("mime_type").Length(120).Default("")
		table.Integer("menu_order").Default(0)
		table.String("comment_status").Length(16).Default("open")
		table.BigInteger("comment_count").Default(0)
		table.ForeignID("locked_by").Nullable().References("users").NullOnDelete()
		table.Timestamp("locked_at").Nullable()
		table.Timestamp("published_at").Nullable()
		table.Timestamp("trashed_at").Nullable()
		table.Timestamps()

		table.Unique("site_id", "post_type", "slug")
		table.Index("site_id", "post_type", "status", "published_at")
		table.Index("site_id", "author_id")
		table.Index("site_id", "parent_id")
	})
}

func createPostRevisionsTable(ctx context.Context) error {
	return schema.Create(ctx, "post_revisions", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("site_id").Constrained().CascadeOnDelete()
		table.ForeignID("post_id").Constrained().CascadeOnDelete()
		table.ForeignID("author_id").References("users").CascadeOnDelete()
		table.String("title")
		table.Text("excerpt")
		table.JSONB("content_blocks").Nullable()
		table.JSONB("meta").Nullable()
		table.Boolean("is_autosave").Default(false)
		table.Integer("revision_number").Default(1)
		table.Timestamps()

		table.Index("post_id", "created_at")
		table.Index("post_id", "author_id", "is_autosave")
	})
}
