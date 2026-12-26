package models

import (
	"slices"
	"sync"

	"go.laravel.com/auth"
)

// Role represents a WordPress-compatible user role hierarchy.
type Role string

const (
	RoleSuperAdmin    Role = "super_admin"
	RoleAdministrator Role = "administrator"
	RoleEditor        Role = "editor"
	RoleAuthor        Role = "author"
	RoleContributor   Role = "contributor"
	RoleSubscriber    Role = "subscriber"
)

// SiteRoles lists the roles that somebody can have on one site.
var SiteRoles = []Role{RoleAdministrator, RoleEditor, RoleAuthor, RoleContributor, RoleSubscriber}

// AllRoles lists all built-in roles ordered from highest to lowest privilege.
var AllRoles = []Role{
	RoleSuperAdmin,
	RoleAdministrator,
	RoleEditor,
	RoleAuthor,
	RoleContributor,
	RoleSubscriber,
}

// Built-in WordPress-compatible capability identifiers.
const (
	CapManageNetwork        = "manage_network"
	CapManageSites          = "manage_sites"
	CapManageNetworkPlugins = "manage_network_plugins"
	CapManageNetworkThemes  = "manage_network_themes"
	CapManageNetworkUsers   = "manage_network_users"

	CapManageOptions   = "manage_options"
	CapActivatePlugins = "activate_plugins"
	CapSwitchThemes    = "switch_themes"
	CapEditUsers       = "edit_users"
	CapDeleteUsers     = "delete_users"
	CapImport          = "import"
	CapExport          = "export"

	CapEditOthersPosts   = "edit_others_posts"
	CapPublishPosts      = "publish_posts"
	CapDeleteOthersPosts = "delete_others_posts"
	CapModerateComments  = "moderate_comments"
	CapManageCategories  = "manage_categories"
	CapEditPages         = "edit_pages"
	CapEditThemeOptions  = "edit_theme_options"

	CapEditPosts            = "edit_posts"
	CapDeletePosts          = "delete_posts"
	CapDeletePublishedPosts = "delete_published_posts"
	CapEditPublishedPosts   = "edit_published_posts"
	CapUploadFiles          = "upload_files"
	CapRead                 = "read"
)

var (
	customCapMu   sync.RWMutex
	customRoleCap = map[Role][]string{}
)

// RegisterPluginCapabilities grants plugin-declared capabilities to administrators
// (and super admins) and optionally to additional roles at runtime.
func RegisterPluginCapabilities(caps []string, roles ...Role) {
	customCapMu.Lock()
	defer customCapMu.Unlock()

	if len(roles) == 0 {
		roles = []Role{RoleSuperAdmin, RoleAdministrator}
	}
	for _, role := range roles {
		for _, capName := range caps {
			if capName == "" {
				continue
			}
			if !slices.Contains(customRoleCap[role], capName) {
				customRoleCap[role] = append(customRoleCap[role], capName)
			}
		}
	}
}

// RoleCapabilities returns the effective capabilities granted to a role.
func RoleCapabilities(role Role) []string {
	subscriber := []string{CapRead}
	contributor := append(slices.Clone(subscriber), CapEditPosts, CapDeletePosts)
	author := append(slices.Clone(contributor), CapPublishPosts, CapEditPublishedPosts, CapDeletePublishedPosts, CapUploadFiles)
	editor := append(slices.Clone(author),
		CapEditOthersPosts,
		CapDeleteOthersPosts,
		CapModerateComments,
		CapManageCategories,
		CapEditPages,
	)
	admin := append(slices.Clone(editor),
		CapManageOptions,
		CapActivatePlugins,
		CapSwitchThemes,
		CapEditThemeOptions,
		CapEditUsers,
		CapDeleteUsers,
		CapImport,
		CapExport,
	)
	superAdmin := append(slices.Clone(admin),
		CapManageNetwork,
		CapManageSites,
		CapManageNetworkPlugins,
		CapManageNetworkThemes,
		CapManageNetworkUsers,
	)

	var base []string
	switch role {
	case RoleSuperAdmin:
		base = superAdmin
	case RoleAdministrator:
		base = admin
	case RoleEditor:
		base = editor
	case RoleAuthor:
		base = author
	case RoleContributor:
		base = contributor
	case RoleSubscriber:
		base = subscriber
	default:
		return nil
	}

	customCapMu.RLock()
	extra := customRoleCap[role]
	customCapMu.RUnlock()

	if len(extra) == 0 {
		return base
	}
	merged := slices.Clone(base)
	for _, c := range extra {
		if !slices.Contains(merged, c) {
			merged = append(merged, c)
		}
	}
	return merged
}

// RequireCapability creates an auth.Ability that checks a named capability.
func RequireCapability(capability string) auth.Ability[User] {
	return ability(func(user *User) error {
		if user.Can(capability) {
			return nil
		}
		return auth.Deny("Missing required capability: " + capability)
	})
}

// AccessAdmin checks whether a user may enter the /admin dashboard.
func AccessAdmin() auth.Ability[User] {
	return ability(func(user *User) error {
		return auth.Allow(user.Can(CapEditPosts) || user.Can(CapManageOptions) || user.Can(CapRead))
	})
}
