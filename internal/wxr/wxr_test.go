package wxr

import (
	"bytes"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestWXRRoundTrip(t *testing.T) {
	pub := time.Date(2026, 11, 20, 12, 30, 0, 0, time.UTC)
	src := &Document{
		SiteTitle:   "Legacy WP Blog",
		SiteLink:    "https://legacy.example.com",
		Description: "Exported from WordPress",
		Authors: []Author{
			{Login: "jane", Email: "jane@example.com", DisplayName: "Jane Doe"},
		},
		Categories: []Term{
			{Taxonomy: "category", Slug: "news", Name: "News"},
		},
		Tags: []Term{
			{Taxonomy: "post_tag", Slug: "golang", Name: "Golang"},
		},
		Items: []Item{
			{
				Title:       "Migrating to GoPress",
				Slug:        "migrating-to-gopress",
				PostType:    "post",
				Status:      "publish",
				AuthorLogin: "jane",
				Content:     "<p>Zero PHP required.</p>",
				Excerpt:     "Short summary.",
				PublishedAt: pub,
				Categories: []ItemCategory{
					{Domain: "category", NiceName: "news", Name: "News"},
					{Domain: "post_tag", NiceName: "golang", Name: "Golang"},
				},
				Meta: map[string]string{"_seo_title": "Migrating"},
				Comments: []Comment{
					{AuthorName: "Bob", AuthorEmail: "bob@example.com", Content: "Awesome!", Approved: "1", Date: pub},
				},
			},
		},
	}

	var buf bytes.Buffer
	if err := Export(&buf, src); err != nil {
		t.Fatalf("export wxr: %v", err)
	}

	parsed, err := Parse(&buf)
	if err != nil {
		t.Fatalf("parse wxr: %v", err)
	}

	if parsed.SiteTitle != "Legacy WP Blog" || len(parsed.Authors) != 1 || len(parsed.Items) != 1 {
		t.Fatalf("unexpected parsed wxr: %+v", parsed)
	}
	item := parsed.Items[0]
	if item.Slug != "migrating-to-gopress" || len(item.Categories) != 2 || len(item.Comments) != 1 || item.Meta["_seo_title"] != "Migrating" {
		t.Fatalf("unexpected parsed item: %+v", item)
	}
}

func TestParseFollowsWordPressConventions(t *testing.T) {
	const file = `<?xml version="1.0"?>
<rss xmlns:excerpt="http://wordpress.org/export/1.2/excerpt/" xmlns:content="http://purl.org/rss/1.0/modules/content/" xmlns:wp="http://wordpress.org/export/1.2/">
<channel>
<title>My site</title>
<image><title>Icon title</title><link>https://example.com/icon</link></image>
<item>
<title>Empty body</title>
<content:encoded></content:encoded>
<excerpt:encoded>Only an excerpt</excerpt:encoded>
<wp:post_date>2026-01-02 09:00:00</wp:post_date>
<wp:post_date_gmt>2026-01-02 14:00:00</wp:post_date_gmt>
</item>
</channel>
</rss>`
	doc, err := Parse(strings.NewReader(file))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if doc.SiteTitle != "My site" || doc.SiteLink != "" {
		t.Errorf("the icon changed the site: title=%q link=%q", doc.SiteTitle, doc.SiteLink)
	}
	item := doc.Items[0]
	if item.Content != "" || item.Excerpt != "Only an excerpt" {
		t.Errorf("content=%q excerpt=%q", item.Content, item.Excerpt)
	}
	if want := time.Date(2026, 1, 2, 14, 0, 0, 0, time.UTC); !item.PublishedAt.Equal(want) {
		t.Errorf("published at %v, want the GMT value %v", item.PublishedAt, want)
	}
}

func TestExportEscapesAttributes(t *testing.T) {
	category := ItemCategory{Domain: "category", NiceName: `a"b&c`, Name: "A & B"}
	var buf bytes.Buffer
	if err := Export(&buf, &Document{Items: []Item{{Title: "T", Categories: []ItemCategory{category}}}}); err != nil {
		t.Fatalf("export: %v", err)
	}
	doc, err := Parse(&buf)
	if err != nil {
		t.Fatalf("the export is not valid XML: %v", err)
	}
	if got := doc.Items[0].Categories; len(got) != 1 || got[0] != category {
		t.Fatalf("categories = %+v", got)
	}
}

type brokenWriter struct{ remaining int }

func (w *brokenWriter) Write(p []byte) (int, error) {
	if w.remaining -= len(p); w.remaining < 0 {
		return 0, errors.New("disk full")
	}
	return len(p), nil
}

func TestExportReportsWriteErrors(t *testing.T) {
	if err := Export(&brokenWriter{remaining: 500}, &Document{Items: []Item{{Title: "T"}}}); err == nil {
		t.Fatal("a truncated export was reported as complete")
	}
}
