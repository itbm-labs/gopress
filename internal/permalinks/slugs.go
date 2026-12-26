package permalinks

import (
	"context"
	"strconv"
	"strings"
	"time"

	"go.laravel.com/model"

	"github.com/itbm-labs/gopress/models"
)

// MaxPostSlugLength is the size of the slug columns of posts and terms.
const MaxPostSlugLength = 191

// maxSlugAttempts limits the numbered suffixes that UniqueSlug tries.
const maxSlugAttempts = 100

// UniqueSlug converts desired to a slug of at most maxLen characters. While taken
// reports that a slug is in use, it adds a number to the end.
func UniqueSlug(desired string, maxLen int, taken func(candidate string) (bool, error)) (string, error) {
	base := TruncateSlug(Slugify(desired), maxLen)
	candidate := base
	for i := 2; i <= maxSlugAttempts; i++ {
		used, err := taken(candidate)
		if err != nil {
			return "", err
		}
		if !used {
			return candidate, nil
		}
		candidate = withSuffix(base, strconv.Itoa(i), maxLen)
	}
	return withSuffix(base, strconv.FormatInt(time.Now().UnixNano(), 36), maxLen), nil
}

// UniquePostSlug returns a slug that no other post of the same site and type uses.
// It ignores the post with the ID ignoreID.
func UniquePostSlug(ctx context.Context, siteID int64, postType, desired string, ignoreID int64) (string, error) {
	return UniqueSlug(desired, MaxPostSlugLength, func(candidate string) (bool, error) {
		return model.Query[models.Post]().
			WhereEq("site_id", siteID).
			WhereEq("post_type", postType).
			WhereEq("slug", candidate).
			WhereNe("id", ignoreID).
			Exists(ctx)
	})
}

// TruncateSlug shortens a slug to maxLen characters.
func TruncateSlug(slug string, maxLen int) string {
	if len(slug) <= maxLen {
		return slug
	}
	return strings.TrimRight(slug[:maxLen], "-")
}

func withSuffix(base, suffix string, maxLen int) string {
	return TruncateSlug(base, maxLen-len(suffix)-1) + "-" + suffix
}
