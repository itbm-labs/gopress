package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"

	laravel "go.laravel.com"
	"go.laravel.com/auth"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/event"
	"go.laravel.com/model"
	"go.laravel.com/queue"
	"go.laravel.com/search"
	"go.laravel.com/storage"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"github.com/itbm-labs/gopress/actions"
	"github.com/itbm-labs/gopress/events"
	pb "github.com/itbm-labs/gopress/gen/plugin/v1"
	"github.com/itbm-labs/gopress/internal/blocks"
	"github.com/itbm-labs/gopress/internal/multisite"
	"github.com/itbm-labs/gopress/internal/options"
	"github.com/itbm-labs/gopress/internal/permalinks"
	"github.com/itbm-labs/gopress/jobs"
	"github.com/itbm-labs/gopress/models"
	"github.com/itbm-labs/gopress/services"
)

func activeSite(ctx context.Context) models.Site {
	if s, ok := multisite.FromContext(ctx); ok && s.ID > 0 {
		return s
	}
	s, _ := model.Query[models.Site]().OrderByDesc("is_primary").OrderBy("id").First(ctx)
	return s
}

// AuthenticateToken is a stateless Bearer token guard authenticating WordPress-style Application Passwords.
func AuthenticateToken(r *web.Request) (*models.User, error) {
	token := r.BearerToken()
	if token == "" {
		return nil, nil
	}
	sum := sha256.Sum256([]byte(token))
	hashHex := hex.EncodeToString(sum[:])

	rec, err := model.Query[models.ApplicationPassword]().
		WhereEq("token_hash", hashHex).
		With("user").
		First(r)
	if err != nil {
		return auth.Found((*models.User)(nil), err)
	}
	now := date.Now(r)
	if rec.ExpiresAt != nil && rec.ExpiresAt.Before(now) {
		return nil, nil
	}
	_, _ = db.Table("application_passwords").WhereEq("id", rec.ID).Update(r, db.Values{"last_used_at": now})
	return rec.User, nil
}

// optionalBearerUser inspects an optional Bearer token on public read routes without
// panicking when no auth middleware is attached to the route.
func optionalBearerUser(r *web.Request) *models.User {
	if r.BearerToken() == "" {
		return nil
	}
	u, err := AuthenticateToken(r)
	if err != nil {
		return nil
	}
	return u
}

func Version(*web.Request) *web.Response {
	return web.JSON(map[string]string{
		"name":    "GoPress",
		"version": "1.0.0",
		"laravel": laravel.Version,
	})
}

func SiteInfo(r *web.Request) *web.Response {
	site := activeSite(r)
	themeMeta, _ := services.From(r).Themes.LoadTheme(site.ActiveTheme)
	return web.JSON(map[string]any{
		"site":  site,
		"theme": themeMeta,
	})
}

func PostsIndex(r *web.Request) *web.Response {
	site := activeSite(r)
	var filters struct {
		Type     string `json:"type"`
		Status   string `json:"status"`
		PerPage  int    `json:"per_page"`
		AuthorID int64  `json:"author_id"`
	}
	_ = r.QueryInto(&filters)
	if filters.Type == "" {
		filters.Type = "post"
	}
	perPage := filters.PerPage
	if perPage <= 0 || perPage > 100 {
		perPage = 20
	}

	q := model.Query[models.Post]().
		WhereEq("site_id", site.ID).
		WhereEq("post_type", filters.Type).
		With("author", "terms", "featured_media")

	// Unauthenticated callers can only read published content.
	user := optionalBearerUser(r)
	if user != nil && user.Can(models.CapEditPosts) && filters.Status != "" {
		q = q.WhereEq("status", filters.Status)
	} else {
		q = q.WhereEq("status", models.PostStatusPublish)
	}
	if filters.AuthorID > 0 {
		q = q.WhereEq("author_id", filters.AuthorID)
	}

	posts, err := q.OrderByDesc("published_at").OrderByDesc("id").Paginate(r, r.Page(perPage))
	if err != nil {
		return web.Fail(err)
	}
	return web.JSON(posts)
}

func PagesIndex(r *web.Request) *web.Response {
	site := activeSite(r)
	pages, err := model.Query[models.Post]().
		WhereEq("site_id", site.ID).
		WhereEq("post_type", "page").
		WhereEq("status", models.PostStatusPublish).
		With("author", "featured_media").
		OrderBy("menu_order").
		OrderBy("id").
		Paginate(r, r.Page(20))
	if err != nil {
		return web.Fail(err)
	}
	return web.JSON(pages)
}

