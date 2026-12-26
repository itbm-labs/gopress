package commands

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"maps"
	"strconv"
	"strings"

	laravel "go.laravel.com"
	"go.laravel.com/console"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"github.com/itbm-labs/gopress/internal/multisite"
	"github.com/itbm-labs/gopress/internal/options"
	"github.com/itbm-labs/gopress/models"
)

// SearchReplace replaces text in the content and settings of sites. It is useful for a
// move to another domain, for example from staging.example.com to example.com.
type SearchReplace struct {
	siteID int64
	dryRun bool
}

func (*SearchReplace) Name() string { return "search-replace" }
func (*SearchReplace) Description() string {
	return "Replace text in posts, terms, menus, comments, options, and site settings"
}

func (cmd *SearchReplace) Flags(flags *flag.FlagSet) {
	flags.Int64Var(&cmd.siteID, "site", 0, "Restrict replacement to a specific site ID (0 = all sites)")
	flags.BoolVar(&cmd.dryRun, "dry-run", false, "Preview counts without writing changes to the database")
}

func (*SearchReplace) Arguments() []laravel.Argument {
	return []laravel.Argument{
		{Name: "old", Description: "Exact substring to search for", Required: true},
		{Name: "new", Description: "Replacement string", Required: true},
	}
}

func (cmd *SearchReplace) Run(ctx context.Context, c *console.Console) error {
	r := &replacer{old: c.Args[0], new: c.Args[1]}
	if r.old == "" {
		return fmt.Errorf("search string cannot be empty")
	}

	affectedSites := map[int64]bool{}
	var results [][]string
	totalRows, totalReplacements := 0, 0
	record := func(table string, siteIDs []int64, replacements int) {
		for _, id := range siteIDs {
			affectedSites[id] = true
		}
		results = append(results, []string{table, strconv.Itoa(len(siteIDs)), strconv.Itoa(replacements)})
		totalRows += len(siteIDs)
		totalReplacements += replacements
	}

	siteIDs, n, err := replaceRows(ctx, cmd, r, "site_id", func(p *models.Post) (int64, db.Values) {
		values := db.Values{}
		r.text(values, "title", &p.Title)
		r.text(values, "excerpt", &p.Excerpt)
		found := r.count
		replaceJSON(r, values, "content_blocks", &p.ContentBlocks)
		blockCount := r.count - found
		// The HTML is a copy of the blocks, so do not count the same text again.
		r.text(values, "content_html", &p.ContentHTML)
		if blockCount > 0 {
			r.count = found + blockCount
		}
		if p.PostType != "attachment" {
			replaceJSON(r, values, "meta", &p.Meta)
		} else if url, ok := p.Meta.V["url"].(string); ok {
			// The other entries tell where the file is on the disk.
			if r.string(&url) {
				meta := maps.Clone(p.Meta.V)
				meta["url"] = url
				values["meta"] = db.JSON[map[string]any]{V: meta}
			}
		}
		replaceJSON(r, values, "seo", &p.SEO)
		return p.SiteID, values
	})
	if err != nil {
		return err
	}
	record("posts", siteIDs, n)

	siteIDs, n, err = replaceRows(ctx, cmd, r, "site_id", func(t *models.Term) (int64, db.Values) {
		values := db.Values{}
		r.text(values, "name", &t.Name)
		r.text(values, "description", &t.Description)
		return t.SiteID, values
	})
	if err != nil {
		return err
	}
	record("terms", siteIDs, n)

	siteIDs, n, err = replaceRows(ctx, cmd, r, "site_id", func(m *models.Menu) (int64, db.Values) {
		values := db.Values{}
		replaceJSON(r, values, "items", &m.Items)
		return m.SiteID, values
	})
	if err != nil {
		return err
	}
	record("menus", siteIDs, n)

	siteIDs, n, err = replaceRows(ctx, cmd, r, "site_id", func(cm *models.Comment) (int64, db.Values) {
		values := db.Values{}
		r.text(values, "content", &cm.Content)
		r.text(values, "author_url", &cm.AuthorURL)
		return cm.SiteID, values
	})
	if err != nil {
		return err
	}
	record("comments", siteIDs, n)

	siteIDs, n, err = replaceRows(ctx, cmd, r, "site_id", func(o *models.Option) (int64, db.Values) {
		values := db.Values{}
		replaceJSON(r, values, "value", &o.Value)
		return o.SiteID, values
	})
	if err != nil {
		return err
	}
	record("options", siteIDs, n)

	siteIDs, n, err = replaceRows(ctx, cmd, r, "id", func(s *models.Site) (int64, db.Values) {
		values := db.Values{}
		r.text(values, "name", &s.Name)
		r.text(values, "tagline", &s.Tagline)
		replaceJSON(r, values, "settings", &s.Settings)
		return s.ID, values
	})
	if err != nil {
		return err
	}
	record("sites", siteIDs, n)

	mode := "Dry run"
	if !cmd.dryRun {
		mode = "Applied"
		for siteID := range affectedSites {
			_ = options.FlushSite(ctx, siteID)
		}
		_ = multisite.InvalidateSitesCache(ctx)
	}
	c.Table([]string{"Table", "Rows Matched", "Replacements"}, results)
	c.Successf("%s: %d total replacements across %d rows.", mode, totalReplacements, totalRows)
	return nil
}

