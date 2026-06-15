package handler

import (
	"log/slog"
	"strings"

	"github.com/gofiber/fiber/v2"
	"github.com/omnichannel/omni-chan-v2/services/webhook-service/internal/config"
	"github.com/omnichannel/omni-chan-v2/services/webhook-service/internal/publisher"
	sharedevents "github.com/omnichannel/omni-chan-v2/shared/events"
	"github.com/omnichannel/omni-chan-v2/shared/normalizer"
	"github.com/omnichannel/omni-chan-v2/shared/validation"
)

type MetaHandler struct {
	cfg       config.MetaConfig
	publisher *publisher.Service
	log       *slog.Logger
}

func NewMetaHandler(cfg config.MetaConfig, pub *publisher.Service, log *slog.Logger) *MetaHandler {
	return &MetaHandler{cfg: cfg, publisher: pub, log: log}
}

func (h *MetaHandler) Verify(c *fiber.Ctx) error {
	mode := c.Query("hub.mode")
	token := c.Query("hub.verify_token")
	challenge := c.Query("hub.challenge")

	if mode == "subscribe" && token == h.cfg.VerifyToken {
		return c.SendString(challenge)
	}
	return c.SendStatus(fiber.StatusForbidden)
}

func (h *MetaHandler) Receive(c *fiber.Ctx) error {
	body := append([]byte(nil), c.Body()...)

	if h.cfg.RawWebhookOnly {
		return c.SendStatus(fiber.StatusOK)
	}

	if !h.verifyMetaSignature(c, body) {
		return c.SendStatus(fiber.StatusForbidden)
	}

	events, err := normalizer.NormalizeMeta(body)
	if err != nil {
		h.log.Warn("meta webhook rejected: invalid payload", "error", err)
		return c.SendStatus(fiber.StatusBadRequest)
	}

	for _, event := range events {
		if err := h.publisher.Publish(c.Context(), event.Type, sharedevents.SourceMeta, event.Payload, nil); err != nil {
			h.log.Error("meta publish failed", "type", event.Type, "error", err)
			return c.SendStatus(fiber.StatusInternalServerError)
		}
	}

	h.log.Info("meta webhook accepted", "events", len(events))
	return c.SendStatus(fiber.StatusOK)
}

func (h *MetaHandler) verifyMetaSignature(c *fiber.Ctx, body []byte) bool {
	if h.cfg.SkipSignatureVerify {
		return true
	}

	secret := strings.TrimSpace(h.cfg.AppSecret)
	if secret == "" {
		h.log.Warn("meta webhook rejected: META_APP_SECRET is not configured")
		return false
	}

	sig := strings.TrimSpace(string(c.Request().Header.Peek("X-Hub-Signature-256")))
	if sig == "" {
		sig = strings.TrimSpace(c.Get("X-Hub-Signature-256"))
	}
	if sig == "" {
		h.log.Warn(
			"meta webhook rejected: missing X-Hub-Signature-256",
			"body_bytes", len(body),
			"user_agent", c.Get("User-Agent"),
			"remote_ip", c.IP(),
		)
		return false
	}

	if validation.VerifyMetaSignature(secret, sig, body) {
		return true
	}

	computed := validation.ComputeMetaSignature(secret, body)
	h.log.Warn(
		"meta webhook rejected: invalid signature",
		"body_bytes", len(body),
		"user_agent", c.Get("User-Agent"),
		"remote_ip", c.IP(),
		"meta_signature_prefix", truncate(sig, 24),
		"computed_signature_prefix", truncate(computed, 24),
	)
	return false
}

func truncate(value string, max int) string {
	if len(value) <= max {
		return value
	}
	return value[:max]
}
