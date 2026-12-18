package restaurant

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

func TestHTTPTenantIsolationAndOpsAuth(t *testing.T) {
	secret := []byte("test-secret-at-least-32-bytes!!")
	opsKey := "ops-secret-key"
	store := NewMemoryStore()
	svc := NewService(store)
	srv := NewServer(svc, AuthConfig{JWTSecret: secret, OpsAPIKey: opsKey})
	h := srv.Handler()

	body, _ := json.Marshal(CreateRestaurantRequest{
		Name:   "Pizza",
		Region: "eu",
		Location: Location{
			City:    "Rome",
			Country: "Italy",
		},
	})

	// unauthorized create — no ops auth
	req := httptest.NewRequest(http.MethodPost, "/restaurants", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Tenant-ID", "brand-acme")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("create without ops: %d %s", rec.Code, rec.Body.String())
	}

	// authorized create via API key
	req = httptest.NewRequest(http.MethodPost, "/restaurants", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Tenant-ID", "brand-acme")
	req.Header.Set("X-Ops-API-Key", opsKey)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create with ops key: %d %s", rec.Code, rec.Body.String())
	}
	var created Restaurant
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}

	// get with wrong tenant
	req = httptest.NewRequest(http.MethodGet, "/restaurants/"+created.RestaurantID, nil)
	req.Header.Set("X-Tenant-ID", "other-brand")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("get other tenant: %d %s", rec.Code, rec.Body.String())
	}

	// get with correct tenant
	req = httptest.NewRequest(http.MethodGet, "/restaurants/"+created.RestaurantID, nil)
	req.Header.Set("X-Tenant-ID", "brand-acme")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("get same tenant: %d %s", rec.Code, rec.Body.String())
	}

	// list scoped to tenant
	_, _ = svc.Create(context.Background(), "other-brand", CreateRestaurantRequest{
		Name: "Other", Region: "eu",
		Location: Location{City: "Milan", Country: "Italy"},
	})
	req = httptest.NewRequest(http.MethodGet, "/restaurants?region=eu", nil)
	req.Header.Set("X-Tenant-ID", "brand-acme")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("list: %d", rec.Code)
	}
	var list []Restaurant
	_ = json.Unmarshal(rec.Body.Bytes(), &list)
	if len(list) != 1 || list[0].TenantID != "brand-acme" {
		t.Fatalf("list=%+v", list)
	}

	// patch without ops
	patchBody, _ := json.Marshal(map[string]string{"status": "inactive"})
	req = httptest.NewRequest(http.MethodPatch, "/restaurants/"+created.RestaurantID, bytes.NewReader(patchBody))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Tenant-ID", "brand-acme")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("patch without ops: %d", rec.Code)
	}

	// patch with ops GVT role
	tok, err := gvt.IssueWithRole(secret, 1, "ops@example.com", gvt.RoleOps, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	req = httptest.NewRequest(http.MethodPatch, "/restaurants/"+created.RestaurantID, bytes.NewReader(patchBody))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Tenant-ID", "brand-acme")
	req.Header.Set("Authorization", "Bearer "+tok)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("patch with ops gvt: %d %s", rec.Code, rec.Body.String())
	}

	// patch with ops but wrong tenant
	req = httptest.NewRequest(http.MethodPatch, "/restaurants/"+created.RestaurantID, bytes.NewReader(patchBody))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Tenant-ID", "other-brand")
	req.Header.Set("X-Ops-API-Key", opsKey)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("patch wrong tenant: %d %s", rec.Code, rec.Body.String())
	}
}
