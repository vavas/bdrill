package order

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

// MenuClient validates menu items exist for a restaurant.
type MenuClient interface {
	ValidateItems(ctx context.Context, restaurantID string, items []OrderItem) ([]OrderItem, error)
}

// PricingClient returns a quote for the order basket.
type PricingClient interface {
	Quote(ctx context.Context, restaurantID, region, currency, fulfillment string, items []OrderItem) (Quote, error)
}

// Quote is the pricing response (snake_case).
type Quote struct {
	Subtotal    string `json:"subtotal"`
	Tax         string `json:"tax"`
	DeliveryFee string `json:"delivery_fee"`
	Total       string `json:"total"`
	Currency    string `json:"currency"`
}

// HTTPMenuClient calls menu-service GET /menu_items/{id}.
type HTTPMenuClient struct {
	base   string
	client *http.Client
}

func NewHTTPMenuClient(baseURL string) *HTTPMenuClient {
	return &HTTPMenuClient{
		base:   trimSlash(baseURL),
		client: &http.Client{Timeout: 5 * time.Second},
	}
}

func (c *HTTPMenuClient) ValidateItems(ctx context.Context, restaurantID string, items []OrderItem) ([]OrderItem, error) {
	out := make([]OrderItem, 0, len(items))
	for _, it := range items {
		if it.Quantity <= 0 {
			return nil, fmt.Errorf("invalid quantity for menu_item_id %s", it.MenuItemID)
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+"/menu_items/"+it.MenuItemID, nil)
		if err != nil {
			return nil, err
		}
		q := req.URL.Query()
		q.Set("restaurant_id", restaurantID)
		req.URL.RawQuery = q.Encode()

		res, err := c.client.Do(req)
		if err != nil {
			return nil, fmt.Errorf("menu-service: %w", err)
		}
		body, _ := io.ReadAll(res.Body)
		_ = res.Body.Close()
		if res.StatusCode == http.StatusNotFound {
			return nil, fmt.Errorf("menu item not found: %s", it.MenuItemID)
		}
		if res.StatusCode >= 300 {
			return nil, fmt.Errorf("menu-service status %d: %s", res.StatusCode, string(body))
		}
		var parsed struct {
			MenuItemID string `json:"menu_item_id"`
			Name       string `json:"name"`
			UnitPrice  string `json:"unit_price"`
			Available  *bool  `json:"available"`
		}
		if err := json.Unmarshal(body, &parsed); err != nil {
			return nil, fmt.Errorf("menu decode: %w", err)
		}
		if parsed.Available != nil && !*parsed.Available {
			return nil, fmt.Errorf("menu item unavailable: %s", it.MenuItemID)
		}
		it.Name = parsed.Name
		it.UnitPrice = parsed.UnitPrice
		out = append(out, it)
	}
	return out, nil
}

// HTTPPricingClient calls pricing-service POST /quotes.
type HTTPPricingClient struct {
	base   string
	client *http.Client
}

func NewHTTPPricingClient(baseURL string) *HTTPPricingClient {
	return &HTTPPricingClient{
		base:   trimSlash(baseURL),
		client: &http.Client{Timeout: 5 * time.Second},
	}
}

func (c *HTTPPricingClient) Quote(ctx context.Context, restaurantID, region, currency, fulfillment string, items []OrderItem) (Quote, error) {
	payload := map[string]any{
		"restaurant_id": restaurantID,
		"region":        region,
		"currency":      currency,
		"fulfillment":   fulfillment,
		"items":         items,
	}
	raw, _ := json.Marshal(payload)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+"/quotes", bytes.NewReader(raw))
	if err != nil {
		return Quote{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := c.client.Do(req)
	if err != nil {
		return Quote{}, fmt.Errorf("pricing-service: %w", err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	if res.StatusCode >= 300 {
		return Quote{}, fmt.Errorf("pricing-service status %d: %s", res.StatusCode, string(body))
	}
	var q Quote
	if err := json.Unmarshal(body, &q); err != nil {
		return Quote{}, fmt.Errorf("pricing decode: %w", err)
	}
	if q.Total == "" {
		return Quote{}, fmt.Errorf("pricing-service returned empty total")
	}
	if q.Currency == "" {
		q.Currency = currency
	}
	return q, nil
}

// StubMenuClient accepts all items (dev / tests without menu-service).
type StubMenuClient struct{}

func (StubMenuClient) ValidateItems(_ context.Context, _ string, items []OrderItem) ([]OrderItem, error) {
	out := make([]OrderItem, len(items))
	copy(out, items)
	for i := range out {
		if out[i].Quantity <= 0 {
			return nil, fmt.Errorf("invalid quantity")
		}
		if out[i].UnitPrice == "" {
			out[i].UnitPrice = "10.00"
		}
		if out[i].Name == "" {
			out[i].Name = out[i].MenuItemID
		}
	}
	return out, nil
}

// StubPricingClient returns a simple sum quote.
type StubPricingClient struct{}

func (StubPricingClient) Quote(_ context.Context, _, _, currency, fulfillment string, items []OrderItem) (Quote, error) {
	if currency == "" {
		currency = "EUR"
	}
	var cents int
	for _, it := range items {
		cents += it.Quantity * 1000 // 10.00 each
	}
	fee := 0
	if fulfillment == "delivery" {
		fee = 299
	}
	tax := cents / 10
	total := cents + tax + fee
	return Quote{
		Subtotal:    fmt.Sprintf("%.2f", float64(cents)/100),
		Tax:         fmt.Sprintf("%.2f", float64(tax)/100),
		DeliveryFee: fmt.Sprintf("%.2f", float64(fee)/100),
		Total:       fmt.Sprintf("%.2f", float64(total)/100),
		Currency:    currency,
	}, nil
}

func trimSlash(s string) string {
	for len(s) > 0 && s[len(s)-1] == '/' {
		s = s[:len(s)-1]
	}
	return s
}
