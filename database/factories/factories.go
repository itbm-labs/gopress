package factories

import (
	"context"
	"fmt"
	"strings"

	"go.laravel.com/db"
	"go.laravel.com/factory"
	"go.laravel.com/model"

	"github.com/itbm-labs/gopress/models"
)

var User = factory.New(func(fake *factory.Faker) models.User {
	return models.User{
		Name:            fake.Name(),
		Username:        strings.ToLower(fake.Unique().UserName()),
		Email:           fake.Unique().Email(),
		EmailVerifiedAt: new(fake.Now()),
		Password:        fake.Password(),
		Role:            models.RoleAuthor,
		Locale:          "en",
	}
}).AfterCreating(joinPrimarySite)

// joinPrimarySite gives a new user their role on the primary site, when one exists.
func joinPrimarySite(ctx context.Context, u *models.User) error {
	sites, err := model.Query[models.Site]().WhereEq("is_primary", true).Limit(1).Get(ctx)
	if err != nil || len(sites) == 0 || u.Role == models.RoleSuperAdmin {
		return err
	}
	return model.Create(ctx, &models.SiteUser{SiteID: sites[0].ID, UserID: u.ID, Role: u.Role})
}

func Administrator(_ *factory.Faker, u *models.User) { u.Role = models.RoleAdministrator }
func Editor(_ *factory.Faker, u *models.User)        { u.Role = models.RoleEditor }
func Author(_ *factory.Faker, u *models.User)        { u.Role = models.RoleAuthor }
func Contributor(_ *factory.Faker, u *models.User)   { u.Role = models.RoleContributor }
func Subscriber(_ *factory.Faker, u *models.User)    { u.Role = models.RoleSubscriber }

var Site = factory.New(func(fake *factory.Faker) models.Site {
	sub := strings.ToLower(fake.Unique().Word())
	return models.Site{
		Domain:             sub + ".gopress.test",
		Path:               "/",
		Name:               fake.Sentence(),
		Tagline:            "Just another GoPress site",
		Locale:             "en",
		Timezone:           "UTC",
		ActiveTheme:        "starter-folio",
		PermalinkStructure: "/%postname%/",
		PostsPerPage:       10,
		CommentsEnabled:    true,
		IsPrimary:          false,
		StorageQuotaMB:     1024,
		Settings:           db.JSON[models.SiteSettings]{V: models.SiteSettings{HomepageMode: "posts"}},
	}
})

var Post = factory.New(func(fake *factory.Faker) models.Post {
	title := fake.Sentence()
	slug := fmt.Sprintf("%s-%d", fake.Slug(), fake.Number(100, 999999))
	blocks := []models.BlockNode{
		{
			InstanceID: fake.UUID(),
			BlockType:  "core/paragraph",
			Attributes: map[string]any{"content": fake.Paragraph()},
		},
	}
	return models.Post{
		PostType:      "post",
		Status:        models.PostStatusDraft,
		Slug:          slug,
		Title:         title,
		Excerpt:       fake.Sentence(),
		ContentBlocks: db.JSON[[]models.BlockNode]{V: blocks},
		ContentHTML:   "<p>" + fake.Paragraph() + "</p>",
		Meta:          db.JSON[map[string]any]{V: map[string]any{}},
		SEO:           db.JSON[models.PostSEO]{V: models.PostSEO{}},
		CommentStatus: "open",
	}
}).For("site", Site).For("author", User)

var Taxonomy = factory.New(func(fake *factory.Faker) models.Taxonomy {
	slug := strings.ToLower(fake.Unique().Word())
	return models.Taxonomy{
		Slug:         slug,
		Label:        strings.ToUpper(slug[:1]) + slug[1:],
		Hierarchical: true,
		Public:       true,
		PostTypes:    db.JSON[[]string]{V: []string{"post"}},
		RewriteSlug:  slug,
	}
}).For("site", Site)

var Term = factory.New(func(fake *factory.Faker) models.Term {
	word := fake.Unique().Word()
	return models.Term{
		Name:        word,
		Slug:        strings.ToLower(word),
		Description: fake.Sentence(),
		Meta:        db.JSON[map[string]any]{V: map[string]any{}},
	}
}).For("site", Site).For("taxonomy", Taxonomy)

var Comment = factory.New(func(fake *factory.Faker) models.Comment {
	return models.Comment{
		AuthorName:  fake.Name(),
		AuthorEmail: fake.Email(),
		Content:     fake.Paragraph(),
		Status:      models.CommentStatusApproved,
		Meta:        db.JSON[map[string]any]{V: map[string]any{}},
	}
}).For("site", Site).For("post", Post)
