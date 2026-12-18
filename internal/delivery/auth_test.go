package delivery

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/vavas/bdrill/internal/gvt"
)

func TestHTTPAuthOnDeliveryAndCourierRoutes(t *testing.T) {
	secret := []byte("test-secret-at-least-32-bytes!!")
	opsKey := "ops-secret-key"
	store := NewMemoryStore()
	svc := NewService(store)
	srv := NewServer(svc, AuthConfig{JWTSecret: secret, OpsAPIKey: opsKey})
	h := srv.Handler()

	courierBody, _ := json.Marshal(CreateCourierRequest{
		Name: "C", Phone: "+1", RestaurantID: testRST, Lat: 52.52, Lng: 13.40,
	})

	// create courier without auth
	req := httptest.NewRequest(http.MethodPost, "/couriers", bytes.NewReader(courierBody))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Tenant-ID", "brand-acme")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("create courier unauth: %d %s", rec.Code, rec.Body.String())
	}

	// create with ops key
	req = httptest.NewRequest(http.MethodPost, "/couriers", bytes.NewReader(courierBody))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Tenant-ID", "brand-acme")
	req.Header.Set("X-Ops-API-Key", opsKey)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create courier ops: %d %s", rec.Code, rec.Body.String())
	}

	// list without auth
	req = httptest.NewRequest(http.MethodGet, "/couriers?restaurant_id="+testRST, nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("list unauth: %d", rec.Code)
	}

	// list with GVT (non-ops) + tenant
	tok, err := gvt.Issue(secret, 1, "user@example.com", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	req = httptest.NewRequest(http.MethodGet, "/couriers?restaurant_id="+testRST, nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("X-Tenant-ID", "brand-acme")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("list with gvt: %d %s", rec.Code, rec.Body.String())
	}

	// list without restaurant_id
	req = httptest.NewRequest(http.MethodGet, "/couriers", nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("X-Tenant-ID", "brand-acme")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("list without restaurant_id: %d", rec.Code)
	}

	// ops GVT for mutations
	opsTok, err := gvt.IssueWithRole(secret, 2, "ops@example.com", gvt.RoleOps, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	req = httptest.NewRequest(http.MethodPost, "/couriers", bytes.NewReader(courierBody))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Tenant-ID", "brand-acme")
	req.Header.Set("Authorization", "Bearer "+opsTok)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create with ops gvt: %d %s", rec.Code, rec.Body.String())
	}
}
