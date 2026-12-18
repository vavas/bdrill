package order

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
)

// Server is the HTTP surface for order-service.
type Server struct {
	svc *Service
}

func NewServer(svc *Service) *Server {
	return &Server{svc: svc}
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.healthz)
	mux.HandleFunc("POST /orders", s.createOrder)
	mux.HandleFunc("GET /orders/{order_id}", s.getOrder)
	mux.HandleFunc("GET /orders", s.listOrders)
	mux.HandleFunc("POST /orders/{order_id}/confirm", s.transition(StatusConfirmed))
	mux.HandleFunc("POST /orders/{order_id}/prepare", s.transition(StatusPreparing))
	mux.HandleFunc("POST /orders/{order_id}/ready", s.transition(StatusReady))
	mux.HandleFunc("POST /orders/{order_id}/out_for_delivery", s.transition(StatusOutForDelivery))
	mux.HandleFunc("POST /orders/{order_id}/deliver", s.transition(StatusDelivered))
	mux.HandleFunc("POST /orders/{order_id}/cancel", s.transition(StatusCancelled))
	mux.HandleFunc("POST /orders/{order_id}/assign_delivery", s.assignDelivery)
	return mux
}

func (s *Server) healthz(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok", "service": "order"})
}

func (s *Server) createOrder(w http.ResponseWriter, r *http.Request) {
	idemKey := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if idemKey == "" {
		writeError(w, http.StatusBadRequest, "Idempotency-Key header (ULID) is required")
		return
	}
	tenantID := headerOr(r, "X-Tenant-ID", "default")
	userID := headerOr(r, "X-User-ID", "")
	if userID == "" {
		writeError(w, http.StatusUnauthorized, "X-User-ID required")
		return
	}

	var req CreateOrderRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}

	res, err := s.svc.Create(r.Context(), idemKey, tenantID, userID, req)
	if err != nil {
		mapError(w, err)
		return
	}
	if res.Cached {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Idempotency-Replayed", "true")
		w.WriteHeader(res.StatusCode)
		_, _ = w.Write(res.Body)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_, _ = w.Write(res.Body)
}

func (s *Server) getOrder(w http.ResponseWriter, r *http.Request) {
	o, err := s.svc.Get(r.Context(), r.PathValue("order_id"))
	if err != nil {
		mapError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, o)
}

func (s *Server) listOrders(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	list, err := s.svc.List(r.Context(), q.Get("user_id"), q.Get("restaurant_id"), q.Get("status"))
	if err != nil {
		mapError(w, err)
		return
	}
	if list == nil {
		list = []Order{}
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) transition(to string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		tenant := headerOr(r, "X-Tenant-ID", "")
		o, err := s.svc.Transition(r.Context(), r.PathValue("order_id"), to, tenant)
		if err != nil {
			mapError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, o)
	}
}

func (s *Server) assignDelivery(w http.ResponseWriter, r *http.Request) {
	o, err := s.svc.Get(r.Context(), r.PathValue("order_id"))
	if err != nil {
		mapError(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{
		"order_id":      o.OrderID,
		"restaurant_id": o.RestaurantID,
		"status":        o.Status,
		"message":       "delivery handoff via orders.events preferred; HTTP accepted for ops/replay",
	})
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
		writeError(w, http.StatusNotFound, "order not found")
	case errors.Is(err, ErrConflict):
		writeError(w, http.StatusConflict, err.Error())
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
