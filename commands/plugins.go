package commands

import (
	"archive/zip"
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	laravel "go.laravel.com"
	"go.laravel.com/console"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"github.com/itbm-labs/gopress/internal/options"
	"github.com/itbm-labs/gopress/internal/plugins"
	"github.com/itbm-labs/gopress/models"
	"github.com/itbm-labs/gopress/services"
)

// PluginList lists discovered out-of-process gRPC plugins and their activation state.
type PluginList struct {
	siteID int64
}

func (*PluginList) Name() string { return "plugin:list" }
func (*PluginList) Description() string {
	return "List discovered GoPress gRPC plugins and their status"
}

func (cmd *PluginList) Flags(flags *flag.FlagSet) {
	flags.Int64Var(&cmd.siteID, "site", 0, "Site ID to inspect (defaults to primary site)")
}

func (cmd *PluginList) Run(ctx context.Context, c *console.Console) error {
	site, err := resolveSite(ctx, cmd.siteID)
	if err != nil {
		return err
	}
	svc := services.From(ctx)
	manifests, err := svc.Plugins.Discover()
	if err != nil {
		return err
	}

	records, _ := model.Query[models.PluginRecord]().WhereEq("site_id", site.ID).Get(ctx)
	activeMap := map[string]bool{}
	for _, rec := range records {
		activeMap[rec.PluginID] = rec.Active
	}

	if len(manifests) == 0 {
		c.Info("No plugins found in " + svc.Plugins.PluginsDir())
		return nil
	}

	rows := make([][]string, 0, len(manifests))
	for _, mf := range manifests {
		state := c.Paint(console.Muted, "inactive")
		if activeMap[mf.ID] {
			state = c.Paint(console.Success, "active")
		}
		rows = append(rows, []string{
			mf.ID,
			mf.Name,
			mf.Version,
			state,
			strings.Join(mf.Permissions, ", "),
		})
	}
	c.Table([]string{"ID", "Name", "Version", "Status", "Permissions"}, rows)
	return nil
}

// PluginInstall installs a plugin from a .zip bundle or local directory into the plugins directory.
type PluginInstall struct {
	force bool
}

func (*PluginInstall) Name() string { return "plugin:install" }
func (*PluginInstall) Description() string {
	return "Install a GoPress plugin from a .zip archive or directory"
}

func (cmd *PluginInstall) Flags(flags *flag.FlagSet) {
	flags.BoolVar(&cmd.force, "force", false, "Overwrite an existing installed plugin directory")
}

func (*PluginInstall) Arguments() []laravel.Argument {
	return []laravel.Argument{
		{Name: "source", Description: "Path to a plugin .zip archive or directory containing manifest.json", Required: true},
	}
}

