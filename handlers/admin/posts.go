package admin

import (
	"context"
	"net/http"
	"time"

	"go.laravel.com/auth"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/event"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"
	"go.laravel.com/workflow"

	"github.com/itbm-labs/gopress/actions"
	"github.com/itbm-labs/gopress/events"
	"github.com/itbm-labs/gopress/internal/blocks"
	"github.com/itbm-labs/gopress/internal/options"
	"github.com/itbm-labs/gopress/models"
	"github.com/itbm-labs/gopress/services"
	"github.com/itbm-labs/gopress/workflows"
)

type PostFilters struct {
	Type   string `json:"type"`
	Status string `json:"status"`
	Search string `json:"search"`
}

func PostsIndex(r *web.Request) *web.Response {
	if err := auth.Authorize(r, models.AccessAdmin()); err != nil {
		return web.Fail(err)
	}
	site := activeSite(r)
	var filters PostFilters
	_ = r.QueryInto(&filters)
	if filters.Type == "" {
		filters.Type = "post"
	}

	q := model.Query[models.Post]().
		WhereEq("site_id", site.ID).
		WhereEq("post_type", filters.Type).
		With("author", "terms")

	if filters.Status != "" && filters.Status != "all" {
		q = q.WhereEq("status", filters.Status)
	} else {
		q = q.WhereNe("status", models.PostStatusTrash)
	}
	if filters.Search != "" {
		q = q.WhereLike("title", "%"+filters.Search+"%", false)
	}

	posts, err := q.OrderByDesc("updated_at").OrderByDesc("id").Paginate(r, r.Page(20))
	if err != nil {
		return web.Fail(err)
	}

	return inertia.Render("Admin/Posts/Index", inertia.Props{
		"posts":     posts,
		"filters":   filters,
		"postTypes": registeredPostTypes(r),
	})
}

func PostsCreate(r *web.Request) *web.Response {
	var q struct {
		Type string `json:"type"`
	}
	_ = r.QueryInto(&q)
	if q.Type == "" {
		q.Type = "post"
	}
	if err := auth.Authorize(r, models.CreatePost(q.Type)); err != nil {
		return web.Fail(err)
	}
	site := activeSite(r)

	return inertia.Render("Admin/Posts/Editor", inertia.Props{
		"post": models.Post{
			SiteID:        site.ID,
			PostType:      q.Type,
			Status:        models.PostStatusDraft,
			CommentStatus: "open",
			ContentBlocks: db.JSON[[]models.BlockNode]{V: []models.BlockNode{}},
			Meta:          db.JSON[map[string]any]{V: map[string]any{}},
			SEO:           db.JSON[models.PostSEO]{V: models.PostSEO{}},
		},
		"blockCatalog":    editorBlockCatalog(r),
		"taxonomies":      loadSiteTaxonomies(r, site.ID),
		"media":           loadSiteMedia(r, site.ID),
		"revisions":       []models.PostRevision{},
		"selectedTermIDs": []int64{},
	})
}

type SavePostForm struct {
	PostType        string             `json:"post_type"`
	Status          models.PostStatus  `json:"status"`
	Title           string             `json:"title"`
	Slug            string             `json:"slug"`
	Excerpt         string             `json:"excerpt"`
	ContentBlocks   []models.BlockNode `json:"content_blocks"`
	Meta            map[string]any     `json:"meta"`
	SEO             models.PostSEO     `json:"seo"`
	Template        string             `json:"template"`
	CommentStatus   string             `json:"comment_status"`
	FeaturedMediaID *int64             `json:"featured_media_id"`
	PublishedAt     *string            `json:"published_at"`
	TermIDs         []int64            `json:"term_ids"`
}

func (f *SavePostForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Title, rule.Required, rule.Max(255)),
		rule.Field(&f.Slug, rule.Max(191)),
		rule.Field(&f.Status, rule.In(
			models.PostStatusDraft,
			models.PostStatusPending,
			models.PostStatusFuture,
			models.PostStatusPublish,
			models.PostStatusPrivate,
			models.PostStatusTrash,
		)),
	)
}

