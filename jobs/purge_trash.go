package jobs

import (
	"context"
	"log/slog"

	"go.laravel.com/date"
	"go.laravel.com/model"

	"github.com/itbm-labs/gopress/actions"
	"github.com/itbm-labs/gopress/models"
)

// PurgeTrashedPosts permanently deletes posts that have been in the trash longer than RetentionDays.
type PurgeTrashedPosts struct {
	RetentionDays int `json:"retention_days"`
}

func (j PurgeTrashedPosts) Handle(ctx context.Context) error {
	days := j.RetentionDays
	if days <= 0 {
		days = 30
	}
	cutoff := date.Now(ctx).AddDate(0, 0, -days)
	expired := model.Query[models.Post]().
		WhereEq("status", models.PostStatusTrash).
		WhereNotNull("trashed_at").
		WhereLt("trashed_at", cutoff)
	deleted := 0
	for post, err := range expired.LazyByID(ctx, 100) {
		if err != nil {
			return err
		}
		if _, err := actions.TrashPost(ctx, &post); err != nil {
			return err
		}
		deleted++
	}
	if deleted > 0 {
		slog.InfoContext(ctx, "Purged expired trashed posts", "count", deleted)
	}
	return nil
}