func (cmd *PluginInstall) Run(ctx context.Context, c *console.Console) error {
	src := c.Args[0]
	pluginsDir := services.From(ctx).Plugins.PluginsDir()
	if err := os.MkdirAll(pluginsDir, 0o755); err != nil {
		return err
	}

	info, err := os.Stat(src)
	if err != nil {
		return fmt.Errorf("stat source %s: %w", src, err)
	}

	tmpDir, err := os.MkdirTemp("", "gopress-plugin-install-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmpDir)

	var stagedDir string
	if info.IsDir() {
		stagedDir = src
	} else if strings.HasSuffix(strings.ToLower(src), ".zip") {
		if err := extractZipSafe(src, tmpDir); err != nil {
			return fmt.Errorf("extract zip: %w", err)
		}
		stagedDir, err = locateManifestDir(tmpDir)
		if err != nil {
			return err
		}
	} else {
		return fmt.Errorf("unsupported plugin source %q: provide a directory or .zip archive", src)
	}

	mf, err := plugins.ParseManifest(stagedDir)
	if err != nil {
		return fmt.Errorf("invalid plugin manifest: %w", err)
	}

	destDir := filepath.Join(pluginsDir, mf.ID)
	if _, err := os.Stat(destDir); err == nil {
		if !cmd.force {
			return fmt.Errorf("plugin %q already exists at %s (pass --force to overwrite)", mf.ID, destDir)
		}
		if err := os.RemoveAll(destDir); err != nil {
			return err
		}
	}

	if err := copyDir(stagedDir, destDir); err != nil {
		return fmt.Errorf("install plugin files: %w", err)
	}

	c.Successf("Installed plugin %s (%s v%s) into %s.", mf.ID, mf.Name, mf.Version, destDir)
	return nil
}

// PluginActivate activates a plugin for a site and records its state in the database.
type PluginActivate struct {
	siteID int64
}

func (*PluginActivate) Name() string        { return "plugin:activate" }
func (*PluginActivate) Description() string { return "Activate a GoPress plugin for a site" }

func (cmd *PluginActivate) Flags(flags *flag.FlagSet) {
	flags.Int64Var(&cmd.siteID, "site", 0, "Site ID (defaults to primary site)")
}

func (*PluginActivate) Arguments() []laravel.Argument {
	return []laravel.Argument{
		{Name: "plugin-id", Description: "The plugin identifier from manifest.json", Required: true},
	}
}

func (cmd *PluginActivate) Run(ctx context.Context, c *console.Console) error {
	site, err := resolveSite(ctx, cmd.siteID)
	if err != nil {
		return err
	}
	pluginID := c.Args[0]
	mf, err := services.From(ctx).Plugins.FindManifest(pluginID)
	if err != nil {
		return err
	}

	now := date.Now(ctx)
	rec, err := model.Query[models.PluginRecord]().
		WhereEq("site_id", site.ID).
		WhereEq("plugin_id", pluginID).
		First(ctx)
	if err != nil {
		rec = models.PluginRecord{
			SiteID:      site.ID,
			PluginID:    mf.ID,
			Name:        mf.Name,
			Version:     mf.Version,
			Active:      true,
			Settings:    db.JSON[map[string]any]{V: map[string]any{}},
			ActivatedAt: &now,
		}
		if err := model.Create(ctx, &rec); err != nil {
			return err
		}
	} else {
		rec.Name = mf.Name
		rec.Version = mf.Version
		rec.Active = true
		rec.ActivatedAt = &now
		if err := model.Save(ctx, &rec); err != nil {
			return err
		}
	}

	_ = options.PurgePageCache(ctx, site.ID)
	c.Successf("Activated plugin %s (%s v%s) on site %d (%s).", mf.ID, mf.Name, mf.Version, site.ID, site.Name)
	return nil
}

// PluginDeactivate deactivates a plugin for a site.
type PluginDeactivate struct {
	siteID int64
}

func (*PluginDeactivate) Name() string        { return "plugin:deactivate" }
func (*PluginDeactivate) Description() string { return "Deactivate a GoPress plugin for a site" }

func (cmd *PluginDeactivate) Flags(flags *flag.FlagSet) {
	flags.Int64Var(&cmd.siteID, "site", 0, "Site ID (defaults to primary site)")
}

func (*PluginDeactivate) Arguments() []laravel.Argument {
	return []laravel.Argument{
		{Name: "plugin-id", Description: "The plugin identifier to deactivate", Required: true},
	}
}

func (cmd *PluginDeactivate) Run(ctx context.Context, c *console.Console) error {
	site, err := resolveSite(ctx, cmd.siteID)
	if err != nil {
		return err
	}
	pluginID := c.Args[0]
	services.From(ctx).Plugins.Deactivate(pluginID)

	_, err = model.Query[models.PluginRecord]().
		WhereEq("site_id", site.ID).
		WhereEq("plugin_id", pluginID).
		Update(ctx, db.Values{"active": false})
	if err != nil {
		return err
	}

	_ = options.PurgePageCache(ctx, site.ID)
	c.Successf("Deactivated plugin %s on site %d (%s).", pluginID, site.ID, site.Name)
	return nil
}

func extractZipSafe(zipPath, destDir string) error {
	r, err := zip.OpenReader(zipPath)
	if err != nil {
		return err
	}
	defer r.Close()

	cleanDest := filepath.Clean(destDir) + string(filepath.Separator)
	for _, f := range r.File {
		target := filepath.Join(destDir, f.Name)
		if !strings.HasPrefix(filepath.Clean(target)+string(filepath.Separator), cleanDest) && filepath.Clean(target) != filepath.Clean(destDir) {
			return fmt.Errorf("illegal path in zip archive: %s", f.Name)
		}
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		mode := f.Mode()
		if mode == 0 {
			mode = 0o644
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
		if err != nil {
			rc.Close()
			return err
		}
		_, copyErr := io.Copy(out, io.LimitReader(rc, 256<<20))
		rc.Close()
		out.Close()
		if copyErr != nil {
			return copyErr
		}
	}
	return nil
}

func locateManifestDir(root string) (string, error) {
	if _, err := os.Stat(filepath.Join(root, "manifest.json")); err == nil {
		return root, nil
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return "", err
	}
	for _, e := range entries {
		if e.IsDir() {
			cand := filepath.Join(root, e.Name())
			if _, err := os.Stat(filepath.Join(cand, "manifest.json")); err == nil {
				return cand, nil
			}
		}
	}
	return "", fmt.Errorf("manifest.json not found in archive")
}

func copyDir(src, dst string) error {
	return filepath.WalkDir(src, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		in, err := os.Open(path)
		if err != nil {
			return err
		}
		defer in.Close()
		out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, info.Mode())
		if err != nil {
			return err
		}
		defer out.Close()
		_, err = io.Copy(out, in)
		return err
	})
}
