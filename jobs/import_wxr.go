package jobs

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"

	"go.laravel.com/model"
	"go.laravel.com/storage"

	"github.com/itbm-labs/gopress/actions"
	"github.com/itbm-labs/gopress/internal/wxr"
	"github.com/itbm-labs/gopress/models"
)

// ImportWXR parses and imports a stored WordPress WXR XML export in the background.
type ImportWXR struct {
	SiteID      int64  `json:"site_id"`
	Disk        string `json:"disk"`
	StoragePath string `json:"storage_path"`
}

func (j ImportWXR) Handle(ctx context.Context) error {
	site, err := model.Find[models.Site](ctx, j.SiteID)
	if err != nil {
		return err
	}
	diskName := j.Disk
	if diskName == "" {
		diskName = "local"
	}
	raw, err := storage.Use(diskName).GetWithLimit(ctx, j.StoragePath, 128<<20)
	if err != nil {
		return fmt.Errorf("read wxr file %s: %w", j.StoragePath, err)
	}
	doc, err := wxr.Parse(bytes.NewReader(raw))
	if err != nil {
		return err
	}
	summary, err := actions.ImportWXRDocument(ctx, site, doc)
	if err != nil {
		return err
	}
	slog.InfoContext(ctx, "WXR import completed",
		"site_id", site.ID,
		"authors", summary.Authors,
		"terms", summary.Terms,
		"posts", summary.Posts,
		"comments", summary.Comments,
	)
	return nil
}