func PostsStore(r *web.Request) *web.Response {
	form, err := r.Validate[SavePostForm]()
	if err != nil {
		return web.Fail(err)
	}
	postType := form.PostType
	if postType == "" {
		postType = "post"
	}
	if err := auth.Authorize(r, models.CreatePost(postType)); err != nil {
		return web.Fail(err)
	}

	user := models.CurrentUser(r)
	site := activeSite(r)
	status := form.Status
	if status == "" {
		status = models.PostStatusDraft
	}
	// Contributors cannot publish directly; downgrade publish requests to pending review.
	if (status == models.PostStatusPublish || status == models.PostStatusFuture) && !user.Can(models.CapPublishPosts) {
		status = models.PostStatusPending
	}

	slugSeed := form.Slug
	if slugSeed == "" {
		slugSeed = form.Title
	}
	slug, err := actions.EnsureUniqueSlug(r, site.ID, postType, slugSeed, 0)
	if err != nil {
		return web.Fail(err)
	}

	commentStatus := form.CommentStatus
	if commentStatus == "" {
		commentStatus = "open"
	}
	meta := form.Meta
	if meta == nil {
		meta = map[string]any{}
	}

	post := models.Post{
		SiteID:          site.ID,
		AuthorID:        user.ID,
		FeaturedMediaID: form.FeaturedMediaID,
		PostType:        postType,
		Status:          status,
		Slug:            slug,
		Title:           form.Title,
		Excerpt:         form.Excerpt,
		ContentBlocks:   db.JSON[[]models.BlockNode]{V: form.ContentBlocks},
		Meta:            db.JSON[map[string]any]{V: meta},
		SEO:             db.JSON[models.PostSEO]{V: form.SEO},
		Template:        form.Template,
		CommentStatus:   commentStatus,
	}

	now := date.Now(r)
	if form.PublishedAt != nil && *form.PublishedAt != "" {
		if ts, err := parseFlexibleTime(*form.PublishedAt); err == nil {
			post.PublishedAt = &ts
		}
	}
	if post.Status == models.PostStatusPublish && post.PublishedAt == nil {
		post.PublishedAt = &now
	}
	post.ContentHTML = actions.RenderPostContent(r, site, &post, user.IsAdmin())

	if err := model.Create(r, &post); err != nil {
		return web.Fail(err)
	}
	if len(form.TermIDs) > 0 {
		_ = actions.SyncPostTerms(r, &post, form.TermIDs)
	}
	_, _ = actions.CreateRevision(r, &post, user.ID, false)
	_ = options.PurgePageCache(r, site.ID)

	triggerPostLifecycle(r, &post)

	inertia.Flash(r, "toast", "Entry saved.")
	return web.RedirectRoute("admin.posts.edit", "post", post.ID)
}

func PostsEdit(r *web.Request) *web.Response {
	site := activeSite(r)
	postID, err := r.PathInt("post")
	if err != nil {
		return web.Fail(err)
	}
	post, err := model.Query[models.Post]().
		WhereEq("site_id", site.ID).
		With("author", "terms", "featured_media", "locked_by_user").
		Find(r, postID)
	if err != nil {
		return web.Fail(err)
	}
	if err := auth.Authorize(r, models.UpdatePost(&post)); err != nil {
		return web.Fail(err)
	}

	user := models.CurrentUser(r)
	_, _ = actions.AcquirePostLock(r, &post, user, false)
	// Reload lock user info cleanly.
	revisions, _ := model.Query[models.PostRevision]().
		WhereEq("post_id", post.ID).
		With("author").
		OrderByDesc("created_at").
		Limit(25).
		Get(r)

	termIDs := make([]int64, 0, len(post.Terms))
	for _, t := range post.Terms {
		termIDs = append(termIDs, t.ID)
	}

	lockPayload := func(ctx context.Context) (map[string]any, error) {
		fresh, err := model.Query[models.Post]().With("locked_by_user").Find(ctx, post.ID)
		if err != nil {
			return nil, err
		}
		name := ""
		if fresh.LockedByUser != nil {
			name = fresh.LockedByUser.Name
		}
		return map[string]any{
			"locked_by":   fresh.LockedBy,
			"locked_name": name,
			"locked_at":   fresh.LockedAt,
		}, nil
	}

	return inertia.Render("Admin/Posts/Editor", inertia.Props{
		"post":            post,
		"postLock":        inertia.Lazy(lockPayload).Live(events.PostLockUpdated{PostID: post.ID}),
		"blockCatalog":    editorBlockCatalog(r),
		"taxonomies":      loadSiteTaxonomies(r, site.ID),
		"media":           loadSiteMedia(r, site.ID),
		"revisions":       revisions,
		"selectedTermIDs": termIDs,
	})
}

