package seo

import (
	"strings"
	"testing"
	"time"

	"github.com/itbm-labs/gopress/models"
)

func TestRSSAtomAndSitemap(t *testing.T) {
	now := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	site := models.Site{Name: "GoPress", Tagline: "Fast CMS", Locale: "en", PermalinkStructure: "/%postname%/"}
	posts := []models.Post{
		{ID: 1, PostType: "post", Status: models.PostStatusPublish, Slug: "first", Title: "First Post", Excerpt: "Hello", PublishedAt: &now, UpdatedAt: now},
	}

	rss, err := RenderRSS("https://gopress.dev", site, posts)
	if err != nil || !strings.Contains(string(rss), "<title>First Post</title>") {
		t.Fatalf("rss failed: %v %s", err, string(rss))
	}

	atom, err := RenderAtom("https://gopress.dev", site, posts)
	if err != nil || !strings.Contains(string(atom), "http://www.w3.org/2005/Atom") {
		t.Fatalf("atom failed: %v %s", err, string(atom))
	}

	idx, err := RenderSitemapIndex("https://gopress.dev", map[string]int{"post": 2500, "page": 3}, now)
	if err != nil || !strings.Contains(string(idx), "sitemap-post-2.xml") {
		t.Fatalf("sitemap index chunking failed: %v %s", err, string(idx))
	}
}
