package handler_test

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	sharedevents "github.com/omnichannel/omni-chan-v2/shared/events"
	"github.com/omnichannel/omni-chan-v2/services/webhook-service/internal/handler"
	"github.com/omnichannel/omni-chan-v2/services/webhook-service/internal/idempotency"
	"github.com/omnichannel/omni-chan-v2/services/webhook-service/internal/metrics"
	"github.com/omnichannel/omni-chan-v2/services/webhook-service/internal/processor"
	sharedvalidation "github.com/omnichannel/omni-chan-v2/shared/validation"
)

const capturedBody = `{"object":"whatsapp_business_account","entry":[{"id":"waba","changes":[{"value":{"metadata":{"phone_number_id":"phone-1"},"messages":[{"from":"6281","id":"wamid-1","timestamp":"1","type":"text","text":{"body":"hi"}}]},"field":"messages"}]}]}`

type noopPub struct{}

func (n *noopPub) PublishEvent(context.Context, sharedevents.CanonicalEvent) error { return nil }
func (n *noopPub) PublishDLQ(context.Context, string, string, []byte, *sharedevents.CanonicalEvent) error {
	return nil
}

func TestVerifyChallenge(t *testing.T) {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	h := handler.NewMetaHandler("token", "secret", false, nil, metrics.New(), log)
	app := fiber.New()
	app.Get("/webhooks/meta", h.Verify)

	req := httptest.NewRequest("GET", "/webhooks/meta?hub.mode=subscribe&hub.verify_token=token&hub.challenge=abc", nil)
	resp, err := app.Test(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	if string(body) != "abc" {
		t.Fatalf("body=%s", body)
	}
}

func TestInvalidSignature(t *testing.T) {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	proc := processor.New(idempotency.NewMemoryStore(), &noopPub{}, metrics.New(), time.Hour, log)
	h := handler.NewMetaHandler("token", "secret", false, proc, metrics.New(), log)
	app := fiber.New()
	app.Post("/webhooks/meta", h.Receive)

	req := httptest.NewRequest("POST", "/webhooks/meta", bytes.NewReader([]byte(capturedBody)))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Hub-Signature-256", "sha256=invalid")
	resp, err := app.Test(req)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != fiber.StatusUnauthorized {
		t.Fatalf("status=%d", resp.StatusCode)
	}
}

func TestValidSignatureACK(t *testing.T) {
	secret := "test-secret"
	sig := sharedvalidation.ComputeMetaSignature(secret, []byte(capturedBody))
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	proc := processor.New(idempotency.NewMemoryStore(), &noopPub{}, metrics.New(), time.Hour, log)
	h := handler.NewMetaHandler("token", secret, false, proc, metrics.New(), log)
	app := fiber.New()
	app.Post("/webhooks/meta", h.Receive)

	req := httptest.NewRequest("POST", "/webhooks/meta", bytes.NewReader([]byte(capturedBody)))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Hub-Signature-256", sig)
	resp, err := app.Test(req)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != fiber.StatusOK {
		t.Fatalf("status=%d", resp.StatusCode)
	}
}