// replaceRows calls edit for each row of a table and stores the columns that it returns.
// It returns the site of each changed row and the number of replacements.
func replaceRows[T any](ctx context.Context, cmd *SearchReplace, r *replacer, siteColumn string, edit func(*T) (int64, db.Values)) ([]int64, int, error) {
	q := model.Query[T]()
	if cmd.siteID > 0 {
		q = q.WhereEq(siteColumn, cmd.siteID)
	}
	var siteIDs []int64
	r.count = 0
	for row, err := range q.LazyByID(ctx, 200) {
		if err != nil {
			return nil, 0, err
		}
		siteID, values := edit(&row)
		if len(values) == 0 {
			continue
		}
		siteIDs = append(siteIDs, siteID)
		if cmd.dryRun {
			continue
		}
		if err := model.Update(ctx, &row, values); err != nil {
			return nil, 0, err
		}
	}
	return siteIDs, r.count, nil
}

// replacer replaces one text with another and counts the replacements.
type replacer struct {
	old, new string
	count    int
}

func (r *replacer) string(s *string) bool {
	n := strings.Count(*s, r.old)
	if n == 0 {
		return false
	}
	*s = strings.ReplaceAll(*s, r.old, r.new)
	r.count += n
	return true
}

// text replaces the text of a column, and adds the column to values if it changed.
func (r *replacer) text(values db.Values, column string, field *string) {
	text := *field
	if r.string(&text) {
		values[column] = text
	}
}

// replaceJSON does the work of text for the strings inside a JSON column.
func replaceJSON[T any](r *replacer, values db.Values, column string, field *db.JSON[T]) {
	raw, err := json.Marshal(field.V)
	if err != nil {
		return
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber() // Large IDs do not fit in a float64.
	var tree any
	if decoder.Decode(&tree) != nil {
		return
	}
	before := r.count
	tree = r.tree(tree)
	if r.count == before {
		return
	}
	var updated T
	if raw, err = json.Marshal(tree); err == nil && json.Unmarshal(raw, &updated) == nil {
		values[column] = db.JSON[T]{V: updated}
	}
}

func (r *replacer) tree(v any) any {
	switch val := v.(type) {
	case string:
		r.string(&val)
		return val
	case []any:
		for i := range val {
			val[i] = r.tree(val[i])
		}
	case map[string]any:
		for key := range val {
			val[key] = r.tree(val[key])
		}
	}
	return v
}
