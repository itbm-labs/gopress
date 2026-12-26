package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"

	"go.laravel.com/auth"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"github.com/itbm-labs/gopress/internal/multisite"
	"github.com/itbm-labs/gopress/models"
)

type passwordKey struct{}

// AnyScope admits every valid Application Password, whatever its scopes are.
const AnyScope = ""

// Authenticate is a stateless guard for routes that need an Application Password. It
// refuses a password that does not have the scope. Handlers still check what the owner
// of the password can do.
func Authenticate(scope string) web.Middleware {
	return authenticate{scope}
}

type authenticate struct{ scope string }

func (m authenticate) Handle(r *web.Request, next web.Next) *web.Response {
	password, err := findPassword(r)
	if err != nil {
		return web.Fail(err)
	}
	if password == nil {
		return web.Fail(auth.ErrUnauthenticated)
	}
	if m.scope != AnyScope && !password.Allows(m.scope) {
		return web.Fail(missingScope(m.scope))
	}
	r = r.WithContext(context.WithValue(r.Context(), passwordKey{}, password))
	return auth.Via(func(*web.Request) (*models.User, error) { return password.User, nil }).Handle(r, next)
}

func missingScope(scope string) error {
	return auth.Deny("This Application Password does not have the scope: " + scope)
}

// currentPassword returns the Application Password that Authenticate accepted.
func currentPassword(ctx context.Context) *models.ApplicationPassword {
	password, _ := ctx.Value(passwordKey{}).(*models.ApplicationPassword)
	return password
}

// authorizePostType keeps the posts routes from giving access to media, which is stored
// as posts too.
func authorizePostType(ctx context.Context, postType string) error {
	if postType == "attachment" && !currentPassword(ctx).Allows(models.ScopeMediaWrite) {
		return missingScope(models.ScopeMediaWrite)
	}
	return nil
}

// optionalUser returns the owner of the Application Password on a public route. Without a
// valid password that has the scope, the caller is anonymous and gets nil. The owner has
// their role on the current site.
func optionalUser(r *web.Request, scope string) *models.User {
	password, err := findPassword(r)
	if err != nil || !password.Allows(scope) {
		return nil
	}
	return models.OnSite(r, password.User, multisite.Current(r).ID)
}

// findPassword returns the valid Application Password in the Authorization header, or nil.
func findPassword(r *web.Request) (*models.ApplicationPassword, error) {
	token := r.BearerToken()
	if token == "" {
		return nil, nil
	}
	sum := sha256.Sum256([]byte(token))
	password, err := model.Query[models.ApplicationPassword]().
		WhereEq("token_hash", hex.EncodeToString(sum[:])).
		With("user").
		First(r)
	if err != nil {
		return auth.Found((*models.ApplicationPassword)(nil), err)
	}
	now := date.Now(r)
	if password.User == nil || (password.ExpiresAt != nil && password.ExpiresAt.Before(now)) {
		return nil, nil
	}
	_, _ = db.Table("application_passwords").WhereEq("id", password.ID).Update(r, db.Values{"last_used_at": now})
	return &password, nil
}
