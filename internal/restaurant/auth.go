package restaurant

import (
	"net/http"
	"strings"

	"github.com/vavas/bdrill/internal/gvt"
)

// AuthConfig controls tenant and ops checks for restaurant-service.
type AuthConfig struct {
	JWTSecret []byte
	OpsAPIKey string
}

// requireTenant returns the X-Tenant-ID header or an empty string if missing.
func requireTenant(r *http.Request) string {
	return strings.TrimSpace(r.Header.Get("X-Tenant-ID"))
}

// isOpsAuthorized accepts either a matching X-Ops-API-Key or a GVT bearer with role=ops.
func (a AuthConfig) isOpsAuthorized(r *http.Request) bool {
	if a.OpsAPIKey != "" {
		if key := strings.TrimSpace(r.Header.Get("X-Ops-API-Key")); key != "" && key == a.OpsAPIKey {
			return true
		}
	}
	if len(a.JWTSecret) == 0 {
		return false
	}
	raw := bearerToken(r.Header.Get("Authorization"))
	if raw == "" {
		return false
	}
	claims, err := gvt.Parse(a.JWTSecret, raw)
	if err != nil {
		return false
	}
	return claims.Role == gvt.RoleOps
}

func bearerToken(header string) string {
	const prefix = "Bearer "
	if !strings.HasPrefix(header, prefix) {
		return ""
	}
	return strings.TrimSpace(strings.TrimPrefix(header, prefix))
}
