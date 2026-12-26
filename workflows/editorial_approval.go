package workflows

import (
	"context"
	"fmt"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/workflow"

	"github.com/itbm-labs/gopress/actions"
	"github.com/itbm-labs/gopress/models"
)

type ApprovalDecision struct {
	Approved   bool   `json:"approved"`
	ReviewerID int64  `json:"reviewer_id"`
	Notes      string `json:"notes,omitempty"`
}

// ApprovalToken returns the typed resume token for a post awaiting editorial approval.
func ApprovalToken(postID int64) workflow.Token[ApprovalDecision] {
	return workflow.Token[ApprovalDecision](fmt.Sprintf("posts.%d.editorial_approval", postID))
}

// EditorialApproval coordinates multi-day human editorial review for pending contributor posts.
// The decision applies only while the post is still pending, because an editor can
// publish, trash, or withdraw it in the meantime.
type EditorialApproval struct {
	SiteID int64 `json:"site_id"`
	PostID int64 `json:"post_id"`
}

func (EditorialApproval) WorkflowName() string {
	return "gopress.editorial_approval"
}

func (w EditorialApproval) Handle(run *workflow.Run) error {
	if err := run.Do("mark-pending", func(ctx context.Context) error {
		_, err := db.Table("posts").
			WhereEq("site_id", w.SiteID).
			WhereEq("id", w.PostID).
			WhereEq("status", models.PostStatusDraft).
			Update(ctx, db.Values{"status": models.PostStatusPending})
		return err
	}); err != nil {
		return err
	}

	decision, decided, err := run.WaitWithin(ApprovalToken(w.PostID), 7*24*time.Hour)
	if err != nil {
		return err
	}

	if !decided || !decision.Approved {
		return run.Do("return-to-draft", func(ctx context.Context) error {
			_, err := db.Table("posts").
				WhereEq("site_id", w.SiteID).
				WhereEq("id", w.PostID).
				WhereEq("status", models.PostStatusPending).
				Update(ctx, db.Values{"status": models.PostStatusDraft})
			return err
		})
	}

	return run.Do("publish-approved-post", func(ctx context.Context) error {
		pending, err := db.Table("posts").
			WhereEq("site_id", w.SiteID).
			WhereEq("id", w.PostID).
			WhereEq("status", models.PostStatusPending).
			Exists(ctx)
		if err != nil || !pending {
			return err
		}
		return actions.PublishPostByID(ctx, w.SiteID, w.PostID)
	})
}
