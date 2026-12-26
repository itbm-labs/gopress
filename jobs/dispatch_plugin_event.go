package jobs

import (
	"context"
	"log/slog"
	"slices"
	"strconv"

	"go.laravel.com/model"
	"go.laravel.com/queue"

	"github.com/itbm-labs/gopress/models"
	"github.com/itbm-labs/gopress/services"
)

// DispatchPluginEvent sends a CMS lifecycle event to the subscribed gRPC plugins and
// queues a delivery to each webhook that asked for the event.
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
	for _, wh := range webhooks {
		if len(wh.Events.V) > 0 && !slices.Contains(wh.Events.V, "*") && !slices.Contains(wh.Events.V, j.EventName) {
			continue
		}
		_, err := queue.Dispatch(ctx, DeliverWebhook{Webhook: wh, EventName: j.EventName, PayloadJSON: j.PayloadJSON})
		if err != nil {
			slog.ErrorContext(ctx, "webhook delivery was not queued", "webhook_id", wh.ID, "err", err)
		}
	}
	return nil
}
