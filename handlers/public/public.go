package public

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/event"
	"go.laravel.com/model"
	"go.laravel.com/search"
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
	"github.com/itbm-labs/gopress/internal/seo"
	"github.com/itbm-labs/gopress/internal/themes"
	"github.com/itbm-labs/gopress/models"
	"github.com/itbm-labs/gopress/services"
)

// Home renders the front page (either static homepage or paginated blog index)
// and also resolves plain permalinks (/?p=123 or /?page_id=45).
func Home(r *web.Request) *web.Response {
	site := activeSite(r)
	if site.ID == 0 {
		return web.HTML("<h1>GoPress</h1><p>No site configured yet. Run <code>./gopress migrate && ./gopress db:seed</code>.</p>")
	}

	// Plain permalink support (?p=123 or ?page_id=45).
	if r.URL.Query().Get("p") != "" || r.URL.Query().Get("page_id") != "" {
		return ResolvePermalink(r)
	}

	// Serve anonymous full-page cache when visitor is a guest with no flash notice.
	if models.CurrentUser(r) == nil && r.Session().Get("status") == nil {
		if entry, ok := options.GetCachedPage(r, site.ID, r.URL.RequestURI()); ok {
			return web.HTML(entry.HTML).
				WithStatus(entry.Status).
				WithHeader("X-GoPress-Cache", "HIT")
		}
	}

	// Static homepage mode.
	if site.Settings.V.HomepageMode == "page" && site.Settings.V.HomepagePostID > 0 {
		page, err := model.Query[models.Post]().
			WhereEq("site_id", site.ID).
			WhereEq("status", models.PostStatusPublish).
			With("author", "terms", "featured_media").
			Find(r, site.Settings.V.HomepagePostID)
		if err == nil {
			return renderSingle(r, site, page, themes.FrontPageCandidates())
		}
	}

	perPage := site.PostsPerPage
	if perPage <= 0 {
		perPage = 10
	}
	paginator, err := model.Query[models.Post]().
		WhereEq("site_id", site.ID).
		WhereEq("post_type", "post").
		WhereEq("status", models.PostStatusPublish).
		With("author", "terms").
		OrderByDesc("published_at").
		OrderByDesc("id").
		Paginate(r, r.Page(perPage))
	if err != nil {
		return web.Fail(err)
	}

	data := baseTemplateData(r, site)
	data.Meta = seo.BuildSiteMeta(r.Root(), site, site.Name, site.Tagline, "/")
	data.Posts = paginator.Items()
	data.Page = paginator.CurrentPage()
	data.TotalPages = paginator.LastPage()
	data.HasPrev = paginator.PreviousPageURL() != ""
	data.HasNext = paginator.NextPageURL() != ""
	data.PrevURL = paginator.PreviousPageURL()
	data.NextURL = paginator.NextPageURL()

	return renderThemeResponse(r, site, themes.FrontPageCandidates(), data, http.StatusOK, true)
}

