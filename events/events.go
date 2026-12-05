package events

import (
	"fmt"
	"time"

	"go.laravel.com/broadcast"
)

// PostLockUpdated broadcasts real-time post editing lock state over Reverb WebSockets.
type PostLockUpdated struct {
	SiteID     int64      `json:"site_id"`
	PostID     int64      `json:"post_id"`
	LockedBy   *int64     `json:"locked_by"`
	LockedName string     `json:"locked_name"`
	LockedAt   *time.Time `json:"locked_at"`
}

func (e PostLockUpdated) BroadcastOn() []broadcast.Channel {
	return []broadcast.Channel{
		broadcast.Presence(fmt.Sprintf("post.%d", e.PostID)),
	}
}

func (e PostLockUpdated) BroadcastProps() any {
	return map[string]any{
		"postLock": map[string]any{
			"locked_by":   e.LockedBy,
			"locked_name": e.LockedName,
			"locked_at":   e.LockedAt,
		},
	}
}

// PostPublished is dispatched whenever a post transitions to published status.
type PostPublished struct {
	SiteID   int64  `json:"site_id"`
	PostID   int64  `json:"post_id"`
	PostType string `json:"post_type"`
	Slug     string `json:"slug"`
	Title    string `json:"title"`
}

func (e PostPublished) BroadcastOn() []broadcast.Channel {
	return []broadcast.Channel{
		broadcast.Private(fmt.Sprintf("site.%d.posts", e.SiteID)),
	}
}

// CommentPosted is dispatched when a visitor or signed-in user submits a comment.
type CommentPosted struct {
	SiteID      int64  `json:"site_id"`
	PostID      int64  `json:"post_id"`
	CommentID   int64  `json:"comment_id"`
	AuthorName  string `json:"author_name"`
	AuthorEmail string `json:"author_email"`
	Status      string `json:"status"`
}

func (e CommentPosted) BroadcastOn() []broadcast.Channel {
	return []broadcast.Channel{
		broadcast.Private(fmt.Sprintf("site.%d.comments", e.SiteID)),
	}
}

// PluginStateChanged notifies horizontally scaled nodes to load/unload a plugin binary.
type PluginStateChanged struct {
	SiteID   int64  `json:"site_id"`
	PluginID string `json:"plugin_id"`
	Active   bool   `json:"active"`
}

func (e PluginStateChanged) BroadcastOn() []broadcast.Channel {
	return []broadcast.Channel{
		broadcast.Private(fmt.Sprintf("site.%d.plugins", e.SiteID)),
	}
}

// UserRegistered is dispatched after a new user account is created.
type UserRegistered struct {
	SiteID int64  `json:"site_id"`
	UserID int64  `json:"user_id"`
	Email  string `json:"email"`
	Role   string `json:"role"`
}
