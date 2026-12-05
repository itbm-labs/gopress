package wxr

import (
	"encoding/xml"
	"fmt"
	"io"
	"strings"
	"time"
)

// Document represents a WordPress eXtended RSS (WXR 1.2) archive.
type Document struct {
	SiteTitle   string
	SiteLink    string
	Description string
	Authors     []Author
	Categories  []Term
	Tags        []Term
	Items       []Item
}

type Author struct {
	Login       string
	Email       string
	DisplayName string
}

type Term struct {
	Taxonomy    string
	Slug        string
	Name        string
	ParentSlug  string
	Description string
}

type Item struct {
	Title       string
	Slug        string
	PostType    string
	Status      string
	AuthorLogin string
	Content     string
	Excerpt     string
	PublishedAt time.Time
	Categories  []ItemCategory
	Meta        map[string]string
	Comments    []Comment
}

type ItemCategory struct {
	Domain   string // "category", "post_tag", etc.
	NiceName string
	Name     string
}

type Comment struct {
	AuthorName  string
	AuthorEmail string
	AuthorURL   string
	Date        time.Time
	Content     string
	Approved    string
}

// Parse streams a WordPress WXR XML file without loading raw XML DOM trees into RAM.
func Parse(r io.Reader) (*Document, error) {
	dec := xml.NewDecoder(r)
	doc := &Document{}

	var (
		inChannel  bool
		inItem     bool
		inAuthor   bool
		inCategory bool
		inTag      bool
		inComment  bool
		inMeta     bool

		curItem     Item
		curAuthor   Author
		curTerm     Term
		curComment  Comment
		curMetaKey  string
		curMetaVal  string
		currentElem string
	)

	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("wxr parse: %w", err)
		}

		switch t := tok.(type) {
		case xml.StartElement:
			name := t.Name.Local
			currentElem = name
			switch name {
			case "channel":
				inChannel = true
			case "author":
				if inChannel && !inItem {
					inAuthor = true
					curAuthor = Author{}
				}
			case "category":
				if inItem {
					cat := ItemCategory{}
					for _, a := range t.Attr {
						if a.Name.Local == "domain" {
							cat.Domain = a.Value
						}
						if a.Name.Local == "nicename" {
							cat.NiceName = a.Value
						}
					}
					var text string
					if err := dec.DecodeElement(&text, &t); err == nil {
						cat.Name = strings.TrimSpace(text)
						if cat.Domain != "" && cat.NiceName != "" {
							curItem.Categories = append(curItem.Categories, cat)
						}
					}
					currentElem = ""
				} else if inChannel {
					inCategory = true
					curTerm = Term{Taxonomy: "category"}
				}
			case "tag":
				if inChannel && !inItem {
					inTag = true
					curTerm = Term{Taxonomy: "post_tag"}
				}
			case "item":
				inItem = true
				curItem = Item{Meta: map[string]string{}}
			case "comment":
				if inItem {
					inComment = true
					curComment = Comment{}
				}
			case "postmeta":
				if inItem {
					inMeta = true
					curMetaKey = ""
					curMetaVal = ""
				}
			}

		case xml.CharData:
			val := string(t)
			if currentElem == "" {
				continue
			}
			switch {
			case inAuthor:
				switch currentElem {
				case "author_login":
					curAuthor.Login += val
				case "author_email":
					curAuthor.Email += val
				case "author_display_name":
					curAuthor.DisplayName += val
				}
			case inCategory:
				switch currentElem {
				case "category_nicename":
					curTerm.Slug += val
				case "cat_name":
					curTerm.Name += val
				case "category_parent":
					curTerm.ParentSlug += val
				case "category_description":
					curTerm.Description += val
				}
			case inTag:
				switch currentElem {
				case "tag_slug":
					curTerm.Slug += val
				case "tag_name":
					curTerm.Name += val
				case "tag_description":
					curTerm.Description += val
				}
			case inComment:
				switch currentElem {
				case "comment_author":
					curComment.AuthorName += val
				case "comment_author_email":
					curComment.AuthorEmail += val
				case "comment_author_url":
					curComment.AuthorURL += val
				case "comment_date_gmt", "comment_date":
					if curComment.Date.IsZero() {
						if ts, ok := parseWPTime(strings.TrimSpace(val)); ok {
							curComment.Date = ts
						}
					}
				case "comment_content":
					curComment.Content += val
				case "comment_approved":
					curComment.Approved += val
				}
			case inMeta:
				switch currentElem {
				case "meta_key":
					curMetaKey += val
				case "meta_value":
					curMetaVal += val
				}
			case inItem:
				switch currentElem {
				case "title":
					curItem.Title += val
				case "post_name":
					curItem.Slug += val
				case "post_type":
					curItem.PostType += val
				case "status":
					curItem.Status += val
				case "creator":
					curItem.AuthorLogin += val
				case "encoded":
					// In WXR both content:encoded and excerpt:encoded share local name "encoded";
					// first occurrence is content, second is excerpt.
					if curItem.Content == "" {
						curItem.Content += val
					} else {
						curItem.Excerpt += val
					}
				case "post_date_gmt", "post_date":
					if curItem.PublishedAt.IsZero() {
						if ts, ok := parseWPTime(strings.TrimSpace(val)); ok {
							curItem.PublishedAt = ts
						}
					}
				}
			case inChannel:
				switch currentElem {
				case "title":
					doc.SiteTitle += val
				case "link":
					doc.SiteLink += val
				case "description":
					doc.Description += val
				}
			}

		case xml.EndElement:
			name := t.Name.Local
			currentElem = ""
			switch name {
			case "author":
				if inAuthor {
					curAuthor.Login = strings.TrimSpace(curAuthor.Login)
					curAuthor.Email = strings.TrimSpace(curAuthor.Email)
					curAuthor.DisplayName = strings.TrimSpace(curAuthor.DisplayName)
					doc.Authors = append(doc.Authors, curAuthor)
					inAuthor = false
				}
			case "category":
				if inCategory {
					curTerm.Slug = strings.TrimSpace(curTerm.Slug)
					curTerm.Name = strings.TrimSpace(curTerm.Name)
					doc.Categories = append(doc.Categories, curTerm)
					inCategory = false
				}
			case "tag":
				if inTag {
					curTerm.Slug = strings.TrimSpace(curTerm.Slug)
					curTerm.Name = strings.TrimSpace(curTerm.Name)
					doc.Tags = append(doc.Tags, curTerm)
					inTag = false
				}
			case "comment":
				if inComment {
					curComment.AuthorName = strings.TrimSpace(curComment.AuthorName)
					curComment.AuthorEmail = strings.TrimSpace(curComment.AuthorEmail)
					curComment.Content = strings.TrimSpace(curComment.Content)
					curComment.Approved = strings.TrimSpace(curComment.Approved)
					curItem.Comments = append(curItem.Comments, curComment)
					inComment = false
				}
			case "postmeta":
				if inMeta {
					k := strings.TrimSpace(curMetaKey)
					if k != "" {
						curItem.Meta[k] = curMetaVal
					}
					inMeta = false
				}
			case "item":
				if inItem {
					curItem.Title = strings.TrimSpace(curItem.Title)
					curItem.Slug = strings.TrimSpace(curItem.Slug)
					curItem.PostType = strings.TrimSpace(curItem.PostType)
					if curItem.PostType == "" {
						curItem.PostType = "post"
					}
					curItem.Status = strings.TrimSpace(curItem.Status)
					if curItem.Status == "" {
						curItem.Status = "draft"
					}
					curItem.AuthorLogin = strings.TrimSpace(curItem.AuthorLogin)
					doc.Items = append(doc.Items, curItem)
					inItem = false
				}
			case "channel":
				inChannel = false
			}
		}
	}

	doc.SiteTitle = strings.TrimSpace(doc.SiteTitle)
	doc.SiteLink = strings.TrimSpace(doc.SiteLink)
	doc.Description = strings.TrimSpace(doc.Description)
	return doc, nil
}

