package actions

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/hash"
	"go.laravel.com/model"
	"go.laravel.com/str"

	"github.com/itbm-labs/gopress/internal/blocks"
	"github.com/itbm-labs/gopress/internal/options"
	"github.com/itbm-labs/gopress/internal/permalinks"
	"github.com/itbm-labs/gopress/internal/wxr"
	"github.com/itbm-labs/gopress/models"
)

// WXRImportSummary reports counts from a completed WXR site migration.
type WXRImportSummary struct {
	Authors  int `json:"authors"`
	Terms    int `json:"terms"`
	Posts    int `json:"posts"`
	Comments int `json:"comments"`
	Media    int `json:"media"`
	// MediaFailed counts the files that the import could not download or store.
	MediaFailed int `json:"media_failed"`
}

// ImportWXRDocument imports authors, taxonomies/terms, posts/pages/CPTs, meta, and comments
// from a parsed WordPress WXR 1.2 document into the target site. It downloads the uploads
// from the WordPress site, which must still be online.
func ImportWXRDocument(ctx context.Context, site models.Site, doc *wxr.Document) (WXRImportSummary, error) {
	var summary WXRImportSummary

	catTax, tagTax, err := ensureDefaultTaxonomies(ctx, site.ID)
	if err != nil {
		return summary, err
	}

	// 1. Import authors (matching by username or email).
	authorByLogin := map[string]int64{}
	fallbackAuthor, err := model.Query[models.User]().OrderBy("id").First(ctx)
	if err != nil {
		return summary, fmt.Errorf("wxr import requires at least one user: %w", err)
	}

	for _, a := range doc.Authors {
		if a.Login == "" && a.Email == "" {
			continue
		}
		var u models.User
		found := false
		if a.Email != "" {
			if existing, err := model.Query[models.User]().WhereEq("email", strings.ToLower(a.Email)).First(ctx); err == nil {
				u = existing
				found = true
			}
		}
		if !found && a.Login != "" {
			if existing, err := model.Query[models.User]().WhereEq("username", strings.ToLower(a.Login)).First(ctx); err == nil {
				u = existing
				found = true
			}
		}
		if !found {
			// Nobody knows this password. Authors choose their own when they reset it.
			pw, err := hash.Make(ctx, rand.Text())
			if err != nil {
				return summary, err
			}
			username, err := GenerateUsername(ctx, cmp.Or(a.Login, a.Email))
			if err != nil {
				return summary, err
			}
			email := strings.ToLower(a.Email)
			if email == "" {
				email = username + "@imported.local"
			}
			u = models.User{
				Name:         cmp.Or(a.DisplayName, a.Login, username),
				Username:     username,
				Email:        email,
				Password:     pw,
				Role:         models.RoleSubscriber,
				Locale:       site.Locale,
				Capabilities: db.JSON[[]string]{V: []string{}},
			}
			if err := model.Create(ctx, &u); err != nil {
				return summary, err
			}
			if err := SetRole(ctx, site.ID, &u, models.RoleAuthor); err != nil {
				return summary, err
			}
			summary.Authors++
		}
		if u.ID > 0 {
			authorByLogin[a.Login] = u.ID
		}
	}

	// 2. Import categories & tags.
	termKey := func(taxSlug, slug string) string { return taxSlug + ":" + slug }
	termIDs := map[string]int64{}

	ensureTerm := func(tax models.Taxonomy, slug, name, desc string) (int64, error) {
		slug = termSlug(slug)
		if name == "" {
			name = slug
		}
		if id, ok := termIDs[termKey(tax.Slug, slug)]; ok {
			return id, nil
		}
		existing, err := model.Query[models.Term]().
			WhereEq("site_id", site.ID).
			WhereEq("taxonomy_id", tax.ID).
			WhereEq("slug", slug).
			First(ctx)
		if err == nil {
			termIDs[termKey(tax.Slug, slug)] = existing.ID
			return existing.ID, nil
		}
		var notFound *db.NotFoundError
		if !errors.As(err, &notFound) {
			return 0, err
		}
		t := models.Term{
			SiteID:      site.ID,
			TaxonomyID:  tax.ID,
			Name:        str.LimitWith(name, 191, ""),
			Slug:        slug,
			Description: desc,
			Meta:        db.JSON[map[string]any]{V: map[string]any{}},
		}
		if err := model.Create(ctx, &t); err != nil {
			return 0, err
		}
		termIDs[termKey(tax.Slug, slug)] = t.ID
		summary.Terms++
		return t.ID, nil
	}

	taxonomyFor := func(slug string) (models.Taxonomy, error) {
		switch slug {
		case "", "category":
			return catTax, nil
		case "post_tag":
			return tagTax, nil
		}
		return ensureTaxonomy(ctx, site.ID, str.LimitWith(slug, 100, ""), str.LimitWith(slug, 120, ""), str.LimitWith(slug, 120, ""), false)
	}

	terms := slices.Concat(doc.Categories, doc.Tags, doc.Terms)
	for _, t := range terms {
		if slices.Contains(internalTaxonomies, t.Taxonomy) {
			continue
		}
		tax, err := taxonomyFor(t.Taxonomy)
		if err != nil {
			return summary, err
		}
		if _, err := ensureTerm(tax, t.Slug, t.Name, t.Description); err != nil {
			return summary, err
		}
	}
	// A child can come before its parent, so connect them when all of them exist.
	for _, t := range terms {
		id, parentID := termIDs[termKey(t.Taxonomy, termSlug(t.Slug))], termIDs[termKey(t.Taxonomy, termSlug(t.ParentSlug))]
		if t.ParentSlug == "" || id == 0 || parentID == 0 || id == parentID {
			continue
		}
		if _, err := db.Table("terms").WhereEq("id", id).WhereNull("parent_id").Update(ctx, db.Values{"parent_id": parentID}); err != nil {
			return summary, err
		}
	}

	authorOf := func(item wxr.Item) int64 {
		if id, ok := authorByLogin[item.AuthorLogin]; ok {
			return id
		}
		return fallbackAuthor.ID
	}

	// 3. Import media first, because posts refer to it.
	uploads := newMediaImport(site)
	for _, item := range doc.Items {
		if item.PostType != "attachment" || item.AttachmentURL == "" {
			continue
		}
		added, err := uploads.add(ctx, item, authorOf(item))
		if err != nil {
			return summary, err
		}
		if added {
			summary.Media++
		} else {
			summary.MediaFailed++
		}
	}

	// 4. Import items (posts, pages, CPTs) and comments.
	for i, item := range doc.Items {
		if slices.Contains(internalPostTypes, item.PostType) {
			continue
		}
		item.PostType = str.LimitWith(item.PostType, 64, "")
		slugSeed := item.Slug
		if slugSeed == "" {
			slugSeed = item.Title
		}
		slug, err := permalinks.UniquePostSlug(ctx, site.ID, item.PostType, slugSeed, 0)
		if err != nil {
			return summary, err
		}

		meta := make(map[string]any, len(item.Meta))
		for k, v := range item.Meta {
			meta[k] = v
		}
		if history := importedSlugHistory(item.Meta); len(history) > 0 {
			meta["_old_slugs"] = history
		} else {
			delete(meta, "_old_slugs")
		}
		cleanHTML := blocks.SanitizePostHTML(uploads.rewrite(item.Content))
		contentBlocks := []models.BlockNode{
			{
				InstanceID: fmt.Sprintf("wxr-%d", i+1),
				BlockType:  "core/html",
				Attributes: map[string]any{"content": cleanHTML},
			},
		}

		post := models.Post{
			SiteID:        site.ID,
			AuthorID:      authorOf(item),
			PostType:      item.PostType,
			Status:        importedStatus(item),
			Slug:          slug,
			Title:         str.LimitWith(item.Title, 255, ""),
			Excerpt:       item.Excerpt,
			ContentBlocks: db.JSON[[]models.BlockNode]{V: contentBlocks},
			ContentHTML:   cleanHTML,
			Meta:          db.JSON[map[string]any]{V: meta},
			SEO:           db.JSON[models.PostSEO]{V: models.PostSEO{}},
			CommentStatus: "open",
		}
		if id, ok := uploads.ids[item.Meta["_thumbnail_id"]]; ok {
			post.FeaturedMediaID = &id
		}
		delete(meta, "_thumbnail_id") // the ID means nothing on this site
		if item.CommentStatus != "" && item.CommentStatus != "open" {
			post.CommentStatus = "closed"
		}
		if post.Status == models.PostStatusTrash {
			now := date.Now(ctx)
			post.TrashedAt = &now
		}
		if !item.PublishedAt.IsZero() {
			post.PublishedAt = &item.PublishedAt
		} else if post.Status == models.PostStatusPublish {
			now := date.Now(ctx)
			post.PublishedAt = &now
		}

		if err := model.Create(ctx, &post); err != nil {
			return summary, fmt.Errorf("create imported post %q: %w", item.Title, err)
		}
		summary.Posts++

		var postTermIDs []int64
		for _, ic := range item.Categories {
			if slices.Contains(internalTaxonomies, ic.Domain) {
				continue
			}
			tax, err := taxonomyFor(ic.Domain)
			if err != nil {
				return summary, err
			}
			tid, err := ensureTerm(tax, ic.NiceName, ic.Name, "")
			if err != nil {
				return summary, err
			}
			postTermIDs = append(postTermIDs, tid)
		}
		if len(postTermIDs) > 0 {
			_ = SyncPostTerms(ctx, &post, postTermIDs)
		}

		commentIDs := map[string]int64{} // WordPress ID to GoPress ID
		for _, cm := range item.Comments {
			status := models.CommentStatusPending
			if cm.Approved == "1" || cm.Approved == "approve" || cm.Approved == "approved" {
				status = models.CommentStatusApproved
			} else if cm.Approved == "spam" {
				status = models.CommentStatusSpam
			} else if cm.Approved == "trash" || cm.Approved == "post-trashed" {
				status = models.CommentStatusTrash
			}
			c := models.Comment{
				SiteID:      site.ID,
				PostID:      post.ID,
				AuthorName:  str.LimitWith(cm.AuthorName, 191, ""),
				AuthorEmail: str.LimitWith(strings.ToLower(cm.AuthorEmail), 191, ""),
				AuthorURL:   str.LimitWith(cm.AuthorURL, 255, ""),
				Content:     blocks.SanitizeCommentHTML(cm.Content),
				Status:      status,
				Meta:        db.JSON[map[string]any]{V: map[string]any{}},
				CreatedAt:   cm.Date,
			}
			// Exports list comments by ID, so a parent always comes before its replies.
			if parentID, ok := commentIDs[cm.ParentID]; ok {
				c.ParentID = &parentID
			}
			if err := model.Create(ctx, &c); err == nil {
				summary.Comments++
				commentIDs[cm.ID] = c.ID
			}
		}
		_ = RefreshPostCommentCount(ctx, post.ID)
	}

	_ = options.PurgePageCache(ctx, site.ID)
	return summary, nil
}

