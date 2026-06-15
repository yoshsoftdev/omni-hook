package router

import (
	"log/slog"

	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/recover"
	"github.com/gofiber/fiber/v2/middleware/requestid"
	"github.com/omnichannel/omni-chan-v2/services/webhook-service/internal/config"
	"github.com/omnichannel/omni-chan-v2/services/webhook-service/internal/handler"
	"github.com/omnichannel/omni-chan-v2/services/webhook-service/internal/publisher"
)

func New(cfg *config.Config, pub *publisher.Service, log *slog.Logger) *fiber.App {
	app := fiber.New(fiber.Config{
		AppName:      cfg.Base.AppName + "-webhook",
		ReadTimeout:  cfg.HTTP.ReadTimeout,
		WriteTimeout: cfg.HTTP.WriteTimeout,
	})

	app.Use(recover.New())
	app.Use(requestid.New())

	app.Get("/health", func(c *fiber.Ctx) error {
		return c.JSON(fiber.Map{
			"success": true,
			"message": "ok",
			"service": "webhook-service",
		})
	})

	meta := handler.NewMetaHandler(cfg.Meta, pub, log)
	telegram := handler.NewTelegramHandler(cfg.Telegram, pub, log)

	v1 := app.Group("/api/v1")
	webhooks := v1.Group("/webhooks")
	webhooks.Get("/meta", meta.Verify)
	webhooks.Post("/meta", meta.Receive)
	webhooks.Post("/telegram", telegram.Receive)

	return app
}