// ResolvePermalink matches dynamic WordPress permalink structures, handles 301 canonical
// redirects on old slugs or trailing-slash mismatches, or renders the theme's 404.html.
func ResolvePermalink(r *web.Request) *web.Response {
	site := activeSite(r)
	if site.ID == 0 {
		return web.Abort(http.StatusNotFound)
	}

	// Do not swallow admin/api/storage paths into public permalink matching.
	p := r.URL.Path
	if strings.HasPrefix(p, "/admin") || strings.HasPrefix(p, "/api") || strings.HasPrefix(p, "/network") {
		return web.Abort(http.StatusNotFound)
	}

	// WordPress-compatible chunked sub-sitemaps: /sitemap-{kind}-{page}.xml
	if kind, pageNum, ok := parseSitemapChunkPath(p); ok {
		return renderSitemapChunk(r, site, kind, pageNum)
	}

	cptBases := services.From(r).Dispatcher.CPTRewriteBases()
	match, ok := permalinks.Match(site.PermalinkStructure, p, r.URL.Query(), cptBases)
	if !ok {
		return renderNotFound(r, site)
	}

	var post models.Post
	var err error
	var found bool

	switch match.Kind {
	case "post_id":
		post, err = model.Query[models.Post]().
			WhereEq("site_id", site.ID).
			WhereEq("status", models.PostStatusPublish).
			With("author", "terms", "featured_media").
			Find(r, match.PostID)
		found = err == nil

	case "cpt_slug":
		post, err = model.Query[models.Post]().
			WhereEq("site_id", site.ID).
			WhereEq("post_type", match.PostType).
			WhereEq("slug", match.Slug).
			WhereEq("status", models.PostStatusPublish).
			With("author", "terms", "featured_media").
			First(r)
		found = err == nil

	case "post_slug":
		q := model.Query[models.Post]().
			WhereEq("site_id", site.ID).
			WhereEq("slug", match.Slug).
			WhereEq("status", models.PostStatusPublish).
			With("author", "terms", "featured_media")
		if match.PostType != "" {
			q = q.WhereEq("post_type", match.PostType)
		} else {
			q = q.WhereIn("post_type", []string{"post", "page"})
		}
		post, err = q.First(r)
		found = err == nil
	}

	if !found {
		// Check historical slugs (_old_slugs) for automatic 301 canonical redirect.
		if match.Slug != "" {
			if moved, ok, _ := actions.FindPostByOldSlug(r, site.ID, match.Slug); ok {
				canonical := permalinks.BuildURL(site.PermalinkStructure, moved, rewriteForCPT(cptBases, moved.PostType))
				return web.Redirect(canonical).WithStatus(http.StatusMovedPermanently)
			}
		}
		return renderNotFound(r, site)
	}

	// Enforce canonical permalink redirect (e.g. missing trailing slash or ?p=id when pretty permalinks enabled).
	canonical := permalinks.BuildURL(site.PermalinkStructure, post, rewriteForCPT(cptBases, post.PostType))
	if permalinks.NeedsCanonicalRedirect(r.URL.Path, r.URL.RawQuery, canonical) {
		return web.Redirect(canonical).WithStatus(http.StatusMovedPermanently)
	}

	var candidates []string
	if post.PostType == "page" {
		candidates = themes.PageCandidates(post)
	} else {
		candidates = themes.SingleCandidates(post)
	}
	return renderSingle(r, site, post, candidates)
}

func renderSingle(r *web.Request, site models.Site, post models.Post, candidates []string) *web.Response {
	var userID int64
	if u := models.CurrentUser(r); u != nil {
		userID = u.ID
	}

	renderedHTML, pluginCSS, pluginJS := actions.HydratePostHTML(r, site, post, userID, r.URL.Path)

	approvedComments, _ := model.Query[models.Comment]().
		WhereEq("site_id", site.ID).
		WhereEq("post_id", post.ID).
		WhereEq("status", models.CommentStatusApproved).
		OrderBy("created_at").
		OrderBy("id").
		Get(r)

	cptBases := services.From(r).Dispatcher.CPTRewriteBases()
	data := baseTemplateData(r, site)
	data.Meta = seo.BuildPostMeta(r.Root(), site, post, rewriteForCPT(cptBases, post.PostType))
	data.Post = &post
	data.RenderedHTML = template.HTML(renderedHTML)
	data.Comments = models.BuildCommentTree(approvedComments)
	data.PluginCSS = pluginCSS
	data.PluginJS = pluginJS

	return renderThemeResponse(r, site, candidates, data, http.StatusOK, true)
}

