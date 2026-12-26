package actions

import (
	"cmp"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/hash"
	"go.laravel.com/model"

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
}

// ImportWXRDocument imports authors, taxonomies/terms, posts/pages/CPTs, meta, and comments
// from a parsed WordPress WXR 1.2 document into the target site.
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
				Role:         models.RoleAuthor,
				Locale:       site.Locale,
				Capabilities: db.JSON[[]string]{V: []string{}},
			}
			if err := model.Create(ctx, &u); err == nil {
				summary.Authors++
			}
		}
		if u.ID > 0 {
			authorByLogin[a.Login] = u.ID
		}
	}

	// 2. Import categories & tags.
	termKey := func(taxSlug, slug string) string { return taxSlug + ":" + slug }
	termIDs := map[string]int64{}

	ensureTerm := func(tax models.Taxonomy, slug, name, desc string) (int64, error) {
		slug = permalinks.Slugify(slug)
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
			Name:        name,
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

	for _, c := range doc.Categories {
		_, _ = ensureTerm(catTax, c.Slug, c.Name, c.Description)
	}
	for _, t := range doc.Tags {
		_, _ = ensureTerm(tagTax, t.Slug, t.Name, t.Description)
	}

	// 3. Import items (posts, pages, CPTs) and comments.
	for i, item := range doc.Items {
		authorID := fallbackAuthor.ID
		if id, ok := authorByLogin[item.AuthorLogin]; ok {
			authorID = id
		}
		slugSeed := item.Slug
		if slugSeed == "" {
			slugSeed = item.Title
		}
		slug, err := EnsureUniqueSlug(ctx, site.ID, item.PostType, slugSeed, 0)
		if err != nil {
			return summary, err
		}

		meta := make(map[string]any, len(item.Meta))
		for k, v := range item.Meta {
			meta[k] = v
		}
		cleanHTML := blocks.SanitizePostHTML(item.Content)
		contentBlocks := []models.BlockNode{
			{
				InstanceID: fmt.Sprintf("wxr-%d", i+1),
				BlockType:  "core/html",
				Attributes: map[string]any{"content": cleanHTML},
			},
		}

		post := models.Post{
			SiteID:        site.ID,
			AuthorID:      authorID,
			PostType:      item.PostType,
			Status:        normalizeWPStatus(item.Status),
			Slug:          slug,
			Title:         item.Title,
			Excerpt:       item.Excerpt,
			ContentBlocks: db.JSON[[]models.BlockNode]{V: contentBlocks},
			ContentHTML:   cleanHTML,
			Meta:          db.JSON[map[string]any]{V: meta},
			SEO:           db.JSON[models.PostSEO]{V: models.PostSEO{}},
			CommentStatus: "open",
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
			tax := catTax
			if ic.Domain == "post_tag" {
				tax = tagTax
			} else if ic.Domain != "category" && ic.Domain != "" {
				if customTax, err := ensureTaxonomy(ctx, site.ID, ic.Domain, ic.Domain, ic.Domain, false); err == nil {
					tax = customTax
				}
			}
			if tid, err := ensureTerm(tax, ic.NiceName, ic.Name, ""); err == nil && tid > 0 {
				postTermIDs = append(postTermIDs, tid)
			}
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
			}
			c := models.Comment{
				SiteID:      site.ID,
				PostID:      post.ID,
				AuthorName:  cm.AuthorName,
				AuthorEmail: cm.AuthorEmail,
				AuthorURL:   cm.AuthorURL,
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

	users, err := model.Query[models.User]().OrderBy("id").Get(ctx)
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
		if taxSlug == "post_tag" {
			doc.Tags = append(doc.Tags, wt)
		} else {
			doc.Categories = append(doc.Categories, wt)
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
			Title:       p.Title,
			Slug:        p.Slug,
			PostType:    p.PostType,
			Status:      string(p.Status),
			AuthorLogin: authorLogin,
			Content:     p.ContentHTML,
			Excerpt:     p.Excerpt,
			Meta:        map[string]string{},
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
		for k, v := range p.Meta.V {
			item.Meta[k] = fmt.Sprint(v)
		}
		for _, cm := range p.Comments {
			approved := "0"
			if cm.Status == models.CommentStatusApproved {
				approved = "1"
			} else if cm.Status == models.CommentStatusSpam {
				approved = "spam"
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
