package actions

import (
	"context"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"github.com/itbm-labs/gopress/models"
)

// SiteMembers returns the accounts that have a role on a site, with that role.
func SiteMembers(ctx context.Context, siteID int64) ([]models.User, error) {
	members, err := model.Query[models.SiteUser]().WhereEq("site_id", siteID).With("user").OrderBy("user_id").Get(ctx)
	if err != nil {
		return nil, err
	}
	users := make([]models.User, 0, len(members))
	for _, member := range members {
		user := *member.User
		if !user.IsSuperAdmin() {
			user.Role = member.Role
		}
		users = append(users, user)
	}
	return users, nil
}

// IsMember reports whether an account has a role on a site.
func IsMember(ctx context.Context, siteID, userID int64) (bool, error) {
	return model.Query[models.SiteUser]().WhereEq("site_id", siteID).WhereEq("user_id", userID).Exists(ctx)
}

// SetRole gives an account a role on a site, and adds the account to the site when
// necessary. The Super Admin role applies to the whole network. The caller must check
// that the current user may grant the role.
func SetRole(ctx context.Context, siteID int64, user *models.User, role models.Role) error {
	network := models.RoleSubscriber
	if role == models.RoleSuperAdmin {
		network, role = models.RoleSuperAdmin, models.RoleAdministrator
	}
	return db.Transaction(ctx, func(ctx context.Context) error {
		if _, err := db.Table("users").WhereEq("id", user.ID).Update(ctx, db.Values{"role": network}); err != nil {
			return err
		}
		member, err := model.Query[models.SiteUser]().WhereEq("site_id", siteID).WhereEq("user_id", user.ID).Get(ctx)
		if err != nil {
			return err
		}
		if len(member) > 0 {
			return model.Update(ctx, &member[0], db.Values{"role": role})
		}
		return model.Create(ctx, &models.SiteUser{SiteID: siteID, UserID: user.ID, Role: role})
	})
}

// RemoveMember removes an account from a site and gives its content there to heir. It
// also deletes the account when that has no other site, and reports whether it did.
func RemoveMember(ctx context.Context, siteID int64, user, heir *models.User) (deleted bool, err error) {
	err = db.Transaction(ctx, func(ctx context.Context) error {
		if err := giveContent(ctx, siteID, user.ID, heir.ID); err != nil {
			return err
		}
		if _, err := db.Table("site_users").WhereEq("site_id", siteID).WhereEq("user_id", user.ID).Delete(ctx); err != nil {
			return err
		}
		elsewhere, err := model.Query[models.SiteUser]().WhereEq("user_id", user.ID).Exists(ctx)
		if err != nil || elsewhere {
			return err
		}
		deleted = true
		// The account can own content on a site that it no longer belongs to.
		if err := giveContent(ctx, 0, user.ID, heir.ID); err != nil {
			return err
		}
		return model.Delete(ctx, user)
	})
	return deleted, err
}

// giveContent changes the author of the posts, media, and revisions of an account on one
// site, or on all sites when siteID is 0. The database would otherwise delete that content
// with the account.
func giveContent(ctx context.Context, siteID, from, to int64) error {
	for _, table := range []string{"posts", "post_revisions"} {
		q := db.Table(table).WhereEq("author_id", from)
		if siteID > 0 {
			q = q.WhereEq("site_id", siteID)
		}
		if _, err := q.Update(ctx, db.Values{"author_id": to}); err != nil {
			return err
		}
	}
	return nil
}
