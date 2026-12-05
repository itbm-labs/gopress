package models

import (
	"time"

	"go.laravel.com/auth"
	"go.laravel.com/db"
)

type Taxonomy struct {
	ID           int64             `json:"id"`
	SiteID       int64             `json:"site_id"`
	Slug         string            `json:"slug"`
	Label        string            `json:"label"`
	Hierarchical bool              `json:"hierarchical" db:",default"`
	Public       bool              `json:"public" db:",default"`
	PostTypes    db.JSON[[]string] `json:"post_types"`
	RewriteSlug  string            `json:"rewrite_slug" db:",default"`
	CreatedAt    time.Time         `json:"created_at"`
	UpdatedAt    time.Time         `json:"updated_at"`

	Site  *Site  `json:"site,omitzero" model:"belongs_to"`
	Terms []Term `json:"terms,omitzero" model:"has_many"`
}

type Term struct {
	ID          int64                   `json:"id"`
	SiteID      int64                   `json:"site_id"`
	TaxonomyID  int64                   `json:"taxonomy_id"`
	ParentID    *int64                  `json:"parent_id"`
	Name        string                  `json:"name"`
	Slug        string                  `json:"slug"`
	Description string                  `json:"description"`
	Meta        db.JSON[map[string]any] `json:"meta"`
	Count       int64                   `json:"count" db:",default"`
	CreatedAt   time.Time               `json:"created_at"`
	UpdatedAt   time.Time               `json:"updated_at"`

	Site     *Site     `json:"site,omitzero" model:"belongs_to"`
	Taxonomy *Taxonomy `json:"taxonomy,omitzero" model:"belongs_to"`
	Posts    []Post    `json:"posts,omitzero" model:"belongs_to_many,table=term_relationships,parent_column=term_id,related_column=post_id"`
}

type MenuItem struct {
	ID       string     `json:"id"`
	Label    string     `json:"label"`
	URL      string     `json:"url"`
	Type     string     `json:"type"` // "custom", "post", "page", "taxonomy"
	ObjectID int64      `json:"object_id,omitempty"`
	Target   string     `json:"target,omitempty"`
	Children []MenuItem `json:"children,omitempty"`
}

type Menu struct {
	ID        int64               `json:"id"`
	SiteID    int64               `json:"site_id"`
	Name      string              `json:"name"`
	Slug      string              `json:"slug"`
	Location  string              `json:"location" db:",default"`
	Items     db.JSON[[]MenuItem] `json:"items"`
	CreatedAt time.Time           `json:"created_at"`
	UpdatedAt time.Time           `json:"updated_at"`
}

func ManageTaxonomies() auth.Ability[User] {
	return RequireCapability(CapManageCategories)
}

func ManageMenus() auth.Ability[User] {
	return RequireCapability(CapEditThemeOptions)
}
