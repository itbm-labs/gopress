package admin

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"strings"

	"go.laravel.com/auth"
	"go.laravel.com/db"
	"go.laravel.com/hash"
	"go.laravel.com/inertia"
	"go.laravel.com/mail"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"github.com/itbm-labs/gopress/actions"
	"github.com/itbm-labs/gopress/internal/multisite"
	"github.com/itbm-labs/gopress/mails"
	"github.com/itbm-labs/gopress/models"
)

// UsersIndex shows people their Application Passwords, and shows the accounts too to
// people who can manage them.
func UsersIndex(r *web.Request) *web.Response {
	if err := auth.Authorize(r, models.AccessAdmin()); err != nil {
		return web.Fail(err)
	}
	current := models.CurrentUser(r)
	canManage := current.Can(models.CapEditUsers)
	users := []models.User{}
	if canManage {
		var err error
		if users, err = actions.SiteMembers(r, multisite.Current(r).ID); err != nil {
			return web.Fail(err)
		}
	}
	roles := models.SiteRoles
	if current.IsSuperAdmin() {
		roles = models.AllRoles
	}
	tokens, _ := model.Query[models.ApplicationPassword]().
		WhereEq("user_id", current.ID).
		OrderByDesc("created_at").
		Get(r)

	return inertia.Render("Admin/Users/Index", inertia.Props{
		"canManageUsers":       canManage,
		"users":                users,
		"roles":                roles,
		"applicationPasswords": tokens,
		"scopes":               models.ScopesFor(current),
	})
}

type StoreUserForm struct {
	Name     string      `json:"name"`
	Username string      `json:"username" transform:"lowercase"`
	Email    string      `json:"email" transform:"lowercase"`
	Password string      `json:"password"`
	Role     models.Role `json:"role"`
}

func (f *StoreUserForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Name, rule.Required, rule.Max(120)),
		rule.Field(&f.Username, rule.Required, rule.Max(60)),
		rule.Field(&f.Email, rule.Required, rule.Email, rule.Max(191)),
		rule.Field(&f.Password, rule.Required, rule.Min(8), hash.Password),
		rule.Field(&f.Role, rule.Required, rule.In(models.AllRoles...)),
	)
}

func UsersStore(r *web.Request) *web.Response {
	if err := auth.Authorize(r, models.ManageUsers()); err != nil {
		return web.Fail(err)
	}
	form, err := r.Validate[StoreUserForm]()
	if err != nil {
		return web.Fail(err)
	}
	actor := models.CurrentUser(r)
	if form.Role == models.RoleSuperAdmin && !actor.IsSuperAdmin() {
		return web.Invalid("role", "Only a Super Admin can grant the super_admin role.")
	}
	site := multisite.Current(r)
	user, isNew, err := addUser(r, site.ID, form)
	if err != nil {
		return web.Fail(err)
	}
	_ = mail.To(mail.Addr(user.Email)).Send(r, mails.UserInvitation{
		SiteName: site.Name,
		Name:     user.Name,
		Role:     string(form.Role),
		LoginURL: strings.TrimRight(r.Root(), "/") + "/login",
	})

	if isNew {
		inertia.Flash(r, "toast", "User created: "+user.Name)
	} else {
		inertia.Flash(r, "toast", "Added the existing account "+user.Email+" to this site. Its name and password stay the same.")
	}
	return web.Redirect("/admin/users")
}

// addUser gives a role on a site to the account with the email address in form, and
// creates that account when it does not exist.
func addUser(ctx context.Context, siteID int64, form StoreUserForm) (user models.User, isNew bool, err error) {
	existing, err := model.Query[models.User]().WhereEq("email", form.Email).Get(ctx)
	if err != nil {
		return models.User{}, false, err
	}
	if len(existing) == 0 {
		user, err = actions.CreateUser(ctx, actions.UserInput{
			Name:     form.Name,
			Username: form.Username,
			Email:    form.Email,
			Password: form.Password,
			SiteID:   siteID,
			Role:     form.Role,
		})
		return user, true, err
	}
	user = existing[0]
	member, err := actions.IsMember(ctx, siteID, user.ID)
	if err != nil {
		return models.User{}, false, err
	}
	if member || user.IsSuperAdmin() {
		return models.User{}, false, &web.InputError{Fields: validation.Errors{{Field: "email", Messages: []string{"This person already has access to this site."}}}}
	}
	return user, false, actions.SetRole(ctx, siteID, &user, form.Role)
}

type UpdateUserForm struct {
	Role models.Role `json:"role"`
	Name string      `json:"name"`
}

func (f *UpdateUserForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Role, rule.Required, rule.In(models.AllRoles...)),
		rule.Field(&f.Name, rule.Max(120)),
	)
}

// findMember returns the account in the URL with its role on the current site. Super
// Admins are members of all sites.
func findMember(r *web.Request, siteID int64) (models.User, error) {
	id, err := r.PathInt("user")
	if err != nil {
		return models.User{}, err
	}
	user, err := model.Find[models.User](r, id)
	if err != nil {
		return models.User{}, err
	}
	member := models.OnSite(r, &user, siteID)
	if member.Role == "" {
		return models.User{}, &web.Error{Status: http.StatusNotFound}
	}
	return *member, nil
}

