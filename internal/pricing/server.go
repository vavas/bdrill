package pricing

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"
)

// Server exposes pricing-service HTTP API.
type Server struct {
	svc  *Service
	auth AuthConfig
}

func NewServer(svc *Service, auth AuthConfig) *Server {
	return &Server{svc: svc, auth: auth}
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.healthz)
	mux.HandleFunc("POST /prices", s.setPrice)
	mux.HandleFunc("GET /prices/calculate", s.calculate)
	mux.HandleFunc("POST /prices/promotions", s.createPromo)
	mux.HandleFunc("POST /prices/overrides", s.setOverride)
	mux.HandleFunc("GET /prices/{id}", s.getPrice)
	mux.HandleFunc("GET /prices", s.lookupPrice)
	mux.HandleFunc("POST /quotes", s.quote)
	return mux
}

func (s *Server) healthz(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{
		"status":  "ok",
		"service": "pricing",
	})
}

func (s *Server) requireOpsTenant(w http.ResponseWriter, r *http.Request) bool {
	if !s.auth.isOpsAuthorized(r) {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "ops auth required: X-Ops-API-Key or Bearer GVT with role=ops"})
		return false
	}
	if requireTenant(r) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "X-Tenant-ID is required"})
		return false
	}
	return true
}

func (s *Server) setPrice(w http.ResponseWriter, r *http.Request) {
	if !s.requireOpsTenant(w, r) {
		return
	}
	var req SetPriceRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
		return
	}
	p, err := s.svc.SetPrice(r.Context(), req)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, p)
}

func (s *Server) getPrice(w http.ResponseWriter, r *http.Request) {
	p, err := s.svc.GetPrice(r.Context(), r.PathValue("id"))
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func (s *Server) lookupPrice(w http.ResponseWriter, r *http.Request) {
	restaurantID := r.URL.Query().Get("restaurant_id")
	itemID := r.URL.Query().Get("item_id")
	p, err := s.svc.LookupActive(r.Context(), restaurantID, itemID)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func (s *Server) createPromo(w http.ResponseWriter, r *http.Request) {
	if !s.requireOpsTenant(w, r) {
		return
	}
	var req CreatePromoRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
		return
	}
	p, err := s.svc.CreatePromotion(r.Context(), req)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, p)
}

func (s *Server) setOverride(w http.ResponseWriter, r *http.Request) {
	if !s.requireOpsTenant(w, r) {
		return
	}
	var req SetOverrideRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
		return
	}
	o, err := s.svc.SetRegionalOverride(r.Context(), req)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, o)
}

func (s *Server) calculate(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	at := time.Now().UTC()
	if raw := q.Get("at"); raw != "" {
		t, err := time.Parse(time.RFC3339, raw)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "at must be RFC3339"})
			return
		}
		at = t.UTC()
	}
	out, err := s.svc.Calculate(r.Context(), q.Get("restaurant_id"), q.Get("item_id"), q.Get("region"), at)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) quote(w http.ResponseWriter, r *http.Request) {
	var req QuoteRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
		return
	}
	out, err := s.svc.Quote(r.Context(), req)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrNotFound):
		writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
	case errors.Is(err, ErrInvalidRequest):
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
	case errors.Is(err, ErrConflict):
		writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error()})
	default:
		msg := err.Error()
		if strings.Contains(msg, "invalid") {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": msg})
			return
		}
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal error"})
	}
}
