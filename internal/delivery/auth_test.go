package delivery

import (
	"bytes"
	"context"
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

	// customer GVT cannot list courier PII
	tok, err := gvt.Issue(secret, 1, "user@example.com", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	req = httptest.NewRequest(http.MethodGet, "/couriers?restaurant_id="+testRST, nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("X-Tenant-ID", "brand-acme")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("list with customer gvt: %d %s", rec.Code, rec.Body.String())
	}

	// list with ops key
	req = httptest.NewRequest(http.MethodGet, "/couriers?restaurant_id="+testRST+"&status=all", nil)
	req.Header.Set("X-Ops-API-Key", opsKey)
	req.Header.Set("X-Tenant-ID", "brand-acme")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("list with ops: %d %s", rec.Code, rec.Body.String())
	}

	// list without restaurant_id
	req = httptest.NewRequest(http.MethodGet, "/couriers", nil)
	req.Header.Set("X-Ops-API-Key", opsKey)
	req.Header.Set("X-Tenant-ID", "brand-acme")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("list without restaurant_id: %d", rec.Code)
	}

	// other tenant cannot list this fleet
	req = httptest.NewRequest(http.MethodGet, "/couriers?restaurant_id="+testRST+"&status=all", nil)
	req.Header.Set("X-Ops-API-Key", opsKey)
	req.Header.Set("X-Tenant-ID", "other-brand")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("list other tenant: %d %s", rec.Code, rec.Body.String())
	}
	var other []Courier
	if err := json.Unmarshal(rec.Body.Bytes(), &other); err != nil {
		t.Fatal(err)
	}
	if len(other) != 0 {
		t.Fatalf("other tenant should see empty fleet, got %d", len(other))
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

func TestGetDeliveryOwnerOnly(t *testing.T) {
	secret := []byte("test-secret-at-least-32-bytes!!")
	opsKey := "ops-secret-key"
	store := NewMemoryStore()
	svc := NewService(store)
	ctx := context.Background()
	_, err := svc.CreateCourier(ctx, CreateCourierRequest{
		TenantID: "brand-acme", Name: "C", Phone: "+1", RestaurantID: testRST, Lat: 52.5201, Lng: 13.4051,
	})
	if err != nil {
		t.Fatal(err)
	}
	d, err := svc.CreateFromOrder(ctx, CreateDeliveryRequest{
		OrderID: "ord_owner", TenantID: "brand-acme", UserID: "1", RestaurantID: testRST, Region: "eu",
		Pickup: AddressPoint{Lat: 52.52, Lng: 13.405}, Dropoff: AddressPoint{Lat: 52.53, Lng: 13.41},
	})
	if err != nil {
		t.Fatal(err)
	}
	h := NewServer(svc, AuthConfig{JWTSecret: secret, OpsAPIKey: opsKey}).Handler()

	ownerTok, err := gvt.Issue(secret, 1, "owner@example.com", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodGet, "/deliveries/"+d.DeliveryID, nil)
	req.Header.Set("Authorization", "Bearer "+ownerTok)
	req.Header.Set("X-Tenant-ID", "brand-acme")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("owner get: %d %s", rec.Code, rec.Body.String())
	}

	otherTok, err := gvt.Issue(secret, 2, "other@example.com", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	req = httptest.NewRequest(http.MethodGet, "/deliveries/"+d.DeliveryID, nil)
	req.Header.Set("Authorization", "Bearer "+otherTok)
	req.Header.Set("X-Tenant-ID", "brand-acme")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("other user get: %d %s", rec.Code, rec.Body.String())
	}
}

func TestPatchCourierRejectsOtherTenant(t *testing.T) {
	secret := []byte("test-secret-at-least-32-bytes!!")
	opsKey := "ops-secret-key"
	store := NewMemoryStore()
	svc := NewService(store)
	c, err := svc.CreateCourier(context.Background(), CreateCourierRequest{
		TenantID: "brand-acme", Name: "C", Phone: "+1", RestaurantID: testRST, Lat: 52.52, Lng: 13.40,
	})
	if err != nil {
		t.Fatal(err)
	}
	h := NewServer(svc, AuthConfig{JWTSecret: secret, OpsAPIKey: opsKey}).Handler()
	body, _ := json.Marshal(PatchCourierStatusRequest{Status: CourierOffline})
	req := httptest.NewRequest(http.MethodPatch, "/couriers/"+c.CourierID+"/status", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Ops-API-Key", opsKey)
	req.Header.Set("X-Tenant-ID", "other-brand")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("cross-tenant patch: %d %s", rec.Code, rec.Body.String())
	}
}
