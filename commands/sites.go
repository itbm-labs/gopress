package commands

import (
	"context"
	"flag"
	"fmt"
	"strconv"
	"strings"

	laravel "go.laravel.com"
	"go.laravel.com/console"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"github.com/itbm-labs/gopress/internal/permalinks"
	"github.com/itbm-labs/gopress/models"
)

// SiteList prints all configured multisite tenants.
type SiteList struct{}

func (*SiteList) Name() string        { return "site:list" }
func (*SiteList) Description() string { return "List all GoPress multisite tenants" }

func (*SiteList) Run(ctx context.Context, c *console.Console) error {
	sites, err := model.Query[models.Site]().OrderBy("id").Get(ctx)
	if err != nil {
		return err
	}
	if len(sites) == 0 {
		c.Info("No sites found. Run `db:seed` or `site:create`.")
		return nil
	}

	rows := make([][]string, 0, len(sites))
	for _, s := range sites {
		primary := ""
		if s.IsPrimary {
			primary = c.Paint(console.Success, "primary")
		} else if s.IsArchived {
			primary = c.Paint(console.Warning, "archived")
		} else {
			primary = c.Paint(console.Info, "active")
		}
		rows = append(rows, []string{
			strconv.FormatInt(s.ID, 10),
			s.Domain,
			s.Path,
			s.Name,
			s.ActiveTheme,
			primary,
		})
	}
	c.Table([]string{"ID", "Domain", "Path", "Name", "Theme", "Status"}, rows)
	return nil
}

// SiteCreate provisions a new multisite tenant with default taxonomies.
type SiteCreate struct {
	path    string
	theme   string
	tagline string
	primary bool
}

func (*SiteCreate) Name() string        { return "site:create" }
func (*SiteCreate) Description() string { return "Provision a new GoPress multisite tenant" }

func (cmd *SiteCreate) Flags(flags *flag.FlagSet) {
	flags.StringVar(&cmd.path, "path", "/", "Subdirectory mount path (e.g. / or /blog)")
	flags.StringVar(&cmd.theme, "theme", "starter-folio", "Active theme slug")
	flags.StringVar(&cmd.tagline, "tagline", "Just another GoPress site", "Site tagline")
	flags.BoolVar(&cmd.primary, "primary", false, "Mark as the primary site")
}

func (*SiteCreate) Arguments() []laravel.Argument {
	return []laravel.Argument{
		{Name: "domain", Description: "Hostname for the tenant (e.g. docs.example.com)", Required: true},
		{Name: "name", Description: "Display name for the site", Required: true},
	}
}

func (cmd *SiteCreate) Run(ctx context.Context, c *console.Console) error {
	domain := strings.ToLower(strings.TrimSpace(c.Args[0]))
	name := strings.TrimSpace(c.Args[1])
	path := cmd.path
	if path == "" {
		path = "/"
	}
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}

	site := models.Site{
		Domain:             domain,
		Path:               path,
		Name:               name,
		Tagline:            cmd.tagline,
		ActiveTheme:        cmd.theme,
		PermalinkStructure: permalinks.StructurePostName,
		PostsPerPage:       10,
		Timezone:           "UTC",
		Locale:             "en_US",
		CommentsEnabled:    true,
		IsPrimary:          cmd.primary,
		StorageQuotaMB:     2048,
		Settings:           db.JSON[models.SiteSettings]{V: models.SiteSettings{HomepageMode: "posts"}},
	}
	if err := model.Create(ctx, &site); err != nil {
		return err
	}

	// Provision default category & tag taxonomies for the new tenant.
	cat := models.Taxonomy{
		SiteID:       site.ID,
		Slug:         "category",
		Label:        "Categories",
		Hierarchical: true,
		Public:       true,
		PostTypes:    db.JSON[[]string]{V: []string{"post"}},
		RewriteSlug:  "category",
	}
	_ = model.Create(ctx, &cat)
	tag := models.Taxonomy{
		SiteID:       site.ID,
		Slug:         "post_tag",
		Label:        "Tags",
		Hierarchical: false,
		Public:       true,
		PostTypes:    db.JSON[[]string]{V: []string{"post"}},
		RewriteSlug:  "tag",
	}
	_ = model.Create(ctx, &tag)

	c.Successf("Provisioned site #%d %s (%s%s) with theme %s.", site.ID, site.Name, site.Domain, site.Path, site.ActiveTheme)
	return nil
}

func resolveSite(ctx context.Context, siteID int64) (models.Site, error) {
	if siteID > 0 {
		return model.Find[models.Site](ctx, siteID)
	}
	site, err := model.Query[models.Site]().OrderByDesc("is_primary").OrderBy("id").First(ctx)
	if err != nil {
		return models.Site{}, fmt.Errorf("resolve default site: %w", err)
	}
	return site, nil
}
