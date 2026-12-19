package delivery

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
)

// Server exposes delivery-service HTTP API.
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

func (s *Server) requireTenantAuth(w http.ResponseWriter, r *http.Request) (tenantID string, id callerIdentity, ok bool) {
	id, authed := s.auth.identify(r)
	if !authed {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "authentication required: Bearer GVT or X-Ops-API-Key"})
		return "", callerIdentity{}, false
	}
	tenantID = requireTenant(r)
	if tenantID == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "X-Tenant-ID is required"})
		return "", callerIdentity{}, false
	}
	return tenantID, id, true
}

func (s *Server) requireOpsTenant(w http.ResponseWriter, r *http.Request) (tenantID string, ok bool) {
	if !s.auth.isOpsAuthorized(r) {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "ops auth required: X-Ops-API-Key or Bearer GVT with role=ops"})
		return "", false
	}
	tenantID = requireTenant(r)
	if tenantID == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "X-Tenant-ID is required"})
		return "", false
	}
	return tenantID, true
}

func (s *Server) getDelivery(w http.ResponseWriter, r *http.Request) {
	tenantID, id, ok := s.requireTenantAuth(w, r)
	if !ok {
		return
	}
	d, err := s.svc.GetDelivery(r.Context(), r.PathValue("id"))
	if err != nil {
		writeErr(w, err)
		return
	}
	if d.TenantID != tenantID {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "tenant mismatch"})
		return
	}
	if !id.ops && (d.UserID == "" || d.UserID != id.userID) {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "not the delivery owner"})
		return
	}
	writeJSON(w, http.StatusOK, d)
}

func (s *Server) assignDelivery(w http.ResponseWriter, r *http.Request) {
	tenantID, ok := s.requireOpsTenant(w, r)
	if !ok {
		return
	}
	var req AssignRequest
	if r.Body != nil && r.ContentLength != 0 {
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
			return
		}
	}
	existing, err := s.svc.GetDelivery(r.Context(), r.PathValue("id"))
	if err != nil {
		writeErr(w, err)
		return
	}
	if existing.TenantID != tenantID {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "tenant mismatch"})
		return
	}
	d, err := s.svc.AssignCourier(r.Context(), r.PathValue("id"), req.CourierID)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, d)
}

func (s *Server) transitionDelivery(w http.ResponseWriter, r *http.Request) {
	tenantID, ok := s.requireOpsTenant(w, r)
	if !ok {
		return
	}
	var req TransitionRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
		return
	}
	existing, err := s.svc.GetDelivery(r.Context(), r.PathValue("id"))
	if err != nil {
		writeErr(w, err)
		return
	}
	if existing.TenantID != tenantID {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "tenant mismatch"})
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
	tenantID, ok := s.requireOpsTenant(w, r)
	if !ok {
		return
	}
	restaurantID := r.URL.Query().Get("restaurant_id")
	if restaurantID == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "restaurant_id is required"})
		return
	}
	status := r.URL.Query().Get("status")
	if status == "" {
		status = CourierAvailable
	}
	if status == "all" {
		status = ""
	}
	list, err := s.svc.ListCouriers(r.Context(), tenantID, restaurantID, status)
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
	tenantID, ok := s.requireOpsTenant(w, r)
	if !ok {
		return
	}
	var req CreateCourierRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
		return
	}
	req.TenantID = tenantID
	c, err := s.svc.CreateCourier(r.Context(), req)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, c)
}

func (s *Server) patchCourierStatus(w http.ResponseWriter, r *http.Request) {
	tenantID, ok := s.requireOpsTenant(w, r)
	if !ok {
		return
	}
	existing, err := s.svc.GetCourier(r.Context(), r.PathValue("id"))
	if err != nil {
		writeErr(w, err)
		return
	}
	if existing.TenantID != tenantID {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "tenant mismatch"})
		return
	}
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
