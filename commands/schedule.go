package commands

import (
	"context"

	"go.laravel.com/schedule"

	"github.com/itbm-labs/gopress/jobs"
)

// Schedule registers recurring CMS maintenance jobs run by `gopress schedule:run` / `schedule:work`.
func Schedule(ctx context.Context, s *schedule.Schedule) {
	// Permanently delete trashed posts older than 30 days every morning at 03:00 UTC.
	s.Job(jobs.PurgeTrashedPosts{RetentionDays: 30}).DailyAt("03:00")

	// Delete personal data archives after their download links expire.
	s.Job(jobs.PurgePrivacyExports{}).DailyAt("03:15")

	// Publish scheduled posts that have no publication workflow, or whose workflow failed.
	s.Job(jobs.PublishDuePosts{}).EveryMinute()

	// Prune expired database cache rows hourly so transients stay compact.
	s.Command("cache:prune").Hourly()
}
