package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createTaxonomiesTable(ctx context.Context) error {
	return schema.Create(ctx, "taxonomies", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("site_id").Constrained().CascadeOnDelete()
		table.String("slug").Length(100)
		table.String("label").Length(120)
		table.Boolean("hierarchical").Default(false)
		table.Boolean("public").Default(true)
		table.JSONB("post_types").Nullable()
		table.String("rewrite_slug").Length(120).Default("")
		table.Timestamps()

		table.Unique("site_id", "slug")
	})
}

func createTermsTable(ctx context.Context) error {
	return schema.Create(ctx, "terms", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("site_id").Constrained().CascadeOnDelete()
		table.ForeignID("taxonomy_id").Constrained().CascadeOnDelete()
		table.ForeignID("parent_id").Nullable().References("terms").NullOnDelete()
		table.String("name").Length(191)
		table.String("slug").Length(191)
		table.Text("description")
		table.JSONB("meta").Nullable()
		table.BigInteger("count").Default(0)
		table.Timestamps()

		table.Unique("site_id", "taxonomy_id", "slug")
		table.Index("site_id", "taxonomy_id")
	})
}

func createTermRelationshipsTable(ctx context.Context) error {
	return schema.Create(ctx, "term_relationships", func(table *schema.Blueprint) {
		table.ForeignID("post_id").Constrained().CascadeOnDelete()
		table.ForeignID("term_id").Constrained().CascadeOnDelete()
		table.Integer("term_order").Default(0)

		table.Unique("post_id", "term_id")
		table.Index("term_id")
	})
}