// Export writes a valid WordPress WXR 1.2 XML export stream.
func Export(w io.Writer, doc *Document) error {
	if _, err := io.WriteString(w, xml.Header); err != nil {
		return err
	}
	if _, err := fmt.Fprintf(w, `<rss version="2.0" xmlns:excerpt="http://wordpress.org/export/1.2/excerpt/" xmlns:content="http://purl.org/rss/1.0/modules/content/" xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:wp="http://wordpress.org/export/1.2/">`+"\n<channel>\n"); err != nil {
		return err
	}
	writeTag := func(tag, val string) error {
		var buf strings.Builder
		_ = xml.EscapeText(&buf, []byte(val))
		_, err := fmt.Fprintf(w, "  <%s>%s</%s>\n", tag, buf.String(), tag)
		return err
	}

	_ = writeTag("title", doc.SiteTitle)
	_ = writeTag("link", doc.SiteLink)
	_ = writeTag("description", doc.Description)
	_ = writeTag("wp:wxr_version", "1.2")

	for _, a := range doc.Authors {
		_, _ = io.WriteString(w, "  <wp:author>\n")
		_ = writeTag("wp:author_login", a.Login)
		_ = writeTag("wp:author_email", a.Email)
		_ = writeTag("wp:author_display_name", a.DisplayName)
		_, _ = io.WriteString(w, "  </wp:author>\n")
	}

	for _, c := range doc.Categories {
		_, _ = io.WriteString(w, "  <wp:category>\n")
		_ = writeTag("wp:category_nicename", c.Slug)
		_ = writeTag("wp:cat_name", c.Name)
		_ = writeTag("wp:category_parent", c.ParentSlug)
		_ = writeTag("wp:category_description", c.Description)
		_, _ = io.WriteString(w, "  </wp:category>\n")
	}

	for _, t := range doc.Tags {
		_, _ = io.WriteString(w, "  <wp:tag>\n")
		_ = writeTag("wp:tag_slug", t.Slug)
		_ = writeTag("wp:tag_name", t.Name)
		_ = writeTag("wp:tag_description", t.Description)
		_, _ = io.WriteString(w, "  </wp:tag>\n")
	}

	for _, item := range doc.Items {
		_, _ = io.WriteString(w, "  <item>\n")
		_ = writeTag("title", item.Title)
		_ = writeTag("dc:creator", item.AuthorLogin)
		_ = writeTag("content:encoded", item.Content)
		_ = writeTag("excerpt:encoded", item.Excerpt)
		_ = writeTag("wp:post_name", item.Slug)
		_ = writeTag("wp:post_type", item.PostType)
		_ = writeTag("wp:status", item.Status)
		if !item.PublishedAt.IsZero() {
			_ = writeTag("wp:post_date_gmt", item.PublishedAt.UTC().Format("2006-01-02 15:04:05"))
		}
		for _, c := range item.Categories {
			var nameBuf strings.Builder
			_ = xml.EscapeText(&nameBuf, []byte(c.Name))
			_, _ = fmt.Fprintf(w, `    <category domain="%s" nicename="%s">%s</category>`+"\n", c.Domain, c.NiceName, nameBuf.String())
		}
		for k, v := range item.Meta {
			_, _ = io.WriteString(w, "    <wp:postmeta>\n")
			_ = writeTag("wp:meta_key", k)
			_ = writeTag("wp:meta_value", v)
			_, _ = io.WriteString(w, "    </wp:postmeta>\n")
		}
		for _, cm := range item.Comments {
			_, _ = io.WriteString(w, "    <wp:comment>\n")
			_ = writeTag("wp:comment_author", cm.AuthorName)
			_ = writeTag("wp:comment_author_email", cm.AuthorEmail)
			_ = writeTag("wp:comment_author_url", cm.AuthorURL)
			if !cm.Date.IsZero() {
				_ = writeTag("wp:comment_date_gmt", cm.Date.UTC().Format("2006-01-02 15:04:05"))
			}
			_ = writeTag("wp:comment_content", cm.Content)
			_ = writeTag("wp:comment_approved", cm.Approved)
			_, _ = io.WriteString(w, "    </wp:comment>\n")
		}
		_, _ = io.WriteString(w, "  </item>\n")
	}

	_, err := io.WriteString(w, "</channel>\n</rss>\n")
	return err
}

func parseWPTime(s string) (time.Time, bool) {
	if s == "" || s == "0000-00-00 00:00:00" {
		return time.Time{}, false
	}
	for _, layout := range []string{"2006-01-02 15:04:05", time.RFC3339, time.RFC1123Z} {
		if ts, err := time.Parse(layout, s); err == nil {
			return ts.UTC(), true
		}
	}
	return time.Time{}, false
}
