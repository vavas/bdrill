package delivery

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/vavas/bdrill/internal/gvt"
)

func fmtUserID(id int64) string {
	return fmt.Sprintf("%d", id)
}

// AuthConfig controls tenant and ops checks for delivery-service.
type AuthConfig struct {
	JWTSecret []byte
	OpsAPIKey string
}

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

// isAuthenticated accepts a valid GVT bearer or ops API key (any authenticated caller).
func (a AuthConfig) isAuthenticated(r *http.Request) bool {
	if a.isOpsAuthorized(r) {
		return true
	}
	if len(a.JWTSecret) == 0 {
		return false
	}
	raw := bearerToken(r.Header.Get("Authorization"))
	if raw == "" {
		return false
	}
	_, err := gvt.Parse(a.JWTSecret, raw)
	return err == nil
}

func bearerToken(header string) string {
	const prefix = "Bearer "
	if !strings.HasPrefix(header, prefix) {
		return ""
	}
	return strings.TrimSpace(strings.TrimPrefix(header, prefix))
}

type callerIdentity struct {
	ops    bool
	userID string
}

func (a AuthConfig) identify(r *http.Request) (callerIdentity, bool) {
	if a.OpsAPIKey != "" {
		if key := strings.TrimSpace(r.Header.Get("X-Ops-API-Key")); key != "" && key == a.OpsAPIKey {
			return callerIdentity{ops: true}, true
		}
	}
	if len(a.JWTSecret) == 0 {
		return callerIdentity{}, false
	}
	raw := bearerToken(r.Header.Get("Authorization"))
	if raw == "" {
		return callerIdentity{}, false
	}
	claims, err := gvt.Parse(a.JWTSecret, raw)
	if err != nil {
		return callerIdentity{}, false
	}
	return callerIdentity{
		ops:    claims.Role == gvt.RoleOps,
		userID: fmtUserID(claims.UserID),
	}, true
}