func PostsShow(r *web.Request) *web.Response {
	site := activeSite(r)
	id, err := r.PathInt("post")
	if err != nil {
		return web.Fail(err)
	}
	post, err := model.Query[models.Post]().
		WhereEq("site_id", site.ID).
		With("author", "terms", "featured_media").
		Find(r, id)
	if err != nil {
		return web.Fail(err)
	}
	if post.Status != models.PostStatusPublish {
		user := optionalBearerUser(r)
		if user == nil || (user.ID != post.AuthorID && !user.Can(models.CapEditOthersPosts)) {
			return web.Abort(http.StatusNotFound)
		}
	}
	return web.JSON(post)
}

type StorePostInput struct {
	PostType      string             `json:"post_type"`
	Status        models.PostStatus  `json:"status"`
	Title         string             `json:"title"`
	Slug          string             `json:"slug"`
	Excerpt       string             `json:"excerpt"`
	ContentBlocks []models.BlockNode `json:"content_blocks"`
	Meta          map[string]any     `json:"meta"`
	SEO           models.PostSEO     `json:"seo"`
	TermIDs       []int64            `json:"term_ids"`
}

func (f *StorePostInput) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Title, rule.Required, rule.Max(255)),
		rule.Field(&f.Slug, rule.Max(191)),
	)
}

