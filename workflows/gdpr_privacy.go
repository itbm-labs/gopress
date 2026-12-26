package workflows

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/mail"
	"go.laravel.com/model"
	"go.laravel.com/queue"
	"go.laravel.com/storage"
	"go.laravel.com/urls"
	"go.laravel.com/workflow"

	"github.com/itbm-labs/gopress/jobs"
	"github.com/itbm-labs/gopress/mails"
	"github.com/itbm-labs/gopress/models"
)

// GDPRPrivacyWorkflow compiles a ZIP archive of a user's personal data (export)
// or anonymizes/erases personal records across core tables and plugins (erase).
type GDPRPrivacyWorkflow struct {
	SiteID    int64 `json:"site_id"`
	RequestID int64 `json:"request_id"`
}

func (GDPRPrivacyWorkflow) WorkflowName() string {
	return "gopress.gdpr_privacy"
}

func (w GDPRPrivacyWorkflow) Handle(run *workflow.Run) error {
	reqRecord, err := run.Step("load-request", func(ctx context.Context) (models.PrivacyRequest, error) {
		rec, err := model.Find[models.PrivacyRequest](ctx, w.RequestID)
		if err != nil {
			return models.PrivacyRequest{}, err
		}
		err = model.Update(ctx, &rec, db.Values{"status": "processing"})
		return rec, err
	})
	if err != nil {
		return err
	}

	artifactPath := ""
	if reqRecord.RequestType == "export" {
		artifactPath, err = run.Step("compile-export-zip", func(ctx context.Context) (string, error) {
			return compilePersonalDataZIP(ctx, reqRecord)
		})
		if err != nil {
			return err
		}
	} else {
		if err := run.Do("erase-personal-data", func(ctx context.Context) error {
			return erasePersonalData(ctx, reqRecord)
		}); err != nil {
			return err
		}
	}

	if err := run.Do("notify-plugins-privacy", func(ctx context.Context) error {
		hookName := "privacy.export"
		if reqRecord.RequestType == "erase" {
			hookName = "privacy.erase"
		}
		payload, _ := json.Marshal(map[string]any{
			"site_id":    reqRecord.SiteID,
			"email":      reqRecord.Email,
			"user_id":    reqRecord.UserID,
			"request_id": reqRecord.ID,
		})
		_, err := queue.Dispatch(ctx, jobs.DispatchPluginEvent{
			SiteID:      reqRecord.SiteID,
			EventName:   hookName,
			PayloadJSON: payload,
		})
		return err
	}); err != nil {
		return err
	}

	return run.Do("complete-and-email", func(ctx context.Context) error {
		rec, err := model.Find[models.PrivacyRequest](ctx, w.RequestID)
		if err != nil {
			return err
		}
		values := db.Values{"status": "completed", "completed_at": date.Now(ctx)}
		downloadURL := ""
		if artifactPath != "" {
			values["artifact_path"] = artifactPath
			downloadURL, err = urls.TemporarySignedRoute(ctx, "privacy.export", models.PrivacyExportLifetime, "request", rec.ID)
			if err != nil {
				return err
			}
		}
		if err := model.Update(ctx, &rec, values); err != nil {
			return err
		}

		site, _ := model.Find[models.Site](ctx, rec.SiteID)
		siteName := site.Name
		if siteName == "" {
			siteName = "GoPress"
		}
		return mail.To(mail.Addr(rec.Email)).Send(ctx, mails.PrivacyExportReady{
			SiteName:    siteName,
			RequestType: rec.RequestType,
			DownloadURL: downloadURL,
		})
	})
}

// Failed shows administrators that a request needs their attention.
func (w GDPRPrivacyWorkflow) Failed(ctx context.Context, _ error) error {
	_, err := db.Table("privacy_requests").WhereEq("id", w.RequestID).Update(ctx, db.Values{"status": "failed"})
	return err
}

func compilePersonalDataZIP(ctx context.Context, req models.PrivacyRequest) (string, error) {
	comments, err := model.Query[models.Comment]().
		WhereEq("site_id", req.SiteID).
		WhereRaw("LOWER(author_email) = ?", strings.ToLower(req.Email)).
		OrderBy("id").
		Get(ctx)
	if err != nil {
		return "", err
	}

	var posts []models.Post
	var profile *models.User
	if req.UserID != nil {
		user, err := model.Find[models.User](ctx, *req.UserID)
		if err != nil {
			return "", err
		}
		profile = &user
		posts, err = model.Query[models.Post]().
			WhereEq("site_id", req.SiteID).
			WhereEq("author_id", *req.UserID).
			OrderBy("id").
			Get(ctx)
		if err != nil {
			return "", err
		}
	}

	bundle := map[string]any{
		"email":       req.Email,
		"exported_at": date.Now(ctx).UTC(),
		"profile":     profile,
		"comments":    comments,
		"posts":       posts,
	}
	jsonBytes, err := json.MarshalIndent(bundle, "", "  ")
	if err != nil {
		return "", err
	}

	var zipBuf bytes.Buffer
	zw := zip.NewWriter(&zipBuf)
	f, err := zw.Create("personal-data.json")
	if err != nil {
		return "", err
	}
	if _, err := f.Write(jsonBytes); err != nil {
		return "", err
	}
	if err := zw.Close(); err != nil {
		return "", err
	}

	outPath := fmt.Sprintf("privacy/site-%d/export-%d.zip", req.SiteID, req.ID)
	if err := storage.Use("local").Put(ctx, outPath, zipBuf.Bytes()); err != nil {
		return "", err
	}
	return outPath, nil
}

func erasePersonalData(ctx context.Context, req models.PrivacyRequest) error {
	// Anonymize comments while preserving discussion thread integrity.
	_, err := db.Table("comments").
		WhereEq("site_id", req.SiteID).
		WhereRaw("LOWER(author_email) = ?", strings.ToLower(req.Email)).
		Update(ctx, db.Values{
			"author_name":  "Anonymous",
			"author_email": "erased@anonymous.invalid",
			"author_url":   "",
			"author_ip":    "",
			"user_agent":   "",
			"user_id":      nil,
		})
	return err
}
