package workflows

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/mail"
	"go.laravel.com/model"
	"go.laravel.com/queue"
	"go.laravel.com/storage"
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
		rec.Status = "processing"
		_ = model.Save(ctx, &rec)
		return rec, nil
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
		now := date.Now(ctx)
		rec.Status = "completed"
		rec.CompletedAt = &now
		if artifactPath != "" {
			rec.ArtifactPath = &artifactPath
		}
		if err := model.Save(ctx, &rec); err != nil {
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
			DownloadURL: artifactPath,
		})
	})
}

func compilePersonalDataZIP(ctx context.Context, req models.PrivacyRequest) (string, error) {
	comments, err := model.Query[models.Comment]().
		WhereEq("site_id", req.SiteID).
		WhereEq("author_email", req.Email).
		OrderBy("id").
		Get(ctx)
	if err != nil {
		return "", err
	}

	var posts []models.Post
	if req.UserID != nil {
		posts, _ = model.Query[models.Post]().
			WhereEq("site_id", req.SiteID).
			WhereEq("author_id", *req.UserID).
			OrderBy("id").
			Get(ctx)
	}

	bundle := map[string]any{
		"email":       req.Email,
		"exported_at": date.Now(ctx).UTC(),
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
		WhereEq("author_email", req.Email).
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
