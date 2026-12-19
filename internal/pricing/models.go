package pricing

import "time"

// Supported regions (TBD #3 / restaurant SaaS regions).
const (
	RegionEU    = "eu"
	RegionLatAm = "latam"
	RegionAsia  = "asia"
)

// Default regional multipliers and currencies.
var (
	DefaultMultipliers = map[string]float64{
		RegionEU:    1.00,
		RegionLatAm: 0.85,
		RegionAsia:  0.90,
	}
	DefaultCurrencies = map[string]string{
		RegionEU:    "EUR",
		RegionLatAm: "USD",
		RegionAsia:  "USD",
	}
)

// Price is the base price for a menu item at a restaurant.
type Price struct {
	PriceID      string    `json:"price_id"`
	RestaurantID string    `json:"restaurant_id"`
	ItemID       string    `json:"item_id"`
	BaseAmount   string    `json:"base_amount"`
	Currency     string    `json:"currency"`
	Active       bool      `json:"active"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

// RegionalOverride multiplies base prices for a restaurant in a region.
type RegionalOverride struct {
	OverrideID   string    `json:"override_id"`
	RestaurantID string    `json:"restaurant_id"`
	Region       string    `json:"region"`
	Multiplier   string    `json:"multiplier"`
	Currency     string    `json:"currency"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

// Promotion is a time-bounded promotional price or percent discount.
type Promotion struct {
	PromoID         string    `json:"promo_id"`
	RestaurantID    string    `json:"restaurant_id"`
	ItemID          string    `json:"item_id"`
	Region          string    `json:"region,omitempty"` // empty = all regions
	PromoAmount     string    `json:"promo_amount,omitempty"`
	DiscountPercent string    `json:"discount_percent,omitempty"`
	StartsAt        time.Time `json:"starts_at"`
	EndsAt          time.Time `json:"ends_at"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
}

// SetPriceRequest is POST /prices body.
type SetPriceRequest struct {
	RestaurantID string `json:"restaurant_id"`
	ItemID       string `json:"item_id"`
	BaseAmount   string `json:"base_amount"`
	Currency     string `json:"currency,omitempty"`
	Active       *bool  `json:"active,omitempty"`
}

// CreatePromoRequest is POST /prices/promotions body.
type CreatePromoRequest struct {
	RestaurantID    string `json:"restaurant_id"`
	ItemID          string `json:"item_id"`
	Region          string `json:"region,omitempty"`
	PromoAmount     string `json:"promo_amount,omitempty"`
	DiscountPercent string `json:"discount_percent,omitempty"`
	StartsAt        string `json:"starts_at"` // RFC3339
	EndsAt          string `json:"ends_at"`
}

// SetOverrideRequest upserts a regional multiplier (ops helper used by tests/API).
type SetOverrideRequest struct {
	RestaurantID string `json:"restaurant_id"`
	Region       string `json:"region"`
	Multiplier   string `json:"multiplier"`
	Currency     string `json:"currency,omitempty"`
}

// QuoteItem is one basket line for POST /quotes.
type QuoteItem struct {
	MenuItemID string `json:"menu_item_id"`
	Quantity   int    `json:"quantity"`
}

// QuoteRequest is POST /quotes body (order-service contract).
type QuoteRequest struct {
	RestaurantID string      `json:"restaurant_id"`
	Region       string      `json:"region"`
	Currency     string      `json:"currency,omitempty"`
	Fulfillment  string      `json:"fulfillment,omitempty"`
	Items        []QuoteItem `json:"items"`
}

// Quote is the pricing response used by order-service.
type Quote struct {
	Subtotal    string `json:"subtotal"`
	Tax         string `json:"tax"`
	DeliveryFee string `json:"delivery_fee"`
	Total       string `json:"total"`
	Currency    string `json:"currency"`
}

// CalculatedPrice is GET /prices/calculate response.
type CalculatedPrice struct {
	RestaurantID   string `json:"restaurant_id"`
	ItemID         string `json:"item_id"`
	Region         string `json:"region"`
	BaseAmount     string `json:"base_amount"`
	Multiplier     string `json:"multiplier"`
	RegionalAmount string `json:"regional_amount"`
	PromoID        string `json:"promo_id,omitempty"`
	PromoApplied   bool   `json:"promo_applied"`
	FinalAmount    string `json:"final_amount"`
	Currency       string `json:"currency"`
	PriceID        string `json:"price_id"`
}

// EventEnvelope is Kafka JSON (snake_case).
type EventEnvelope struct {
	EventID      string         `json:"event_id"`
	EventType    string         `json:"event_type"`
	OccurredAt   time.Time      `json:"occurred_at"`
	TenantID     string         `json:"tenant_id,omitempty"`
	Region       string         `json:"region,omitempty"`
	RestaurantID string         `json:"restaurant_id"`
	Payload      map[string]any `json:"payload"`
}

// OutboxRow is a transactional outbox record.
type OutboxRow struct {
	ID           int64
	EventID      string
	EventType    string
	Topic        string
	PartitionKey string
	PayloadJSON  []byte
	CreatedAt    time.Time
	PublishedAt  *time.Time
}
