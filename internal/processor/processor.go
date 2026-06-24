package processor

import (
	"context"
	"log/slog"
	"time"

	sharedevents "github.com/omnichannel/omni-chan-v2/shared/events"
	"github.com/omnichannel/omni-chan-v2/services/webhook-service/internal/idempotency"
	"github.com/omnichannel/omni-chan-v2/services/webhook-service/internal/metrics"
	"github.com/omnichannel/omni-chan-v2/services/webhook-service/internal/webhook/meta/normalizer"
)

type Processor struct {
	idempotency idempotency.Store
	publisher   EventPublisher
	metrics     *metrics.Collector
	idempotencyTTL time.Duration
	log         *slog.Logger
}

// EventPublisher publishes canonical events and DLQ messages.
type EventPublisher interface {
	PublishEvent(ctx context.Context, event sharedevents.CanonicalEvent) error
	PublishDLQ(ctx context.Context, category string, errMsg string, raw []byte, event *sharedevents.CanonicalEvent) error
}

func New(
	store idempotency.Store,
	pub EventPublisher,
	m *metrics.Collector,
	idempotencyTTL time.Duration,
	log *slog.Logger,
) *Processor {
	return &Processor{
		idempotency:    store,
		publisher:      pub,
		metrics:        m,
		idempotencyTTL: idempotencyTTL,
		log:            log,
	}
}

func (p *Processor) Process(ctx context.Context, body []byte) error {
	start := time.Now()
	p.metrics.IncRequests()

	events, err := normalizer.Normalize(body)
	if err != nil {
		p.log.Warn("normalize failed", "error", err.Error())
		_ = p.publisher.PublishDLQ(ctx, "message", err.Error(), body, nil)
		p.metrics.IncDLQPublished()
		return err
	}

	var published int64
	for _, event := range events {
		key := normalizer.IdempotencyKey(event)
		dup, err := p.idempotency.IsDuplicate(ctx, key, p.idempotencyTTL)
		if err != nil {
			p.metrics.IncPublishFailures()
			_ = p.publisher.PublishDLQ(ctx, normalizer.DLQCategory(event.Type), err.Error(), body, &event)
			p.metrics.IncDLQPublished()
			continue
		}
		if dup {
			p.metrics.IncDuplicatesSuppressed()
			continue
		}

		if err := p.publisher.PublishEvent(ctx, event); err != nil {
			p.metrics.IncPublishFailures()
			_ = p.publisher.PublishDLQ(ctx, normalizer.DLQCategory(event.Type), err.Error(), body, &event)
			p.metrics.IncDLQPublished()
			p.log.Warn("publish failed",
				"event_id", event.EventID,
				"event_type", event.Type,
				"channel_id", event.Metadata["phone_number_id"],
				"error", err.Error(),
			)
			continue
		}
		published++
		p.log.Info("event_published",
			"event", "webhook_event_published",
			"event_id", event.EventID,
			"event_type", event.Type,
			"phone_number_id", event.Metadata["phone_number_id"],
		)
	}

	p.metrics.IncEventsPublished(published)
	p.metrics.ObserveDuration(time.Since(start).Milliseconds())
	return nil
}