// ExportWXRDocument serializes a site's authors, categories, tags, posts, and comments to WXR 1.2.
func ExportWXRDocument(ctx context.Context, site models.Site, baseURL string) (*wxr.Document, error) {
	doc := &wxr.Document{
		SiteTitle:   site.Name,
		SiteLink:    baseURL,
		Description: site.Tagline,
	}

	// Accounts belong to the whole network. Export only the authors of this site.
	authorIDs, err := db.Table("posts").WhereEq("site_id", site.ID).Distinct().Pluck[int64](ctx, "author_id")
	if err != nil {
		return nil, err
	}
	users, err := model.Query[models.User]().WhereIn("id", authorIDs).OrderBy("id").Get(ctx)
	if err != nil {
		return nil, err
	}
	userByID := make(map[int64]models.User, len(users))
	for _, u := range users {
		userByID[u.ID] = u
		doc.Authors = append(doc.Authors, wxr.Author{
			Login:       u.Username,
			Email:       u.Email,
			DisplayName: u.Name,
		})
	}

	terms, err := model.Query[models.Term]().
		WhereEq("site_id", site.ID).
		With("taxonomy").
		OrderBy("id").
		Get(ctx)
	if err != nil {
		return nil, err
	}
	slugByID := make(map[int64]string, len(terms))
	for _, t := range terms {
		slugByID[t.ID] = t.Slug
	}
	for _, t := range terms {
		taxSlug := "category"
		if t.Taxonomy != nil {
			taxSlug = t.Taxonomy.Slug
		}
		wt := wxr.Term{
			Taxonomy:    taxSlug,
			Slug:        t.Slug,
			Name:        t.Name,
			Description: t.Description,
		}
		if t.ParentID != nil {
			wt.ParentSlug = slugByID[*t.ParentID]
		}
		switch taxSlug {
		case "category":
			doc.Categories = append(doc.Categories, wt)
		case "post_tag":
			doc.Tags = append(doc.Tags, wt)
		default:
			doc.Terms = append(doc.Terms, wt)
		}
	}

	posts, err := model.Query[models.Post]().
		WhereEq("site_id", site.ID).
		WhereNe("status", models.PostStatusTrash).
		With("terms", "comments").
		OrderBy("id").
		Get(ctx)
	if err != nil {
		return nil, err
	}

	taxByID := map[int64]string{}
	taxRows, err := model.Query[models.Taxonomy]().WhereEq("site_id", site.ID).Get(ctx)
	if err != nil {
		return nil, err
	}
	for _, tx := range taxRows {
		taxByID[tx.ID] = tx.Slug
	}

	for _, p := range posts {
		authorLogin := "admin"
		if u, ok := userByID[p.AuthorID]; ok {
			authorLogin = u.Username
		}
		item := wxr.Item{
			ID:            strconv.FormatInt(p.ID, 10),
			Title:         p.Title,
			Slug:          p.Slug,
			PostType:      p.PostType,
			Status:        string(p.Status),
			AuthorLogin:   authorLogin,
			Content:       p.ContentHTML,
			Excerpt:       p.Excerpt,
			CommentStatus: p.CommentStatus,
			Meta:          map[string]string{},
		}
		if p.PublishedAt != nil {
			item.PublishedAt = *p.PublishedAt
		} else {
			item.PublishedAt = p.CreatedAt
		}
		for _, t := range p.Terms {
			dom := taxByID[t.TaxonomyID]
			if dom == "" {
				dom = "category"
			}
			item.Categories = append(item.Categories, wxr.ItemCategory{
				Domain:   dom,
				NiceName: t.Slug,
				Name:     t.Name,
			})
		}
		if p.PostType == "attachment" {
			item.AttachmentURL = p.MetaString("url")
			if strings.HasPrefix(item.AttachmentURL, "/") {
				item.AttachmentURL = strings.TrimRight(baseURL, "/") + item.AttachmentURL
			}
			item.Meta["_wp_attachment_image_alt"] = p.MetaString("alt_text")
		} else {
			for k, v := range p.Meta.V {
				item.Meta[k] = exportedMeta(v)
			}
		}
		if p.FeaturedMediaID != nil {
			item.Meta["_thumbnail_id"] = strconv.FormatInt(*p.FeaturedMediaID, 10)
		}
		for _, cm := range p.Comments {
			approved := "0"
			if cm.Status == models.CommentStatusApproved {
				approved = "1"
			} else if cm.Status == models.CommentStatusSpam || cm.Status == models.CommentStatusTrash {
				approved = string(cm.Status)
			}
			parentID := "0"
			if cm.ParentID != nil {
				parentID = strconv.FormatInt(*cm.ParentID, 10)
			}
			item.Comments = append(item.Comments, wxr.Comment{
				ID:          strconv.FormatInt(cm.ID, 10),
				ParentID:    parentID,
				AuthorName:  cm.AuthorName,
				AuthorEmail: cm.AuthorEmail,
				AuthorURL:   cm.AuthorURL,
				Date:        cm.CreatedAt,
				Content:     cm.Content,
				Approved:    approved,
			})
		}
		doc.Items = append(doc.Items, item)
	}

	return doc, nil
}

