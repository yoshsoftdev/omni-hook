package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/omnichannel/omni-chan-v2/services/webhook-service/internal/config"
	"github.com/omnichannel/omni-chan-v2/services/webhook-service/internal/publisher"
	"github.com/omnichannel/omni-chan-v2/services/webhook-service/internal/router"
	sharednats "github.com/omnichannel/omni-chan-v2/shared/nats"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		panic(err)
	}

	log := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	nc, err := sharednats.Connect(cfg.NATS.URL)
	if err != nil {
		log.Error("nats connect failed", "error", err)
		os.Exit(1)
	}
	defer nc.Close()

	pub, err := sharednats.NewPublisher(nc, cfg.NATS, log)
	if err != nil {
		log.Error("nats publisher init failed", "error", err)
		os.Exit(1)
	}

	pubService := publisher.New(pub, log)
	app := router.New(cfg, pubService, log)

	go func() {
		log.Info("webhook service starting", "addr", cfg.HTTP.Addr())
		if err := app.Listen(cfg.HTTP.Addr()); err != nil {
			log.Error("server stopped", "error", err)
		}
	}()

	<-ctx.Done()
	log.Info("shutting down webhook service")

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = shutdownCtx
	_ = app.Shutdown()
}
