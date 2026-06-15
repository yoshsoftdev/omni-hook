package handler

import (
	"log/slog"

	"github.com/gofiber/fiber/v2"
	"github.com/omnichannel/omni-chan-v2/services/webhook-service/internal/config"
	"github.com/omnichannel/omni-chan-v2/services/webhook-service/internal/publisher"
	sharedevents "github.com/omnichannel/omni-chan-v2/shared/events"
	"github.com/omnichannel/omni-chan-v2/shared/normalizer"
	"github.com/omnichannel/omni-chan-v2/shared/validation"
)

type TelegramHandler struct {
	cfg       config.TelegramConfig
	publisher *publisher.Service
	log       *slog.Logger
}

func NewTelegramHandler(cfg config.TelegramConfig, pub *publisher.Service, log *slog.Logger) *TelegramHandler {
	return &TelegramHandler{cfg: cfg, publisher: pub, log: log}
}

func (h *TelegramHandler) Receive(c *fiber.Ctx) error {
	if h.cfg.SecretToken != "" {
		token := c.Get("X-Telegram-Bot-Api-Secret-Token")
		if !validation.VerifyTelegramSecretToken(h.cfg.SecretToken, token) {
			h.log.Warn("telegram webhook rejected: invalid secret token")
			return c.SendStatus(fiber.StatusForbidden)
		}
	}

	body := c.Body()
	events, err := normalizer.NormalizeTelegram(body)
	if err != nil {
		h.log.Warn("telegram webhook rejected: invalid payload", "error", err)
		return c.SendStatus(fiber.StatusBadRequest)
	}

	for _, event := range events {
		if err := h.publisher.Publish(c.Context(), event.Type, sharedevents.SourceTelegram, event.Payload, nil); err != nil {
			h.log.Error("telegram publish failed", "type", event.Type, "error", err)
			return c.SendStatus(fiber.StatusInternalServerError)
		}
	}

	h.log.Info("telegram webhook accepted", "events", len(events))
	return c.SendStatus(fiber.StatusOK)
}