// ensureDefaultTaxonomies returns the category and tag taxonomies that every site has.
func ensureDefaultTaxonomies(ctx context.Context, siteID int64) (categories, tags models.Taxonomy, err error) {
	if categories, err = ensureTaxonomy(ctx, siteID, "category", "Categories", "category", true); err != nil {
		return categories, tags, err
	}
	tags, err = ensureTaxonomy(ctx, siteID, "post_tag", "Tags", "tag", false)
	return categories, tags, err
}

func ensureTaxonomy(ctx context.Context, siteID int64, slug, label, rewriteSlug string, hierarchical bool) (models.Taxonomy, error) {
	existing, err := model.Query[models.Taxonomy]().
		WhereEq("site_id", siteID).
		WhereEq("slug", slug).
		First(ctx)
	if err == nil {
		return existing, nil
	}
	var notFound *db.NotFoundError
	if !errors.As(err, &notFound) {
		return models.Taxonomy{}, err
	}
	tax := models.Taxonomy{
		SiteID:       siteID,
		Slug:         slug,
		Label:        label,
		Hierarchical: hierarchical,
		Public:       true,
		PostTypes:    db.JSON[[]string]{V: []string{"post"}},
		RewriteSlug:  rewriteSlug,
	}
	if err := model.Create(ctx, &tax); err != nil {
		return models.Taxonomy{}, err
	}
	return tax, nil
}