func UsersUpdate(r *web.Request) *web.Response {
	if err := auth.Authorize(r, models.ManageUsers()); err != nil {
		return web.Fail(err)
	}
	site := multisite.Current(r)
	target, err := findMember(r, site.ID)
	if err != nil {
		return web.Fail(err)
	}
	form, err := r.Validate[UpdateUserForm]()
	if err != nil {
		return web.Fail(err)
	}
	if err := auth.Authorize(r, models.UpdateUser(&target, form.Role)); err != nil {
		return web.Fail(err)
	}
	if form.Role != target.Role {
		if err := actions.SetRole(r, site.ID, &target, form.Role); err != nil {
			return web.Fail(err)
		}
	}
	// The name shows on all sites of the network.
	if name := strings.TrimSpace(form.Name); name != "" && models.CurrentUser(r).IsSuperAdmin() {
		if err := model.Update(r, &target, db.Values{"name": name}); err != nil {
			return web.Fail(err)
		}
	}
	inertia.Flash(r, "toast", "User updated.")
	return web.Redirect("/admin/users")
}

// UsersDestroy removes a person from the current site. It deletes the account too when
// the person has no other site.
func UsersDestroy(r *web.Request) *web.Response {
	if err := auth.Authorize(r, models.ManageUsers()); err != nil {
		return web.Fail(err)
	}
	site := multisite.Current(r)
	target, err := findMember(r, site.ID)
	if err != nil {
		return web.Fail(err)
	}
	if err := auth.Authorize(r, models.DeleteUser(&target)); err != nil {
		return web.Fail(err)
	}
	if target.IsSuperAdmin() {
		// Without this, the person would keep their access to all sites.
		if err := actions.SetRole(r, site.ID, &target, models.RoleSubscriber); err != nil {
			return web.Fail(err)
		}
	}
	deleted, err := actions.RemoveMember(r, site.ID, &target, models.CurrentUser(r))
	if err != nil {
		return web.Fail(err)
	}
	if deleted {
		inertia.Flash(r, "toast", "User deleted. Their content now belongs to you.")
	} else {
		inertia.Flash(r, "toast", "User removed from this site. Their content here now belongs to you.")
	}
	return web.Redirect("/admin/users")
}

type CreateAppPasswordForm struct {
	Label  string   `json:"label"`
	Scopes []string `json:"scopes"`
}

func (f *CreateAppPasswordForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Label, rule.Required, rule.Max(120)),
		rule.Field(&f.Scopes, rule.Required, rule.Each(rule.In(models.ScopeNames()...))),
	)
}

// AppPasswordsStore creates a scoped Application Password, stores only its SHA-256 hash,
// and flashes the plaintext token exactly once for copy-paste into CLI/API clients.
func AppPasswordsStore(r *web.Request) *web.Response {
	if err := auth.Authorize(r, models.AccessAdmin()); err != nil {
		return web.Fail(err)
	}
	form, err := r.Validate[CreateAppPasswordForm]()
	if err != nil {
		return web.Fail(err)
	}

	rawBytes := make([]byte, 24)
	_, _ = rand.Read(rawBytes)
	plainToken := "gp_" + hex.EncodeToString(rawBytes)
	sum := sha256.Sum256([]byte(plainToken))

	record := models.ApplicationPassword{
		UserID:      models.CurrentUser(r).ID,
		Label:       form.Label,
		TokenPrefix: plainToken[:11],
		TokenHash:   hex.EncodeToString(sum[:]),
		Scopes:      models.NormalizeScopes(form.Scopes),
	}
	if err := model.Create(r, &record); err != nil {
		return web.Fail(err)
	}

	if r.ExpectsJSON() {
		return web.Created(map[string]any{
			"id":           record.ID,
			"label":        record.Label,
			"token_prefix": record.TokenPrefix,
			"scopes":       record.Scopes,
			"plain_token":  plainToken,
		})
	}
	inertia.Flash(r, "newAppPassword", plainToken)
	inertia.Flash(r, "toast", "Application Password created. Copy it now—it will not be shown again.")
	return web.Redirect("/admin/users")
}

func AppPasswordsDestroy(r *web.Request) *web.Response {
	if err := auth.Authorize(r, models.AccessAdmin()); err != nil {
		return web.Fail(err)
	}
	id, err := r.PathInt("token")
	if err != nil {
		return web.Fail(err)
	}
	tok, err := model.Find[models.ApplicationPassword](r, id)
	if err != nil {
		return web.Fail(err)
	}
	user := models.CurrentUser(r)
	if tok.UserID != user.ID && !user.IsSuperAdmin() {
		return web.Fail(auth.Deny("Cannot revoke another user's application password."))
	}
	if err := model.Delete(r, &tok); err != nil {
		return web.Fail(err)
	}
	inertia.Flash(r, "toast", "Application Password revoked.")
	return web.Redirect("/admin/users")
}
