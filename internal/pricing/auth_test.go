package pricing

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/vavas/bdrill/internal/gvt"
)

func TestPriceMutationsRequireOpsAuth(t *testing.T) {
	secret := []byte("test-secret-at-least-32-bytes!!")
	opsKey := "ops-secret-key"
	svc := NewService(NewMemoryStore())
	h := NewServer(svc, AuthConfig{JWTSecret: secret, OpsAPIKey: opsKey}).Handler()

	body, _ := json.Marshal(SetPriceRequest{
		RestaurantID: testRST, ItemID: testItem, BaseAmount: "10.00", Currency: "EUR",
	})

	req := httptest.NewRequest(http.MethodPost, "/prices", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Tenant-ID", "brand-acme")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauth set price: %d %s", rec.Code, rec.Body.String())
	}

	tok, err := gvt.Issue(secret, 1, "user@example.com", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	req = httptest.NewRequest(http.MethodPost, "/prices", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Tenant-ID", "brand-acme")
	req.Header.Set("Authorization", "Bearer "+tok)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("customer gvt set price: %d %s", rec.Code, rec.Body.String())
	}

	req = httptest.NewRequest(http.MethodPost, "/prices", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Tenant-ID", "brand-acme")
	req.Header.Set("X-Ops-API-Key", opsKey)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("ops set price: %d %s", rec.Code, rec.Body.String())
	}

	qbody, _ := json.Marshal(QuoteRequest{
		RestaurantID: testRST, Region: RegionEU, Currency: "EUR", Fulfillment: "pickup",
		Items: []QuoteItem{{MenuItemID: testItem, Quantity: 1}},
	})
	req = httptest.NewRequest(http.MethodPost, "/quotes", bytes.NewReader(qbody))
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("quote: %d %s", rec.Code, rec.Body.String())
	}
}