func PostsUpdate(r *web.Request) *web.Response {
	site := activeSite(r)
	postID, err := r.PathInt("post")
	if err != nil {
		return web.Fail(err)
	}
	post, err := model.Query[models.Post]().WhereEq("site_id", site.ID).Find(r, postID)
	if err != nil {
		return web.Fail(err)
	}
	if err := auth.Authorize(r, models.UpdatePost(&post)); err != nil {
		return web.Fail(err)
	}

	form, err := r.Validate[SavePostForm]()
	if err != nil {
		return web.Fail(err)
	}

	user := models.CurrentUser(r)
	prevStatus := post.Status
	oldSlug := post.Slug

	newStatus := form.Status
	if newStatus == "" {
		newStatus = post.Status
	}
	if (newStatus == models.PostStatusPublish || newStatus == models.PostStatusFuture) && !user.Can(models.CapPublishPosts) {
		newStatus = models.PostStatusPending
	}

	slugSeed := form.Slug
	if slugSeed == "" {
		slugSeed = form.Title
	}
	newSlug, err := actions.EnsureUniqueSlug(r, site.ID, post.PostType, slugSeed, post.ID)
	if err != nil {
		return web.Fail(err)
	}

	post.Title = form.Title
	post.Slug = newSlug
	actions.RecordSlugHistory(&post, oldSlug)
	post.Excerpt = form.Excerpt
	post.Status = newStatus
	post.Template = form.Template
	post.FeaturedMediaID = form.FeaturedMediaID
	if form.CommentStatus != "" {
		post.CommentStatus = form.CommentStatus
	}
	post.ContentBlocks = db.JSON[[]models.BlockNode]{V: form.ContentBlocks}
	if form.Meta != nil {
		if post.Meta.V == nil {
			post.Meta.V = map[string]any{}
		}
		for k, v := range form.Meta {
			post.Meta.V[k] = v
		}
	}
	post.SEO = db.JSON[models.PostSEO]{V: form.SEO}

	now := date.Now(r)
	if form.PublishedAt != nil && *form.PublishedAt != "" {
		if ts, err := parseFlexibleTime(*form.PublishedAt); err == nil {
			post.PublishedAt = &ts
		}
	}
	if post.Status == models.PostStatusPublish && post.PublishedAt == nil {
		post.PublishedAt = &now
	}
	if post.Status == models.PostStatusTrash && post.TrashedAt == nil {
		post.TrashedAt = &now
	} else if post.Status != models.PostStatusTrash {
		post.TrashedAt = nil
	}

	post.ContentHTML = actions.RenderPostContent(r, site, &post, user.IsAdmin())

	if err := model.Save(r, &post); err != nil {
		return web.Fail(err)
	}
	if form.TermIDs != nil {
		_ = actions.SyncPostTerms(r, &post, form.TermIDs)
	}
	_, _ = actions.CreateRevision(r, &post, user.ID, false)
	_ = options.PurgePageCache(r, site.ID)

	if prevStatus != post.Status || post.Status == models.PostStatusFuture {
		triggerPostLifecycle(r, &post)
	}

	inertia.Flash(r, "toast", "Changes saved.")
	return web.RedirectRoute("admin.posts.edit", "post", post.ID)
}

func PostsDestroy(r *web.Request) *web.Response {
	site := activeSite(r)
	postID, err := r.PathInt("post")
	if err != nil {
		return web.Fail(err)
	}
	post, err := model.Query[models.Post]().WhereEq("site_id", site.ID).Find(r, postID)
	if err != nil {
		return web.Fail(err)
	}
	if err := auth.Authorize(r, models.DeletePost(&post)); err != nil {
		return web.Fail(err)
	}

	if post.Status != models.PostStatusTrash {
		now := date.Now(r)
		post.Status = models.PostStatusTrash
		post.TrashedAt = &now
		if err := model.Save(r, &post); err != nil {
			return web.Fail(err)
		}
		inertia.Flash(r, "toast", "Moved to trash.")
	} else {
		if err := model.Delete(r, &post); err != nil {
			return web.Fail(err)
		}
		inertia.Flash(r, "toast", "Permanently deleted.")
	}
	_ = options.PurgePageCache(r, site.ID)
	return web.Redirect("/admin/posts?type=" + post.PostType)
}

