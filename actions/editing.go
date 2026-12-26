package actions

import (
	"cmp"
	"context"
	"maps"
	"net/http"
	"slices"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/storage"
	"go.laravel.com/validation"
	"go.laravel.com/web"

	"github.com/itbm-labs/gopress/internal/blocks"
	"github.com/itbm-labs/gopress/internal/options"
	"github.com/itbm-labs/gopress/internal/permalinks"
	"github.com/itbm-labs/gopress/internal/plugins"
	"github.com/itbm-labs/gopress/models"
	"github.com/itbm-labs/gopress/services"
)

// PostInput holds the fields that a person can set when they create a post.
type PostInput struct {
	PostType        string
	Status          models.PostStatus
	Title           string
	Slug            string
	Excerpt         string
	ContentBlocks   []models.BlockNode
	Meta            map[string]any
	SEO             models.PostSEO
	Template        string
	CommentStatus   string
	FeaturedMediaID *int64
	PublishedAt     string
	TermIDs         []int64
}

// CreatePost stores a new post written by user, with its terms and first revision.
// The caller must check that user may create the post type.
func CreatePost(ctx context.Context, site models.Site, user *models.User, in PostInput) (models.Post, error) {
	if !postTypeExists(ctx, site.ID, in.PostType) {
		return models.Post{}, invalid("post_type", "The selected post type is not available on this site.")
	}
	slug, err := permalinks.UniquePostSlug(ctx, site.ID, in.PostType, cmp.Or(in.Slug, in.Title), 0)
	if err != nil {
		return models.Post{}, err
	}
	post := models.Post{
		SiteID:          site.ID,
		AuthorID:        user.ID,
		FeaturedMediaID: in.FeaturedMediaID,
		PostType:        in.PostType,
		Slug:            slug,
		Title:           in.Title,
		Excerpt:         in.Excerpt,
		Meta:            db.JSON[map[string]any]{V: map[string]any{}},
		SEO:             db.JSON[models.PostSEO]{V: in.SEO},
		Template:        in.Template,
		CommentStatus:   cmp.Or(in.CommentStatus, "open"),
	}
	MergePostMeta(&post, in.Meta)
	status := in.Status
	if status == "" {
		status = models.PostStatusDraft
	}
	if err := SetPostStatus(ctx, &post, user, status, in.PublishedAt); err != nil {
		return models.Post{}, err
	}
	SetPostBlocks(ctx, site, &post, in.ContentBlocks, user.IsAdmin())
	if err := checkPost(ctx, &post); err != nil {
		return models.Post{}, err
	}

	if err := model.Create(ctx, &post); err != nil {
		return models.Post{}, err
	}
	if len(in.TermIDs) > 0 {
		_ = SyncPostTerms(ctx, &post, in.TermIDs)
	}
	recordPostChange(ctx, &post, user)
	return post, nil
}

// SavePost writes an edited post and adds a revision by user. It leaves the post's
// terms alone when termIDs is nil.
func SavePost(ctx context.Context, post *models.Post, user *models.User, termIDs []int64) error {
	if err := checkPost(ctx, post); err != nil {
		return err
	}
	if err := model.Save(ctx, post); err != nil {
		return err
	}
	if termIDs != nil {
		_ = SyncPostTerms(ctx, post, termIDs)
	}
	recordPostChange(ctx, post, user)
	return nil
}

// postTypeExists reports whether people can create posts of a type. Attachments are not
// in the list, because only an upload to the media library creates one.
func postTypeExists(ctx context.Context, siteID int64, postType string) bool {
	return slices.Contains([]string{"post", "page", "wp_block"}, postType) ||
		slices.ContainsFunc(services.From(ctx).Dispatcher.PostTypes(siteID), func(pt plugins.PostTypeDef) bool {
			return pt.Slug == postType
		})
}

// checkPost validates the fields that the database does not check, or for which the
// database gives no useful error.
func checkPost(ctx context.Context, post *models.Post) error {
	if post.CommentStatus != "open" && post.CommentStatus != "closed" {
		return invalid("comment_status", "The comment status must be open or closed.")
	}
	if len(post.Template) > 120 {
		return invalid("template", "The template name must not be longer than 120 characters.")
	}
	if post.FeaturedMediaID == nil {
		return nil
	}
	found, err := model.Query[models.Post]().
		WhereEq("site_id", post.SiteID).
		WhereEq("post_type", "attachment").
		WhereEq("id", *post.FeaturedMediaID).
		Exists(ctx)
	if err != nil {
		return err
	}
	if !found {
		return invalid("featured_media_id", "The selected image is not in the media library of this site.")
	}
	return nil
}

func recordPostChange(ctx context.Context, post *models.Post, user *models.User) {
	_, _ = CreateRevision(ctx, post, user.ID, false)
	refreshPostTermCounts(ctx, post.ID)
	_ = options.PurgePageCache(ctx, post.SiteID)
}

