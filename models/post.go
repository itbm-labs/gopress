package models

import (
	"context"
	"time"

	"go.laravel.com/auth"
	"go.laravel.com/db"
)

type PostStatus string

const (
	PostStatusDraft     PostStatus = "draft"
	PostStatusAutoDraft PostStatus = "auto-draft"
	PostStatusPending   PostStatus = "pending"
	PostStatusFuture    PostStatus = "future"
	PostStatusPublish   PostStatus = "publish"
	PostStatusPrivate   PostStatus = "private"
	PostStatusTrash     PostStatus = "trash"
)

// EditablePostStatuses lists the statuses that people can choose for a post.
var EditablePostStatuses = []PostStatus{
	PostStatusDraft,
	PostStatusPending,
	PostStatusFuture,
	PostStatusPublish,
	PostStatusPrivate,
	PostStatusTrash,
}

// PostStatuses lists every status that a post can have.
var PostStatuses = append([]PostStatus{PostStatusAutoDraft}, EditablePostStatuses...)

// BlockNode represents one node in the canonical Gutenberg-style block AST.
type BlockNode struct {
	InstanceID  string         `json:"instance_id"`
	BlockType   string         `json:"block_type"`
	Attributes  map[string]any `json:"attributes,omitempty"`
	InnerBlocks []BlockNode    `json:"inner_blocks,omitempty"`
	Locked      bool           `json:"locked,omitempty"`
}

// PostSEO stores built-in SEO, OpenGraph, and JSON-LD metadata for a post or page.
type PostSEO struct {
	Title       string `json:"title,omitempty"`
	Description string `json:"description,omitempty"`
	Canonical   string `json:"canonical,omitempty"`
	OGImage     string `json:"og_image,omitempty"`
	NoIndex     bool   `json:"noindex,omitempty"`
	SchemaType  string `json:"schema_type,omitempty"`
}

// Post represents posts, pages, attachments, synced patterns (wp_block), and plugin Custom Post Types.
type Post struct {
	ID              int64                   `json:"id"`
	SiteID          int64                   `json:"site_id" search:"filterable"`
	AuthorID        int64                   `json:"author_id" search:"filterable"`
	ParentID        *int64                  `json:"parent_id"`
	FeaturedMediaID *int64                  `json:"featured_media_id"`
	PostType        string                  `json:"post_type" db:",default" search:"filterable"`
	Status          PostStatus              `json:"status" db:",default" search:"filterable"`
	Slug            string                  `json:"slug"`
	Title           string                  `json:"title" search:"text,weight=3"`
	Excerpt         string                  `json:"excerpt" search:"text,weight=2"`
	ContentBlocks   db.JSON[[]BlockNode]    `json:"content_blocks"`
	ContentHTML     string                  `json:"content_html" search:"fulltext"`
	Meta            db.JSON[map[string]any] `json:"meta"`
	SEO             db.JSON[PostSEO]        `json:"seo"`
	Template        string                  `json:"template" db:",default"`
	MimeType        string                  `json:"mime_type" db:",default"`
	MenuOrder       int                     `json:"menu_order" db:",default"`
	CommentStatus   string                  `json:"comment_status" db:",default"`
	CommentCount    int64                   `json:"comment_count" db:",default"`
	LockedBy        *int64                  `json:"locked_by"`
	LockedAt        *time.Time              `json:"locked_at"`
	PublishedAt     *time.Time              `json:"published_at" search:"filterable,sortable"`
	TrashedAt       *time.Time              `json:"trashed_at"`
	CreatedAt       time.Time               `json:"created_at" search:"sortable"`
	UpdatedAt       time.Time               `json:"updated_at"`

	Site          *Site          `json:"site,omitzero" model:"belongs_to"`
	Author        *User          `json:"author,omitzero" model:"belongs_to,foreign_key=author_id"`
	FeaturedMedia *Post          `json:"featured_media,omitzero" model:"belongs_to,foreign_key=featured_media_id"`
	LockedByUser  *User          `json:"locked_by_user,omitzero" model:"belongs_to,foreign_key=locked_by"`
	Terms         []Term         `json:"terms,omitzero" model:"belongs_to_many,table=term_relationships,parent_column=post_id,related_column=term_id"`
	Comments      []Comment      `json:"comments,omitzero" model:"has_many"`
	Revisions     []PostRevision `json:"revisions,omitzero" model:"has_many"`
}