func PostsStore(r *web.Request) *web.Response {
	form, err := r.Validate[StorePostInput]()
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
	site := activeSite(r)
	user := models.CurrentUser(r)

	status := form.Status
	if status == "" {
		status = models.PostStatusDraft
	}
	if status == models.PostStatusPublish && !user.Can(models.CapPublishPosts) {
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
	meta := form.Meta
	if meta == nil {
		meta = map[string]any{}
	}

	post := models.Post{
		SiteID:        site.ID,
		AuthorID:      user.ID,
		PostType:      postType,
		Status:        status,
		Slug:          slug,
		Title:         form.Title,
		Excerpt:       form.Excerpt,
		ContentBlocks: db.JSON[[]models.BlockNode]{V: form.ContentBlocks},
		Meta:          db.JSON[map[string]any]{V: meta},
		SEO:           db.JSON[models.PostSEO]{V: form.SEO},
		CommentStatus: "open",
	}
	if post.Status == models.PostStatusPublish {
		now := date.Now(r)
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

	if post.Status == models.PostStatusPublish {
		_ = event.Dispatch(r, events.PostPublished{
			SiteID:   site.ID,
			PostID:   post.ID,
			PostType: post.PostType,
			Slug:     post.Slug,
			Title:    post.Title,
		})
	}
	return web.Created(post)
}

// PatchPostInput uses Laravel Go's validation.Sometimes[T] so PATCH requests distinguish
// omitted fields from explicit zero/empty updates.
type PatchPostInput struct {
	Title         validation.Sometimes[string]             `json:"title"`
	Slug          validation.Sometimes[string]             `json:"slug"`
	Excerpt       validation.Sometimes[string]             `json:"excerpt"`
	Status        validation.Sometimes[models.PostStatus]  `json:"status"`
	ContentBlocks validation.Sometimes[[]models.BlockNode] `json:"content_blocks"`
	Meta          validation.Sometimes[map[string]any]     `json:"meta"`
	SEO           validation.Sometimes[models.PostSEO]     `json:"seo"`
	TermIDs       validation.Sometimes[[]int64]            `json:"term_ids"`
}

func (f *PatchPostInput) Rules() validation.Rules {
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

func PostsUpdate(r *web.Request) *web.Response {
	site := activeSite(r)
	id, err := r.PathInt("post")
	if err != nil {
		return web.Fail(err)
	}
	post, err := model.Query[models.Post]().WhereEq("site_id", site.ID).Find(r, id)
	if err != nil {
		return web.Fail(err)
	}
	if err := auth.Authorize(r, models.UpdatePost(&post)); err != nil {
		return web.Fail(err)
	}
	form, err := r.Validate[PatchPostInput]()
	if err != nil {
		return web.Fail(err)
	}

	user := models.CurrentUser(r)
	if v, ok := form.Title.Get(); ok {
		post.Title = v
	}
	if v, ok := form.Slug.Get(); ok && v != "" {
		oldSlug := post.Slug
		unique, err := actions.EnsureUniqueSlug(r, site.ID, post.PostType, v, post.ID)
		if err != nil {
			return web.Fail(err)
		}
		post.Slug = unique
		actions.RecordSlugHistory(&post, oldSlug)
	}
	if v, ok := form.Excerpt.Get(); ok {
		post.Excerpt = v
	}
	if v, ok := form.Status.Get(); ok {
		if v == models.PostStatusPublish && !user.Can(models.CapPublishPosts) {
			v = models.PostStatusPending
		}
		post.Status = v
		if v == models.PostStatusPublish && post.PublishedAt == nil {
			now := date.Now(r)
			post.PublishedAt = &now
		}
	}
	if v, ok := form.ContentBlocks.Get(); ok {
		post.ContentBlocks = db.JSON[[]models.BlockNode]{V: v}
		post.ContentHTML = actions.RenderPostContent(r, site, &post, user.IsAdmin())
	}
	if v, ok := form.Meta.Get(); ok {
		if post.Meta.V == nil {
			post.Meta.V = map[string]any{}
		}
		for k, val := range v {
			post.Meta.V[k] = val
		}
	}
	if v, ok := form.SEO.Get(); ok {
		post.SEO = db.JSON[models.PostSEO]{V: v}
	}

	if err := model.Save(r, &post); err != nil {
		return web.Fail(err)
	}
	if ids, ok := form.TermIDs.Get(); ok {
		_ = actions.SyncPostTerms(r, &post, ids)
	}
	_, _ = actions.CreateRevision(r, &post, user.ID, false)
	_ = options.PurgePageCache(r, site.ID)

	return web.JSON(post)
}

func PostsDestroy(r *web.Request) *web.Response {
	site := activeSite(r)
	id, err := r.PathInt("post")
	if err != nil {
		return web.Fail(err)
	}
	post, err := model.Query[models.Post]().WhereEq("site_id", site.ID).Find(r, id)
	if err != nil {
		return web.Fail(err)
	}
	if err := auth.Authorize(r, models.DeletePost(&post)); err != nil {
		return web.Fail(err)
	}
	if err := model.Delete(r, &post); err != nil {
		return web.Fail(err)
	}
	_ = options.PurgePageCache(r, site.ID)
	return web.NoContent()
}

func TypesIndex(r *web.Request) *web.Response {
	types := []map[string]any{
		{"slug": "post", "label": "Posts", "public": true, "has_archive": true},
		{"slug": "page", "label": "Pages", "public": true, "has_archive": false},
		{"slug": "attachment", "label": "Media", "public": true, "has_archive": false},
	}
	for _, pt := range services.From(r).Dispatcher.PostTypes() {
		types = append(types, map[string]any{
			"slug":         pt.Slug,
			"label":        pt.Label,
			"public":       pt.Public,
			"has_archive":  pt.HasArchive,
			"rewrite_slug": pt.RewriteSlug,
		})
	}
	return web.JSON(types)
}

func TaxonomiesIndex(r *web.Request) *web.Response {
	site := activeSite(r)
	rows, err := model.Query[models.Taxonomy]().WhereEq("site_id", site.ID).OrderBy("id").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	return web.JSON(rows)
}

func TermsIndex(r *web.Request) *web.Response {
	site := activeSite(r)
	var filters struct {
		Taxonomy string `json:"taxonomy"`
	}
	_ = r.QueryInto(&filters)

	q := model.Query[models.Term]().WhereEq("site_id", site.ID).With("taxonomy")
	if filters.Taxonomy != "" {
		if tax, err := model.Query[models.Taxonomy]().WhereEq("site_id", site.ID).WhereEq("slug", filters.Taxonomy).First(r); err == nil {
			q = q.WhereEq("taxonomy_id", tax.ID)
		}
	}
	rows, err := q.OrderBy("name").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	return web.JSON(rows)
}

type StoreTermInput struct {
	TaxonomyID  int64  `json:"taxonomy_id"`
	Name        string `json:"name"`
	Slug        string `json:"slug"`
	Description string `json:"description"`
}

func (f *StoreTermInput) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.TaxonomyID, rule.Required, model.Exists[models.Taxonomy]()),
		rule.Field(&f.Name, rule.Required, rule.Max(120)),
	)
}

