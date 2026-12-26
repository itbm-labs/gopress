package models

import (
	"context"
	"slices"
	"time"

	"go.laravel.com/auth"
	"go.laravel.com/db"
)

type User struct {
	ID              int64      `json:"id"`
	Name            string     `json:"name"`
	Username        string     `json:"username"`
	Email           string     `json:"email"`
	EmailVerifiedAt *time.Time `json:"email_verified_at"`
	Password        string     `json:"-"`
	RememberToken   *string    `json:"-"`
	// Role is super_admin or subscriber in the database. CurrentUser and OnSite replace it
	// with the role that the user has on a site.
	Role         Role              `json:"role" db:",default"`
	Bio          *string           `json:"bio"`
	AvatarURL    *string           `json:"avatar_url"`
	WebsiteURL   *string           `json:"website_url"`
	Locale       string            `json:"locale" db:",default"`
	Capabilities db.JSON[[]string] `json:"capabilities"`
	TOTPEnabled  bool              `json:"totp_enabled" db:",default"`
	TOTPSecret   *string           `json:"-"`
	CreatedAt    time.Time         `json:"created_at"`
	UpdatedAt    time.Time         `json:"updated_at"`

	Posts                []Post                `json:"posts,omitzero" model:"has_many,foreign_key=author_id"`
	ApplicationPasswords []ApplicationPassword `json:"application_passwords,omitzero" model:"has_many"`
}

// Can reports whether the user possesses the specified capability.
func (u *User) Can(capability string) bool {
	if u == nil || u.Role == "" { // no role on this site
		return false
	}
	if u.Role == RoleSuperAdmin {
		return true
	}
	if slices.Contains(RoleCapabilities(u.Role), capability) {
		return true
	}
	return slices.Contains(u.Capabilities.V, capability)
}

// EffectiveCapabilities returns the deduplicated list of capabilities for UI/API inspection.
func (u *User) EffectiveCapabilities() []string {
	if u == nil || u.Role == "" {
		return nil
	}
	caps := RoleCapabilities(u.Role)
	for _, extra := range u.Capabilities.V {
		if !slices.Contains(caps, extra) {
			caps = append(caps, extra)
		}
	}
	return caps
}

func (u *User) IsAdmin() bool {
	return u != nil && (u.Role == RoleAdministrator || u.Role == RoleSuperAdmin)
}

func (u *User) IsSuperAdmin() bool {
	return u != nil && u.Role == RoleSuperAdmin
}

type ApplicationPassword struct {
	ID          int64             `json:"id"`
	UserID      int64             `json:"user_id"`
	Label       string            `json:"label"`
	TokenPrefix string            `json:"token_prefix"`
	TokenHash   string            `json:"-"`
	Scopes      db.JSON[[]string] `json:"scopes"`
	LastUsedAt  *time.Time        `json:"last_used_at"`
	ExpiresAt   *time.Time        `json:"expires_at"`
	CreatedAt   time.Time         `json:"created_at"`
	UpdatedAt   time.Time         `json:"updated_at"`

	User *User `json:"user,omitzero" model:"belongs_to"`
}

// CurrentUser returns the signed-in user with their role on the current site, or nil.
// Do not store this copy with model.Save, because its role is not the one in the users table.
func CurrentUser(ctx context.Context) *User {
	return onCurrentSite(ctx, auth.User[User](ctx))
}

func ManageUsers() auth.Ability[User] {
	return RequireCapability(CapEditUsers)
}

// UpdateUser allows user managers to edit an account. Only a Super Admin may edit
// another Super Admin or grant that role.
func UpdateUser(target *User, role Role) auth.Ability[User] {
	return ability(func(user *User) error {
		if (target.IsSuperAdmin() || role == RoleSuperAdmin) && !user.IsSuperAdmin() {
			return auth.Deny("Only a Super Admin can change a Super Admin or grant that role.")
		}
		if user.ID == target.ID && role != target.Role {
			return auth.Deny("You cannot change your own role.")
		}
		return auth.Allow(user.Can(CapEditUsers))
	})
}

func DeleteUser(target *User) auth.Ability[User] {
	return ability(func(user *User) error {
		if user.ID == target.ID {
			return auth.Deny("You cannot delete your own account.")
		}
		if target.Role == RoleSuperAdmin && user.Role != RoleSuperAdmin {
			return auth.Deny("Only a Super Admin can delete another Super Admin.")
		}
		return auth.Allow(user.Can(CapDeleteUsers))
	})
}
