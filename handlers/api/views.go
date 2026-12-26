package api

import (
	"strings"
	"time"

	"github.com/itbm-labs/gopress/models"
)

// The types in this file are what anonymous callers may read. The models also carry
// personal data, such as email and IP addresses, that must not leave the server.

type authorView struct {
	ID         int64   `json:"id"`
	Name       string  `json:"name"`
	Username   string  `json:"username"`
	Bio        *string `json:"bio"`
	AvatarURL  *string `json:"avatar_url"`
	WebsiteURL *string `json:"website_url"`
}

// postView is a post whose author is reduced to a public profile.
type postView struct {
	models.Post
	Author *authorView `json:"author,omitempty"`
}

func viewPost(post models.Post) postView {
	post.Meta.V = publicMeta(post.Meta.V)
	if post.FeaturedMedia != nil {
		image := *post.FeaturedMedia
		image.Meta.V = publicMeta(image.Meta.V)
		post.FeaturedMedia = &image
	}
	view := postView{Post: post}
	if a := post.Author; a != nil {
		view.Author = &authorView{
			ID:         a.ID,
			Name:       a.Name,
			Username:   a.Username,
			Bio:        a.Bio,
			AvatarURL:  a.AvatarURL,
			WebsiteURL: a.WebsiteURL,
		}
	}
	return view
}

// publicMeta returns the metadata without internal entries. As in WordPress, the names of
// internal entries start with an underscore. The storage location of uploads is internal too.
func publicMeta(meta map[string]any) map[string]any {
	public := make(map[string]any, len(meta))
	for key, value := range meta {
		if !strings.HasPrefix(key, "_") && key != "disk" && key != "path" {
			public[key] = value
		}
	}
	return public
}

type commentView struct {
	ID         int64                `json:"id"`
	SiteID     int64                `json:"site_id"`
	PostID     int64                `json:"post_id"`
	ParentID   *int64               `json:"parent_id"`
	UserID     *int64               `json:"user_id"`
	AuthorName string               `json:"author_name"`
	AuthorURL  string               `json:"author_url"`
	Content    string               `json:"content"`
	Status     models.CommentStatus `json:"status"`
	CreatedAt  time.Time            `json:"created_at"`
	UpdatedAt  time.Time            `json:"updated_at"`
}

func viewComment(c models.Comment) commentView {
	return commentView{
		ID:         c.ID,
		SiteID:     c.SiteID,
		PostID:     c.PostID,
		ParentID:   c.ParentID,
		UserID:     c.UserID,
		AuthorName: c.AuthorName,
		AuthorURL:  c.AuthorURL,
		Content:    c.Content,
		Status:     c.Status,
		CreatedAt:  c.CreatedAt,
		UpdatedAt:  c.UpdatedAt,
	}
}
