package delivery

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
)

// Server exposes delivery-service HTTP API.
type Server struct {
	svc *Service
}

func NewServer(svc *Service) *Server {
	return &Server{svc: svc}
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.healthz)
	mux.HandleFunc("GET /deliveries/{id}", s.getDelivery)
	mux.HandleFunc("POST /deliveries/{id}/assign", s.assignDelivery)
	mux.HandleFunc("POST /deliveries/{id}/status", s.transitionDelivery)
	mux.HandleFunc("GET /couriers", s.listCouriers)
	mux.HandleFunc("POST /couriers", s.createCourier)
	mux.HandleFunc("PATCH /couriers/{id}/status", s.patchCourierStatus)
	return mux
}

func (s *Server) healthz(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{
		"status":  "ok",
		"service": "delivery",
	})
}

func (s *Server) getDelivery(w http.ResponseWriter, r *http.Request) {
	d, err := s.svc.GetDelivery(r.Context(), r.PathValue("id"))
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, d)
}

func (s *Server) assignDelivery(w http.ResponseWriter, r *http.Request) {
	var req AssignRequest
	if r.Body != nil && r.ContentLength != 0 {
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
			return
		}
	}
	d, err := s.svc.AssignCourier(r.Context(), r.PathValue("id"), req.CourierID)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, d)
}

func (s *Server) transitionDelivery(w http.ResponseWriter, r *http.Request) {
	var req TransitionRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
		return
	}
	d, err := s.svc.Transition(r.Context(), r.PathValue("id"), req.Status)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, d)
}

func (s *Server) listCouriers(w http.ResponseWriter, r *http.Request) {
	restaurantID := r.URL.Query().Get("restaurant_id")
	status := r.URL.Query().Get("status")
	if status == "" {
		status = CourierAvailable
	}
	if status == "all" {
		status = ""
	}
	list, err := s.svc.ListCouriers(r.Context(), restaurantID, status)
	if err != nil {
		writeErr(w, err)
		return
	}
	if list == nil {
		list = []Courier{}
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) createCourier(w http.ResponseWriter, r *http.Request) {
	var req CreateCourierRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
		return
	}
	c, err := s.svc.CreateCourier(r.Context(), req)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, c)
}

func (s *Server) patchCourierStatus(w http.ResponseWriter, r *http.Request) {
	var req PatchCourierStatusRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
		return
	}
	c, err := s.svc.PatchCourierStatus(r.Context(), r.PathValue("id"), req)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, c)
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
	case errors.Is(err, ErrInvalidRequest), errors.Is(err, ErrNoCourier):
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
