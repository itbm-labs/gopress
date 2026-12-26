package commands

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/console"
	"go.laravel.com/date"
	"go.laravel.com/queue"
	"go.laravel.com/storage"

	"github.com/itbm-labs/gopress/actions"
	"github.com/itbm-labs/gopress/internal/wxr"
	"github.com/itbm-labs/gopress/jobs"
)

// ImportWXR imports a WordPress WXR 1.2 XML export file into a GoPress site.
type ImportWXR struct {
	siteID int64
	sync   bool
}

func (*ImportWXR) Name() string        { return "import:wxr" }
func (*ImportWXR) Description() string { return "Import a WordPress WXR 1.2 XML export into a site" }

func (cmd *ImportWXR) Flags(flags *flag.FlagSet) {
	flags.Int64Var(&cmd.siteID, "site", 0, "Target site ID (defaults to primary site)")
	flags.BoolVar(&cmd.sync, "sync", true, "Run import synchronously (pass --sync=false to enqueue a background job)")
}

func (*ImportWXR) Arguments() []laravel.Argument {
	return []laravel.Argument{
		{Name: "file", Description: "Path to the WordPress WXR 1.2 XML file", Required: true},
	}
}

func (cmd *ImportWXR) Run(ctx context.Context, c *console.Console) error {
	site, err := resolveSite(ctx, cmd.siteID)
	if err != nil {
		return err
	}
	filePath := c.Args[0]

	if !cmd.sync {
		raw, err := os.ReadFile(filePath)
		if err != nil {
			return err
		}
		key := fmt.Sprintf("imports/site-%d/%d-%s", site.ID, date.Now(ctx).Unix(), filepath.Base(filePath))
		if err := storage.Use("local").Put(ctx, key, raw); err != nil {
			return err
		}
		if _, err := queue.Dispatch(ctx, jobs.ImportWXR{
			SiteID:      site.ID,
			Disk:        "local",
			StoragePath: key,
		}); err != nil {
			return err
		}
		c.Successf("Queued WXR import job for %s on site %d (%s).", filePath, site.ID, site.Name)
		return nil
	}

	f, err := os.Open(filePath)
	if err != nil {
		return err
	}
	defer f.Close()

	c.Step("Parsing WordPress WXR 1.2 XML...")
	doc, err := wxr.Parse(f)
	if err != nil {
		return fmt.Errorf("parse wxr: %w", err)
	}

	summary, err := actions.ImportWXRDocument(ctx, site, doc)
	if err != nil {
		return err
	}

	c.Successf("Imported WXR into site %d (%s): %d authors, %d terms, %d posts, %d comments, %d media files.",
		site.ID, site.Name, summary.Authors, summary.Terms, summary.Posts, summary.Comments, summary.Media)
	if summary.MediaFailed > 0 {
		c.Warnf("%d media files could not be imported. The log shows the reason for each one.", summary.MediaFailed)
	}
	return nil
}

// ExportWXR exports a GoPress site to a WordPress-compatible WXR 1.2 XML file.
type ExportWXR struct {
	siteID int64
}

func (*ExportWXR) Name() string { return "export:wxr" }
func (*ExportWXR) Description() string {
	return "Export a GoPress site to a WordPress WXR 1.2 XML file"
}

func (cmd *ExportWXR) Flags(flags *flag.FlagSet) {
	flags.Int64Var(&cmd.siteID, "site", 0, "Source site ID (defaults to primary site)")
}

func (*ExportWXR) Arguments() []laravel.Argument {
	return []laravel.Argument{
		{Name: "output", Description: "Destination XML file path (or '-' for stdout)", Required: true},
	}
}

func (cmd *ExportWXR) Run(ctx context.Context, c *console.Console) error {
	site, err := resolveSite(ctx, cmd.siteID)
	if err != nil {
		return err
	}
	outPath := c.Args[0]
	baseURL := config.From(ctx).App.URL
	if baseURL == "" {
		baseURL = "http://" + site.Domain
	}

	doc, err := actions.ExportWXRDocument(ctx, site, baseURL)
	if err != nil {
		return err
	}

	if outPath == "-" {
		return wxr.Export(os.Stdout, doc)
	}

	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		return err
	}
	f, err := os.Create(outPath)
	if err != nil {
		return err
	}
	if err := errors.Join(wxr.Export(f, doc), f.Close()); err != nil {
		return err
	}

	c.Successf("Exported site %d (%s) to %s (%d items).", site.ID, site.Name, outPath, len(doc.Items))
	return nil
}
