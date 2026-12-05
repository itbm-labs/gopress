package wxr

import (
	"bytes"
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
