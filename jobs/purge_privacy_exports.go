package jobs

import (
	"context"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/storage"

	"github.com/itbm-labs/gopress/models"
)

// PurgePrivacyExports deletes personal data archives after their download links expire.
type PurgePrivacyExports struct{}

func (PurgePrivacyExports) Handle(ctx context.Context) error {
	expired, err := model.Query[models.PrivacyRequest]().
		WhereNotNull("artifact_path").
		WhereLt("completed_at", date.Now(ctx).Add(-models.PrivacyExportLifetime)).
		Get(ctx)
	if err != nil {
		return err
	}
	for i := range expired {
		if err := storage.Use("local").Delete(ctx, *expired[i].ArtifactPath); err != nil {
			return err
		}
		if err := model.Update(ctx, &expired[i], db.Values{"artifact_path": nil}); err != nil {
			return err
		}
	}
	return nil
}
