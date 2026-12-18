package order

import (
	"fmt"
	"os"
	"strings"
)

// Config holds order-service runtime configuration.
type Config struct {
	HTTPAddr       string
	DatabaseURL    string
	RedisAddr      string
	KafkaBrokers   []string
	MenuServiceURL string
	PricingURL     string
	UseStubClients bool
}

func LoadConfig() (Config, error) {
	cfg := Config{
		HTTPAddr:       envOr("HTTP_ADDR", ":8080"),
		DatabaseURL:    os.Getenv("DATABASE_URL"),
		RedisAddr:      envOr("REDIS_ADDR", "localhost:6379"),
		MenuServiceURL: envOr("MENU_SERVICE_URL", "http://menu-service"),
		PricingURL:     envOr("PRICING_SERVICE_URL", "http://pricing-service"),
		UseStubClients: envOr("ORDER_STUB_CLIENTS", "false") == "true",
	}
	brokers := envOr("KAFKA_BROKERS", "localhost:9092")
	for _, b := range strings.Split(brokers, ",") {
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