// TaxonomyArchive renders category, tag, and custom taxonomy archive pages.
func TaxonomyArchive(r *web.Request) *web.Response {
	site := activeSite(r)
	taxSlug := r.PathValue("taxonomy")
	if taxSlug == "" {
		if strings.HasPrefix(r.URL.Path, "/tag/") {
			taxSlug = "post_tag"
		} else {
			taxSlug = "category"
		}
	}
	termSlug := r.PathValue("slug")

	tax, err := model.Query[models.Taxonomy]().
		WhereEq("site_id", site.ID).
		WhereEq("slug", taxSlug).
		First(r)
	if err != nil {
		return renderNotFound(r, site)
	}

	term, err := model.Query[models.Term]().
		WhereEq("site_id", site.ID).
		WhereEq("taxonomy_id", tax.ID).
		WhereEq("slug", termSlug).
		First(r)
	if err != nil {
		return renderNotFound(r, site)
	}

	postIDs, err := db.Table("term_relationships").
		WhereEq("term_id", term.ID).
		Pluck[int64](r, "post_id")
	if err != nil {
		return web.Fail(err)
	}

	var posts []models.Post
	if len(postIDs) > 0 {
		posts, err = model.Query[models.Post]().
			WhereEq("site_id", site.ID).
			WhereIn("id", postIDs).
			WhereEq("status", models.PostStatusPublish).
			With("author", "terms").
			OrderByDesc("published_at").
			Get(r)
		if err != nil {
			return web.Fail(err)
		}
	}

	data := baseTemplateData(r, site)
	data.ArchiveTitle = term.Name
	data.ArchiveDesc = term.Description
	data.Meta = seo.BuildSiteMeta(r.Root(), site, term.Name, term.Description, r.URL.Path)
	data.Posts = posts

	return renderThemeResponse(r, site, themes.TaxonomyCandidates(tax.Slug, term.Slug), data, http.StatusOK, true)
}

// AuthorArchive renders all published posts by a specific author username.
func AuthorArchive(r *web.Request) *web.Response {
	site := activeSite(r)
	username := r.PathValue("username")

	author, err := model.Query[models.User]().WhereEq("username", username).First(r)
	if err != nil {
		return renderNotFound(r, site)
	}

	posts, err := model.Query[models.Post]().
		WhereEq("site_id", site.ID).
		WhereEq("author_id", author.ID).
		WhereEq("post_type", "post").
		WhereEq("status", models.PostStatusPublish).
		With("author", "terms").
		OrderByDesc("published_at").
		Get(r)
	if err != nil {
		return web.Fail(err)
	}

	desc := ""
	if author.Bio != nil {
		desc = *author.Bio
	}
	data := baseTemplateData(r, site)
	data.ArchiveTitle = author.Name
	data.ArchiveDesc = desc
	data.Meta = seo.BuildSiteMeta(r.Root(), site, author.Name, desc, r.URL.Path)
	data.Posts = posts

	return renderThemeResponse(r, site, themes.AuthorCandidates(author.Username), data, http.StatusOK, true)
}

// DateArchive renders year/month/day archives.
func DateArchive(r *web.Request) *web.Response {
	site := activeSite(r)
	yearStr := r.PathValue("year")
	year, err := strconv.Atoi(yearStr)
	if err != nil {
		return renderNotFound(r, site)
	}

	q := model.Query[models.Post]().
		WhereEq("site_id", site.ID).
		WhereEq("post_type", "post").
		WhereEq("status", models.PostStatusPublish).
		WhereYear("published_at", "=", year)

	title := fmt.Sprintf("Archive: %d", year)
	if mStr := r.PathValue("month"); mStr != "" {
		if month, err := strconv.Atoi(mStr); err == nil && month >= 1 && month <= 12 {
			q = q.WhereMonth("published_at", "=", month)
			title = fmt.Sprintf("Archive: %04d-%02d", year, month)
		}
	}

	posts, err := q.With("author", "terms").OrderByDesc("published_at").Get(r)
	if err != nil {
		return web.Fail(err)
	}

	data := baseTemplateData(r, site)
	data.ArchiveTitle = title
	data.Meta = seo.BuildSiteMeta(r.Root(), site, title, site.Tagline, r.URL.Path)
	data.Posts = posts

	return renderThemeResponse(r, site, themes.DateArchiveCandidates(), data, http.StatusOK, true)
}

