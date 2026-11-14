package handler

import (
	"errors"
	"log/slog"

	"github.com/gofiber/fiber/v2"
	"github.com/omnichannel/omni-chan-v2/services/webhook-service/internal/metrics"
	"github.com/omnichannel/omni-chan-v2/services/webhook-service/internal/processor"
	sharedvalidation "github.com/omnichannel/omni-chan-v2/shared/validation"
)

type GramInstaHandler struct {
	verifyToken string
	appSecret   string
	debugMode   bool
	processor   *processor.Processor
	metrics     *metrics.Collector
	log         *slog.Logger
}

func NewGramInstaHandler(verifyToken, appSecret string, debugMode bool, proc *processor.Processor, m *metrics.Collector, log *slog.Logger) *GramInstaHandler {
	return &GramInstaHandler{
		verifyToken: verifyToken,
		appSecret:   appSecret,
		debugMode:   debugMode,
		processor:   proc,
		metrics:     m,
		log:         log,
	}
}

func (h *GramInstaHandler) Verify(c *fiber.Ctx) error {
	challenge, err := sharedvalidation.VerifyMetaWebhookChallenge(
		c.Query("hub.mode"),
		c.Query("hub.verify_token"),
		c.Query("hub.challenge"),
		h.verifyToken,
	)
	if err != nil {
		return c.SendStatus(fiber.StatusForbidden)
	}
	return c.SendString(challenge)
}

func (h *GramInstaHandler) Receive(c *fiber.Ctx) error {
	body := c.Body()
	signature := c.Get("X-Hub-Signature-256")

	if h.debugMode {
		h.log.Info("instagram webhook incoming post", "body", string(body))
	}

	if h.appSecret != "" {
		if !sharedvalidation.VerifyMetaSignature(h.appSecret, signature, body) {
			h.metrics.IncValidationFailures()
			h.log.Warn("invalid instagram signature")
			return c.SendStatus(fiber.StatusUnauthorized)
		}
	}

	if err := h.processor.ProcessInstagram(c.UserContext(), body); errors.Is(err, processor.ErrPublishUnavailable) {
		// Event bus is down: do not ACK, so the provider retries later instead of
		// the message being lost. Malformed payloads still return 200 (sent to DLQ).
		h.log.Error("webhook not acknowledged: publish unavailable", "error", err.Error())
		return c.SendStatus(fiber.StatusServiceUnavailable)
	}
	return c.SendStatus(fiber.StatusOK)
}
