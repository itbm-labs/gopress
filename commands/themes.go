package commands

import (
	"context"
	"flag"
	"fmt"

	laravel "go.laravel.com"
	"go.laravel.com/console"
	"go.laravel.com/model"

	"github.com/itbm-labs/gopress/internal/options"
	"github.com/itbm-labs/gopress/services"
)

// ThemeList lists installed themes and indicates which one is active for the site.
type ThemeList struct {
	siteID int64
}

func (*ThemeList) Name() string { return "theme:list" }
func (*ThemeList) Description() string {
	return "List installed GoPress themes and highlight the active theme"
}

func (cmd *ThemeList) Flags(flags *flag.FlagSet) {
	flags.Int64Var(&cmd.siteID, "site", 0, "Site ID to inspect (defaults to primary site)")
}

func (cmd *ThemeList) Run(ctx context.Context, c *console.Console) error {
	site, err := resolveSite(ctx, cmd.siteID)
	if err != nil {
		return err
	}
	list, err := services.From(ctx).Themes.ListThemes()
	if err != nil {
		return err
	}
	if len(list) == 0 {
		c.Info("No filesystem themes installed; core embedded fallback templates are active.")
		return nil
	}

	rows := make([][]string, 0, len(list))
	for _, t := range list {
		status := c.Paint(console.Muted, "inactive")
		if t.Slug == site.ActiveTheme {
			status = c.Paint(console.Success, "active")
		}
		parent := "-"
		if t.Parent != "" {
			parent = t.Parent
		}
		rows = append(rows, []string{t.Slug, t.Name, t.Version, parent, status})
	}
	c.Table([]string{"Slug", "Name", "Version", "Parent", "Status"}, rows)
	return nil
}

// ThemeActivate switches the active theme for a site and invalidates caches.
type ThemeActivate struct {
	siteID int64
}

func (*ThemeActivate) Name() string        { return "theme:activate" }
func (*ThemeActivate) Description() string { return "Activate an installed theme for a site" }

func (cmd *ThemeActivate) Flags(flags *flag.FlagSet) {
	flags.Int64Var(&cmd.siteID, "site", 0, "Site ID (defaults to primary site)")
}

func (*ThemeActivate) Arguments() []laravel.Argument {
	return []laravel.Argument{
		{Name: "slug", Description: "Theme directory slug (e.g. starter-folio or starter-folio-dark)", Required: true},
	}
}

func (cmd *ThemeActivate) Run(ctx context.Context, c *console.Console) error {
	site, err := resolveSite(ctx, cmd.siteID)
	if err != nil {
		return err
	}
	slug := c.Args[0]
	svc := services.From(ctx)
	theme, err := svc.Themes.LoadTheme(slug)
	if err != nil {
		return fmt.Errorf("theme %q not found: %w", slug, err)
	}

	site.ActiveTheme = theme.Slug
	if err := model.Save(ctx, &site); err != nil {
		return err
	}
	svc.Themes.ClearCache()
	_ = options.PurgePageCache(ctx, site.ID)

	c.Successf("Activated theme %s (%s v%s) on site %d (%s).", theme.Slug, theme.Name, theme.Version, site.ID, site.Name)
	return nil
}