type AutosaveForm struct {
	Title         string             `json:"title"`
	Excerpt       string             `json:"excerpt"`
	ContentBlocks []models.BlockNode `json:"content_blocks"`
}

func PostsAutosave(r *web.Request) *web.Response {
	site := activeSite(r)
	postID, err := r.PathInt("post")
	if err != nil {
		return web.Fail(err)
	}
	post, err := model.Query[models.Post]().WhereEq("site_id", site.ID).Find(r, postID)
	if err != nil {
		return web.Fail(err)
	}
	if err := auth.Authorize(r, models.UpdatePost(&post)); err != nil {
		return web.Fail(err)
	}
	form, err := r.Bind[AutosaveForm]()
	if err != nil {
		return web.Fail(err)
	}

	snapshot := post
	if form.Title != "" {
		snapshot.Title = form.Title
	}
	snapshot.Excerpt = form.Excerpt
	snapshot.ContentBlocks = db.JSON[[]models.BlockNode]{V: form.ContentBlocks}

	rev, err := actions.CreateRevision(r, &snapshot, models.CurrentUser(r).ID, true)
	if err != nil {
		return web.Fail(err)
	}
	return web.JSON(map[string]any{"revision_id": rev.ID, "saved_at": rev.UpdatedAt})
}

type LockForm struct {
	TakeOver bool `json:"take_over"`
	Release  bool `json:"release"`
}

func PostsLock(r *web.Request) *web.Response {
	site := activeSite(r)
	postID, err := r.PathInt("post")
	if err != nil {
		return web.Fail(err)
	}
	post, err := model.Query[models.Post]().WhereEq("site_id", site.ID).Find(r, postID)
	if err != nil {
		return web.Fail(err)
	}
	if err := auth.Authorize(r, models.UpdatePost(&post)); err != nil {
		return web.Fail(err)
	}
	form, _ := r.Bind[LockForm]()
	user := models.CurrentUser(r)

	if form.Release {
		if err := actions.ReleasePostLock(r, &post, user.ID, user.IsAdmin()); err != nil {
			return web.Fail(err)
		}
		return web.NoContent()
	}

	acquired, err := actions.AcquirePostLock(r, &post, user, form.TakeOver)
	if err != nil {
		return web.Fail(err)
	}
	return web.JSON(map[string]any{"acquired": acquired, "locked_by": post.LockedBy, "locked_at": post.LockedAt})
}

func PostsRestoreRevision(r *web.Request) *web.Response {
	site := activeSite(r)
	postID, err := r.PathInt("post")
	if err != nil {
		return web.Fail(err)
	}
	revID, err := r.PathInt("revision")
	if err != nil {
		return web.Fail(err)
	}
	post, err := model.Query[models.Post]().WhereEq("site_id", site.ID).Find(r, postID)
	if err != nil {
		return web.Fail(err)
	}
	if err := auth.Authorize(r, models.UpdatePost(&post)); err != nil {
		return web.Fail(err)
	}
	rev, err := model.Query[models.PostRevision]().WhereEq("post_id", post.ID).Find(r, revID)
	if err != nil {
		return web.Fail(err)
	}

	user := models.CurrentUser(r)
	post.Title = rev.Title
	post.Excerpt = rev.Excerpt
	post.ContentBlocks = rev.ContentBlocks
	post.ContentHTML = actions.RenderPostContent(r, site, &post, user.IsAdmin())
	if err := model.Save(r, &post); err != nil {
		return web.Fail(err)
	}
	_, _ = actions.CreateRevision(r, &post, user.ID, false)
	_ = options.PurgePageCache(r, site.ID)

	inertia.Flash(r, "toast", "Revision restored.")
	return web.RedirectRoute("admin.posts.edit", "post", post.ID)
}

