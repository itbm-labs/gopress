package admin

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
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
		if users, err = model.Query[models.User]().OrderBy("id").Get(r); err != nil {
			return web.Fail(err)
		}
	}
	tokens, _ := model.Query[models.ApplicationPassword]().
		WhereEq("user_id", current.ID).
		OrderByDesc("created_at").
		Get(r)

	return inertia.Render("Admin/Users/Index", inertia.Props{
		"canManageUsers":       canManage,
		"users":                users,
		"roles":                models.AllRoles,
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
		rule.Field(&f.Email, rule.Required, rule.Email, rule.Max(191), model.Unique[models.User]()),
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
	user, err := actions.CreateUser(r, actions.UserInput{
		Name:     form.Name,
		Username: form.Username,
		Email:    form.Email,
		Password: form.Password,
		Role:     form.Role,
	})
	if err != nil {
		return web.Fail(err)
	}

	site := multisite.Current(r)
	_ = mail.To(mail.Addr(user.Email)).Send(r, mails.UserInvitation{
		SiteName: site.Name,
		Name:     user.Name,
		Role:     string(user.Role),
		LoginURL: strings.TrimRight(r.Root(), "/") + "/login",
	})

	inertia.Flash(r, "toast", "User created: "+user.Name)
	return web.Redirect("/admin/users")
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

func UsersUpdate(r *web.Request) *web.Response {
	id, err := r.PathInt("user")
	if err != nil {
		return web.Fail(err)
	}
	target, err := model.Find[models.User](r, id)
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
	values := db.Values{"role": form.Role}
	if name := strings.TrimSpace(form.Name); name != "" {
		values["name"] = name
	}
	if err := model.Update(r, &target, values); err != nil {
		return web.Fail(err)
	}
	inertia.Flash(r, "toast", "User updated.")
	return web.Redirect("/admin/users")
}

func UsersDestroy(r *web.Request) *web.Response {
	id, err := r.PathInt("user")
	if err != nil {
		return web.Fail(err)
	}
	target, err := model.Find[models.User](r, id)
	if err != nil {
		return web.Fail(err)
	}
	if err := auth.Authorize(r, models.DeleteUser(&target)); err != nil {
		return web.Fail(err)
	}
	if err := actions.DeleteUser(r, &target, models.CurrentUser(r)); err != nil {
		return web.Fail(err)
	}
	inertia.Flash(r, "toast", "User removed. Their content now belongs to you.")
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
	if tok.UserID != user.ID && !user.Can(models.CapEditUsers) {
		return web.Fail(auth.Deny("Cannot revoke another user's application password."))
	}
	if err := model.Delete(r, &tok); err != nil {
		return web.Fail(err)
	}
	inertia.Flash(r, "toast", "Application Password revoked.")
	return web.Redirect("/admin/users")
}
