package restaurant

import (
	"encoding/json"
	"errors"
	"net/http"
)

// Server is the HTTP surface for restaurant-service.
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
	mux.HandleFunc("POST /restaurants", s.create)
	mux.HandleFunc("GET /restaurants/{restaurant_id}", s.get)
	mux.HandleFunc("GET /restaurants", s.list)
	mux.HandleFunc("PATCH /restaurants/{restaurant_id}", s.patch)
	return mux
}

func (s *Server) healthz(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok", "service": "restaurant"})
}

func (s *Server) create(w http.ResponseWriter, r *http.Request) {
	if !s.auth.isOpsAuthorized(r) {
		writeError(w, http.StatusUnauthorized, "ops auth required: X-Ops-API-Key or Bearer GVT with role=ops")
		return
	}
	tenantID := requireTenant(r)
	if tenantID == "" {
		writeError(w, http.StatusBadRequest, "X-Tenant-ID is required")
		return
	}
	var req CreateRestaurantRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	out, err := s.svc.Create(r.Context(), tenantID, req)
	if err != nil {
		mapError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, out)
}

func (s *Server) get(w http.ResponseWriter, r *http.Request) {
	tenantID := requireTenant(r)
	if tenantID == "" {
		writeError(w, http.StatusBadRequest, "X-Tenant-ID is required")
		return
	}
	out, err := s.svc.Get(r.Context(), tenantID, r.PathValue("restaurant_id"))
	if err != nil {
		mapError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) list(w http.ResponseWriter, r *http.Request) {
	tenantID := requireTenant(r)
	if tenantID == "" {
		writeError(w, http.StatusBadRequest, "X-Tenant-ID is required")
		return
	}
	q := r.URL.Query()
	list, err := s.svc.List(r.Context(), tenantID, q.Get("region"), q.Get("city"), q.Get("cuisine"))
	if err != nil {
		mapError(w, err)
		return
	}
	if list == nil {
		list = []Restaurant{}
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) patch(w http.ResponseWriter, r *http.Request) {
	if !s.auth.isOpsAuthorized(r) {
		writeError(w, http.StatusUnauthorized, "ops auth required: X-Ops-API-Key or Bearer GVT with role=ops")
		return
	}
	tenantID := requireTenant(r)
	if tenantID == "" {
		writeError(w, http.StatusBadRequest, "X-Tenant-ID is required")
		return
	}
	var req PatchRestaurantRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	out, err := s.svc.Patch(r.Context(), tenantID, r.PathValue("restaurant_id"), req)
	if err != nil {
		mapError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func mapError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrNotFound):
		writeError(w, http.StatusNotFound, "restaurant not found")
	case errors.Is(err, ErrForbidden):
		writeError(w, http.StatusForbidden, "tenant mismatch")
	case errors.Is(err, ErrUnauthorized):
		writeError(w, http.StatusUnauthorized, err.Error())
	case errors.Is(err, ErrInvalidRequest):
		writeError(w, http.StatusBadRequest, err.Error())
	default:
		writeError(w, http.StatusInternalServerError, err.Error())
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}