// Search executes full-text search via Laravel Go's search engine and the search.query plugin filter hook.
func Search(r *web.Request) *web.Response {
	site := activeSite(r)
	var queryParams struct {
		Q string `json:"q"`
	}
	_ = r.QueryInto(&queryParams)
	term := strings.TrimSpace(queryParams.Q)

	// Allow plugins to rewrite or augment search query via search.query filter hook.
	if term != "" {
		filtered := services.From(r).Dispatcher.ApplyFilterChain(r, &pb.RequestContext{
			SiteId:      strconv.FormatInt(site.ID, 10),
			Locale:      site.Locale,
			CurrentPath: r.URL.Path,
		}, "search.query", []byte(term))
		term = strings.TrimSpace(string(filtered))
	}

	var posts []models.Post
	if term != "" {
		found, err := search.Query[models.Post](term).
			WhereEq("site_id", site.ID).
			WhereEq("status", models.PostStatusPublish).
			With("author", "terms").
			Limit(30).
			Get(r)
		if err != nil {
			return web.Fail(err)
		}
		posts = found
	}

	data := baseTemplateData(r, site)
	data.SearchQuery = term
	data.ArchiveTitle = "Search"
	data.Meta = seo.BuildSiteMeta(r.Root(), site, "Search: "+term, site.Tagline, r.URL.Path)
	data.Posts = posts

	return renderThemeResponse(r, site, themes.SearchCandidates(), data, http.StatusOK, false)
}

// RSSFeed serves the site's RSS 2.0 XML syndication feed at /feed.
func RSSFeed(r *web.Request) *web.Response {
	site := activeSite(r)
	posts, err := model.Query[models.Post]().
		WhereEq("site_id", site.ID).
		WhereEq("post_type", "post").
		WhereEq("status", models.PostStatusPublish).
		With("author").
		OrderByDesc("published_at").
		Limit(25).
		Get(r)
	if err != nil {
		return web.Fail(err)
	}

	xmlBytes, err := seo.RenderRSS(r.Root(), site, posts)
	if err != nil {
		return web.Fail(err)
	}
	return web.Text(string(xmlBytes)).WithHeader("Content-Type", "application/rss+xml; charset=utf-8")
}

// AtomFeed serves the site's Atom 1.0 XML feed at /feed/atom.
func AtomFeed(r *web.Request) *web.Response {
	site := activeSite(r)
	posts, err := model.Query[models.Post]().
		WhereEq("site_id", site.ID).
		WhereEq("post_type", "post").
		WhereEq("status", models.PostStatusPublish).
		OrderByDesc("published_at").
		Limit(25).
		Get(r)
	if err != nil {
		return web.Fail(err)
	}

	xmlBytes, err := seo.RenderAtom(r.Root(), site, posts)
	if err != nil {
		return web.Fail(err)
	}
	return web.Text(string(xmlBytes)).WithHeader("Content-Type", "application/atom+xml; charset=utf-8")
}

// SitemapIndex serves /sitemap.xml referencing chunked 2,000-URL sub-sitemaps.
func SitemapIndex(r *web.Request) *web.Response {
	site := activeSite(r)
	postCount, _ := model.Query[models.Post]().WhereEq("site_id", site.ID).WhereEq("post_type", "post").WhereEq("status", models.PostStatusPublish).Count(r)
	pageCount, _ := model.Query[models.Post]().WhereEq("site_id", site.ID).WhereEq("post_type", "page").WhereEq("status", models.PostStatusPublish).Count(r)
	termCount, _ := model.Query[models.Term]().WhereEq("site_id", site.ID).Count(r)

	xmlBytes, err := seo.RenderSitemapIndex(r.Root(), map[string]int{
		"post": postCount,
		"page": pageCount,
		"term": termCount,
	}, date.Now(r))
	if err != nil {
		return web.Fail(err)
	}
	return web.Text(string(xmlBytes)).WithHeader("Content-Type", "application/xml; charset=utf-8")
}

