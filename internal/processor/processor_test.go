package processor_test

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/omnichannel/omni-chan-v2/services/webhook-service/internal/idempotency"
	"github.com/omnichannel/omni-chan-v2/services/webhook-service/internal/metrics"
	"github.com/omnichannel/omni-chan-v2/services/webhook-service/internal/processor"
	sharedevents "github.com/omnichannel/omni-chan-v2/shared/events"
)

const capturedBody = `{"object":"whatsapp_business_account","entry":[{"id":"waba","changes":[{"value":{"metadata":{"phone_number_id":"phone-1"},"messages":[{"from":"6281","id":"wamid-1","timestamp":"1","type":"text","text":{"body":"hi"}}]},"field":"messages"}]}]}`

type mockPub struct {
	events int
	dlq    int
	fail   bool
}

func (m *mockPub) PublishEvent(ctx context.Context, event sharedevents.CanonicalEvent) error {
	if m.fail {
		return errors.New("publish failed")
	}
	m.events++
	return nil
}

func (m *mockPub) PublishDLQ(ctx context.Context, category string, errMsg string, raw []byte, event *sharedevents.CanonicalEvent) error {
	m.dlq++
	return nil
}

func TestProcessorPublishSuccess(t *testing.T) {
	pub := &mockPub{}
	m := metrics.New()
	proc := processor.New(idempotency.NewMemoryStore(), pub, m, time.Hour, slog.New(slog.NewJSONHandler(os.Stdout, nil)))
	if err := proc.Process(context.Background(), []byte(capturedBody)); err != nil {
		t.Fatalf("process: %v", err)
	}
	if pub.events != 1 {
		t.Fatalf("published=%d", pub.events)
	}
}

func TestProcessorDuplicateSuppressed(t *testing.T) {
	pub := &mockPub{}
	store := idempotency.NewMemoryStore()
	proc := processor.New(store, pub, metrics.New(), time.Hour, slog.New(slog.NewJSONHandler(os.Stdout, nil)))
	body := []byte(capturedBody)
	_ = proc.Process(context.Background(), body)
	_ = proc.Process(context.Background(), body)
	if pub.events != 1 {
		t.Fatalf("published=%d", pub.events)
	}
}

func TestProcessorPublishFailureDLQ(t *testing.T) {
	pub := &mockPub{fail: true}
	proc := processor.New(idempotency.NewMemoryStore(), pub, metrics.New(), time.Hour, slog.New(slog.NewJSONHandler(os.Stdout, nil)))
	_ = proc.Process(context.Background(), []byte(capturedBody))
	if pub.dlq != 1 {
		t.Fatalf("dlq=%d", pub.dlq)
	}
}

func TestProcessorMalformedDLQ(t *testing.T) {
	pub := &mockPub{}
	proc := processor.New(idempotency.NewMemoryStore(), pub, metrics.New(), time.Hour, slog.New(slog.NewJSONHandler(os.Stdout, nil)))
	err := proc.Process(context.Background(), []byte("not-json"))
	if err == nil {
		t.Fatal("expected error")
	}
	if pub.dlq != 1 {
		t.Fatalf("dlq=%d", pub.dlq)
	}
}

// flakyPub fails the first failTimes publishes, then succeeds.
type flakyPub struct {
	failTimes int
	events    int
	dlq       int
	attempts  int
}

func (f *flakyPub) PublishEvent(ctx context.Context, event sharedevents.CanonicalEvent) error {
	f.attempts++
	if f.attempts <= f.failTimes {
		return errors.New("nats: no responders")
	}
	f.events++
	return nil
}

func (f *flakyPub) PublishDLQ(ctx context.Context, category string, errMsg string, raw []byte, event *sharedevents.CanonicalEvent) error {
	f.dlq++
	return nil
}

func TestProcessorPublishFailureReturnsUnavailable(t *testing.T) {
	pub := &mockPub{fail: true}
	proc := processor.New(idempotency.NewMemoryStore(), pub, metrics.New(), time.Hour, slog.New(slog.NewJSONHandler(os.Stdout, nil)))
	err := proc.Process(context.Background(), []byte(capturedBody))
	if !errors.Is(err, processor.ErrPublishUnavailable) {
		t.Fatalf("expected ErrPublishUnavailable, got %v", err)
	}
}

// Regression: an event whose publish failed must not be suppressed as a
// duplicate when the provider redelivers the same webhook.
func TestProcessorRedeliveryAfterPublishFailureIsPublished(t *testing.T) {
	pub := &flakyPub{failTimes: 1}
	store := idempotency.NewMemoryStore()
	proc := processor.New(store, pub, metrics.New(), time.Hour, slog.New(slog.NewJSONHandler(os.Stdout, nil)))
	body := []byte(capturedBody)

	if err := proc.Process(context.Background(), body); !errors.Is(err, processor.ErrPublishUnavailable) {
		t.Fatalf("first attempt: expected ErrPublishUnavailable, got %v", err)
	}
	if err := proc.Process(context.Background(), body); err != nil {
		t.Fatalf("redelivery: %v", err)
	}
	if pub.events != 1 {
		t.Fatalf("expected event published on redelivery, published=%d", pub.events)
	}
	// A third delivery after success is a real duplicate.
	if err := proc.Process(context.Background(), body); err != nil {
		t.Fatal(err)
	}
	if pub.events != 1 {
		t.Fatalf("expected duplicate suppressed after success, published=%d", pub.events)
	}
}

type brokenStore struct{}

func (brokenStore) IsDuplicate(context.Context, string, time.Duration) (bool, error) {
	return false, errors.New("redis: connection refused")
}
func (brokenStore) Release(context.Context, string) error {
	return errors.New("redis: connection refused")
}

// Dedup store outage must not drop customer messages: publish anyway (fail open).
func TestProcessorIdempotencyOutageStillPublishes(t *testing.T) {
	pub := &mockPub{}
	proc := processor.New(brokenStore{}, pub, metrics.New(), time.Hour, slog.New(slog.NewJSONHandler(os.Stdout, nil)))
	if err := proc.Process(context.Background(), []byte(capturedBody)); err != nil {
		t.Fatalf("process: %v", err)
	}
	if pub.events != 1 || pub.dlq != 0 {
		t.Fatalf("expected publish without DLQ, events=%d dlq=%d", pub.events, pub.dlq)
	}
}
