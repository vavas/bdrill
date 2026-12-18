package gateway

import (
	"fmt"
	"os"
	"strings"
)

type Config struct {
	HTTPAddr    string
	ShopAPIURL  string
	AuthURL     string
	JWTSecret   []byte
	TenantMap   map[string]string // host → tenant_id
	DefaultBase string            // e.g. bdrill.local — subdomain becomes tenant
}

func LoadConfig() (Config, error) {
	cfg := Config{
		HTTPAddr:    getenv("HTTP_ADDR", ":8080"),
		ShopAPIURL:  strings.TrimRight(getenv("SHOP_API_URL", "http://shop-api"), "/"),
		AuthURL:     strings.TrimRight(getenv("AUTH_URL", "http://auth-service"), "/"),
		JWTSecret:   []byte(os.Getenv("JWT_SECRET")),
		TenantMap:   parseTenantMap(os.Getenv("TENANT_HOST_MAP")),
		DefaultBase: strings.ToLower(strings.TrimSpace(os.Getenv("TENANT_BASE_DOMAIN"))),
	}
	if len(cfg.JWTSecret) < 16 {
		return Config{}, fmt.Errorf("JWT_SECRET must be at least 16 characters")
	}
	if cfg.ShopAPIURL == "" {
		return Config{}, fmt.Errorf("SHOP_API_URL is required")
	}
	if cfg.AuthURL == "" {
		return Config{}, fmt.Errorf("AUTH_URL is required")
	}
	return cfg, nil
}

// TENANT_HOST_MAP format: "shop1.example.com=shop1,shop2.example.com=shop2"
func parseTenantMap(raw string) map[string]string {
	out := make(map[string]string)
	for _, part := range strings.Split(raw, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		host, tenant, ok := strings.Cut(part, "=")
		if !ok {
			continue
		}
		host = strings.ToLower(strings.TrimSpace(host))
		tenant = strings.TrimSpace(tenant)
		if host != "" && tenant != "" {
			out[host] = tenant
		}
	}
	return out
}

func getenv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
