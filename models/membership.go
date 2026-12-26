package models

import (
	"context"
	"log/slog"
	"sync"

	"go.laravel.com/auth"
	"go.laravel.com/db"
)

// People have one role on each site, in the site_users table. Without a row there, they
// have no access to the site. Super Admins have all capabilities on all sites, and only
// their role comes from the users table.

type siteRolesKey struct{}

// siteRoles remembers the roles that a request already looked up on its site.
type siteRoles struct {
	siteID int64
	mu     sync.Mutex
	byUser map[int64]Role
}

// WithSiteRoles makes [CurrentUser] and all abilities use the roles on one site.
func WithSiteRoles(ctx context.Context, siteID int64) context.Context {
	return context.WithValue(ctx, siteRolesKey{}, &siteRoles{siteID: siteID, byUser: map[int64]Role{}})
}

// OnSite returns a copy of user with the role that they have on a site. When it cannot
// read the role, the copy has no role.
func OnSite(ctx context.Context, user *User, siteID int64) *User {
	if user == nil || user.Role == RoleSuperAdmin {
		return user
	}
	role, err := siteRole(ctx, siteID, user.ID)
	if err != nil {
		slog.ErrorContext(ctx, "cannot read the role of a user", "site_id", siteID, "user_id", user.ID, "err", err)
	}
	member := *user
	member.Role = role
	return &member
}

// onCurrentSite is [OnSite] for the site of the request. Outside a site, only Super
// Admins have a role.
func onCurrentSite(ctx context.Context, user *User) *User {
	if user == nil || user.Role == RoleSuperAdmin {
		return user
	}
	roles, ok := ctx.Value(siteRolesKey{}).(*siteRoles)
	if !ok {
		member := *user
		member.Role = ""
		return &member
	}
	roles.mu.Lock()
	defer roles.mu.Unlock()
	role, known := roles.byUser[user.ID]
	if !known {
		role = OnSite(ctx, user, roles.siteID).Role
		roles.byUser[user.ID] = role
	}
	member := *user
	member.Role = role
	return &member
}

func siteRole(ctx context.Context, siteID, userID int64) (Role, error) {
	found, err := db.Table("site_users").WhereEq("site_id", siteID).WhereEq("user_id", userID).Pluck[Role](ctx, "role")
	if err != nil || len(found) == 0 {
		return "", err
	}
	if found[0] == RoleSuperAdmin {
		// Only the users table can make somebody a Super Admin.
		return RoleAdministrator, nil
	}
	return found[0], nil
}

// ability returns an authorization check that sees the user with their role on the site.
func ability(check func(user *User) error) auth.Ability[User] {
	return func(ctx context.Context, user *User) error {
		return check(onCurrentSite(ctx, user))
	}
}
