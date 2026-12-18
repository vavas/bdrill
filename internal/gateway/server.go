package gateway

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strconv"
	"strings"

	"github.com/vavas/bdrill/internal/gvt"
)

type Server struct {
	cfg       Config
	shopProxy *httputil.ReverseProxy
	authProxy *httputil.ReverseProxy
}

func NewServer(cfg Config) (*Server, error) {
	shopURL, err := url.Parse(cfg.ShopAPIURL)
	if err != nil {
		return nil, fmt.Errorf("SHOP_API_URL: %w", err)
	}
	authURL, err := url.Parse(cfg.AuthURL)
	if err != nil {
		return nil, fmt.Errorf("AUTH_URL: %w", err)
	}

	s := &Server{cfg: cfg}
	s.shopProxy = httputil.NewSingleHostReverseProxy(shopURL)
	s.authProxy = httputil.NewSingleHostReverseProxy(authURL)
	s.shopProxy.ErrorHandler = proxyError
	s.authProxy.ErrorHandler = proxyError
	return s, nil
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.healthz)
	mux.HandleFunc("/auth/", s.proxyAuth)
	mux.HandleFunc("/", s.proxyShop)
	return mux
}

func (s *Server) healthz(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) proxyAuth(w http.ResponseWriter, r *http.Request) {
	// /auth/register → /register on auth-service
	r.URL.Path = strings.TrimPrefix(r.URL.Path, "/auth")
	if r.URL.Path == "" {
		r.URL.Path = "/"
	}
	s.authProxy.ServeHTTP(w, r)
}

func (s *Server) proxyShop(w http.ResponseWriter, r *http.Request) {
	tenantID, ok := ResolveTenant(r.Host, s.cfg.TenantMap, s.cfg.DefaultBase)
	if !ok {
		writeError(w, http.StatusBadRequest, "unknown tenant host; set Host to a mapped domain")
		return
	}

	raw := bearerToken(r.Header.Get("Authorization"))
	if raw == "" {
		writeError(w, http.StatusUnauthorized, "missing bearer token")
		return
	}
	claims, err := gvt.Parse(s.cfg.JWTSecret, raw)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "invalid token")
		return
	}

	r.Header.Del("X-Tenant-ID")
	r.Header.Del("X-User-ID")
	r.Header.Set("X-Tenant-ID", tenantID)
	r.Header.Set("X-User-ID", strconv.FormatInt(claims.UserID, 10))
	r.Header.Set("Authorization", "Bearer "+raw)
	r.Header.Set("X-Tenant-Context", fmt.Sprintf("tenant=%s;user=%d", tenantID, claims.UserID))

	s.shopProxy.ServeHTTP(w, r)
}

func bearerToken(header string) string {
	const prefix = "Bearer "
	if !strings.HasPrefix(header, prefix) {
		return ""
	}
	return strings.TrimSpace(strings.TrimPrefix(header, prefix))
}

func proxyError(w http.ResponseWriter, _ *http.Request, err error) {
	writeError(w, http.StatusBadGateway, "upstream error: "+err.Error())
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}
