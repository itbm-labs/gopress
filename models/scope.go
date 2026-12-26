package models

import (
	"slices"
	"strings"

	"go.laravel.com/db"
)

// Scopes limit what an Application Password can do. A scope never gives access that the
// owner of the password does not have. ScopeAll puts no limit on the password.
const (
	ScopeAll           = "*"
	ScopePostsRead     = "posts:read"
	ScopePostsWrite    = "posts:write"
	ScopeTermsWrite    = "terms:write"
	ScopeMediaWrite    = "media:write"
	ScopeCommentsWrite = "comments:write"
	ScopeUsersRead     = "users:read"
	ScopeSettingsRead  = "settings:read"
	ScopeSettingsWrite = "settings:write"
	ScopePluginsUse    = "plugins:use"
)

// Scope describes a scope to the people who choose it.
type Scope struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	// Capability is what a person needs before the scope is of use to them.
	Capability string `json:"-"`
}

// Scopes lists the scopes of a limited Application Password.
var Scopes = []Scope{
	{ScopePostsRead, "Read posts and pages that are not published", CapEditPosts},
	{ScopePostsWrite, "Create, change, publish, and delete posts and pages", CapEditPosts},
	{ScopeTermsWrite, "Create and delete categories, tags, and other terms", CapManageCategories},
	{ScopeMediaWrite, "Upload and delete media", CapUploadFiles},
	{ScopeCommentsWrite, "Create, moderate, and delete comments", CapRead},
	{ScopeUsersRead, "Read the list of users", CapEditUsers},
	{ScopeSettingsRead, "Read the site settings", CapManageOptions},
	{ScopeSettingsWrite, "Change the site settings", CapManageOptions},
	{ScopePluginsUse, "Identify you to the API routes of plugins", CapRead},
}

// ScopeNames lists every value that an Application Password can have as a scope.
func ScopeNames() []string {
	names := []string{ScopeAll}
	for _, scope := range Scopes {
		names = append(names, scope.Name)
	}
	return names
}

// ScopesFor lists the scopes that are of use to a person.
func ScopesFor(user *User) []Scope {
	return slices.DeleteFunc(slices.Clone(Scopes), func(scope Scope) bool {
		return !user.Can(scope.Capability)
	})
}

// NormalizeScopes removes scopes that add nothing to the others.
func NormalizeScopes(scopes []string) db.JSON[[]string] {
	if slices.Contains(scopes, ScopeAll) {
		return db.JSON[[]string]{V: []string{ScopeAll}}
	}
	scopes = slices.Clone(scopes)
	slices.Sort(scopes)
	return db.JSON[[]string]{V: slices.Compact(scopes)}
}

// Allows reports whether the password has a scope. A write scope includes the read scope
// of the same resource. A password without scopes allows nothing.
func (p *ApplicationPassword) Allows(scope string) bool {
	if p == nil {
		return false
	}
	if slices.Contains(p.Scopes.V, ScopeAll) || slices.Contains(p.Scopes.V, scope) {
		return true
	}
	resource, isRead := strings.CutSuffix(scope, ":read")
	return isRead && slices.Contains(p.Scopes.V, resource+":write")
}
