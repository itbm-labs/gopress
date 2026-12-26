package wxr

import (
	"encoding/xml"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
	"time"
)

const (
	wpTimeLayout = "2006-01-02 15:04:05"

	excerptNamespacePrefix = "http://wordpress.org/export/"
)

// Document represents a WordPress eXtended RSS (WXR 1.2) archive.
type Document struct {
	SiteTitle   string
	SiteLink    string
	Description string
	Authors     []Author
	Categories  []Term
	Tags        []Term
	Terms       []Term // terms of other taxonomies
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
	ID          string
	Title       string
	Slug        string
	PostType    string
	Status      string
	AuthorLogin string
	Content     string
	Excerpt     string
	// HasPassword reports that WordPress asks visitors for a password.
	HasPassword   bool
	CommentStatus string // "open", "closed", or empty when the file does not say
	PublishedAt   time.Time
	Categories    []ItemCategory
	Meta          map[string]string
	Comments      []Comment
	// AttachmentURL is the address of the file of an attachment.
	AttachmentURL string
}

type ItemCategory struct {
	Domain   string // "category", "post_tag", etc.
	NiceName string
	Name     string
}

type Comment struct {
	ID          string
	ParentID    string // "0" or empty for a top-level comment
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
		inTerm     bool
		inComment  bool
		inMeta     bool
		inImage    bool

		curItem     Item
		curAuthor   Author
		curTerm     Term
		curComment  Comment
		curMetaKey  string
		curMetaVal  string
		currentElem xml.Name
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
			currentElem = t.Name
			switch name {
			case "channel":
				inChannel = true
			case "image":
				// The site icon has its own title and link, which are not the site's.
				inImage = true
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
					currentElem = xml.Name{}
				} else if inChannel {
					inCategory = true
					curTerm = Term{Taxonomy: "category"}
				}
			case "tag":
				if inChannel && !inItem {
					inTag = true
					curTerm = Term{Taxonomy: "post_tag"}
				}
			case "term":
				if inChannel && !inItem {
					inTerm = true
					curTerm = Term{}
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
			if currentElem.Local == "" || inImage {
				continue
			}
			switch {
			case inAuthor:
				switch currentElem.Local {
				case "author_login":
					curAuthor.Login += val
				case "author_email":
					curAuthor.Email += val
				case "author_display_name":
					curAuthor.DisplayName += val
				}
			case inCategory:
				switch currentElem.Local {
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
				switch currentElem.Local {
				case "tag_slug":
					curTerm.Slug += val
				case "tag_name":
					curTerm.Name += val
				case "tag_description":
					curTerm.Description += val
				}
			case inTerm:
				switch currentElem.Local {
				case "term_taxonomy":
					curTerm.Taxonomy += val
				case "term_slug":
					curTerm.Slug += val
				case "term_name":
					curTerm.Name += val
				case "term_parent":
					curTerm.ParentSlug += val
				case "term_description":
					curTerm.Description += val
				}
			case inComment:
				switch currentElem.Local {
				case "comment_author":
					curComment.AuthorName += val
				case "comment_author_email":
					curComment.AuthorEmail += val
				case "comment_author_url":
					curComment.AuthorURL += val
				case "comment_id":
					curComment.ID += val
				case "comment_parent":
					curComment.ParentID += val
				case "comment_date_gmt", "comment_date":
					setWPTime(&curComment.Date, currentElem.Local, val)
				case "comment_content":
					curComment.Content += val
				case "comment_approved":
					curComment.Approved += val
				}
			case inMeta:
				switch currentElem.Local {
				case "meta_key":
					curMetaKey += val
				case "meta_value":
					curMetaVal += val
				}
			case inItem:
				switch currentElem.Local {
				case "title":
					curItem.Title += val
				case "post_id":
					curItem.ID += val
				case "attachment_url":
					curItem.AttachmentURL += val
				case "post_name":
					curItem.Slug += val
				case "post_type":
					curItem.PostType += val
				case "status":
					curItem.Status += val
				case "comment_status":
					curItem.CommentStatus += val
				case "post_password":
					curItem.HasPassword = curItem.HasPassword || strings.TrimSpace(val) != ""
				case "creator":
					curItem.AuthorLogin += val
				case "encoded":
					// content:encoded and excerpt:encoded differ only in their namespace.
					if strings.HasPrefix(currentElem.Space, excerptNamespacePrefix) {
						curItem.Excerpt += val
					} else {
						curItem.Content += val
					}
				case "post_date_gmt", "post_date":
					setWPTime(&curItem.PublishedAt, currentElem.Local, val)
				}
			case inChannel:
				switch currentElem.Local {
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
			currentElem = xml.Name{}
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
					curTerm.ParentSlug = strings.TrimSpace(curTerm.ParentSlug)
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
			case "term":
				if inTerm {
					curTerm.Taxonomy = strings.TrimSpace(curTerm.Taxonomy)
					curTerm.Slug = strings.TrimSpace(curTerm.Slug)
					curTerm.Name = strings.TrimSpace(curTerm.Name)
					curTerm.ParentSlug = strings.TrimSpace(curTerm.ParentSlug)
					doc.Terms = append(doc.Terms, curTerm)
					inTerm = false
				}
			case "comment":
				if inComment {
					curComment.AuthorName = strings.TrimSpace(curComment.AuthorName)
					curComment.AuthorEmail = strings.TrimSpace(curComment.AuthorEmail)
					curComment.Content = strings.TrimSpace(curComment.Content)
					curComment.Approved = strings.TrimSpace(curComment.Approved)
					curComment.ID = strings.TrimSpace(curComment.ID)
					curComment.ParentID = strings.TrimSpace(curComment.ParentID)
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
					curItem.CommentStatus = strings.TrimSpace(curItem.CommentStatus)
					doc.Items = append(doc.Items, curItem)
					inItem = false
				}
			case "image":
				inImage = false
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
	x := &exporter{w: w}
	x.raw(xml.Header)
	x.raw(`<rss version="2.0" xmlns:excerpt="http://wordpress.org/export/1.2/excerpt/" xmlns:content="http://purl.org/rss/1.0/modules/content/" xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:wp="http://wordpress.org/export/1.2/">` + "\n<channel>\n")
	x.tag("title", doc.SiteTitle)
	x.tag("link", doc.SiteLink)
	x.tag("description", doc.Description)
	x.tag("wp:wxr_version", "1.2")

	for _, a := range doc.Authors {
		x.raw("  <wp:author>\n")
		x.tag("wp:author_login", a.Login)
		x.tag("wp:author_email", a.Email)
		x.tag("wp:author_display_name", a.DisplayName)
		x.raw("  </wp:author>\n")
	}

	for _, c := range doc.Categories {
		x.raw("  <wp:category>\n")
		x.tag("wp:category_nicename", c.Slug)
		x.tag("wp:cat_name", c.Name)
		x.tag("wp:category_parent", c.ParentSlug)
		x.tag("wp:category_description", c.Description)
		x.raw("  </wp:category>\n")
	}

	for _, t := range doc.Tags {
		x.raw("  <wp:tag>\n")
		x.tag("wp:tag_slug", t.Slug)
		x.tag("wp:tag_name", t.Name)
		x.tag("wp:tag_description", t.Description)
		x.raw("  </wp:tag>\n")
	}

	for _, t := range doc.Terms {
		x.raw("  <wp:term>\n")
		x.tag("wp:term_taxonomy", t.Taxonomy)
		x.tag("wp:term_slug", t.Slug)
		x.tag("wp:term_parent", t.ParentSlug)
		x.tag("wp:term_name", t.Name)
		x.tag("wp:term_description", t.Description)
		x.raw("  </wp:term>\n")
	}

	for _, item := range doc.Items {
		x.item(item)
	}

	x.raw("</channel>\n</rss>\n")
	return x.err
}

// exporter writes XML fragments and remembers the first write error.
type exporter struct {
	w   io.Writer
	err error
}

func (x *exporter) raw(s string) {
	if x.err == nil {
		_, x.err = io.WriteString(x.w, s)
	}
}

func (x *exporter) tag(name, value string) {
	x.raw("  <" + name + ">" + escape(value) + "</" + name + ">\n")
}

func (x *exporter) date(name string, t time.Time) {
	if !t.IsZero() {
		x.tag(name, t.UTC().Format(wpTimeLayout))
	}
}

func (x *exporter) item(item Item) {
	x.raw("  <item>\n")
	x.tag("title", item.Title)
	x.tag("dc:creator", item.AuthorLogin)
	x.tag("content:encoded", item.Content)
	x.tag("excerpt:encoded", item.Excerpt)
	x.tag("wp:post_id", item.ID)
	x.tag("wp:post_name", item.Slug)
	x.tag("wp:post_type", item.PostType)
	x.tag("wp:status", item.Status)
	x.tag("wp:comment_status", item.CommentStatus)
	x.date("wp:post_date_gmt", item.PublishedAt)
	if item.AttachmentURL != "" {
		x.tag("wp:attachment_url", item.AttachmentURL)
	}
	for _, c := range item.Categories {
		x.raw(fmt.Sprintf(`    <category domain="%s" nicename="%s">%s</category>`+"\n", escape(c.Domain), escape(c.NiceName), escape(c.Name)))
	}
	for _, key := range slices.Sorted(maps.Keys(item.Meta)) {
		x.raw("    <wp:postmeta>\n")
		x.tag("wp:meta_key", key)
		x.tag("wp:meta_value", item.Meta[key])
		x.raw("    </wp:postmeta>\n")
	}
	for _, c := range item.Comments {
		x.raw("    <wp:comment>\n")
		x.tag("wp:comment_id", c.ID)
		x.tag("wp:comment_author", c.AuthorName)
		x.tag("wp:comment_author_email", c.AuthorEmail)
		x.tag("wp:comment_author_url", c.AuthorURL)
		x.date("wp:comment_date_gmt", c.Date)
		x.tag("wp:comment_content", c.Content)
		x.tag("wp:comment_approved", c.Approved)
		x.tag("wp:comment_parent", c.ParentID)
		x.raw("    </wp:comment>\n")
	}
	x.raw("  </item>\n")
}

func escape(s string) string {
	var buf strings.Builder
	_ = xml.EscapeText(&buf, []byte(s)) // A strings.Builder never fails.
	return buf.String()
}

// setWPTime stores a parsed date. WordPress writes each date twice, in site time and
// in GMT. The GMT value wins because the site's time zone is not in the export.
func setWPTime(dst *time.Time, elem, val string) {
	if !dst.IsZero() && !strings.HasSuffix(elem, "_gmt") {
		return
	}
	if ts, ok := parseWPTime(strings.TrimSpace(val)); ok {
		*dst = ts
	}
}

func parseWPTime(s string) (time.Time, bool) {
	if s == "" || s == "0000-00-00 00:00:00" {
		return time.Time{}, false
	}
	for _, layout := range []string{wpTimeLayout, time.RFC3339, time.RFC1123Z} {
		if ts, err := time.Parse(layout, s); err == nil {
			return ts.UTC(), true
		}
	}
	return time.Time{}, false
}
