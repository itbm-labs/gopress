package models

import (
	"time"

	"go.laravel.com/auth"
	"go.laravel.com/db"
)

type Option struct {
	ID        int64        `json:"id"`
	SiteID    int64        `json:"site_id"`
	Key       string       `json:"key"`
	Value     db.JSON[any] `json:"value"`
	Autoload  bool         `json:"autoload" db:",default"`
	CreatedAt time.Time    `json:"created_at"`
	UpdatedAt time.Time    `json:"updated_at"`
}

type Webhook struct {
	ID              int64             `json:"id"`
	SiteID          int64             `json:"site_id"`
	Name            string            `json:"name"`
	URL             string            `json:"url"`
	Secret          string            `json:"-" db:",default"`
	Events          db.JSON[[]string] `json:"events"`
	Active          bool              `json:"active" db:",default"`
	LastTriggeredAt *time.Time        `json:"last_triggered_at"`
	CreatedAt       time.Time         `json:"created_at"`
	UpdatedAt       time.Time         `json:"updated_at"`
}

// PrivacyExportLifetime is how long a person can download their personal data archive.
const PrivacyExportLifetime = 7 * 24 * time.Hour

type PrivacyRequest struct {
	ID            int64      `json:"id"`
	SiteID        int64      `json:"site_id"`
	UserID        *int64     `json:"user_id"`
	Email         string     `json:"email"`
	RequestType   string     `json:"request_type"` // "export" or "erase"
	Status        string     `json:"status" db:",default"`
	ArtifactPath  *string    `json:"-"`
	WorkflowRunID *string    `json:"workflow_run_id"`
	CompletedAt   *time.Time `json:"completed_at"`
	CreatedAt     time.Time  `json:"created_at"`
	UpdatedAt     time.Time  `json:"updated_at"`
}

type PluginRecord struct {
	ID            int64                   `json:"id"`
	SiteID        int64                   `json:"site_id"`
	PluginID      string                  `json:"plugin_id"`
	Name          string                  `json:"name"`
	Version       string                  `json:"version"`
	Active        bool                    `json:"active" db:",default"`
	NetworkActive bool                    `json:"network_active" db:",default"`
	Manifest      db.JSON[map[string]any] `json:"manifest"`
	Settings      db.JSON[map[string]any] `json:"settings"`
	ActivatedAt   *time.Time              `json:"activated_at"`
	CreatedAt     time.Time               `json:"created_at"`
	UpdatedAt     time.Time               `json:"updated_at"`
}

func (PluginRecord) TableName() string {
	return "plugins"
}

func ManagePlugins() auth.Ability[User] {
	return RequireCapability(CapActivatePlugins)
}
