package delivery

import "time"

// Delivery FSM statuses (in-house courier fleet).
const (
	StatusAssigned       = "assigned"
	StatusPickedUp       = "picked_up"
	StatusOutForDelivery = "out_for_delivery"
	StatusDelivered      = "delivered"
	StatusFailed         = "failed"
)

// Courier statuses.
const (
	CourierAvailable = "available"
	CourierBusy      = "busy"
	CourierOffline   = "offline"
)

// GeoPoint is a lat/lng coordinate.
type GeoPoint struct {
	Lat float64 `json:"lat"`
	Lng float64 `json:"lng"`
}

// AddressPoint is an address with coordinates.
type AddressPoint struct {
	Address string  `json:"address,omitempty"`
	Lat     float64 `json:"lat"`
	Lng     float64 `json:"lng"`
}

// Delivery is the API / persistence model (JSON snake_case).
type Delivery struct {
	DeliveryID   string       `json:"delivery_id"`
	OrderID      string       `json:"order_id"`
	TenantID     string       `json:"tenant_id"`
	UserID       string       `json:"user_id,omitempty"`
	RestaurantID string       `json:"restaurant_id"`
	Region       string       `json:"region"`
	CourierID    string       `json:"courier_id,omitempty"`
	Status       string       `json:"status"`
	Pickup       AddressPoint `json:"pickup"`
	Dropoff      AddressPoint `json:"dropoff"`
	ETASeconds   int          `json:"eta_seconds"`
	ZoneRadiusM  float64      `json:"zone_radius_m,omitempty"`
	CreatedAt    time.Time    `json:"created_at"`
	UpdatedAt    time.Time    `json:"updated_at"`
}

// Courier is an in-house fleet member.
type Courier struct {
	CourierID    string    `json:"courier_id"`
	TenantID     string    `json:"tenant_id"`
	Name         string    `json:"name"`
	Phone        string    `json:"phone"`
	Status       string    `json:"status"`
	RestaurantID string    `json:"restaurant_id"` // home / zone restaurant
	Lat          float64   `json:"lat"`
	Lng          float64   `json:"lng"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

// CreateCourierRequest is POST /couriers body.
type CreateCourierRequest struct {
	TenantID     string  `json:"tenant_id,omitempty"`
	Name         string  `json:"name"`
	Phone        string  `json:"phone"`
	RestaurantID string  `json:"restaurant_id"`
	Status       string  `json:"status,omitempty"`
	Lat          float64 `json:"lat"`
	Lng          float64 `json:"lng"`
}

// PatchCourierStatusRequest is PATCH /couriers/{id}/status body.
type PatchCourierStatusRequest struct {
	Status string   `json:"status"`
	Lat    *float64 `json:"lat,omitempty"`
	Lng    *float64 `json:"lng,omitempty"`
}

// AssignRequest is POST /deliveries/{id}/assign body (courier_id optional = auto).
type AssignRequest struct {
	CourierID string `json:"courier_id,omitempty"`
}

// TransitionRequest is used by service tests / internal status updates.
type TransitionRequest struct {
	Status string `json:"status"`
}

// CreateDeliveryRequest creates a delivery row (ops / Kafka path).
type CreateDeliveryRequest struct {
	OrderID      string       `json:"order_id"`
	TenantID     string       `json:"tenant_id"`
	UserID       string       `json:"user_id,omitempty"`
	RestaurantID string       `json:"restaurant_id"`
	Region       string       `json:"region"`
	Pickup       AddressPoint `json:"pickup"`
	Dropoff      AddressPoint `json:"dropoff"`
	ZoneRadiusM  float64      `json:"zone_radius_m,omitempty"`
	AutoAssign   bool         `json:"auto_assign,omitempty"`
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
	DeliveryID   *string        `json:"delivery_id,omitempty"`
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

// DefaultZoneRadiusM is used when a delivery has no explicit zone radius.
const DefaultZoneRadiusM = 15000 // 15 km

// AverageCourierSpeedKMH used for ETA (courier→restaurant + restaurant→customer).
const AverageCourierSpeedKMH = 25.0
