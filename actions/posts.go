package actions

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/event"
	"go.laravel.com/model"

	"github.com/itbm-labs/gopress/events"
	pb "github.com/itbm-labs/gopress/gen/plugin/v1"
	"github.com/itbm-labs/gopress/internal/blocks"
	"github.com/itbm-labs/gopress/internal/options"
	"github.com/itbm-labs/gopress/models"
	"github.com/itbm-labs/gopress/services"
)

// RenderPostContent compiles a post's Block AST into static HTML (leaving dynamic plugin
// blocks as hydration placeholders) and runs registered shortcodes.
func RenderPostContent(ctx context.Context, site models.Site, post *models.Post, allowUnsafeHTML bool) string {
	disp := services.From(ctx).Dispatcher
	res := blocks.Render(post.ContentBlocks.V, blocks.RenderOptions{
		AllowUnsafeHTML: allowUnsafeHTML,
		ShortcodeCtx: blocks.ShortcodeContext{
			SiteName: site.Name,
			Now:      date.Now(ctx),
			PluginFunc: func(name string, attrs map[string]string, inner string) (string, bool) {
				reqCtx := &pb.RequestContext{
					SiteId: strconv.FormatInt(site.ID, 10),
					Locale: site.Locale,
				}
				return disp.HandleShortcode(ctx, reqCtx, name, attrs, inner)
			},
		},
	})
	return res.HTML
}

// HydratePostHTML hydrates dynamic plugin blocks in parallel via batched gRPC and runs
// the sequential post.content.render filter pipeline.
func HydratePostHTML(ctx context.Context, site models.Site, post models.Post, userID int64, currentPath string) (string, []string, []string) {
	disp := services.From(ctx).Dispatcher
	htmlOut := post.ContentHTML

	reqCtx := &pb.RequestContext{
		SiteId:      strconv.FormatInt(site.ID, 10),
		Locale:      site.Locale,
		CurrentPath: currentPath,
	}
	if userID > 0 {
		reqCtx.UserId = strconv.FormatInt(userID, 10)
	}

	dynRefs := blocks.CollectDynamicBlocks(post.ContentBlocks.V, blocks.RenderOptions{
		ShortcodeCtx: blocks.ShortcodeContext{SiteName: site.Name, Now: date.Now(ctx)},
	})

	var cssURLs, jsURLs []string
	if len(dynRefs) > 0 {
		inputs := make([]*pb.BlockInput, 0, len(dynRefs))
		for _, ref := range dynRefs {
			inputs = append(inputs, &pb.BlockInput{
				InstanceId:     ref.InstanceID,
				BlockType:      ref.BlockType,
				AttributesJson: ref.AttributesJSON,
				InnerHtml:      ref.InnerHTML,
			})
		}

		rendered := disp.RenderPageBlocks(ctx, reqCtx, inputs)
		renderedHTML := make(map[string]string, len(rendered))
		cssSeen := map[string]bool{}
		jsSeen := map[string]bool{}
		for id, rb := range rendered {
			renderedHTML[id] = rb.GetHtml()
			for _, u := range rb.GetCssUrls() {
				if u != "" && !cssSeen[u] {
					cssSeen[u] = true
					cssURLs = append(cssURLs, u)
				}
			}
			for _, u := range rb.GetJsUrls() {
				if u != "" && !jsSeen[u] {
					jsSeen[u] = true
					jsURLs = append(jsURLs, u)
				}
			}
		}
		htmlOut = blocks.HydrateDynamic(htmlOut, dynRefs, renderedHTML)
	}

	filtered := disp.ApplyFilterChain(ctx, reqCtx, "post.content.render", []byte(htmlOut))
	return string(filtered), cssURLs, jsURLs
}

// PostLockTTL is how long an edit lock protects a post after its owner last renewed it.
const PostLockTTL = 15 * time.Minute

// RecordSlugHistory stores previous slugs in post.Meta["_old_slugs"] for 301 canonical redirects.
func RecordSlugHistory(post *models.Post, oldSlug string) {
	if oldSlug == "" || oldSlug == post.Slug {
		return
	}
	if post.Meta.V == nil {
		post.Meta.V = map[string]any{}
	}
	history := post.OldSlugs()
	if !slices.Contains(history, oldSlug) {
		history = append(history, oldSlug)
	}
	post.Meta.V["_old_slugs"] = history
}

// CreateRevision writes an immutable revision row or updates a user's single autosave snapshot.
func CreateRevision(ctx context.Context, post *models.Post, authorID int64, isAutosave bool) (models.PostRevision, error) {
	if isAutosave {
		existing, err := model.Query[models.PostRevision]().
			WhereEq("post_id", post.ID).
			WhereEq("author_id", authorID).
			WhereEq("is_autosave", true).
			First(ctx)
		if err == nil {
			existing.Title = post.Title
			existing.Excerpt = post.Excerpt
			existing.ContentBlocks = post.ContentBlocks
			existing.Meta = post.Meta
			if err := model.Save(ctx, &existing); err != nil {
				return models.PostRevision{}, err
			}
			return existing, nil
		}
		var notFound *db.NotFoundError
		if !errors.As(err, &notFound) {
			return models.PostRevision{}, err
		}
	}

	count, err := model.Query[models.PostRevision]().
		WhereEq("post_id", post.ID).
		WhereEq("is_autosave", false).
		Count(ctx)
	if err != nil {
		return models.PostRevision{}, err
	}

	rev := models.PostRevision{
		SiteID:         post.SiteID,
		PostID:         post.ID,
		AuthorID:       authorID,
		Title:          post.Title,
		Excerpt:        post.Excerpt,
		ContentBlocks:  post.ContentBlocks,
		Meta:           post.Meta,
		IsAutosave:     isAutosave,
		RevisionNumber: count + 1,
	}
	if err := model.Create(ctx, &rev); err != nil {
		return models.PostRevision{}, err
	}
	return rev, nil
}

