package actions

import (
	"context"
	"fmt"

	"go.laravel.com/model"

	"github.com/itbm-labs/gopress/internal/permalinks"
	"github.com/itbm-labs/gopress/models"
)

// ClaimUsername converts a username that a person chose to its stored form, and
// returns a validation error when another account has it.
func ClaimUsername(ctx context.Context, chosen string) (string, error) {
	username := permalinks.Slugify(chosen)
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
	base := permalinks.Slugify(seed)
	candidate := base
	for i := 2; ; i++ {
		taken, err := usernameTaken(ctx, candidate)
		if err != nil {
			return "", err
		}
		if !taken {
			return candidate, nil
		}
		candidate = fmt.Sprintf("%s-%d", base, i)
	}
}

func usernameTaken(ctx context.Context, username string) (bool, error) {
	return model.Query[models.User]().WhereEq("username", username).Exists(ctx)
}
