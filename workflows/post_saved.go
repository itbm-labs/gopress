package workflows

import (
	"context"
	"log/slog"

	"go.laravel.com/event"
	"go.laravel.com/workflow"

	"github.com/itbm-labs/gopress/events"
	"github.com/itbm-labs/gopress/models"
)

// PostSaved starts the work that follows from a saved post's new status: it announces
// a publication, schedules a future one, or asks for an editorial review. before is
// the post as it was, or a zero Post for a new one.
func PostSaved(ctx context.Context, before, after models.Post) {
	rescheduled := after.Status == models.PostStatusFuture && after.PublishedAt != nil &&
		(before.PublishedAt == nil || !before.PublishedAt.Equal(*after.PublishedAt))
	if before.Status == after.Status && !rescheduled {
		return
	}

	var err error
	switch after.Status {
	case models.PostStatusPublish:
		err = event.Dispatch(ctx, events.PostPublished{
			SiteID:   after.SiteID,
			PostID:   after.ID,
			PostType: after.PostType,
			Slug:     after.Slug,
			Title:    after.Title,
		})
	case models.PostStatusFuture:
		if after.PublishedAt != nil {
			_, err = workflow.Start(ctx, PublishScheduledPost{
				SiteID:    after.SiteID,
				PostID:    after.ID,
				PublishAt: *after.PublishedAt,
			})
		}
	case models.PostStatusPending:
		_, err = workflow.Start(ctx, EditorialApproval{SiteID: after.SiteID, PostID: after.ID})
	}
	if err != nil {
		// The post is already saved, so report the failure without failing the request.
		slog.ErrorContext(ctx, "post follow-up failed", "post_id", after.ID, "status", after.Status, "err", err)
	}
}
