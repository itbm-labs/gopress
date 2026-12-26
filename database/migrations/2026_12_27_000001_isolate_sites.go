package migrations

import (
	"context"
	"strings"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/schema"

	"github.com/itbm-labs/gopress/internal/blocks"
	"github.com/itbm-labs/gopress/models"
)

const (
	superAdmin    = "super_admin"
	administrator = "administrator"
)

// addStorageBytesToPosts counts the files of existing attachments for the storage quota.
// The resized copies of their images are not in the count, because their size is unknown.
func addStorageBytesToPosts(ctx context.Context) error {
	err := schema.Alter(ctx, "posts", func(table *schema.Blueprint) {
		table.BigInteger("storage_bytes").Default(0)
	})
	if err != nil {
		return err
	}
	type attachment struct {
		ID   int64
		Meta db.JSON[struct {
			SizeBytes float64 `json:"size_bytes"`
		}]
	}
	attachments := db.Table("posts").Select("id", "meta").WhereEq("post_type", "attachment").WhereNotNull("meta")
	for att, err := range attachments.LazyByID[attachment](ctx, 200, "id") {
		if err != nil {
			return err
		}
		if size := int64(att.Meta.V.SizeBytes); size > 0 {
			if _, err := db.Table("posts").WhereEq("id", att.ID).Update(ctx, db.Values{"storage_bytes": size}); err != nil {
				return err
			}
		}
	}
	return nil
}

// sanitizeStoredRawHTML cleans raw HTML that people without the permission for it stored
// before GoPress sanitized blocks when it saves them. Visitors do not see a change,
// because the published HTML was always sanitized. It must run before
// moveRolesToSites, which removes the administrator role from the users table.
func sanitizeStoredRawHTML(ctx context.Context) error {
	roles := map[int64]string{}
	users, err := db.Table("users").Select("id", "role").Get[struct {
		ID   int64
		Role string
	}](ctx)
	if err != nil {
		return err
	}
	for _, u := range users {
		roles[u.ID] = u.Role
	}
	trusted := func(userID int64) bool { return roles[userID] == superAdmin || roles[userID] == administrator }

	type content struct {
		ID            int64
		AuthorID      int64
		ContentHTML   string
		ContentBlocks db.JSON[[]models.BlockNode]
	}
	clean := func(table string, columns []string, untrusted func(row content, node models.BlockNode) bool) error {
		rows := db.Table(table).Select(columns...).WhereNotNull("content_blocks")
		for row, err := range rows.LazyByID[content](ctx, 100, "id") {
			if err != nil {
				return err
			}
			nodes, changed := sanitizeNodes(row.ContentBlocks.V, func(node models.BlockNode) bool { return untrusted(row, node) })
			if !changed {
				continue
			}
			if _, err := db.Table(table).WhereEq("id", row.ID).Update(ctx, db.Values{"content_blocks": db.JSON[[]models.BlockNode]{V: nodes}}); err != nil {
				return err
			}
		}
		return nil
	}

	// Raw HTML that is part of the published HTML came from an administrator, who can
	// also edit the posts of others. The published HTML does not show this for shortcodes.
	err = clean("posts", []string{"id", "author_id", "content_html", "content_blocks"}, func(row content, node models.BlockNode) bool {
		if node.BlockType == "core/html" {
			raw, _ := node.Attributes["content"].(string)
			return !strings.Contains(row.ContentHTML, raw)
		}
		return !trusted(row.AuthorID)
	})
	if err != nil {
		return err
	}
	return clean("post_revisions", []string{"id", "author_id", "content_blocks"}, func(row content, _ models.BlockNode) bool {
		return !trusted(row.AuthorID)
	})
}

// sanitizeNodes returns nodes with the raw HTML of untrusted blocks sanitized, and
// reports whether that changed any of them.
func sanitizeNodes(nodes []models.BlockNode, untrusted func(models.BlockNode) bool) ([]models.BlockNode, bool) {
	out := make([]models.BlockNode, len(nodes))
	changed := false
	for i, node := range nodes {
		inner, innerChanged := sanitizeNodes(node.InnerBlocks, untrusted)
		node.InnerBlocks = nil
		if untrusted(node) {
			before := node.Attributes["content"]
			node = blocks.SanitizeRawBlocks([]models.BlockNode{node})[0]
			// Only text has raw HTML, and other values do not support a comparison.
			if text, ok := before.(string); ok && node.Attributes["content"] != text {
				changed = true
			}
		}
		node.InnerBlocks = inner
		changed = changed || innerChanged
		out[i] = node
	}
	return out, changed
}

// moveRolesToSites gives each account its role on every site, because roles applied to
// the whole network before. From now on, only the super_admin role is in the users table.
func moveRolesToSites(ctx context.Context) error {
	sites, err := db.Table("sites").Pluck[int64](ctx, "id")
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	type account struct {
		ID   int64
		Role string
	}
	for user, err := range db.Table("users").Select("id", "role").LazyByID[account](ctx, 200, "id") {
		if err != nil {
			return err
		}
		role := user.Role
		if role == superAdmin {
			role = administrator
		}
		for _, site := range sites {
			// Until now, GoPress did not use the roles that were in this table.
			membership := db.Values{"site_id": site, "user_id": user.ID}
			if err := db.Table("site_users").UpdateOrInsert(ctx, membership, db.Values{"role": role, "created_at": now, "updated_at": now}); err != nil {
				return err
			}
		}
	}
	_, err = db.Table("users").WhereNe("role", superAdmin).Update(ctx, db.Values{"role": "subscriber"})
	return err
}