// SitemapChunk serves /sitemaps/{kind}/{page} and /sitemap-{kind}-{page}.xml with up to 2,000 URLs per chunk.
func SitemapChunk(r *web.Request) *web.Response {
	site := activeSite(r)
	kind := r.PathValue("kind")
	pageNum, err := r.PathInt("page")
	if err != nil || pageNum < 1 {
		return web.Abort(http.StatusNotFound)
	}
	return renderSitemapChunk(r, site, kind, pageNum)
}

func parseSitemapChunkPath(path string) (string, int64, bool) {
	if !strings.HasPrefix(path, "/sitemap-") || !strings.HasSuffix(path, ".xml") {
		return "", 0, false
	}
	body := strings.TrimSuffix(strings.TrimPrefix(path, "/sitemap-"), ".xml")
	idx := strings.LastIndex(body, "-")
	if idx <= 0 || idx == len(body)-1 {
		return "", 0, false
	}
	kind := body[:idx]
	pageNum, err := strconv.ParseInt(body[idx+1:], 10, 64)
	if err != nil || pageNum < 1 {
		return "", 0, false
	}
	return kind, pageNum, true
}

func renderSitemapChunk(r *web.Request, site models.Site, kind string, pageNum int64) *web.Response {
	offset := int(pageNum-1) * seo.SitemapChunkSize
	base := strings.TrimRight(r.Root(), "/")
	var entries []seo.SitemapEntry

	if kind == "term" {
		terms, err := model.Query[models.Term]().
			WhereEq("site_id", site.ID).
			With("taxonomy").
			OrderBy("id").
			Limit(seo.SitemapChunkSize).
			Offset(offset).
			Get(r)
		if err != nil {
			return web.Fail(err)
		}
		for _, t := range terms {
			taxSlug := "category"
			if t.Taxonomy != nil {
				taxSlug = t.Taxonomy.Slug
			}
			entries = append(entries, seo.SitemapEntry{
				Loc:     fmt.Sprintf("%s/taxonomy/%s/%s", base, taxSlug, t.Slug),
				LastMod: t.UpdatedAt,
			})
		}
	} else {
		posts, err := model.Query[models.Post]().
			WhereEq("site_id", site.ID).
			WhereEq("post_type", kind).
			WhereEq("status", models.PostStatusPublish).
			OrderBy("id").
			Limit(seo.SitemapChunkSize).
			Offset(offset).
			Get(r)
		if err != nil {
			return web.Fail(err)
		}
		for _, p := range posts {
			entries = append(entries, seo.SitemapEntry{
				Loc:     base + permalinks.BuildURL(site.PermalinkStructure, p, ""),
				LastMod: p.UpdatedAt,
			})
		}
	}

	xmlBytes, err := seo.RenderSitemapURLSet(entries)
	if err != nil {
		return web.Fail(err)
	}
	return web.Text(string(xmlBytes)).WithHeader("Content-Type", "application/xml; charset=utf-8")
}

// RobotsTxt serves the site's editable robots.txt policy.
func RobotsTxt(r *web.Request) *web.Response {
	site := activeSite(r)
	body := strings.TrimSpace(site.Settings.V.RobotsTxt)
	if body == "" {
		body = fmt.Sprintf("User-agent: *\nAllow: /\nDisallow: /admin/\nSitemap: %s/sitemap.xml\n", strings.TrimRight(r.Root(), "/"))
	}
	return web.Text(body).WithHeader("Content-Type", "text/plain; charset=utf-8")
}

