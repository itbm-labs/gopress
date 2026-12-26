package actions

import (
	"context"
	"strings"
	"unicode/utf8"

	"go.laravel.com/db"
	"go.laravel.com/hash"
	"go.laravel.com/model"

	"github.com/itbm-labs/gopress/internal/permalinks"
	"github.com/itbm-labs/gopress/models"
)

// MinPasswordLength is the shortest password that an account can have.
const MinPasswordLength = 8

// maxUsernameLength is the size of the username column.
const maxUsernameLength = 100

// UserInput holds the fields of a new account.
type UserInput struct {
	Name string
	// Username is optional. By default, it comes from the email address.
	Username string
	Email    string
	Password string
	Role     models.Role
	Locale   string
}

// CreateUser stores a new account. The caller must check that the email address is
// valid and that the current user may grant the role.
func CreateUser(ctx context.Context, in UserInput) (models.User, error) {
	email := strings.ToLower(strings.TrimSpace(in.Email))
	taken, err := model.Query[models.User]().WhereEq("email", email).Exists(ctx)
	if err != nil {
		return models.User{}, err
	}
	if taken {
		return models.User{}, invalid("email", "The email has already been taken.")
	}
	var username string
	if strings.TrimSpace(in.Username) == "" {
		localPart, _, _ := strings.Cut(email, "@")
		username, err = GenerateUsername(ctx, localPart)
	} else {
		username, err = claimUsername(ctx, in.Username)
	}
	if err != nil {
		return models.User{}, err
	}
	password, err := hashPassword(ctx, in.Password)
	if err != nil {
		return models.User{}, err
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		name = username
	}
	locale := in.Locale
	if locale == "" {
		locale = "en"
	}

	user := models.User{
		Name:         name,
		Username:     username,
		Email:        email,
		Password:     password,
		Role:         in.Role,
		Locale:       locale,
		Capabilities: db.JSON[[]string]{V: []string{}},
	}
	err = model.Create(ctx, &user)
	return user, err
}

// SetPassword replaces the password of an account. It also revokes "keep me signed in"
// cookies, so that somebody who knew the old password does not stay signed in.
func SetPassword(ctx context.Context, user *models.User, password string) error {
	hashed, err := hashPassword(ctx, password)
	if err != nil {
		return err
	}
	return model.Update(ctx, user, db.Values{"password": hashed, "remember_token": nil})
}

func hashPassword(ctx context.Context, password string) (string, error) {
	if utf8.RuneCountInString(password) < MinPasswordLength {
		return "", invalid("password", "The password must have at least 8 characters.")
	}
	return hash.Make(ctx, password)
}

// DeleteUser deletes an account and gives its posts, media, and revisions to heir. The
// database would otherwise delete that content with the account.
func DeleteUser(ctx context.Context, user, heir *models.User) error {
	return db.Transaction(ctx, func(ctx context.Context) error {
		for _, table := range []string{"posts", "post_revisions"} {
			if _, err := db.Table(table).WhereEq("author_id", user.ID).Update(ctx, db.Values{"author_id": heir.ID}); err != nil {
				return err
			}
		}
		return model.Delete(ctx, user)
	})
}

// claimUsername converts a username that a person chose to its stored form, and
// returns a validation error when another account has it.
func claimUsername(ctx context.Context, chosen string) (string, error) {
	username := permalinks.TruncateSlug(permalinks.Slugify(chosen), maxUsernameLength)
	taken, err := usernameTaken(ctx, username)
	if err != nil {
		return "", err
	}
	if taken {
		return "", invalid("username", "The username has already been taken.")
	}
	return username, nil
}

// GenerateUsername returns an unused username that is based on seed.
func GenerateUsername(ctx context.Context, seed string) (string, error) {
	return permalinks.UniqueSlug(seed, maxUsernameLength, func(candidate string) (bool, error) {
		return usernameTaken(ctx, candidate)
	})
}

func usernameTaken(ctx context.Context, username string) (bool, error) {
	return model.Query[models.User]().WhereEq("username", username).Exists(ctx)
}
