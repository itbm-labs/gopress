package workflows

import (
	"context"
	"encoding/json"
	"time"

	"go.laravel.com/model"
	"go.laravel.com/queue"
	"go.laravel.com/workflow"

	"github.com/itbm-labs/gopress/actions"
	"github.com/itbm-labs/gopress/jobs"
	"github.com/itbm-labs/gopress/models"
)

// PublishScheduledPost sleeps durably across server restarts until PublishAt,
// atomically publishes the post, flushes caches, and fans out plugin/webhook events.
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

	published, err := run.Step("publish-post", func(ctx context.Context) (bool, error) {
		post, err := model.Query[models.Post]().
			WhereEq("site_id", w.SiteID).
			Find(ctx, w.PostID)
		if err != nil {
			return false, err
		}
		// Skip if an editor reverted the post back to draft or trashed it while sleeping.
		if post.Status != models.PostStatusFuture {
			return false, nil
		}
		if err := actions.PublishPostByID(ctx, w.SiteID, w.PostID); err != nil {
			return false, err
		}
		return true, nil
	})
	if err != nil || !published {
		return err
	}

	return run.Do("dispatch-plugin-events", func(ctx context.Context) error {
		payload, _ := json.Marshal(map[string]any{
			"site_id": w.SiteID,
			"post_id": w.PostID,
			"source":  "scheduled_workflow",
		})
		_, err := queue.Dispatch(ctx, jobs.DispatchPluginEvent{
			SiteID:      w.SiteID,
			EventName:   "post.published",
			PayloadJSON: payload,
		})
		return err
	})
}
