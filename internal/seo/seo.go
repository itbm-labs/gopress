package seo

import (
	"encoding/json"
	"encoding/xml"
	"fmt"
	"html/template"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/itbm-labs/gopress/internal/permalinks"
	"github.com/itbm-labs/gopress/models"
)

// MetaTags holds structured head metadata rendered by public theme templates.
type MetaTags struct {
	Title       string
	Description string
	Canonical   string
	Robots      string
	OGType      string
	OGImage     string
	SiteName    string
	JSONLD      template.JS
}

// BuildPostMeta computes SEO metadata and JSON-LD Article/WebPage schema for a post or page.
func BuildPostMeta(baseURL string, site models.Site, post models.Post, cptRewrite string) MetaTags {
	title := post.SEO.V.Title
	if title == "" {
		title = post.Title
	}
	suffix := site.Settings.V.SEOTitleSuffix
	if suffix == "" {
		suffix = site.Name
	}
	fullTitle := title
	if suffix != "" && !strings.Contains(title, suffix) {
		fullTitle = title + " — " + suffix
	}

	desc := post.SEO.V.Description
	if desc == "" {
		desc = post.Excerpt
	}
	if desc == "" {
		desc = site.Tagline
	}

	canonical := post.SEO.V.Canonical
	if canonical == "" {
		canonical = strings.TrimRight(baseURL, "/") + permalinks.BuildURL(site.PermalinkStructure, post, cptRewrite)
	}

	robots := "index, follow"
	if post.SEO.V.NoIndex || post.Status != models.PostStatusPublish {
		robots = "noindex, nofollow"
	}

	ogImage := post.SEO.V.OGImage
	if ogImage == "" {
		ogImage = site.Settings.V.DefaultOGImage
	}

	schemaType := post.SEO.V.SchemaType
	if schemaType == "" {
		if post.PostType == "page" {
			schemaType = "WebPage"
		} else {
			schemaType = "Article"
		}
	}

	ld := map[string]any{
		"@context":    "https://schema.org",
		"@type":       schemaType,
		"headline":    post.Title,
		"description": desc,
		"url":         canonical,
		"publisher": map[string]any{
			"@type": "Organization",
			"name":  site.Name,
		},
	}
	if post.PublishedAt != nil {
		ld["datePublished"] = post.PublishedAt.UTC().Format(time.RFC3339)
	}
	if !post.UpdatedAt.IsZero() {
		ld["dateModified"] = post.UpdatedAt.UTC().Format(time.RFC3339)
	}
	if post.Author != nil {
		ld["author"] = map[string]any{
			"@type": "Person",
			"name":  post.Author.Name,
		}
	}
	if ogImage != "" {
		ld["image"] = ogImage
	}
	ldBytes, _ := json.Marshal(ld)

	return MetaTags{
		Title:       fullTitle,
		Description: desc,
		Canonical:   canonical,
		Robots:      robots,
		OGType:      "article",
		OGImage:     ogImage,
		SiteName:    site.Name,
		JSONLD:      template.JS(ldBytes),
	}
}

// BuildSiteMeta computes SEO metadata and JSON-LD WebSite schema for home/archive pages.
func BuildSiteMeta(baseURL string, site models.Site, pageTitle, desc, path string) MetaTags {
	fullTitle := site.Name
	if pageTitle != "" && pageTitle != site.Name {
		fullTitle = pageTitle + " — " + site.Name
	}
	if desc == "" {
		desc = site.Tagline
	}
	canonical := strings.TrimRight(baseURL, "/") + path
	ldBytes, _ := json.Marshal(map[string]any{
		"@context":    "https://schema.org",
		"@type":       "WebSite",
		"name":        site.Name,
		"description": desc,
		"url":         strings.TrimRight(baseURL, "/") + "/",
	})
	return MetaTags{
		Title:       fullTitle,
		Description: desc,
		Canonical:   canonical,
		Robots:      "index, follow",
		OGType:      "website",
		OGImage:     site.Settings.V.DefaultOGImage,
		SiteName:    site.Name,
		JSONLD:      template.JS(ldBytes),
	}
}

