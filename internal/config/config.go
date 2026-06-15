package config

import (
	"os"
	"strings"

	sharedconfig "github.com/omnichannel/omni-chan-v2/shared/config"
	"github.com/joho/godotenv"
)

type Config struct {
	Base     sharedconfig.Base
	HTTP     sharedconfig.HTTP
	NATS     sharedconfig.NATS
	Meta     MetaConfig
	Telegram TelegramConfig
}

type MetaConfig struct {
	AppSecret            string
	VerifyToken          string
	SkipSignatureVerify  bool
	RawWebhookOnly       bool
}

type TelegramConfig struct {
	SecretToken string
}

func Load() (*Config, error) {
	_ = godotenv.Load()
	cfg := &Config{
		Base: sharedconfig.LoadBase(),
		HTTP: sharedconfig.LoadHTTP(8081),
		NATS: sharedconfig.LoadNATS(),
		Meta: MetaConfig{
			AppSecret:           strings.TrimSpace(os.Getenv("META_APP_SECRET")),
			VerifyToken:         strings.TrimSpace(os.Getenv("META_VERIFY_TOKEN")),
			SkipSignatureVerify: envBool("META_SKIP_SIGNATURE_VERIFY", false),
			RawWebhookOnly:      envBool("META_RAW_WEBHOOK_ONLY", false),
		},
		Telegram: TelegramConfig{
			SecretToken: os.Getenv("TELEGRAM_WEBHOOK_SECRET"),
		},
	}
	if cfg.Meta.VerifyToken == "" && cfg.Base.AppEnv == "development" {
		cfg.Meta.VerifyToken = "dev-meta-verify-token"
	}
	if cfg.NATS.InternalToken == "" && cfg.Base.AppEnv == "development" {
		cfg.NATS.InternalToken = "dev-internal-token"
	}
	return cfg, nil
}

func envBool(key string, fallback bool) bool {
	raw := strings.ToLower(strings.TrimSpace(os.Getenv(key)))
	switch raw {
	case "1", "true", "yes", "on":
		return true
	case "0", "false", "no", "off":
		return false
	default:
		return fallback
	}
}
