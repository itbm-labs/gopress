package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createOptionsTable(ctx context.Context) error {
	return schema.Create(ctx, "options", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("site_id").Constrained().CascadeOnDelete()
		table.String("key").Length(191)
		table.JSONB("value").Nullable()
		table.Boolean("autoload").Default(true)
		table.Timestamps()

		table.Unique("site_id", "key")
		table.Index("site_id", "autoload")
	})
}

func createMenusTable(ctx context.Context) error {
	return schema.Create(ctx, "menus", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("site_id").Constrained().CascadeOnDelete()
		table.String("name").Length(120)
		table.String("slug").Length(120)
		table.String("location").Length(80).Default("")
		table.JSONB("items").Nullable()
		table.Timestamps()

		table.Unique("site_id", "slug")
		table.Index("site_id", "location")
	})
}

func createPluginsTable(ctx context.Context) error {
	return schema.Create(ctx, "plugins", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("site_id").Constrained().CascadeOnDelete()
		table.String("plugin_id").Length(120)
		table.String("name").Length(191)
		table.String("version").Length(40)
		table.Boolean("active").Default(false)
		table.Boolean("network_active").Default(false)
		table.JSONB("manifest").Nullable()
		table.JSONB("settings").Nullable()
		table.Timestamp("activated_at").Nullable()
		table.Timestamps()

		table.Unique("site_id", "plugin_id")
		table.Index("site_id", "active")
	})
}