// SetPostStatus applies the status that user asked for, and keeps the publication and
// trash dates in step with it. Users who may not publish submit for review instead.
// An empty publishedAt keeps the current publication date. To publish with a date in the
// future is to schedule the post. The status of an attachment never changes.
func SetPostStatus(ctx context.Context, post *models.Post, user *models.User, status models.PostStatus, publishedAt string) error {
	if post.PostType == "attachment" {
		return nil
	}
	if (status == models.PostStatusPublish || status == models.PostStatusFuture) && !user.Can(models.CapPublishPosts) {
		status = models.PostStatusPending
	}
	if publishedAt != "" {
		ts, ok := parsePublishedAt(publishedAt)
		if !ok {
			return invalid("published_at", "The publication date is not a valid date and time.")
		}
		post.PublishedAt = &ts
	}

	now := date.Now(ctx)
	switch {
	case status == models.PostStatusPublish && post.PublishedAt == nil:
		post.PublishedAt = &now
	case status == models.PostStatusPublish && post.PublishedAt.After(now):
		status = models.PostStatusFuture
	case status == models.PostStatusFuture && post.PublishedAt == nil:
		return invalid("published_at", "A scheduled post needs a publication date.")
	}
	if status != models.PostStatusTrash {
		post.TrashedAt = nil
	} else if post.TrashedAt == nil {
		post.TrashedAt = &now
	}
	post.Status = status
	return nil
}

// TrashPost moves a post to the trash, or deletes it when it is already there.
// It deletes an attachment immediately. It reports whether the post was deleted.
func TrashPost(ctx context.Context, post *models.Post) (deleted bool, err error) {
	if post.PostType == "attachment" {
		return true, DeleteAttachment(ctx, post)
	}
	termIDs, err := postTermIDs(ctx, post.ID)
	if err != nil {
		return false, err
	}
	deleted = post.Status == models.PostStatusTrash
	if deleted {
		err = model.Delete(ctx, post)
	} else {
		err = model.Update(ctx, post, db.Values{"status": models.PostStatusTrash, "trashed_at": date.Now(ctx)})
	}
	if err != nil {
		return false, err
	}
	_ = refreshTermCounts(ctx, termIDs)
	_ = options.PurgePageCache(ctx, post.SiteID)
	return deleted, nil
}

// DeleteAttachment deletes an attachment, its file, and the resized copies of that file.
func DeleteAttachment(ctx context.Context, att *models.Post) error {
	if err := model.Delete(ctx, att); err != nil {
		return err
	}
	paths := []string{att.MetaString("path")}
	sizes, _ := att.Meta.V["sizes"].(map[string]any)
	for _, size := range sizes {
		if variant, ok := size.(map[string]any); ok {
			variantPath, _ := variant["path"].(string)
			paths = append(paths, variantPath)
		}
	}
	disk := storage.Use(cmp.Or(att.MetaString("disk"), "public"))
	for _, path := range paths {
		if path != "" {
			_ = disk.Delete(ctx, path)
		}
	}
	_ = options.PurgePageCache(ctx, att.SiteID)
	return nil
}

// SetPostBlocks replaces a post's content and renders its HTML. Raw HTML is kept only
// when trusted is true, which requires that an administrator saves the post. Other people
// can store only sanitized blocks, so an administrator never makes their raw HTML live.
func SetPostBlocks(ctx context.Context, site models.Site, post *models.Post, nodes []models.BlockNode, trusted bool) {
	if !trusted {
		nodes = blocks.SanitizeRawBlocks(nodes)
	}
	nodes = blocks.EnsureInstanceIDs(nodes)
	post.ContentBlocks = db.JSON[[]models.BlockNode]{V: nodes}
	post.ContentHTML = RenderPostContent(ctx, site, post, trusted)
}

// attachmentFileKeys lists the attachment metadata that describes the stored file.
// Deleting an attachment deletes that file, so people must not be able to change it.
var attachmentFileKeys = []string{"disk", "path", "url", "sizes"}

// MergePostMeta adds the submitted metadata to a post.
func MergePostMeta(post *models.Post, submitted map[string]any) {
	if post.Meta.V == nil {
		post.Meta.V = map[string]any{}
	}
	if post.PostType == "attachment" {
		submitted = maps.Clone(submitted)
		for _, key := range attachmentFileKeys {
			delete(submitted, key)
		}
	}
	maps.Copy(post.Meta.V, submitted)
}

func parsePublishedAt(raw string) (time.Time, bool) {
	for _, layout := range []string{time.RFC3339, "2006-01-02T15:04", "2006-01-02 15:04:05"} {
		if ts, err := time.Parse(layout, raw); err == nil {
			return ts.UTC(), true
		}
	}
	return time.Time{}, false
}

// invalid returns the error that a failed form validation gives for one field.
func invalid(field, message string) error {
	return &web.InputError{Fields: validation.Errors{{Field: field, Messages: []string{message}}}}
}

func forbidden() error {
	return &web.Error{Status: http.StatusForbidden}
}