type ApprovalForm struct {
	Approved bool   `json:"approved"`
	Notes    string `json:"notes"`
}

func PostsReviewDecision(r *web.Request) *web.Response {
	site := activeSite(r)
	postID, err := r.PathInt("post")
	if err != nil {
		return web.Fail(err)
	}
	post, err := model.Query[models.Post]().WhereEq("site_id", site.ID).Find(r, postID)
	if err != nil {
		return web.Fail(err)
	}
	if err := auth.Authorize(r, models.PublishPost(&post)); err != nil {
		return web.Fail(err)
	}
	form, err := r.Bind[ApprovalForm]()
	if err != nil {
		return web.Fail(err)
	}

	resumed, err := workflow.Resume(r, workflows.ApprovalToken(post.ID), workflows.ApprovalDecision{
		Approved:   form.Approved,
		ReviewerID: models.CurrentUser(r).ID,
		Notes:      form.Notes,
	})
	if err != nil {
		return web.Fail(err)
	}
	if resumed == workflow.ResumeNotFound {
		// Fallback when no editorial workflow is active: publish or return to draft directly.
		if form.Approved {
			if err := actions.PublishPostByID(r, site.ID, post.ID); err != nil {
				return web.Fail(err)
			}
		} else {
			post.Status = models.PostStatusDraft
			_ = model.Save(r, &post)
		}
	}

	inertia.Flash(r, "toast", "Editorial review recorded.")
	return web.RedirectRoute("admin.posts.edit", "post", post.ID)
}

func triggerPostLifecycle(r *web.Request, post *models.Post) {
	switch post.Status {
	case models.PostStatusPublish:
		_ = event.Dispatch(r, events.PostPublished{
			SiteID:   post.SiteID,
			PostID:   post.ID,
			PostType: post.PostType,
			Slug:     post.Slug,
			Title:    post.Title,
		})
	case models.PostStatusFuture:
		if post.PublishedAt != nil {
			_, _ = workflow.Start(r, workflows.PublishScheduledPost{
				SiteID:    post.SiteID,
				PostID:    post.ID,
				PublishAt: *post.PublishedAt,
			})
		}
	case models.PostStatusPending:
		_, _ = workflow.Start(r, workflows.EditorialApproval{
			SiteID: post.SiteID,
			PostID: post.ID,
		})
	}
}

func registeredPostTypes(ctx context.Context) []map[string]any {
	list := []map[string]any{
		{"slug": "post", "label": "Posts"},
		{"slug": "page", "label": "Pages"},
		{"slug": "wp_block", "label": "Synced Patterns"},
	}
	for _, pt := range services.From(ctx).Dispatcher.PostTypes() {
		list = append(list, map[string]any{
			"slug":  pt.Slug,
			"label": pt.Label,
		})
	}
	return list
}

func editorBlockCatalog(ctx context.Context) []blocks.BlockDefinition {
	catalog := blocks.CoreCatalog()
	for blkType, pluginID := range services.From(ctx).Dispatcher.RegisteredBlocks() {
		catalog = append(catalog, blocks.BlockDefinition{
			Type:        blkType,
			Title:       blkType,
			Category:    "plugin",
			Description: "Dynamic block rendered via gRPC plugin " + pluginID,
			Dynamic:     true,
			PluginID:    pluginID,
			Defaults:    map[string]any{},
		})
	}
	return catalog
}

func loadSiteTaxonomies(ctx context.Context, siteID int64) []models.Taxonomy {
	list, _ := model.Query[models.Taxonomy]().
		WhereEq("site_id", siteID).
		With("terms").
		OrderBy("id").
		Get(ctx)
	return list
}

func loadSiteMedia(ctx context.Context, siteID int64) []models.Post {
	list, _ := model.Query[models.Post]().
		WhereEq("site_id", siteID).
		WhereEq("post_type", "attachment").
		OrderByDesc("id").
		Limit(40).
		Get(ctx)
	return list
}

func parseFlexibleTime(raw string) (time.Time, error) {
	for _, layout := range []string{time.RFC3339, "2006-01-02T15:04", "2006-01-02 15:04:05"} {
		if ts, err := time.Parse(layout, raw); err == nil {
			return ts.UTC(), nil
		}
	}
	return time.Time{}, http.ErrAbortHandler
}