// PublishPostByID flips a post to published status, flushes page cache, and dispatches PostPublished.
func PublishPostByID(ctx context.Context, siteID, postID int64) error {
	post, err := model.Query[models.Post]().WhereEq("site_id", siteID).Find(ctx, postID)
	if err != nil {
		return err
	}

	now := date.Now(ctx)
	values := db.Values{"status": models.PostStatusPublish, "trashed_at": nil}
	if post.PublishedAt == nil || post.PublishedAt.After(now) {
		values["published_at"] = now
	}
	// Two workers can reach the same post. Only the one that changes it announces it.
	changed, err := model.Query[models.Post]().
		WhereEq("id", post.ID).
		WhereNe("status", models.PostStatusPublish).
		Update(ctx, values)
	if err != nil || changed == 0 {
		return err
	}
	refreshPostTermCounts(ctx, post.ID)
	_ = options.PurgePageCache(ctx, siteID)

	return event.Dispatch(ctx, events.PostPublished{
		SiteID:   post.SiteID,
		PostID:   post.ID,
		PostType: post.PostType,
		Slug:     post.Slug,
		Title:    post.Title,
	})
}

// AcquirePostLock sets or takes over a collaborative edit lock and broadcasts PostLockUpdated via Reverb.
func AcquirePostLock(ctx context.Context, post *models.Post, user *models.User, force bool) (bool, error) {
	now := date.Now(ctx)
	if !force && post.LockedBy != nil && *post.LockedBy != user.ID && post.LockedAt != nil && now.Sub(*post.LockedAt) < PostLockTTL {
		return false, nil
	}

	if err := model.Update(ctx, post, db.Values{"locked_by": user.ID, "locked_at": now}); err != nil {
		return false, err
	}

	_ = event.Dispatch(ctx, events.PostLockUpdated{
		SiteID:     post.SiteID,
		PostID:     post.ID,
		LockedBy:   post.LockedBy,
		LockedName: user.Name,
		LockedAt:   post.LockedAt,
	})
	return true, nil
}

// ReleasePostLock clears the edit lock if userID holds it.
func ReleasePostLock(ctx context.Context, post *models.Post, userID int64) error {
	if post.LockedBy == nil || *post.LockedBy != userID {
		return nil
	}
	if err := model.Update(ctx, post, db.Values{"locked_by": nil, "locked_at": nil}); err != nil {
		return err
	}
	_ = event.Dispatch(ctx, events.PostLockUpdated{
		SiteID: post.SiteID,
		PostID: post.ID,
	})
	return nil
}

// SyncPostTerms updates a post's terms and refreshes affected term counts.
// It ignores terms that belong to other sites.
func SyncPostTerms(ctx context.Context, post *models.Post, termIDs []int64) error {
	termIDs, err := model.Query[models.Term]().
		WhereEq("site_id", post.SiteID).
		WhereIn("id", termIDs).
		Pluck[int64](ctx, "id")
	if err != nil {
		return err
	}
	changes, err := model.Sync(ctx, post, "terms", termIDs)
	if err != nil {
		return err
	}
	return refreshTermCounts(ctx, slices.Concat(changes.Attached, changes.Detached))
}

// refreshPostTermCounts recounts the terms of a post whose status changed.
func refreshPostTermCounts(ctx context.Context, postID int64) {
	if termIDs, err := postTermIDs(ctx, postID); err == nil {
		_ = refreshTermCounts(ctx, termIDs)
	}
}

func postTermIDs(ctx context.Context, postID int64) ([]int64, error) {
	return db.Table("term_relationships").WhereEq("post_id", postID).Pluck[int64](ctx, "term_id")
}

// refreshTermCounts stores how many published posts each term has.
func refreshTermCounts(ctx context.Context, termIDs []int64) error {
	for _, termID := range termIDs {
		count, err := db.Table("term_relationships").
			Join("posts", "posts.id", "=", "term_relationships.post_id").
			WhereEq("term_relationships.term_id", termID).
			WhereEq("posts.status", models.PostStatusPublish).
			Count(ctx)
		if err != nil {
			return err
		}
		if _, err := db.Table("terms").WhereEq("id", termID).Update(ctx, db.Values{"count": count}); err != nil {
			return err
		}
	}
	return nil
}

// RefreshPostCommentCount recalculates the approved comment count for a post.
func RefreshPostCommentCount(ctx context.Context, postID int64) error {
	cnt, err := model.Query[models.Comment]().
		WhereEq("post_id", postID).
		WhereEq("status", models.CommentStatusApproved).
		Count(ctx)
	if err != nil {
		return err
	}
	_, err = db.Table("posts").WhereEq("id", postID).Update(ctx, db.Values{"comment_count": cnt})
	return err
}

// FindPostByOldSlug finds a published post whose _old_slugs meta contains slug for 301 canonical redirects.
func FindPostByOldSlug(ctx context.Context, siteID int64, slug string) (models.Post, bool, error) {
	post, err := model.Query[models.Post]().
		WhereEq("site_id", siteID).
		WhereEq("status", models.PostStatusPublish).
		WhereJSONContains("meta->_old_slugs", strings.ToLower(slug)).
		OrderByDesc("id").
		First(ctx)
	var notFound *db.NotFoundError
	if errors.As(err, &notFound) {
		return models.Post{}, false, nil
	}
	return post, err == nil, err
}