func TermsStore(r *web.Request) *web.Response {
	if err := auth.Authorize(r, models.ManageTaxonomies()); err != nil {
		return web.Fail(err)
	}
	form, err := r.Validate[StoreTermInput]()
	if err != nil {
		return web.Fail(err)
	}
	site := activeSite(r)
	slug := form.Slug
	if slug == "" {
		slug = permalinks.Slugify(form.Name)
	}
	term := models.Term{
		SiteID:      site.ID,
		TaxonomyID:  form.TaxonomyID,
		Name:        form.Name,
		Slug:        slug,
		Description: form.Description,
		Meta:        db.JSON[map[string]any]{V: map[string]any{}},
	}
	if err := model.Create(r, &term); err != nil {
		return web.Fail(err)
	}
	return web.Created(term)
}

func TermsDestroy(r *web.Request) *web.Response {
	if err := auth.Authorize(r, models.ManageTaxonomies()); err != nil {
		return web.Fail(err)
	}
	site := activeSite(r)
	id, err := r.PathInt("term")
	if err != nil {
		return web.Fail(err)
	}
	term, err := model.Query[models.Term]().WhereEq("site_id", site.ID).Find(r, id)
	if err != nil {
		return web.Fail(err)
	}
	if err := model.Delete(r, &term); err != nil {
		return web.Fail(err)
	}
	return web.NoContent()
}

func MediaIndex(r *web.Request) *web.Response {
	site := activeSite(r)
	rows, err := model.Query[models.Post]().
		WhereEq("site_id", site.ID).
		WhereEq("post_type", "attachment").
		OrderByDesc("id").
		Paginate(r, r.Page(24))
	if err != nil {
		return web.Fail(err)
	}
	return web.JSON(rows)
}

type MediaUploadInput struct {
	File    *web.Upload `json:"file"`
	Title   string      `json:"title"`
	AltText string      `json:"alt_text"`
}

func (f *MediaUploadInput) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.File, rule.Required, rule.Max(20480)),
	)
}

func MediaStore(r *web.Request) *web.Response {
	if err := auth.Authorize(r, models.RequireCapability(models.CapUploadFiles)); err != nil {
		return web.Fail(err)
	}
	form, err := r.Validate[MediaUploadInput]()
	if err != nil {
		return web.Fail(err)
	}
	site := activeSite(r)
	disk := storage.Use("public")
	storedPath, err := form.File.Store(r, disk, multisite.MediaPrefix(site.ID))
	if err != nil {
		return web.Fail(err)
	}
	urlStr, _ := disk.URL(r, storedPath)
	title := form.Title
	if title == "" {
		title = strings.TrimSuffix(form.File.Name, filepath.Ext(form.File.Name))
	}
	slug, _ := actions.EnsureUniqueSlug(r, site.ID, "attachment", title, 0)
	att := models.Post{
		SiteID:        site.ID,
		AuthorID:      models.CurrentUser(r).ID,
		PostType:      "attachment",
		Status:        models.PostStatusPublish,
		Slug:          slug,
		Title:         title,
		MimeType:      form.File.ContentType(),
		ContentBlocks: db.JSON[[]models.BlockNode]{V: []models.BlockNode{}},
		Meta: db.JSON[map[string]any]{V: map[string]any{
			"disk":       "public",
			"path":       storedPath,
			"url":        urlStr,
			"size_bytes": form.File.Size,
			"alt_text":   form.AltText,
		}},
		SEO:           db.JSON[models.PostSEO]{V: models.PostSEO{}},
		CommentStatus: "closed",
	}
	if err := model.Create(r, &att); err != nil {
		return web.Fail(err)
	}
	_, _ = queue.Dispatch(r, jobs.ProcessMediaAttachment{Attachment: att})
	return web.Created(att)
}

func MediaDestroy(r *web.Request) *web.Response {
	if err := auth.Authorize(r, models.RequireCapability(models.CapUploadFiles)); err != nil {
		return web.Fail(err)
	}
	site := activeSite(r)
	id, err := r.PathInt("media")
	if err != nil {
		return web.Fail(err)
	}
	att, err := model.Query[models.Post]().WhereEq("site_id", site.ID).WhereEq("post_type", "attachment").Find(r, id)
	if err != nil {
		return web.Fail(err)
	}
	if p := att.MetaString("path"); p != "" {
		_ = storage.Use("public").Delete(r, p)
	}
	if err := model.Delete(r, &att); err != nil {
		return web.Fail(err)
	}
	return web.NoContent()
}

