package handler_test

import (
	"io"
	"log/slog"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/omnichannel/omni-chan-v2/services/webhook-service/internal/handler"
	"github.com/omnichannel/omni-chan-v2/services/webhook-service/internal/idempotency"
	"github.com/omnichannel/omni-chan-v2/services/webhook-service/internal/metrics"
	"github.com/omnichannel/omni-chan-v2/services/webhook-service/internal/processor"
)

func metricsApp(token string) *fiber.App {
	log := slog.New(slog.NewJSONHandler(io.Discard, nil))
	m := metrics.New()
	proc := processor.New(idempotency.NewMemoryStore(), &noopPub{}, m, time.Hour, log)
	h := handler.NewMetaHandler("verify", "", false, proc, m, log)
	app := fiber.New()
	app.Get("/api/v1/metrics", handler.RequireInternalToken(token), h.Metrics)
	return app
}

func getMetrics(t *testing.T, app *fiber.App, header string) int {
	t.Helper()
	req := httptest.NewRequest("GET", "/api/v1/metrics", nil)
	if header != "" {
		req.Header.Set(handler.InternalTokenHeader, header)
	}
	resp, err := app.Test(req)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode
}

func TestMetricsRequiresInternalToken(t *testing.T) {
	app := metricsApp("s3cret-internal")
	cases := map[string]int{
		"":                 fiber.StatusNotFound, // anonymous internet caller
		"wrong":            fiber.StatusNotFound,
		"s3cret":           fiber.StatusNotFound, // prefix of the token
		"s3cret-internalX": fiber.StatusNotFound, // token plus suffix
		"s3cret-internal":  fiber.StatusOK,
	}
	for header, want := range cases {
		if got := getMetrics(t, app, header); got != want {
			t.Errorf("header %q: status=%d, want %d", header, got, want)
		}
	}
}

func TestMetricsFailsClosedWithoutConfiguredToken(t *testing.T) {
	app := metricsApp("")
	for _, header := range []string{"", "anything"} {
		if got := getMetrics(t, app, header); got != fiber.StatusNotFound {
			t.Errorf("header %q: status=%d, want 404 when no token configured", header, got)
		}
	}
}