// ThemeAsset safely serves static CSS/JS/images from themes/<slug>/assets using os.OpenInRoot.
func ThemeAsset(r *web.Request) *web.Response {
	themeSlug := filepath.Base(r.PathValue("theme"))
	relPath := strings.TrimPrefix(r.PathValue("path"), "/")
	if themeSlug == "" || themeSlug == "." || relPath == "" {
		return web.Abort(http.StatusNotFound)
	}
	assetsDir := filepath.Join(services.From(r).Themes.ThemesDir(), themeSlug, "assets")
	f, err := os.OpenInRoot(assetsDir, relPath)
	if err != nil {
		return web.Abort(http.StatusNotFound)
	}
	defer f.Close()

	data, err := io.ReadAll(io.LimitReader(f, 5<<20))
	if err != nil {
		return web.Abort(http.StatusNotFound)
	}
	ct := mime.TypeByExtension(filepath.Ext(relPath))
	if ct == "" {
		ct = http.DetectContentType(data)
	}
	return web.Text(string(data)).
		WithHeader("Content-Type", ct).
		WithHeader("Cache-Control", "public, max-age=3600")
}

// StoreComment validates, spam-checks via plugins, sanitizes, and stores a public comment.
type StoreComment struct {
	AuthorName  string `json:"author_name"`
	AuthorEmail string `json:"author_email" transform:"lowercase"`
	AuthorURL   string `json:"author_url"`
	ParentID    *int64 `json:"parent_id"`
	Content     string `json:"content"`
}

func (f *StoreComment) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.AuthorName, rule.Required, rule.Max(120)),
		rule.Field(&f.AuthorEmail, rule.Required, rule.Email, rule.Max(191)),
		rule.Field(&f.AuthorURL, rule.Max(255)),
		rule.Field(&f.Content, rule.Required, rule.Min(2), rule.Max(5000)),
	)
}

func PostComment(r *web.Request) *web.Response {
	site := activeSite(r)
	if !site.CommentsEnabled {
		return web.Abort(http.StatusForbidden)
	}

	postID, err := r.PathInt("post")
	if err != nil {
		return web.Fail(err)
	}
	post, err := model.Query[models.Post]().
		WhereEq("site_id", site.ID).
		WhereEq("status", models.PostStatusPublish).
		Find(r, postID)
	if err != nil {
		return web.Fail(err)
	}
	if post.CommentStatus != "open" {
		return web.Abort(http.StatusForbidden)
	}

	form, err := r.Validate[StoreComment]()
	if err != nil {
		return web.Fail(err)
	}

	status := models.CommentStatusApproved
	if site.CommentModeration {
		status = models.CommentStatusPending
	}
	if u := models.CurrentUser(r); u != nil && u.Can(models.CapModerateComments) {
		status = models.CommentStatusApproved
	}

	// Run comment.spam_check plugin filter hook.
	spamCheckIn, _ := json.Marshal(map[string]any{
		"author_name":  form.AuthorName,
		"author_email": form.AuthorEmail,
		"content":      form.Content,
		"ip":           r.IP(),
		"status":       string(status),
	})
	spamCheckOut := services.From(r).Dispatcher.ApplyFilterChain(r, &pb.RequestContext{
		SiteId:      strconv.FormatInt(site.ID, 10),
		Locale:      site.Locale,
		CurrentPath: r.URL.Path,
	}, "comment.spam_check", spamCheckIn)
	var spamVerdict struct {
		Status string `json:"status"`
		Spam   bool   `json:"spam"`
	}
	if json.Unmarshal(spamCheckOut, &spamVerdict) == nil {
		if spamVerdict.Spam || spamVerdict.Status == "spam" {
			status = models.CommentStatusSpam
		}
	}

	var userID *int64
	if u := models.CurrentUser(r); u != nil {
		id := u.ID
		userID = &id
	}

	comment := models.Comment{
		SiteID:      site.ID,
		PostID:      post.ID,
		ParentID:    form.ParentID,
		UserID:      userID,
		AuthorName:  form.AuthorName,
		AuthorEmail: form.AuthorEmail,
		AuthorURL:   form.AuthorURL,
		AuthorIP:    r.IP(),
		UserAgent:   truncateStr(r.Header.Get("User-Agent"), 250),
		Content:     blocks.SanitizeCommentHTML(form.Content),
		Status:      status,
		Meta:        db.JSON[map[string]any]{V: map[string]any{}},
	}
	if err := model.Create(r, &comment); err != nil {
		return web.Fail(err)
	}
	_ = actions.RefreshPostCommentCount(r, post.ID)

	_ = event.Dispatch(r, events.CommentPosted{
		SiteID:      site.ID,
		PostID:      post.ID,
		CommentID:   comment.ID,
		AuthorName:  comment.AuthorName,
		AuthorEmail: comment.AuthorEmail,
		Status:      string(comment.Status),
	})

	notice := "Your comment has been published."
	if status == models.CommentStatusPending {
		notice = "Your comment is awaiting moderation."
	}
	return web.Redirect(permalinks.BuildURL(site.PermalinkStructure, post, "")+"#comments").
		With("status", notice)
}

