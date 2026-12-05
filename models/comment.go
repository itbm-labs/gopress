package models

import (
	"time"

	"go.laravel.com/auth"
	"go.laravel.com/db"
)

type CommentStatus string

const (
	CommentStatusApproved CommentStatus = "approved"
	CommentStatusPending  CommentStatus = "pending"
	CommentStatusSpam     CommentStatus = "spam"
	CommentStatusTrash    CommentStatus = "trash"
)

type Comment struct {
	ID          int64                   `json:"id"`
	SiteID      int64                   `json:"site_id"`
	PostID      int64                   `json:"post_id"`
	ParentID    *int64                  `json:"parent_id"`
	UserID      *int64                  `json:"user_id"`
	AuthorName  string                  `json:"author_name"`
	AuthorEmail string                  `json:"author_email"`
	AuthorURL   string                  `json:"author_url" db:",default"`
	AuthorIP    string                  `json:"author_ip" db:",default"`
	UserAgent   string                  `json:"user_agent" db:",default"`
	Content     string                  `json:"content"`
	Status      CommentStatus           `json:"status" db:",default"`
	Meta        db.JSON[map[string]any] `json:"meta"`
	CreatedAt   time.Time               `json:"created_at"`
	UpdatedAt   time.Time               `json:"updated_at"`

	Site *Site `json:"site,omitzero" model:"belongs_to"`
	Post *Post `json:"post,omitzero" model:"belongs_to"`
	User *User `json:"user,omitzero" model:"belongs_to"`
}

// CommentNode organizes flat comments into nested discussion threads.
type CommentNode struct {
	Comment
	Replies []*CommentNode `json:"replies,omitempty"`
}

// BuildCommentTree converts a flat chronologically sorted comment slice into a threaded tree.
func BuildCommentTree(comments []Comment) []*CommentNode {
	nodes := make(map[int64]*CommentNode, len(comments))
	ordered := make([]*CommentNode, 0, len(comments))
	for _, c := range comments {
		n := &CommentNode{Comment: c}
		nodes[c.ID] = n
		ordered = append(ordered, n)
	}

	var roots []*CommentNode
	for _, n := range ordered {
		if n.ParentID != nil {
			if parent, ok := nodes[*n.ParentID]; ok {
				parent.Replies = append(parent.Replies, n)
				continue
			}
		}
		roots = append(roots, n)
	}
	return roots
}

func ModerateComments() auth.Ability[User] {
	return RequireCapability(CapModerateComments)
}
