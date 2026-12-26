package jobs

import (
	"context"
	"errors"

	"go.laravel.com/date"
	"go.laravel.com/model"

	"github.com/itbm-labs/gopress/actions"
	"github.com/itbm-labs/gopress/models"
)

// PublishDuePosts publishes scheduled posts whose date has passed. A post that a person
// schedules has a workflow for this. Imports and plugins create scheduled posts without
// one, and a workflow can fail.
type PublishDuePosts struct{}

func (PublishDuePosts) Handle(ctx context.Context) error {
	due, err := model.Query[models.Post]().
		WhereEq("status", models.PostStatusFuture).
		Where("published_at", "<=", date.Now(ctx)).
		OrderBy("id").
		Limit(200).
		Get(ctx)
	if err != nil {
		return err
	}
	var errs []error
	for _, post := range due {
		errs = append(errs, actions.PublishPostByID(ctx, post.SiteID, post.ID))
	}
	return errors.Join(errs...)
}