func renderNotFound(r *web.Request, site models.Site) *web.Response {
	data := baseTemplateData(r, site)
	data.Meta = seo.BuildSiteMeta(r.Root(), site, "Page Not Found", "The requested page could not be found.", r.URL.Path)
	data.Meta.Robots = "noindex, follow"
	return renderThemeResponse(r, site, themes.NotFoundCandidates(), data, http.StatusNotFound, false)
}

func renderThemeResponse(r *web.Request, site models.Site, candidates []string, data themes.TemplateData, status int, cacheable bool) *web.Response {
	themeSlug := site.ActiveTheme
	if themeSlug == "" {
		themeSlug = services.From(r).DefaultTheme
	}
	htmlOut, resolvedFile, err := services.From(r).Themes.Render(themeSlug, candidates, data)
	if err != nil {
		return web.Fail(err)
	}

	if cacheable && status == http.StatusOK && models.CurrentUser(r) == nil && data.FlashNotice == "" {
		_ = options.PutCachedPage(r, site.ID, r.URL.RequestURI(), options.PageCacheEntry{
			HTML:        htmlOut,
			ContentType: "text/html; charset=utf-8",
			Status:      status,
		}, services.From(r).PageCacheTTL)
	}

	return web.HTML(htmlOut).
		WithStatus(status).
		WithHeader("X-GoPress-Template", resolvedFile)
}

func baseTemplateData(r *web.Request, site models.Site) themes.TemplateData {
	menus := loadMenusByLocation(r, site.ID)
	notice, _ := r.Session().Get("status").(string)
	return themes.TemplateData{
		Site:        site,
		CurrentPath: r.URL.Path,
		Menus:       menus,
		CurrentUser: models.CurrentUser(r),
		FlashNotice: notice,
		CSRFToken:   r.Session().Token(),
		Year:        date.Now(r).Year(),
	}
}

func loadMenusByLocation(ctx context.Context, siteID int64) map[string][]models.MenuItem {
	out := map[string][]models.MenuItem{}
	rows, err := model.Query[models.Menu]().WhereEq("site_id", siteID).Get(ctx)
	if err != nil {
		return out
	}
	for _, m := range rows {
		if m.Location != "" {
			out[m.Location] = m.Items.V
		}
	}
	return out
}

func activeSite(ctx context.Context) models.Site {
	if s, ok := multisite.FromContext(ctx); ok && s.ID > 0 {
		return s
	}
	s, err := model.Query[models.Site]().OrderByDesc("is_primary").OrderBy("id").First(ctx)
	if err != nil {
		var notFound *db.NotFoundError
		if errors.As(err, &notFound) {
			return models.Site{}
		}
		return models.Site{}
	}
	return s
}

func rewriteForCPT(bases map[string]string, postType string) string {
	for rw, pt := range bases {
		if pt == postType {
			return rw
		}
	}
	return ""
}

func truncateStr(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen]
}
