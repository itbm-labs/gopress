package admin

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"strings"

	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/hash"
	"go.laravel.com/inertia"
	"go.laravel.com/mail"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"github.com/itbm-labs/gopress/internal/permalinks"
	"github.com/itbm-labs/gopress/mails"
	"github.com/itbm-labs/gopress/models"
)

func UsersIndex(r *web.Request) *web.Response {
	if err := auth.Authorize(r, models.ManageUsers()); err != nil {
		return web.Fail(err)
	}
	users, err := model.Query[models.User]().OrderBy("id").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	current := models.CurrentUser(r)
	tokens, _ := model.Query[models.ApplicationPassword]().
		WhereEq("user_id", current.ID).
		OrderByDesc("created_at").
		Get(r)

	return inertia.Render("Admin/Users/Index", inertia.Props{
		"users":                users,
		"roles":                models.AllRoles,
		"applicationPasswords": tokens,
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
		rule.Field(&f.Username, rule.Required, rule.Max(60), model.Unique[models.User]()),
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

	pwHash, err := hash.Make(r, form.Password)
	if err != nil {
		return web.Fail(err)
	}
	user := models.User{
		Name:         form.Name,
		Username:     permalinks.Slugify(form.Username),
		Email:        form.Email,
		Password:     pwHash,
		Role:         form.Role,
		Locale:       "en",
		Capabilities: db.JSON[[]string]{V: []string{}},
	}
	if err := model.Create(r, &user); err != nil {
		return web.Fail(err)
	}

	site := activeSite(r)
	_ = mail.To(mail.Addr(user.Email)).Send(r, mails.UserInvitation{
		SiteName: site.Name,
		Name:     user.Name,
		Role:     string(user.Role),
		LoginURL: config.From(r).App.URL + "/login",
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
	if err := auth.Authorize(r, models.ManageUsers()); err != nil {
		return web.Fail(err)
	}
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
	if form.Role == models.RoleSuperAdmin && !models.CurrentUser(r).IsSuperAdmin() {
		return web.Invalid("role", "Only a Super Admin can assign super_admin.")
	}
	target.Role = form.Role
	if strings.TrimSpace(form.Name) != "" {
		target.Name = form.Name
	}
	if err := model.Save(r, &target); err != nil {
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
	if err := model.Delete(r, &target); err != nil {
		return web.Fail(err)
	}
	inertia.Flash(r, "toast", "User removed.")
	return web.Redirect("/admin/users")
}

type CreateAppPasswordForm struct {
	Label  string   `json:"label"`
	Scopes []string `json:"scopes"`
}

func (f *CreateAppPasswordForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Label, rule.Required, rule.Max(120)),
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

	scopes := form.Scopes
	if len(scopes) == 0 {
		scopes = []string{"*"}
	}

	record := models.ApplicationPassword{
		UserID:      models.CurrentUser(r).ID,
		Label:       form.Label,
		TokenPrefix: plainToken[:11],
		TokenHash:   hex.EncodeToString(sum[:]),
		Scopes:      db.JSON[[]string]{V: scopes},
	}
	if err := model.Create(r, &record); err != nil {
		return web.Fail(err)
	}

	if r.ExpectsJSON() {
		return web.Created(map[string]any{
			"id":           record.ID,
			"label":        record.Label,
			"token_prefix": record.TokenPrefix,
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
