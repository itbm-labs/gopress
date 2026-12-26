package actions

import (
	"cmp"
	"context"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"github.com/itbm-labs/gopress/internal/options"
	"github.com/itbm-labs/gopress/internal/permalinks"
	"github.com/itbm-labs/gopress/models"
)

// TermInput holds the fields of a new category, tag, or custom taxonomy term.
type TermInput struct {
	TaxonomyID  int64
	ParentID    *int64
	Name        string
	Slug        string
	Description string
}

// CreateTerm adds a term to one of the site's taxonomies.
func CreateTerm(ctx context.Context, site models.Site, in TermInput) (models.Term, error) {
	found, err := model.Query[models.Taxonomy]().WhereEq("site_id", site.ID).WhereEq("id", in.TaxonomyID).Exists(ctx)
	if err != nil {
		return models.Term{}, err
	}
	if !found {
		return models.Term{}, invalid("taxonomy_id", "The selected taxonomy is not part of this site.")
	}

	inTaxonomy := func() *model.Builder[models.Term] {
		return model.Query[models.Term]().WhereEq("site_id", site.ID).WhereEq("taxonomy_id", in.TaxonomyID)
	}
	if in.ParentID != nil {
		found, err := inTaxonomy().WhereEq("id", *in.ParentID).Exists(ctx)
		if err != nil {
			return models.Term{}, err
		}
		if !found {
			return models.Term{}, invalid("parent_id", "The selected parent is not part of this taxonomy.")
		}
	}
	slug := permalinks.Slugify(cmp.Or(in.Slug, in.Name))
	taken, err := inTaxonomy().WhereEq("slug", slug).Exists(ctx)
	if err != nil {
		return models.Term{}, err
	}
	if taken {
		return models.Term{}, invalid("name", "A term with this name or slug already exists.")
	}

	term := models.Term{
		SiteID:      site.ID,
		TaxonomyID:  in.TaxonomyID,
		ParentID:    in.ParentID,
		Name:        in.Name,
		Slug:        slug,
		Description: in.Description,
		Meta:        db.JSON[map[string]any]{V: map[string]any{}},
	}
	if err := model.Create(ctx, &term); err != nil {
		return models.Term{}, err
	}
	_ = options.PurgePageCache(ctx, site.ID)
	return term, nil
}
