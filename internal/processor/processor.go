package processor

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/omnichannel/omni-chan-v2/services/webhook-service/internal/idempotency"
	"github.com/omnichannel/omni-chan-v2/services/webhook-service/internal/metrics"
	instagramnormalizer "github.com/omnichannel/omni-chan-v2/services/webhook-service/internal/webhook/instagram/normalizer"
	"github.com/omnichannel/omni-chan-v2/services/webhook-service/internal/webhook/meta/normalizer"
	sharedevents "github.com/omnichannel/omni-chan-v2/shared/events"
)

// ErrPublishUnavailable means at least one valid event could not be handed to the
// event bus. Callers must NOT acknowledge the webhook, so the provider redelivers it.
// Already-published events of the same payload stay deduplicated by their keys.
var ErrPublishUnavailable = errors.New("webhook event publish unavailable")

type Processor struct {
	idempotency    idempotency.Store
	publisher      EventPublisher
	metrics        *metrics.Collector
	idempotencyTTL time.Duration
	log            *slog.Logger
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
	return p.processWith(ctx, body, normalizer.Normalize, normalizer.IdempotencyKey, normalizer.DLQCategory)
}

func (p *Processor) ProcessInstagram(ctx context.Context, body []byte) error {
	return p.processWith(ctx, body, instagramnormalizer.Normalize, instagramnormalizer.IdempotencyKey, instagramnormalizer.DLQCategory)
}

func (p *Processor) processWith(
	ctx context.Context,
	body []byte,
	normalize func([]byte) ([]sharedevents.CanonicalEvent, error),
	idempotencyKey func(sharedevents.CanonicalEvent) string,
	dlqCategory func(string) string,
) error {
	start := time.Now()
	p.metrics.IncRequests()

	events, err := normalize(body)
	if err != nil {
		p.log.Warn("normalize failed", "error", err.Error())
		_ = p.publisher.PublishDLQ(ctx, "message", err.Error(), body, nil)
		p.metrics.IncDLQPublished()
		return err
	}

	var published, failed int64
	for _, event := range events {
		key := idempotencyKey(event)
		marked := false
		dup, err := p.idempotency.IsDuplicate(ctx, key, p.idempotencyTTL)
		switch {
		case err != nil:
			// Dedup store unavailable: fail open and publish. Consumers are idempotent,
			// and dropping a customer message is worse than a duplicate.
			p.log.Warn("idempotency check failed; publishing without dedup",
				"event_id", event.EventID, "event_type", event.Type, "error", err.Error())
		case dup:
			p.metrics.IncDuplicatesSuppressed()
			continue
		default:
			marked = true
		}

		if err := p.publisher.PublishEvent(ctx, event); err != nil {
			failed++
			p.metrics.IncPublishFailures()
			if marked {
				// Un-mark so the provider's redelivery is not suppressed as a duplicate.
				if relErr := p.idempotency.Release(ctx, key); relErr != nil {
					p.log.Error("idempotency release failed", "event_id", event.EventID, "error", relErr.Error())
				}
			}
			_ = p.publisher.PublishDLQ(ctx, dlqCategory(event.Type), err.Error(), body, &event)
			p.metrics.IncDLQPublished()
			p.log.Warn("publish failed",
				"event_id", event.EventID,
				"event_type", event.Type,
				"phone_number_id", event.Metadata["phone_number_id"],
				"ig_user_id", event.Metadata["ig_user_id"],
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
			"ig_user_id", event.Metadata["ig_user_id"],
		)
	}

	p.metrics.IncEventsPublished(published)
	p.metrics.ObserveDuration(time.Since(start).Milliseconds())
	if failed > 0 {
		return fmt.Errorf("%w: %d of %d events", ErrPublishUnavailable, failed, len(events))
	}
	return nil
}
