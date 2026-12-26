package listeners

import (
	"context"
	"encoding/json"
	"log/slog"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/mail"
	"go.laravel.com/model"
	"go.laravel.com/queue"
	"go.laravel.com/str"

	"github.com/itbm-labs/gopress/events"
	"github.com/itbm-labs/gopress/internal/options"
	"github.com/itbm-labs/gopress/jobs"
	"github.com/itbm-labs/gopress/mails"
	"github.com/itbm-labs/gopress/models"
)

var All = []laravel.Listener{
	laravel.Listen(OnPostPublished),
	laravel.Listen(OnCommentPosted),
	laravel.Listen(OnUserRegistered),
	laravel.Listen(OnAttachmentStored),
}

func OnPostPublished(ctx context.Context, e events.PostPublished) error {
	_ = options.PurgePageCache(ctx, e.SiteID)

	payload, _ := json.Marshal(e)
	_, err := queue.Dispatch(ctx, jobs.DispatchPluginEvent{
		SiteID:      e.SiteID,
		EventName:   "post.published",
		PayloadJSON: payload,
	})
	return err
}

func OnCommentPosted(ctx context.Context, e events.CommentPosted) error {
	_ = options.PurgePageCache(ctx, e.SiteID)

	post, err := model.Query[models.Post]().With("author", "site").Find(ctx, e.PostID)
	isSpam := e.Status == string(models.CommentStatusSpam)
	if err == nil && !isSpam && post.Author != nil && post.Author.Email != "" {
		siteName := "GoPress"
		if post.Site != nil && post.Site.Name != "" {
			siteName = post.Site.Name
		}
		comment, _ := model.Find[models.Comment](ctx, e.CommentID)
		moderateURL := config.From(ctx).App.URL + "/admin/comments"
		if sendErr := mail.To(mail.Addr(post.Author.Email)).Send(ctx, mails.CommentNotification{
			SiteName:    siteName,
			PostTitle:   post.Title,
			AuthorName:  e.AuthorName,
			AuthorEmail: e.AuthorEmail,
			Status:      e.Status,
			Excerpt:     str.Limit(comment.Content, 240),
			ModerateURL: moderateURL,
		}); sendErr != nil {
			slog.WarnContext(ctx, "failed to send comment notification email", "err", sendErr)
		}
	}

	payload, _ := json.Marshal(e)
	_, err = queue.Dispatch(ctx, jobs.DispatchPluginEvent{
		SiteID:      e.SiteID,
		EventName:   "comment.created",
		PayloadJSON: payload,
	})
	return err
}

func OnUserRegistered(ctx context.Context, e events.UserRegistered) error {
	payload, _ := json.Marshal(e)
	_, err := queue.Dispatch(ctx, jobs.DispatchPluginEvent{
		SiteID:      e.SiteID,
		EventName:   "user.registered",
		PayloadJSON: payload,
	})
	return err
}

// OnAttachmentStored queues the work that makes the resized copies of an image.
func OnAttachmentStored(ctx context.Context, e events.AttachmentStored) error {
	att, err := model.Find[models.Post](ctx, e.AttachmentID)
	if err != nil {
		return err
	}
	_, err = queue.Dispatch(ctx, jobs.ProcessMediaAttachment{Attachment: att})
	return err
}