func CommentsIndex(r *web.Request) *web.Response {
	site := activeSite(r)
	var filters struct {
		PostID int64 `json:"post_id"`
	}
	_ = r.QueryInto(&filters)

	q := model.Query[models.Comment]().
		WhereEq("site_id", site.ID).
		WhereEq("status", models.CommentStatusApproved)
	if filters.PostID > 0 {
		q = q.WhereEq("post_id", filters.PostID)
	}
	rows, err := q.OrderBy("created_at").Paginate(r, r.Page(30))
	if err != nil {
		return web.Fail(err)
	}
	return web.JSON(rows)
}

type StoreCommentInput struct {
	PostID      int64  `json:"post_id"`
	ParentID    *int64 `json:"parent_id"`
	AuthorName  string `json:"author_name"`
	AuthorEmail string `json:"author_email" transform:"lowercase"`
	Content     string `json:"content"`
}

func (f *StoreCommentInput) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.PostID, rule.Required, model.Exists[models.Post]()),
		rule.Field(&f.AuthorName, rule.Required, rule.Max(120)),
		rule.Field(&f.AuthorEmail, rule.Required, rule.Email),
		rule.Field(&f.Content, rule.Required, rule.Min(2), rule.Max(5000)),
	)
}

func CommentsStore(r *web.Request) *web.Response {
	form, err := r.Validate[StoreCommentInput]()
	if err != nil {
		return web.Fail(err)
	}
	site := activeSite(r)
	status := models.CommentStatusApproved
	if site.CommentModeration {
		status = models.CommentStatusPending
	}
	var uid *int64
	if u := models.CurrentUser(r); u != nil {
		id := u.ID
		uid = &id
	}
	c := models.Comment{
		SiteID:      site.ID,
		PostID:      form.PostID,
		ParentID:    form.ParentID,
		UserID:      uid,
		AuthorName:  form.AuthorName,
		AuthorEmail: form.AuthorEmail,
		Content:     blocks.SanitizeCommentHTML(form.Content),
		Status:      status,
		Meta:        db.JSON[map[string]any]{V: map[string]any{}},
	}
	if err := model.Create(r, &c); err != nil {
		return web.Fail(err)
	}
	_ = actions.RefreshPostCommentCount(r, c.PostID)
	return web.Created(c)
}

func CommentsUpdate(r *web.Request) *web.Response {
	if err := auth.Authorize(r, models.ModerateComments()); err != nil {
		return web.Fail(err)
	}
	site := activeSite(r)
	id, err := r.PathInt("comment")
	if err != nil {
		return web.Fail(err)
	}
	c, err := model.Query[models.Comment]().WhereEq("site_id", site.ID).Find(r, id)
	if err != nil {
		return web.Fail(err)
	}
	var body struct {
		Status  validation.Sometimes[models.CommentStatus] `json:"status"`
		Content validation.Sometimes[string]               `json:"content"`
	}
	if err := r.ValidateInto(&body,
		rule.Field(&body.Status, rule.In(models.CommentStatusApproved, models.CommentStatusPending, models.CommentStatusSpam, models.CommentStatusTrash)),
	); err != nil {
		return web.Fail(err)
	}
	if st, ok := body.Status.Get(); ok {
		c.Status = st
	}
	if content, ok := body.Content.Get(); ok {
		c.Content = blocks.SanitizeCommentHTML(content)
	}
	if err := model.Save(r, &c); err != nil {
		return web.Fail(err)
	}
	_ = actions.RefreshPostCommentCount(r, c.PostID)
	return web.JSON(c)
}

func CommentsDestroy(r *web.Request) *web.Response {
	if err := auth.Authorize(r, models.ModerateComments()); err != nil {
		return web.Fail(err)
	}
	site := activeSite(r)
	id, err := r.PathInt("comment")
	if err != nil {
		return web.Fail(err)
	}
	c, err := model.Query[models.Comment]().WhereEq("site_id", site.ID).Find(r, id)
	if err != nil {
		return web.Fail(err)
	}
	postID := c.PostID
	if err := model.Delete(r, &c); err != nil {
		return web.Fail(err)
	}
	_ = actions.RefreshPostCommentCount(r, postID)
	return web.NoContent()
}

func MenusIndex(r *web.Request) *web.Response {
	site := activeSite(r)
	rows, err := model.Query[models.Menu]().WhereEq("site_id", site.ID).OrderBy("id").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	return web.JSON(rows)
}

