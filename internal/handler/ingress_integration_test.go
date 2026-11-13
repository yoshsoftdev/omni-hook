package handler_test

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	natsserver "github.com/nats-io/nats-server/v2/server"
	"github.com/nats-io/nats.go"
	sharedconfig "github.com/omnichannel/omni-chan-v2/shared/config"
	sharedevents "github.com/omnichannel/omni-chan-v2/shared/events"
	sharednats "github.com/omnichannel/omni-chan-v2/shared/nats"
	sharedvalidation "github.com/omnichannel/omni-chan-v2/shared/validation"

	"github.com/omnichannel/omni-chan-v2/services/webhook-service/internal/handler"
	"github.com/omnichannel/omni-chan-v2/services/webhook-service/internal/idempotency"
	"github.com/omnichannel/omni-chan-v2/services/webhook-service/internal/metrics"
	"github.com/omnichannel/omni-chan-v2/services/webhook-service/internal/processor"
	"github.com/omnichannel/omni-chan-v2/services/webhook-service/internal/publisher"
)

func startNATS(t *testing.T) *nats.Conn {
	t.Helper()
	srv, err := natsserver.NewServer(&natsserver.Options{
		Host: "127.0.0.1", Port: -1, JetStream: true, StoreDir: t.TempDir(), NoLog: true, NoSigs: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	go srv.Start()
	if !srv.ReadyForConnections(10 * time.Second) {
		t.Fatal("nats not ready")
	}
	t.Cleanup(srv.Shutdown)
	nc, err := nats.Connect(srv.ClientURL())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(nc.Close)
	return nc
}

// End to end through the real pieces: signed Meta webhook → handler → processor
// → JetStream publisher → backend's shared MetaSubscriber. A redelivered webhook
// must not produce a second event.
func TestWebhookIngressReachesBackendSubscriberOnce(t *testing.T) {
	nc := startNATS(t)
	log := slog.New(slog.NewJSONHandler(io.Discard, nil))
	cfg := sharedconfig.NATS{StreamName: "WEBHOOK_EVENTS", InternalToken: "internal-secret", MaxPublishRetry: 1, PublishRetryWait: time.Millisecond}

	pub, err := publisher.New(nc, cfg, log)
	if err != nil {
		t.Fatal(err)
	}
	proc := processor.New(idempotency.NewMemoryStore(), pub, metrics.New(), time.Hour, log)
	secret := "app-secret"
	h := handler.NewMetaHandler("verify", secret, false, proc, metrics.New(), log)
	app := fiber.New()
	app.Post("/webhooks/meta", h.Receive)

	sub, err := sharednats.NewMetaSubscriber(nc, cfg, log)
	if err != nil {
		t.Fatal(err)
	}
	got := make(chan sharedevents.CanonicalEvent, 4)
	var count atomic.Int64
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := sub.Subscribe(ctx, "backend-it", func(_ context.Context, ev sharedevents.CanonicalEvent) error {
		count.Add(1)
		got <- ev
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	post := func() int {
		req := httptest.NewRequest("POST", "/webhooks/meta", bytes.NewReader([]byte(capturedBody)))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Hub-Signature-256", sharedvalidation.ComputeMetaSignature(secret, []byte(capturedBody)))
		resp, err := app.Test(req)
		if err != nil {
			t.Fatal(err)
		}
		return resp.StatusCode
	}

	if code := post(); code != fiber.StatusOK {
		t.Fatalf("first delivery status = %d", code)
	}
	select {
	case ev := <-got:
		if ev.Type != sharedevents.TypeMessageReceived || ev.Metadata["phone_number_id"] != "phone-1" {
			t.Fatalf("unexpected event: type=%s metadata=%v", ev.Type, ev.Metadata)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("backend subscriber never received the event")
	}

	// Meta redelivers the same webhook.
	if code := post(); code != fiber.StatusOK {
		t.Fatalf("redelivery status = %d", code)
	}
	time.Sleep(500 * time.Millisecond)
	if n := count.Load(); n != 1 {
		t.Fatalf("subscriber handled %d events, want 1 (duplicate not suppressed)", n)
	}
}
