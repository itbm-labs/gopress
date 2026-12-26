package permalinks

import (
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/itbm-labs/gopress/models"
)

// Common WordPress permalink presets.
const (
	StructurePlain        = "plain"
	StructurePostName     = "/%postname%/"
	StructureDayAndName   = "/%year%/%monthnum%/%day%/%postname%/"
	StructureMonthAndName = "/%year%/%monthnum%/%postname%/"
	StructureNumeric      = "/archives/%post_id%"
)

// Structures lists the permalink structures that Match can resolve.
var Structures = []string{
	StructurePlain,
	StructurePostName,
	StructureDayAndName,
	StructureMonthAndName,
	StructureNumeric,
}

// MatchResult describes what a public URL path resolved to.
type MatchResult struct {
	Kind     string // "post_id", "post_slug", "cpt_slug", "date_archive"
	PostID   int64
	PostType string
	Slug     string
	Year     int
	Month    int
	Day      int
}

var (
	reNonSlug    = regexp.MustCompile(`[^a-z0-9-]+`)
	reMultiDash  = regexp.MustCompile(`-{2,}`)
	reDayName    = regexp.MustCompile(`^/(\d{4})/(\d{2})/(\d{2})/([^/]+)/?$`)
	reMonthName  = regexp.MustCompile(`^/(\d{4})/(\d{2})/([^/]+)/?$`)
	reNumeric    = regexp.MustCompile(`^/archives/(\d+)/?$`)
	reSingleSlug = regexp.MustCompile(`^/([^/]+)/?$`)
	reTwoSegment = regexp.MustCompile(`^/([^/]+)/([^/]+)/?$`)
)

// Slugify converts arbitrary text into a clean URL slug.
func Slugify(input string) string {
	s := strings.ToLower(strings.TrimSpace(input))
	s = reNonSlug.ReplaceAllString(s, "-")
	s = reMultiDash.ReplaceAllString(s, "-")
	s = strings.Trim(s, "-")
	if s == "" {
		return "untitled"
	}
	return s
}

// BuildURL generates the canonical relative URL for a post, page, or Custom Post Type.
func BuildURL(structure string, post models.Post, cptRewriteSlug string) string {
	if post.PostType == "page" {
		return "/" + post.Slug + "/"
	}
	if post.PostType != "" && post.PostType != "post" {
		base := cptRewriteSlug
		if base == "" {
			base = post.PostType
		}
		return "/" + strings.Trim(base, "/") + "/" + post.Slug + "/"
	}

	if structure == "" {
		structure = StructurePostName
	}
	if structure == StructurePlain {
		return fmt.Sprintf("/?p=%d", post.ID)
	}

	ref := post.CreatedAt
	if post.PublishedAt != nil && !post.PublishedAt.IsZero() {
		ref = *post.PublishedAt
	}
	if ref.IsZero() {
		ref = time.Now().UTC()
	}

	replacer := strings.NewReplacer(
		"%year%", fmt.Sprintf("%04d", ref.Year()),
		"%monthnum%", fmt.Sprintf("%02d", int(ref.Month())),
		"%day%", fmt.Sprintf("%02d", ref.Day()),
		"%post_id%", strconv.FormatInt(post.ID, 10),
		"%postname%", post.Slug,
	)
	out := replacer.Replace(structure)
	if !strings.HasPrefix(out, "/") {
		out = "/" + out
	}
	return out
}

// Match resolves an incoming URL path and query against the built-in permalink
// structures and any registered CPT rewrite bases (map[rewriteSlug]postType).
func Match(path string, query url.Values, cptBases map[string]string) (MatchResult, bool) {
	if pVal := query.Get("p"); pVal != "" {
		if id, err := strconv.ParseInt(pVal, 10, 64); err == nil && id > 0 {
			return MatchResult{Kind: "post_id", PostID: id, PostType: "post"}, true
		}
	}
	if pageID := query.Get("page_id"); pageID != "" {
		if id, err := strconv.ParseInt(pageID, 10, 64); err == nil && id > 0 {
			return MatchResult{Kind: "post_id", PostID: id, PostType: "page"}, true
		}
	}

	if m := reNumeric.FindStringSubmatch(path); len(m) == 2 {
		if id, err := strconv.ParseInt(m[1], 10, 64); err == nil {
			return MatchResult{Kind: "post_id", PostID: id, PostType: "post"}, true
		}
	}

	if m := reDayName.FindStringSubmatch(path); len(m) == 5 {
		y, _ := strconv.Atoi(m[1])
		mo, _ := strconv.Atoi(m[2])
		d, _ := strconv.Atoi(m[3])
		return MatchResult{
			Kind:     "post_slug",
			PostType: "post",
			Year:     y,
			Month:    mo,
			Day:      d,
			Slug:     m[4],
		}, true
	}

	if m := reMonthName.FindStringSubmatch(path); len(m) == 4 {
		y, _ := strconv.Atoi(m[1])
		mo, _ := strconv.Atoi(m[2])
		return MatchResult{
			Kind:     "post_slug",
			PostType: "post",
			Year:     y,
			Month:    mo,
			Slug:     m[3],
		}, true
	}

	if len(cptBases) > 0 {
		if m := reTwoSegment.FindStringSubmatch(path); len(m) == 3 {
			if postType, ok := cptBases[m[1]]; ok {
				return MatchResult{
					Kind:     "cpt_slug",
					PostType: postType,
					Slug:     m[2],
				}, true
			}
		}
	}

	if m := reSingleSlug.FindStringSubmatch(path); len(m) == 2 {
		return MatchResult{
			Kind: "post_slug",
			Slug: m[1],
		}, true
	}

	return MatchResult{}, false
}

// NeedsCanonicalRedirect reports whether the request path differs from the canonical URL.
// Trailing slashes are normalized before comparison because Go HTTP routers strip
// trailing slashes from incoming paths before dispatching fallback handlers.
func NeedsCanonicalRedirect(reqPath, reqRawQuery, canonical string) bool {
	if strings.Contains(canonical, "?") {
		current := reqPath
		if reqRawQuery != "" {
			current += "?" + reqRawQuery
		}
		return current != canonical
	}
	normReq := strings.TrimRight(reqPath, "/")
	if normReq == "" {
		normReq = "/"
	}
	normCanon := strings.TrimRight(canonical, "/")
	if normCanon == "" {
		normCanon = "/"
	}
	if normReq != normCanon {
		return true
	}
	// Redirect plain permalink queries (/?p=123 or /?page_id=45) to pretty canonical URLs.
	if reqRawQuery != "" {
		if q, err := url.ParseQuery(reqRawQuery); err == nil {
			if q.Get("p") != "" || q.Get("page_id") != "" {
				return true
			}
		}
	}
	return false
}
