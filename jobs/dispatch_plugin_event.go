package jobs

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"log/slog"
	"slices"
	"strconv"

	"go.laravel.com/date"
	"go.laravel.com/httpclient"
	"go.laravel.com/model"

	"github.com/itbm-labs/gopress/models"
	"github.com/itbm-labs/gopress/services"
)

// DispatchPluginEvent fans out async CMS lifecycle events to subscribed gRPC plugins
// and configured outgoing webhooks with HMAC-SHA256 signatures.
type DispatchPluginEvent struct {
	SiteID      int64  `json:"site_id"`
	EventName   string `json:"event_name"`
	PayloadJSON []byte `json:"payload_json"`
}

func (j DispatchPluginEvent) Handle(ctx context.Context) error {
	if disp := services.From(ctx).Dispatcher; disp != nil {
		if err := disp.DispatchEvent(ctx, strconv.FormatInt(j.SiteID, 10), j.EventName, j.PayloadJSON); err != nil {
			slog.WarnContext(ctx, "plugin event dispatch had errors", "event", j.EventName, "err", err)
		}
	}

	webhooks, err := model.Query[models.Webhook]().
		WhereEq("site_id", j.SiteID).
		WhereEq("active", true).
		Get(ctx)
	if err != nil {
		return err
	}

	now := date.Now(ctx)
	for i := range webhooks {
		wh := &webhooks[i]
		if len(wh.Events.V) > 0 && !slices.Contains(wh.Events.V, "*") && !slices.Contains(wh.Events.V, j.EventName) {
			continue
		}

		req := httpclient.Header("X-GoPress-Event", j.EventName).
			Header("Content-Type", "application/json")
		if wh.Secret != "" {
			mac := hmac.New(sha256.New, []byte(wh.Secret))
			mac.Write(j.PayloadJSON)
			req = req.Header("X-GoPress-Signature-256", "sha256="+hex.EncodeToString(mac.Sum(nil)))
		}
		if _, err := req.Body(j.PayloadJSON, "application/json").Post(ctx, wh.URL); err != nil {
			slog.WarnContext(ctx, "webhook delivery failed", "webhook_id", wh.ID, "url", wh.URL, "err", err)
			continue
		}
		wh.LastTriggeredAt = &now
		_ = model.Save(ctx, wh)
	}

	return nil
}
