package registrations

import (
	"net/http"

	"go.laravel.com/auth"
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

	user, err := actions.CreateUser(r, actions.UserInput{
		Name:     form.Name,
		Username: form.Username,
		Email:    form.Email,
		Password: form.Password,
		SiteID:   site.ID,
		Role:     models.RoleSubscriber,
		Locale:   site.Locale,
	})
	if err != nil {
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
