package actions

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"

	"go.laravel.com/db"
	"go.laravel.com/event"
	"go.laravel.com/model"
	"go.laravel.com/str"

	"github.com/itbm-labs/gopress/events"
	pb "github.com/itbm-labs/gopress/gen/plugin/v1"
	"github.com/itbm-labs/gopress/internal/blocks"
	"github.com/itbm-labs/gopress/internal/options"
	"github.com/itbm-labs/gopress/models"
	"github.com/itbm-labs/gopress/services"
)

// CommentInput holds a comment as its author submitted it.
type CommentInput struct {
	ParentID    *int64
	AuthorName  string
	AuthorEmail string
	AuthorURL   string
	AuthorIP    string
	UserAgent   string
	Content     string
	// Path is the URL path of the request, which spam filters receive as context.
	Path string
}

// FindCommentablePost returns a published post on site that accepts comments.
func FindCommentablePost(ctx context.Context, site models.Site, postID int64) (models.Post, error) {
	if !site.CommentsEnabled {
		return models.Post{}, forbidden()
	}
	post, err := model.Query[models.Post]().
		WhereEq("site_id", site.ID).
		WhereEq("status", models.PostStatusPublish).
		Find(ctx, postID)
	if err != nil {
		return models.Post{}, err
	}
	if post.CommentStatus != "open" {
		return models.Post{}, forbidden()
	}
	return post, nil
}

// SubmitComment runs the site's moderation rules and spam filters on a comment, stores
// it, and announces it. user is nil for visitors who are not signed in.
func SubmitComment(ctx context.Context, site models.Site, post models.Post, user *models.User, in CommentInput) (models.Comment, error) {
	if in.ParentID != nil {
		exists, err := model.Query[models.Comment]().
			WhereEq("post_id", post.ID).
			WhereEq("status", models.CommentStatusApproved).
			WhereEq("id", *in.ParentID).
			Exists(ctx)
		if err != nil {
			return models.Comment{}, err
		}
		if !exists {
			return models.Comment{}, invalid("parent_id", "The comment you are replying to is not available.")
		}
	}

	content := strings.TrimSpace(blocks.SanitizeCommentHTML(in.Content))
	if content == "" {
		return models.Comment{}, invalid("content", "The comment has no text.")
	}

	comment := models.Comment{
		SiteID:      site.ID,
		PostID:      post.ID,
		ParentID:    in.ParentID,
		AuthorName:  in.AuthorName,
		AuthorEmail: in.AuthorEmail,
		AuthorURL:   in.AuthorURL,
		AuthorIP:    in.AuthorIP,
		UserAgent:   str.LimitWith(in.UserAgent, 250, ""),
		Content:     content,
		Status:      models.CommentStatusApproved,
		Meta:        db.JSON[map[string]any]{V: map[string]any{}},
	}
	if user != nil {
		comment.UserID = &user.ID
	}
	if site.CommentModeration && !user.Can(models.CapModerateComments) {
		comment.Status = models.CommentStatusPending
	}
	if isSpam(ctx, site, comment.Status, in) {
		comment.Status = models.CommentStatusSpam
	}

	if err := model.Create(ctx, &comment); err != nil {
		return models.Comment{}, err
	}
	_ = RefreshPostCommentCount(ctx, post.ID)
	_ = event.Dispatch(ctx, events.CommentPosted{
		SiteID:      site.ID,
		PostID:      post.ID,
		CommentID:   comment.ID,
		AuthorName:  comment.AuthorName,
		AuthorEmail: comment.AuthorEmail,
		Status:      string(comment.Status),
	})
	return comment, nil
}

// SaveComment writes a moderated comment and refreshes what visitors see.
func SaveComment(ctx context.Context, comment *models.Comment) error {
	if err := model.Save(ctx, comment); err != nil {
		return err
	}
	refreshComments(ctx, comment)
	return nil
}

// DeleteComment deletes a comment and refreshes what visitors see.
func DeleteComment(ctx context.Context, comment *models.Comment) error {
	if err := model.Delete(ctx, comment); err != nil {
		return err
	}
	refreshComments(ctx, comment)
	return nil
}

func refreshComments(ctx context.Context, comment *models.Comment) {
	_ = RefreshPostCommentCount(ctx, comment.PostID)
	_ = options.PurgePageCache(ctx, comment.SiteID)
}

// isSpam asks the comment.spam_check plugin filters for a verdict.
func isSpam(ctx context.Context, site models.Site, status models.CommentStatus, in CommentInput) bool {
	payload, _ := json.Marshal(map[string]any{
		"author_name":  in.AuthorName,
		"author_email": in.AuthorEmail,
		"content":      in.Content,
		"ip":           in.AuthorIP,
		"status":       status,
	})
	reply := services.From(ctx).Dispatcher.ApplyFilterChain(ctx, &pb.RequestContext{
		SiteId:      strconv.FormatInt(site.ID, 10),
		Locale:      site.Locale,
		CurrentPath: in.Path,
	}, "comment.spam_check", payload)
	var verdict struct {
		Status models.CommentStatus `json:"status"`
		Spam   bool                 `json:"spam"`
	}
	err := json.Unmarshal(reply, &verdict)
	return err == nil && (verdict.Spam || verdict.Status == models.CommentStatusSpam)
}
