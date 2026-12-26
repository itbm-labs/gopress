package admin

import (
	"cmp"
	"context"

	"go.laravel.com/auth"
	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"
	"go.laravel.com/workflow"

	"github.com/itbm-labs/gopress/actions"
	"github.com/itbm-labs/gopress/events"
	"github.com/itbm-labs/gopress/internal/blocks"
	"github.com/itbm-labs/gopress/internal/multisite"
	"github.com/itbm-labs/gopress/internal/permalinks"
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
	if err := auth.Authorize(r, models.RequireCapability(models.CapEditPosts)); err != nil {
		return web.Fail(err)
	}
	site := multisite.Current(r)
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
	// People see only their own entries unless they can edit the entries of others.
	user := models.CurrentUser(r)
	if !user.Can(models.CapEditOthersPosts) {
		q = q.WhereEq("author_id", user.ID)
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
	site := multisite.Current(r)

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
	PublishedAt     string             `json:"published_at"`
	TermIDs         []int64            `json:"term_ids"`
}

func (f *SavePostForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Title, rule.Required, rule.Max(255)),
		rule.Field(&f.Slug, rule.Max(191)),
		rule.Field(&f.Status, rule.In(models.EditablePostStatuses...)),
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

	post, err := actions.CreatePost(r, multisite.Current(r), models.CurrentUser(r), actions.PostInput{
		PostType:        postType,
		Status:          form.Status,
		Title:           form.Title,
		Slug:            form.Slug,
		Excerpt:         form.Excerpt,
		ContentBlocks:   form.ContentBlocks,
		Meta:            form.Meta,
		SEO:             form.SEO,
		Template:        form.Template,
		CommentStatus:   form.CommentStatus,
		FeaturedMediaID: form.FeaturedMediaID,
		PublishedAt:     form.PublishedAt,
		TermIDs:         form.TermIDs,
	})
	if err != nil {
		return web.Fail(err)
	}
	workflows.PostSaved(r, models.Post{}, post)

	inertia.Flash(r, "toast", "Entry saved.")
	return web.RedirectRoute("admin.posts.edit", "post", post.ID)
}

func PostsEdit(r *web.Request) *web.Response {
	site := multisite.Current(r)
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
	site := multisite.Current(r)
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
	before := post
	slug, err := permalinks.UniquePostSlug(r, site.ID, post.PostType, cmp.Or(form.Slug, form.Title), post.ID)
	if err != nil {
		return web.Fail(err)
	}
	if err := actions.SetPostStatus(r, &post, user, cmp.Or(form.Status, post.Status), form.PublishedAt); err != nil {
		return web.Fail(err)
	}

	post.Title = form.Title
	post.Slug = slug
	actions.RecordSlugHistory(&post, before.Slug)
	post.Excerpt = form.Excerpt
	post.Template = form.Template
	post.FeaturedMediaID = form.FeaturedMediaID
	post.CommentStatus = cmp.Or(form.CommentStatus, post.CommentStatus)
	post.SEO = db.JSON[models.PostSEO]{V: form.SEO}
	actions.MergePostMeta(&post, form.Meta)
	actions.SetPostBlocks(r, site, &post, form.ContentBlocks, user.IsAdmin())

	if err := actions.SavePost(r, &post, user, form.TermIDs); err != nil {
		return web.Fail(err)
	}
	workflows.PostSaved(r, before, post)

	inertia.Flash(r, "toast", "Changes saved.")
	return web.RedirectRoute("admin.posts.edit", "post", post.ID)
}

func PostsDestroy(r *web.Request) *web.Response {
	site := multisite.Current(r)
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

	deleted, err := actions.TrashPost(r, &post)
	if err != nil {
		return web.Fail(err)
	}
	if deleted {
		inertia.Flash(r, "toast", "Permanently deleted.")
	} else {
		inertia.Flash(r, "toast", "Moved to trash.")
	}
	return web.Redirect("/admin/posts?type=" + post.PostType)
}

type AutosaveForm struct {
	Title         string             `json:"title"`
	Excerpt       string             `json:"excerpt"`
	ContentBlocks []models.BlockNode `json:"content_blocks"`
}

func PostsAutosave(r *web.Request) *web.Response {
	site := multisite.Current(r)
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

	user := models.CurrentUser(r)
	snapshot := post
	snapshot.Title = cmp.Or(form.Title, post.Title)
	snapshot.Excerpt = form.Excerpt
	actions.SetPostBlocks(r, site, &snapshot, form.ContentBlocks, user.IsAdmin())

	rev, err := actions.CreateRevision(r, &snapshot, user.ID, true)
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
	site := multisite.Current(r)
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
		if err := actions.ReleasePostLock(r, &post, user.ID); err != nil {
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
	site := multisite.Current(r)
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
	rev, err := model.Query[models.PostRevision]().WhereEq("post_id", post.ID).With("author").Find(r, revID)
	if err != nil {
		return web.Fail(err)
	}

	user := models.CurrentUser(r)
	post.Title = rev.Title
	post.Excerpt = rev.Excerpt
	trusted := user.IsAdmin() && rev.Author.IsAdmin()
	actions.SetPostBlocks(r, site, &post, rev.ContentBlocks.V, trusted)
	if err := actions.SavePost(r, &post, user, nil); err != nil {
		return web.Fail(err)
	}

	inertia.Flash(r, "toast", "Revision restored.")
	return web.RedirectRoute("admin.posts.edit", "post", post.ID)
}

type ApprovalForm struct {
	Approved bool   `json:"approved"`
	Notes    string `json:"notes"`
}

func PostsReviewDecision(r *web.Request) *web.Response {
	site := multisite.Current(r)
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

	if post.Status != models.PostStatusPending {
		return web.Invalid("approved", "This post is not waiting for a review.")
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
			if err := model.Update(r, &post, db.Values{"status": models.PostStatusDraft}); err != nil {
				return web.Fail(err)
			}
		}
	}

	inertia.Flash(r, "toast", "Editorial review recorded.")
	return web.RedirectRoute("admin.posts.edit", "post", post.ID)
}

func registeredPostTypes(ctx context.Context) []map[string]any {
	list := []map[string]any{
		{"slug": "post", "label": "Posts"},
		{"slug": "page", "label": "Pages"},
		{"slug": "wp_block", "label": "Synced Patterns"},
	}
	for _, pt := range services.From(ctx).Dispatcher.PostTypes(multisite.Current(ctx).ID) {
		list = append(list, map[string]any{
			"slug":  pt.Slug,
			"label": pt.Label,
		})
	}
	return list
}

func editorBlockCatalog(ctx context.Context) []blocks.BlockDefinition {
	catalog := blocks.CoreCatalog()
	for blkType, pluginID := range services.From(ctx).Dispatcher.RegisteredBlocks(multisite.Current(ctx).ID) {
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
