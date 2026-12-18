package order

import "time"

// Order is the API / persistence model (JSON snake_case).
type Order struct {
	OrderID      string      `json:"order_id"`
	TenantID     string      `json:"tenant_id"`
	UserID       string      `json:"user_id"`
	RestaurantID string      `json:"restaurant_id"`
	Region       string      `json:"region"`
	Status       string      `json:"status"`
	Fulfillment  string      `json:"fulfillment"`
	Currency     string      `json:"currency"`
	Subtotal     string      `json:"subtotal"`
	Tax          string      `json:"tax"`
	DeliveryFee  string      `json:"delivery_fee"`
	Total        string      `json:"total"`
	Items        []OrderItem `json:"items"`
	Dropoff      *Dropoff    `json:"dropoff,omitempty"`
	Pickup       *Dropoff    `json:"pickup,omitempty"`
	CreatedAt    time.Time   `json:"created_at"`
	UpdatedAt    time.Time   `json:"updated_at"`
}

// OrderItem is a line on an order.
type OrderItem struct {
	MenuItemID string   `json:"menu_item_id"`
	Quantity   int      `json:"quantity"`
	Modifiers  []string `json:"modifiers,omitempty"`
	UnitPrice  string   `json:"unit_price,omitempty"`
	Name       string   `json:"name,omitempty"`
}

// Dropoff is delivery destination (optional for pickup).
type Dropoff struct {
	Address string  `json:"address,omitempty"`
	Lat     float64 `json:"lat,omitempty"`
	Lng     float64 `json:"lng,omitempty"`
}

// CreateOrderRequest is the body for POST /orders.
type CreateOrderRequest struct {
	RestaurantID string      `json:"restaurant_id"`
	Region       string      `json:"region"`
	Items        []OrderItem `json:"items"`
	Fulfillment  string      `json:"fulfillment"` // delivery | pickup
	Dropoff      *Dropoff    `json:"dropoff,omitempty"`
	Pickup       *Dropoff    `json:"pickup,omitempty"` // restaurant / pickup coords for delivery
	Currency     string      `json:"currency,omitempty"`
}

// EventEnvelope is the Kafka JSON envelope (snake_case).
type EventEnvelope struct {
	EventID      string         `json:"event_id"`
	EventType    string         `json:"event_type"`
	OccurredAt   time.Time      `json:"occurred_at"`
	TenantID     string         `json:"tenant_id"`
	Region       string         `json:"region"`
	RestaurantID string         `json:"restaurant_id"`
	OrderID      string         `json:"order_id"`
	DeliveryID   *string        `json:"delivery_id"`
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
