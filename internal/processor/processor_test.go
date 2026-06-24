package processor_test

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"testing"
	"time"

	sharedevents "github.com/omnichannel/omni-chan-v2/shared/events"
	"github.com/omnichannel/omni-chan-v2/services/webhook-service/internal/idempotency"
	"github.com/omnichannel/omni-chan-v2/services/webhook-service/internal/metrics"
	"github.com/omnichannel/omni-chan-v2/services/webhook-service/internal/processor"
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