// RSS 2.0 XML structures.
type rssDocument struct {
	XMLName xml.Name   `xml:"rss"`
	Version string     `xml:"version,attr"`
	XMLNSDC string     `xml:"xmlns:dc,attr"`
	Channel rssChannel `xml:"channel"`
}

type rssChannel struct {
	Title         string    `xml:"title"`
	Link          string    `xml:"link"`
	Description   string    `xml:"description"`
	Language      string    `xml:"language"`
	LastBuildDate string    `xml:"lastBuildDate"`
	Generator     string    `xml:"generator"`
	Items         []rssItem `xml:"item"`
}

type rssItem struct {
	Title       string `xml:"title"`
	Link        string `xml:"link"`
	GUID        string `xml:"guid"`
	PubDate     string `xml:"pubDate"`
	Description string `xml:"description"`
	Creator     string `xml:"dc:creator,omitempty"` // The author element of RSS takes an email address.
}

// RenderRSS generates an RSS 2.0 XML feed for the given site and published posts.
func RenderRSS(baseURL string, site models.Site, posts []models.Post) ([]byte, error) {
	base := strings.TrimRight(baseURL, "/")
	items := make([]rssItem, 0, len(posts))
	lastBuild := time.Now().UTC()

	for i, p := range posts {
		link := base + permalinks.BuildURL(site.PermalinkStructure, p, "")
		pub := p.CreatedAt
		if p.PublishedAt != nil {
			pub = *p.PublishedAt
		}
		if i == 0 && !pub.IsZero() {
			lastBuild = pub
		}
		author := ""
		if p.Author != nil {
			author = p.Author.Name
		}
		desc := p.Excerpt
		if desc == "" {
			desc = p.ContentHTML
		}
		items = append(items, rssItem{
			Title:       p.Title,
			Link:        link,
			GUID:        link,
			PubDate:     pub.UTC().Format(time.RFC1123Z),
			Description: desc,
			Creator:     author,
		})
	}

	doc := rssDocument{
		Version: "2.0",
		XMLNSDC: "http://purl.org/dc/elements/1.1/",
		Channel: rssChannel{
			Title:         site.Name,
			Link:          base + "/",
			Description:   site.Tagline,
			Language:      site.Language(),
			LastBuildDate: lastBuild.UTC().Format(time.RFC1123Z),
			Generator:     "GoPress",
			Items:         items,
		},
	}

	raw, err := xml.MarshalIndent(doc, "", "  ")
	if err != nil {
		return nil, err
	}
	return append([]byte(xml.Header), raw...), nil
}

// Atom 1.0 XML structures.
type atomFeed struct {
	XMLName xml.Name    `xml:"feed"`
	XMLNS   string      `xml:"xmlns,attr"`
	Title   string      `xml:"title"`
	ID      string      `xml:"id"`
	Updated string      `xml:"updated"`
	Author  atomAuthor  `xml:"author"`
	Link    atomLink    `xml:"link"`
	Entries []atomEntry `xml:"entry"`
}

type atomAuthor struct {
	Name string `xml:"name"`
}

type atomLink struct {
	Href string `xml:"href,attr"`
	Rel  string `xml:"rel,attr,omitempty"`
}

type atomEntry struct {
	Title   string   `xml:"title"`
	ID      string   `xml:"id"`
	Updated string   `xml:"updated"`
	Link    atomLink `xml:"link"`
	Summary string   `xml:"summary"`
}

