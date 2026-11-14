package main

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/recover"
	"github.com/gofiber/fiber/v2/middleware/requestid"
	"github.com/omnichannel/omni-chan-v2/services/webhook-service/internal/config"
	"github.com/omnichannel/omni-chan-v2/services/webhook-service/internal/handler"
	"github.com/omnichannel/omni-chan-v2/services/webhook-service/internal/idempotency"
	"github.com/omnichannel/omni-chan-v2/services/webhook-service/internal/metrics"
	"github.com/omnichannel/omni-chan-v2/services/webhook-service/internal/processor"
	"github.com/omnichannel/omni-chan-v2/services/webhook-service/internal/publisher"
	"github.com/omnichannel/omni-chan-v2/shared/observability"
	"github.com/redis/go-redis/v9"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	cfg, err := config.Load()
	if err != nil {
		panic(err)
	}

	log := slog.New(observability.WrapLogHandler(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
		Level: slog.LevelInfo,
	})))
	shutdownTracing := observability.SetupTracing(ctx, "webhook-service", log)
	defer func() { _ = shutdownTracing(context.Background()) }()

	nc, err := publisher.Connect(cfg.NATS.URL)
	if err != nil {
		log.Error("nats connect failed", "error", err)
		os.Exit(1)
	}
	defer nc.Close()

	pub, err := publisher.New(nc, cfg.NATS, log)
	if err != nil {
		log.Error("nats publisher init failed", "error", err)
		os.Exit(1)
	}

	readiness := map[string]observability.Check{
		"nats": func(context.Context) error {
			if !nc.IsConnected() {
				return errors.New("nats disconnected")
			}
			return nil
		},
	}

	var store idempotency.Store
	if cfg.Redis.URL != "" {
		opt, err := redis.ParseURL(cfg.Redis.URL)
		if err != nil {
			log.Error("redis url parse failed", "error", err)
			os.Exit(1)
		}
		rdb := redis.NewClient(opt)
		if err := rdb.Ping(ctx).Err(); err != nil {
			log.Warn("redis unavailable, using in-memory idempotency", "error", err)
			store = idempotency.NewMemoryStore()
		} else {
			store = idempotency.NewRedisStore(rdb)
			readiness["redis"] = func(ctx context.Context) error { return rdb.Ping(ctx).Err() }
		}
	} else {
		store = idempotency.NewMemoryStore()
	}

	m := metrics.New()
	reg := observability.NewRegistry()
	reg.MustRegister(observability.NewSnapshotCollector("omni", m.Values))
	observability.Serve(ctx, observability.MetricsAddr("127.0.0.1:9104"), reg, readiness, log)
	proc := processor.New(store, pub, m, cfg.Redis.IdempotencyTTL, log)
	metaHandler := handler.NewMetaHandler(cfg.Meta.VerifyToken, cfg.Meta.AppSecret, cfg.Debug.Enabled, proc, m, log)
	gramInstaHandler := handler.NewGramInstaHandler(cfg.Instagram.VerifyToken, cfg.Instagram.AppSecret, cfg.Debug.Enabled, proc, m, log)
	mediaHandler := handler.NewMediaHandler(cfg.Media.TokenSecret, cfg.Media.BackendURL, cfg.NATS.InternalToken)
	automationHandler := handler.NewAutomationHandler(cfg.Media.BackendURL, cfg.NATS.InternalToken)

	app := fiber.New(fiber.Config{
		AppName:      cfg.App.AppName,
		ReadTimeout:  cfg.HTTP.ReadTimeout,
		WriteTimeout: cfg.HTTP.WriteTimeout,
	})
	app.Use(recover.New())
	app.Use(requestid.New())
	app.Use(observability.FiberMiddleware(observability.FiberOptions{Metrics: observability.NewHTTPMetrics(reg), Log: log}))

	api := app.Group("/api/v1")
	webhooks := api.Group("/webhooks")
	webhooks.Get("/meta", metaHandler.Verify)
	webhooks.Post("/meta", metaHandler.Receive)
	webhooks.Get("/graminsta", gramInstaHandler.Verify)
	webhooks.Post("/graminsta", gramInstaHandler.Receive)
	// Operational metrics: internal callers only (this service is internet-facing).
	api.Get("/metrics", handler.RequireInternalToken(cfg.NATS.InternalToken), metaHandler.Metrics)
	api.Get("/health", func(c *fiber.Ctx) error {
		return c.JSON(fiber.Map{"status": "ok", "service": "webhook-service"})
	})
	// Public Automation API (integrator-facing). Backend remains internal-only.
	api.Post("/automation/endpoints/:id", automationHandler.Invoke)
	app.Get("/media/:token", mediaHandler.Serve)

	go func() {
		log.Info("webhook service starting", "addr", cfg.HTTP.Addr())
		if err := app.Listen(cfg.HTTP.Addr()); err != nil {
			log.Error("server stopped", "error", err)
		}
	}()

	<-ctx.Done()
	_ = app.Shutdown()
}