// MetaString reads a string value from Post.Meta safely.
func (p Post) MetaString(key string) string {
	if p.Meta.V == nil {
		return ""
	}
	v, _ := p.Meta.V[key].(string)
	return v
}

// OldSlugs returns historical slugs recorded for 301 canonical redirects.
func (p Post) OldSlugs() []string {
	if p.Meta.V == nil {
		return nil
	}
	raw, ok := p.Meta.V["_old_slugs"]
	if !ok || raw == nil {
		return nil
	}
	switch v := raw.(type) {
	case []string:
		return v
	case []any:
		out := make([]string, 0, len(v))
		for _, item := range v {
			if s, ok := item.(string); ok && s != "" {
				out = append(out, s)
			}
		}
		return out
	default:
		return nil
	}
}

type PostRevision struct {
	ID             int64                   `json:"id"`
	SiteID         int64                   `json:"site_id"`
	PostID         int64                   `json:"post_id"`
	AuthorID       int64                   `json:"author_id"`
	Title          string                  `json:"title"`
	Excerpt        string                  `json:"excerpt"`
	ContentBlocks  db.JSON[[]BlockNode]    `json:"content_blocks"`
	Meta           db.JSON[map[string]any] `json:"meta"`
	IsAutosave     bool                    `json:"is_autosave" db:",default"`
	RevisionNumber int                     `json:"revision_number" db:",default"`
	CreatedAt      time.Time               `json:"created_at"`
	UpdatedAt      time.Time               `json:"updated_at"`

	Author *User `json:"author,omitzero" model:"belongs_to,foreign_key=author_id"`
}

func CreatePost(postType string) auth.Ability[User] {
	return func(_ context.Context, user *User) error {
		if postType == "page" {
			return auth.Allow(user.Can(CapEditPages))
		}
		if postType == "attachment" {
			return auth.Allow(user.Can(CapUploadFiles))
		}
		return auth.Allow(user.Can(CapEditPosts))
	}
}

func UpdatePost(post *Post) auth.Ability[User] {
	return func(_ context.Context, user *User) error {
		if post.PostType == "page" {
			return auth.Allow(user.Can(CapEditPages))
		}
		if user.ID != post.AuthorID {
			return auth.Allow(user.Can(CapEditOthersPosts))
		}
		switch post.Status {
		case PostStatusPublish, PostStatusFuture, PostStatusPrivate:
			return auth.Allow(user.Can(CapEditPublishedPosts))
		}
		return auth.Allow(user.Can(CapEditPosts))
	}
}

func PublishPost(post *Post) auth.Ability[User] {
	return func(_ context.Context, user *User) error {
		if !user.Can(CapPublishPosts) {
			return auth.Deny("Your role cannot publish content directly; save as pending review.")
		}
		if user.ID != post.AuthorID && !user.Can(CapEditOthersPosts) {
			return auth.Deny("You cannot publish another author's content.")
		}
		return nil
	}
}

func DeletePost(post *Post) auth.Ability[User] {
	return func(_ context.Context, user *User) error {
		if post.PostType == "page" && !user.Can(CapEditPages) {
			return auth.Allow(false)
		}
		if user.ID == post.AuthorID {
			if post.Status == PostStatusPublish {
				return auth.Allow(user.Can(CapDeletePublishedPosts))
			}
			return auth.Allow(user.Can(CapDeletePosts))
		}
		return auth.Allow(user.Can(CapDeleteOthersPosts))
	}
}

// UpdateMedia allows people to change their own uploads, and editors to change all of them.
func UpdateMedia(att *Post) auth.Ability[User] {
	return mediaAbility(att, CapEditOthersPosts)
}

// DeleteMedia allows people to delete their own uploads, and editors to delete all of them.
func DeleteMedia(att *Post) auth.Ability[User] {
	return mediaAbility(att, CapDeleteOthersPosts)
}

func mediaAbility(att *Post, othersCapability string) auth.Ability[User] {
	return func(_ context.Context, user *User) error {
		return auth.Allow(user.Can(CapUploadFiles) && (user.ID == att.AuthorID || user.Can(othersCapability)))
	}
}
