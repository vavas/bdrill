package delivery

import (
	"fmt"
	"os"
	"strings"
)

// Config holds delivery-service runtime configuration.
type Config struct {
	HTTPAddr     string
	DatabaseURL  string
	KafkaBrokers []string
	JWTSecret    []byte
	OpsAPIKey    string
}

func LoadConfig() (Config, error) {
	cfg := Config{
		HTTPAddr:    envOr("HTTP_ADDR", ":8080"),
		DatabaseURL: os.Getenv("DATABASE_URL"),
		JWTSecret:   []byte(os.Getenv("JWT_SECRET")),
		OpsAPIKey:   os.Getenv("OPS_API_KEY"),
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
	if len(cfg.JWTSecret) == 0 && cfg.OpsAPIKey == "" {
		return Config{}, fmt.Errorf("JWT_SECRET or OPS_API_KEY is required for delivery auth")
	}
	return cfg, nil
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
