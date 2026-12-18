package restaurant

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
)

// Server is the HTTP surface for restaurant-service.
type Server struct {
	svc *Service
}

func NewServer(svc *Service) *Server {
	return &Server{svc: svc}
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
	tenantID := headerOr(r, "X-Tenant-ID", "default")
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
	out, err := s.svc.Get(r.Context(), r.PathValue("restaurant_id"))
	if err != nil {
		mapError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) list(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	list, err := s.svc.List(r.Context(), q.Get("region"), q.Get("city"), q.Get("cuisine"))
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
	var req PatchRestaurantRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	out, err := s.svc.Patch(r.Context(), r.PathValue("restaurant_id"), req)
	if err != nil {
		mapError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func headerOr(r *http.Request, key, fallback string) string {
	if v := strings.TrimSpace(r.Header.Get(key)); v != "" {
		return v
	}
	return fallback
}

func mapError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrNotFound):
		writeError(w, http.StatusNotFound, "restaurant not found")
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
