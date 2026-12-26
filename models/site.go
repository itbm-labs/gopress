package models

import (
	"strings"
	"time"

	"go.laravel.com/auth"
	"go.laravel.com/db"
)

type SiteSettings struct {
	HomepageMode   string            `json:"homepage_mode,omitempty"` // "posts" or "page"
	HomepagePostID int64             `json:"homepage_post_id,omitempty"`
	BlogPagePostID int64             `json:"blog_page_post_id,omitempty"`
	RobotsTxt      string            `json:"robots_txt,omitempty"`
	CustomCSS      string            `json:"custom_css,omitempty"`
	ThemeOverrides map[string]string `json:"theme_overrides,omitempty"`
	SEOTitleSuffix string            `json:"seo_title_suffix,omitempty"`
	DefaultOGImage string            `json:"default_og_image,omitempty"`
	XMLRPCEnabled  bool              `json:"xmlrpc_enabled,omitempty"`
}

type Site struct {
	ID                  int64                 `json:"id"`
	Domain              string                `json:"domain"`
	Path                string                `json:"path" db:",default"`
	Name                string                `json:"name"`
	Tagline             string                `json:"tagline" db:",default"`
	Locale              string                `json:"locale" db:",default"`
	Timezone            string                `json:"timezone" db:",default"`
	ActiveTheme         string                `json:"active_theme" db:",default"`
	PermalinkStructure  string                `json:"permalink_structure" db:",default"`
	PostsPerPage        int                   `json:"posts_per_page" db:",default"`
	CommentsEnabled     bool                  `json:"comments_enabled" db:",default"`
	CommentModeration   bool                  `json:"comment_moderation" db:",default"`
	RegistrationEnabled bool                  `json:"registration_enabled" db:",default"`
	IsPrimary           bool                  `json:"is_primary" db:",default"`
	IsArchived          bool                  `json:"is_archived" db:",default"`
	StorageQuotaMB      int64                 `json:"storage_quota_mb" db:",default"`
	Settings            db.JSON[SiteSettings] `json:"settings"`
	CreatedAt           time.Time             `json:"created_at"`
	UpdatedAt           time.Time             `json:"updated_at"`
}

// Language returns the locale as a BCP 47 language tag, such as en-GB, for HTML and feeds.
func (s Site) Language() string {
	return strings.ReplaceAll(s.Locale, "_", "-")
}

type SiteUser struct {
	ID        int64     `json:"id"`
	SiteID    int64     `json:"site_id"`
	UserID    int64     `json:"user_id"`
	Role      Role      `json:"role" db:",default"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`

	Site *Site `json:"site,omitzero" model:"belongs_to"`
	User *User `json:"user,omitzero" model:"belongs_to"`
}

func ManageNetwork() auth.Ability[User] {
	return RequireCapability(CapManageNetwork)
}

func ManageSiteOptions() auth.Ability[User] {
	return RequireCapability(CapManageOptions)
}

func SwitchThemes() auth.Ability[User] {
	return RequireCapability(CapSwitchThemes)
}