// RenderAtom generates an Atom 1.0 XML feed.
func RenderAtom(baseURL string, site models.Site, posts []models.Post) ([]byte, error) {
	base := strings.TrimRight(baseURL, "/")
	entries := make([]atomEntry, 0, len(posts))
	updated := time.Now().UTC()

	for i, p := range posts {
		link := base + permalinks.BuildURL(site.PermalinkStructure, p, "")
		ts := p.UpdatedAt
		if ts.IsZero() && p.PublishedAt != nil {
			ts = *p.PublishedAt
		}
		if i == 0 && !ts.IsZero() {
			updated = ts
		}
		entries = append(entries, atomEntry{
			Title:   p.Title,
			ID:      link,
			Updated: ts.UTC().Format(time.RFC3339),
			Link:    atomLink{Href: link},
			Summary: p.Excerpt,
		})
	}

	feed := atomFeed{
		XMLNS:   "http://www.w3.org/2005/Atom",
		Title:   site.Name,
		ID:      base + "/feed/atom",
		Author:  atomAuthor{Name: site.Name},
		Updated: updated.UTC().Format(time.RFC3339),
		Link:    atomLink{Href: base + "/feed/atom", Rel: "self"},
		Entries: entries,
	}

	raw, err := xml.MarshalIndent(feed, "", "  ")
	if err != nil {
		return nil, err
	}
	return append([]byte(xml.Header), raw...), nil
}

// Sitemap structures (chunked 2,000 URLs per sitemap per WordPress core).
const SitemapChunkSize = 2000

type SitemapEntry struct {
	Loc     string
	LastMod time.Time
}

type sitemapIndexDoc struct {
	XMLName  xml.Name          `xml:"sitemapindex"`
	XMLNS    string            `xml:"xmlns,attr"`
	Sitemaps []sitemapIndexRef `xml:"sitemap"`
}

type sitemapIndexRef struct {
	Loc     string `xml:"loc"`
	LastMod string `xml:"lastmod,omitempty"`
}

type urlSetDoc struct {
	XMLName xml.Name        `xml:"urlset"`
	XMLNS   string          `xml:"xmlns,attr"`
	URLs    []sitemapURLRef `xml:"url"`
}

type sitemapURLRef struct {
	Loc     string `xml:"loc"`
	LastMod string `xml:"lastmod,omitempty"`
}

// RenderSitemapIndex generates /sitemap.xml referencing chunked sub-sitemaps.
func RenderSitemapIndex(baseURL string, chunks map[string]int, lastMod time.Time) ([]byte, error) {
	base := strings.TrimRight(baseURL, "/")
	var refs []sitemapIndexRef
	for _, kind := range slices.Sorted(maps.Keys(chunks)) {
		pages := (chunks[kind] + SitemapChunkSize - 1) / SitemapChunkSize
		for p := 1; p <= pages; p++ {
			refs = append(refs, sitemapIndexRef{
				Loc:     fmt.Sprintf("%s/sitemap-%s-%d.xml", base, kind, p),
				LastMod: lastMod.UTC().Format(time.RFC3339),
			})
		}
	}
	doc := sitemapIndexDoc{
		XMLNS:    "http://www.sitemaps.org/schemas/sitemap/0.9",
		Sitemaps: refs,
	}
	raw, err := xml.MarshalIndent(doc, "", "  ")
	if err != nil {
		return nil, err
	}
	return append([]byte(xml.Header), raw...), nil
}

// RenderSitemapURLSet generates an individual sub-sitemap XML document.
func RenderSitemapURLSet(entries []SitemapEntry) ([]byte, error) {
	urls := make([]sitemapURLRef, 0, len(entries))
	for _, e := range entries {
		lm := ""
		if !e.LastMod.IsZero() {
			lm = e.LastMod.UTC().Format(time.RFC3339)
		}
		urls = append(urls, sitemapURLRef{
			Loc:     e.Loc,
			LastMod: lm,
		})
	}
	doc := urlSetDoc{
		XMLNS: "http://www.sitemaps.org/schemas/sitemap/0.9",
		URLs:  urls,
	}
	raw, err := xml.MarshalIndent(doc, "", "  ")
	if err != nil {
		return nil, err
	}
	return append([]byte(xml.Header), raw...), nil
}
