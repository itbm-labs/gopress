package registrations

import (
	"net/http"
	"strings"

	"go.laravel.com/auth"
	"go.laravel.com/db"
	"go.laravel.com/event"
	"go.laravel.com/hash"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"github.com/itbm-labs/gopress/actions"
	"github.com/itbm-labs/gopress/events"
	"github.com/itbm-labs/gopress/internal/multisite"
	"github.com/itbm-labs/gopress/models"
)

type Register struct {
	Name     string `json:"name"`
	Username string `json:"username" transform:"lowercase"`
	Email    string `json:"email" transform:"lowercase"`
	Password string `json:"password"`
}

func (f *Register) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Name, rule.Required, rule.Max(120)),
		rule.Field(&f.Username, rule.Max(60)),
		rule.Field(&f.Email, rule.Required, rule.Email, rule.Max(191), model.Unique[models.User]()),
		rule.Field(&f.Password, rule.Required, rule.Min(8), hash.Password),
	)
}

func Create(r *web.Request) *web.Response {
	site := multisite.Current(r)
	if !site.RegistrationEnabled {
		return web.Abort(http.StatusForbidden)
	}
	return inertia.Render("Auth/Register")
}

func Store(r *web.Request) *web.Response {
	site := multisite.Current(r)
	if !site.RegistrationEnabled {
		return web.Abort(http.StatusForbidden)
	}

	form, err := r.Validate[Register]()
	if err != nil {
		return web.Fail(err)
	}

	var username string
	if strings.TrimSpace(form.Username) == "" {
		localPart, _, _ := strings.Cut(form.Email, "@")
		username, err = actions.GenerateUsername(r, localPart)
	} else {
		username, err = actions.ClaimUsername(r, form.Username)
	}
	if err != nil {
		return web.Fail(err)
	}
	hashed, err := hash.Make(r, form.Password)
	if err != nil {
		return web.Fail(err)
	}

	user := models.User{
		Name:         form.Name,
		Username:     username,
		Email:        form.Email,
		Password:     hashed,
		Role:         models.RoleSubscriber,
		Locale:       site.Locale,
		Capabilities: db.JSON[[]string]{V: []string{}},
	}
	if err := model.Create(r, &user); err != nil {
		return web.Fail(err)
	}

	if err := auth.Login(r, &user, false); err != nil {
		return web.Fail(err)
	}

	_ = event.Dispatch(r, events.UserRegistered{
		SiteID: site.ID,
		UserID: user.ID,
		Email:  user.Email,
		Role:   string(user.Role),
	})

	return web.Redirect("/admin")
}
