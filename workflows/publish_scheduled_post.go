package workflows

import (
	"context"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/model"
	"go.laravel.com/workflow"

	"github.com/itbm-labs/gopress/actions"
	"github.com/itbm-labs/gopress/models"
)

// PublishScheduledPost sleeps durably across server restarts until PublishAt,
// then publishes the post. The PostPublished event informs plugins and webhooks.
type PublishScheduledPost struct {
	SiteID    int64     `json:"site_id"`
	PostID    int64     `json:"post_id"`
	PublishAt time.Time `json:"publish_at"`
}

func (PublishScheduledPost) WorkflowName() string {
	return "gopress.publish_scheduled_post"
}

func (w PublishScheduledPost) Handle(run *workflow.Run) error {
	if err := run.SleepUntil(w.PublishAt, workflow.Named("wait-for-publish-time")); err != nil {
		return err
	}

	return run.Do("publish-post", func(ctx context.Context) error {
		post, err := model.Query[models.Post]().
			WhereEq("site_id", w.SiteID).
			Find(ctx, w.PostID)
		if err != nil {
			return err
		}
		// Skip a post that is no longer scheduled. Skip a post that was moved to a later
		// date too, because that change started its own workflow.
		if post.Status != models.PostStatusFuture || post.PublishedAt == nil || post.PublishedAt.After(date.Now(ctx)) {
			return nil
		}
		return actions.PublishPostByID(ctx, w.SiteID, w.PostID)
	})
}
