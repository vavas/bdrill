package gateway

import (
	"net"
	"strings"
)

// ResolveTenant maps Host header → tenant_id.
// Order: exact TENANT_HOST_MAP match, then subdomain of TENANT_BASE_DOMAIN.
func ResolveTenant(host string, exact map[string]string, baseDomain string) (string, bool) {
	host = normalizeHost(host)
	if host == "" {
		return "", false
	}
	if tenant, ok := exact[host]; ok {
		return tenant, true
	}
	baseDomain = strings.ToLower(strings.TrimSpace(baseDomain))
	if baseDomain == "" {
		return "", false
	}
	suffix := "." + baseDomain
	if !strings.HasSuffix(host, suffix) {
		return "", false
	}
	sub := strings.TrimSuffix(host, suffix)
	if sub == "" || strings.Contains(sub, ".") {
		return "", false
	}
	return sub, true
}

func normalizeHost(hostport string) string {
	hostport = strings.TrimSpace(strings.ToLower(hostport))
	if hostport == "" {
		return ""
	}
	// Strip port if present (Host: shop1.example.com:8080).
	if h, _, err := net.SplitHostPort(hostport); err == nil {
		return h
	}
	return hostport
}
