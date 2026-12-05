package themes

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/itbm-labs/gopress/models"
)

// WordPress Template Hierarchy candidate builders (highest to lowest specificity).

func SingleCandidates(post models.Post) []string {
	var c []string
	if post.PostType != "" && post.Slug != "" {
		c = append(c, fmt.Sprintf("single-%s-%s.html", post.PostType, post.Slug))
	}
	if post.PostType != "" {
		c = append(c, fmt.Sprintf("single-%s.html", post.PostType))
	}
	c = append(c, "single.html", "singular.html", "index.html")
	return c
}

func PageCandidates(page models.Post) []string {
	var c []string
	if tpl := strings.TrimSpace(page.Template); tpl != "" {
		tpl = filepath.Base(tpl)
		if !strings.HasSuffix(tpl, ".html") {
			tpl += ".html"
		}
		c = append(c, tpl)
	}
	if page.Slug != "" {
		c = append(c, fmt.Sprintf("page-%s.html", page.Slug))
	}
	if page.ID > 0 {
		c = append(c, fmt.Sprintf("page-%d.html", page.ID))
	}
	c = append(c, "page.html", "singular.html", "index.html")
	return c
}

func FrontPageCandidates() []string {
	return []string{"front-page.html", "home.html", "index.html"}
}

func HomeCandidates() []string {
	return []string{"home.html", "index.html"}
}

func TaxonomyCandidates(taxSlug, termSlug string) []string {
	var c []string
	if taxSlug == "category" {
		if termSlug != "" {
			c = append(c, fmt.Sprintf("category-%s.html", termSlug))
		}
		c = append(c, "category.html")
	} else if taxSlug == "post_tag" {
		if termSlug != "" {
			c = append(c, fmt.Sprintf("tag-%s.html", termSlug))
		}
		c = append(c, "tag.html")
	}
	if taxSlug != "" && termSlug != "" {
		c = append(c, fmt.Sprintf("taxonomy-%s-%s.html", taxSlug, termSlug))
	}
	if taxSlug != "" {
		c = append(c, fmt.Sprintf("taxonomy-%s.html", taxSlug))
	}
	c = append(c, "taxonomy.html", "archive.html", "index.html")
	return c
}

func AuthorCandidates(username string) []string {
	var c []string
	if username != "" {
		c = append(c, fmt.Sprintf("author-%s.html", username))
	}
	c = append(c, "author.html", "archive.html", "index.html")
	return c
}

func DateArchiveCandidates() []string {
	return []string{"date.html", "archive.html", "index.html"}
}

func PostTypeArchiveCandidates(postType string) []string {
	var c []string
	if postType != "" {
		c = append(c, fmt.Sprintf("archive-%s.html", postType))
	}
	c = append(c, "archive.html", "index.html")
	return c
}

func SearchCandidates() []string {
	return []string{"search.html", "index.html"}
}

func NotFoundCandidates() []string {
	return []string{"404.html", "index.html"}
}
