package config

import (
	"fmt"
	"os"
	"strconv"
	"time"

	"github.com/joho/godotenv"
	sharedconfig "github.com/omnichannel/omni-chan-v2/shared/config"
)

type Config struct {
	App      sharedconfig.Base
	HTTP     sharedconfig.HTTP
	NATS     sharedconfig.NATS
	Meta     MetaConfig
	Instagram InstagramConfig
	Redis    RedisConfig
	Debug    DebugConfig
}

type MetaConfig struct {
	AppSecret   string
	VerifyToken string
}

type InstagramConfig struct {
	AppSecret   string
	VerifyToken string
}

type RedisConfig struct {
	URL            string
	IdempotencyTTL time.Duration
}

type DebugConfig struct {
	Enabled bool
}

func Load() (*Config, error) {
	_ = godotenv.Load()
	cfg := &Config{
		App: sharedconfig.LoadBase(),
		HTTP: sharedconfig.LoadHTTP(8081),
		NATS: sharedconfig.LoadNATS(),
		Meta: MetaConfig{
			AppSecret:   os.Getenv("META_APP_SECRET"),
			VerifyToken: getEnv("META_VERIFY_TOKEN", "dev-meta-verify-token"),
		},
		Instagram: InstagramConfig{
			AppSecret:   getEnv("INSTAGRAM_APP_SECRET", os.Getenv("META_APP_SECRET")),
			VerifyToken: getEnv("INSTAGRAM_VERIFY_TOKEN", getEnv("META_VERIFY_TOKEN", "dev-meta-verify-token")),
		},
		Redis: RedisConfig{
			URL:            getEnv("REDIS_URL", "redis://localhost:6379/1"),
			IdempotencyTTL: getEnvDuration("IDEMPOTENCY_TTL", 24*time.Hour),
		},
		Debug: DebugConfig{
			Enabled: getEnvBool("DEBUG_MODE", false),
		},
	}
	if cfg.Meta.AppSecret == "" && cfg.App.AppEnv == "production" {
		return nil, fmt.Errorf("META_APP_SECRET is required in production")
	}
	return cfg, nil
}

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func getEnvDuration(key string, fallback time.Duration) time.Duration {
	if v := os.Getenv(key); v != "" {
		d, err := time.ParseDuration(v)
		if err == nil {
			return d
		}
	}
	return fallback
}

func getEnvInt(key string, fallback int) int {
	if v := os.Getenv(key); v != "" {
		n, err := strconv.Atoi(v)
		if err == nil {
			return n
		}
	}
	return fallback
}

func getEnvBool(key string, fallback bool) bool {
	if v := os.Getenv(key); v != "" {
		b, err := strconv.ParseBool(v)
		if err == nil {
			return b
		}
	}
	return fallback
}