func SearchIndex(r *web.Request) *web.Response {
	site := activeSite(r)
	var q struct {
		Q string `json:"q"`
	}
	_ = r.QueryInto(&q)
	if strings.TrimSpace(q.Q) == "" {
		return web.JSON([]models.Post{})
	}
	rows, err := search.Query[models.Post](strings.TrimSpace(q.Q)).
		WhereEq("site_id", site.ID).
		WhereEq("status", models.PostStatusPublish).
		With("author", "terms").
		Limit(25).
		Get(r)
	if err != nil {
		return web.Fail(err)
	}
	return web.JSON(rows)
}

func UsersMe(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	return web.JSON(map[string]any{
		"user":         user,
		"capabilities": user.EffectiveCapabilities(),
	})
}

func UsersIndex(r *web.Request) *web.Response {
	if err := auth.Authorize(r, models.ManageUsers()); err != nil {
		return web.Fail(err)
	}
	users, err := model.Query[models.User]().OrderBy("id").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	return web.JSON(users)
}

func SettingsShow(r *web.Request) *web.Response {
	if err := auth.Authorize(r, models.ManageSiteOptions()); err != nil {
		return web.Fail(err)
	}
	site := activeSite(r)
	opts, _ := options.Autoload(r, site.ID)
	return web.JSON(map[string]any{
		"site":    site,
		"options": opts,
	})
}

func SettingsUpdate(r *web.Request) *web.Response {
	if err := auth.Authorize(r, models.ManageSiteOptions()); err != nil {
		return web.Fail(err)
	}
	var body struct {
		Name               validation.Sometimes[string] `json:"name"`
		Tagline            validation.Sometimes[string] `json:"tagline"`
		PermalinkStructure validation.Sometimes[string] `json:"permalink_structure"`
		PostsPerPage       validation.Sometimes[int]    `json:"posts_per_page"`
	}
	if err := r.ValidateInto(&body,
		rule.Field(&body.Name, rule.Required, rule.Max(191)),
		rule.Field(&body.PostsPerPage, rule.Between(1, 100)),
	); err != nil {
		return web.Fail(err)
	}
	site := activeSite(r)
	if v, ok := body.Name.Get(); ok {
		site.Name = v
	}
	if v, ok := body.Tagline.Get(); ok {
		site.Tagline = v
	}
	if v, ok := body.PermalinkStructure.Get(); ok {
		site.PermalinkStructure = v
	}
	if v, ok := body.PostsPerPage.Get(); ok {
		site.PostsPerPage = v
	}
	if err := model.Save(r, &site); err != nil {
		return web.Fail(err)
	}
	_ = multisite.InvalidateSitesCache(r)
	_ = options.PurgePageCache(r, site.ID)
	return web.JSON(site)
}

// PluginProxy delegates /api/v1/plugins/{plugin}/{path...} to an active gRPC plugin's HandleHTTP RPC.
func PluginProxy(r *web.Request) *web.Response {
	site := activeSite(r)
	pluginID := r.PathValue("plugin")
	subPath := "/" + strings.TrimPrefix(r.PathValue("path"), "/")

	headers := make(map[string]string, len(r.Header))
	for k, vals := range r.Header {
		if len(vals) > 0 && !strings.EqualFold(k, "Authorization") && !strings.EqualFold(k, "Cookie") {
			headers[k] = vals[0]
		}
	}
	bodyBytes, _ := io.ReadAll(io.LimitReader(r.Body, 4<<20))

	reqCtx := &pb.RequestContext{
		SiteId:      strconv.FormatInt(site.ID, 10),
		Locale:      site.Locale,
		CurrentPath: r.URL.Path,
	}
	if u := optionalBearerUser(r); u != nil {
		reqCtx.UserId = strconv.FormatInt(u.ID, 10)
	}

	resp, found, err := services.From(r).Dispatcher.HandleHTTP(r, pluginID, &pb.PluginHTTPRequest{
		Context: reqCtx,
		Method:  r.Method,
		Path:    subPath,
		Headers: headers,
		Body:    bodyBytes,
	})
	if err != nil {
		return web.Fail(err)
	}
	if !found {
		return web.Abort(http.StatusNotFound)
	}

	statusCode := int(resp.GetStatusCode())
	if statusCode == 0 {
		statusCode = http.StatusOK
	}
	out := web.Text(string(resp.GetBody())).WithStatus(statusCode)
	for k, v := range resp.GetHeaders() {
		out = out.WithHeader(k, v)
	}
	return out
}
