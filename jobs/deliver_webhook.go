package jobs

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/httpclient"
	"go.laravel.com/model"
	"go.laravel.com/queue"

	"github.com/itbm-labs/gopress/models"
	"github.com/itbm-labs/gopress/services"
)

// DeliverWebhook posts an event to one webhook, signed with HMAC-SHA256. Each webhook
// has its own job, so a receiver that fails gets a retry and others get no duplicates.
type DeliverWebhook struct {
	Webhook     models.Webhook `queue:"model"`
	EventName   string         `json:"event_name"`
	PayloadJSON []byte         `json:"payload_json"`
}

func (DeliverWebhook) JobOptions() queue.Options {
	return queue.Options{
		Tries:   5,
		Backoff: []time.Duration{10 * time.Second, time.Minute, 10 * time.Minute, time.Hour},
	}
}

func (j DeliverWebhook) Handle(ctx context.Context) error {
	wh := j.Webhook
	if !wh.Active {
		return nil
	}
	req := httpclient.Header("X-GoPress-Event", j.EventName)
	if wh.Secret != "" {
		mac := hmac.New(sha256.New, []byte(wh.Secret))
		mac.Write(j.PayloadJSON)
		req = req.Header("X-GoPress-Signature-256", "sha256="+hex.EncodeToString(mac.Sum(nil)))
	}
	resp, err := req.Transport(services.From(ctx).OutboundHTTP).Body(j.PayloadJSON, "application/json").Post(ctx, wh.URL)
	if err == nil {
		err = resp.EnsureSuccessful()
	}
	if err != nil {
		return fmt.Errorf("deliver %s to webhook %d: %w", j.EventName, wh.ID, err)
	}
	return model.Update(ctx, &wh, db.Values{"last_triggered_at": date.Now(ctx)})
}
