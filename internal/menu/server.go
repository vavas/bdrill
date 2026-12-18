package menu

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
)

// Server is the HTTP surface for menu-service.
type Server struct {
	svc *Service
}

func NewServer(svc *Service) *Server {
	return &Server{svc: svc}
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.healthz)
	mux.HandleFunc("POST /menus", s.createMenu)
	mux.HandleFunc("GET /menus/{menu_id}", s.getMenu)
	mux.HandleFunc("GET /menus", s.listMenus)
	mux.HandleFunc("POST /menus/{menu_id}/items", s.addItem)
	mux.HandleFunc("PATCH /menus/{menu_id}/items/{item_id}", s.patchItem)
	mux.HandleFunc("DELETE /menus/{menu_id}/items/{item_id}", s.deleteItem)
	mux.HandleFunc("GET /menu_items/{item_id}", s.getItem)
	return mux
}

func (s *Server) healthz(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok", "service": "menu"})
}

func (s *Server) createMenu(w http.ResponseWriter, r *http.Request) {
	tenantID := headerOr(r, "X-Tenant-ID", "default")
	var req CreateMenuRequest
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

func (s *Server) getMenu(w http.ResponseWriter, r *http.Request) {
	out, err := s.svc.Get(r.Context(), r.PathValue("menu_id"))
	if err != nil {
		mapError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) listMenus(w http.ResponseWriter, r *http.Request) {
	restaurantID := r.URL.Query().Get("restaurant_id")
	list, err := s.svc.ListByRestaurant(r.Context(), restaurantID)
	if err != nil {
		mapError(w, err)
		return
	}
	if list == nil {
		list = []Menu{}
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) addItem(w http.ResponseWriter, r *http.Request) {
	var req AddItemRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	out, err := s.svc.AddItem(r.Context(), r.PathValue("menu_id"), req)
	if err != nil {
		mapError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, out)
}

func (s *Server) patchItem(w http.ResponseWriter, r *http.Request) {
	var req PatchItemRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	out, err := s.svc.PatchItem(r.Context(), r.PathValue("menu_id"), r.PathValue("item_id"), req)
	if err != nil {
		mapError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) deleteItem(w http.ResponseWriter, r *http.Request) {
	if err := s.svc.DeleteItem(r.Context(), r.PathValue("menu_id"), r.PathValue("item_id")); err != nil {
		mapError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) getItem(w http.ResponseWriter, r *http.Request) {
	out, err := s.svc.GetItem(r.Context(), r.PathValue("item_id"))
	if err != nil {
		mapError(w, err)
		return
	}
	// order-service expects menu_item_id + unit_price + available
	writeJSON(w, http.StatusOK, map[string]any{
		"menu_item_id":  out.ItemID,
		"item_id":       out.ItemID,
		"name":          out.Name,
		"unit_price":    out.UnitPrice,
		"available":     out.Available,
		"stop_listed":   out.StopListed,
		"restaurant_id": out.RestaurantID,
		"modifiers":     out.Modifiers,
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
		writeError(w, http.StatusNotFound, "not found")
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
