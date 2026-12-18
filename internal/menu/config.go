package menu

import (
	"fmt"
	"os"
	"strings"
	"time"
)

// Config holds menu-service runtime configuration.
type Config struct {
	HTTPAddr     string
	DatabaseURL  string
	KafkaBrokers []string
	CacheTTL     time.Duration
}

func LoadConfig() (Config, error) {
	cfg := Config{
		HTTPAddr:    envOr("HTTP_ADDR", ":8080"),
		DatabaseURL: os.Getenv("DATABASE_URL"),
		CacheTTL:    5 * time.Minute,
	}
	for _, b := range strings.Split(envOr("KAFKA_BROKERS", "localhost:9092"), ",") {
		b = strings.TrimSpace(b)
		if b != "" {
			cfg.KafkaBrokers = append(cfg.KafkaBrokers, b)
		}
	}
	if cfg.DatabaseURL == "" {
		return Config{}, fmt.Errorf("DATABASE_URL is required")
	}
	if len(cfg.KafkaBrokers) == 0 {
		return Config{}, fmt.Errorf("KAFKA_BROKERS is required")
	}
	return cfg, nil
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