// internalPostTypes lists the WordPress post types that hold no content that GoPress can
// show, such as menu entries and theme settings, and uploads, which mediaImport handles.
var internalPostTypes = []string{
	"attachment", "revision", "nav_menu_item", "custom_css", "customize_changeset",
	"oembed_cache", "user_request", "wp_template", "wp_template_part", "wp_global_styles",
	"wp_navigation", "wp_font_family", "wp_font_face",
}

// internalTaxonomies lists the WordPress taxonomies that group those post types.
var internalTaxonomies = []string{
	"nav_menu", "link_category", "post_format", "wp_theme", "wp_template_part_area", "wp_pattern_category",
}

// importedStatus returns the status of an imported item. A post with a password becomes
// private, because GoPress has no passwords for posts and the post must not become public.
func importedStatus(item wxr.Item) models.PostStatus {
	status := normalizeWPStatus(item.Status)
	if item.HasPassword && (status == models.PostStatusPublish || status == models.PostStatusFuture) {
		return models.PostStatusPrivate
	}
	return status
}

// importedSlugHistory returns the former slugs of an item from a WordPress or a GoPress export.
func importedSlugHistory(meta map[string]string) []string {
	var history []string
	_ = json.Unmarshal([]byte(meta["_old_slugs"]), &history)
	if old := meta["_wp_old_slug"]; old != "" {
		history = append(history, old)
	}
	return history
}

// exportedMeta returns a metadata value as text. WXR has no types, so lists and objects
// become JSON.
func exportedMeta(value any) string {
	if text, ok := value.(string); ok {
		return text
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return ""
	}
	return string(raw)
}

// termSlug returns the slug of a term in the size that the database can store.
func termSlug(name string) string {
	return permalinks.TruncateSlug(permalinks.Slugify(name), permalinks.MaxPostSlugLength)
}

func normalizeWPStatus(s string) models.PostStatus {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "publish":
		return models.PostStatusPublish
	case "future":
		return models.PostStatusFuture
	case "pending":
		return models.PostStatusPending
	case "private":
		return models.PostStatusPrivate
	case "trash":
		return models.PostStatusTrash
	default:
		return models.PostStatusDraft
	}
}
