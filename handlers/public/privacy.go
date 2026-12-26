package public

import (
	"net/http"

	"go.laravel.com/model"
	"go.laravel.com/storage"
	"go.laravel.com/web"

	"github.com/itbm-labs/gopress/models"
)

// PrivacyExport downloads a personal data archive. The signature of the URL is the only
// protection of the archive, because its subject may have no account.
func PrivacyExport(r *web.Request) *web.Response {
	id, err := r.PathInt("request")
	if err != nil {
		return web.Fail(err)
	}
	req, err := model.Find[models.PrivacyRequest](r, id)
	if err != nil {
		return web.Fail(err)
	}
	if req.ArtifactPath == nil {
		return web.Abort(http.StatusNotFound)
	}
	return web.DiskDownload(storage.Use("local"), *req.ArtifactPath, "personal-data.zip").
		WithHeader("Cache-Control", "no-store")
}
