package restaurant

import "time"

const (
	StatusActive   = "active"
	StatusInactive = "inactive"
)

// Restaurant is stable restaurant data only (no menu / prices).
type Restaurant struct {
	RestaurantID string         `json:"restaurant_id"`
	TenantID     string         `json:"tenant_id"`
	Name         string         `json:"name"`
	Region       string         `json:"region"`
	Status       string         `json:"status"`
	Cuisines     []string       `json:"cuisines"`
	Timezone     string         `json:"timezone"`
	CountryCode  string         `json:"country_code"`
	Location     Location       `json:"location"`
	Hours        []OpeningHours `json:"hours"`
	CreatedAt    time.Time      `json:"created_at"`
	UpdatedAt    time.Time      `json:"updated_at"`
}

// Location holds address and coordinates.
type Location struct {
	Address string  `json:"address"`
	City    string  `json:"city"`
	Country string  `json:"country"`
	Lat     float64 `json:"lat"`
	Lng     float64 `json:"lng"`
}

// OpeningHours is one weekday window (local times HH:MM).
type OpeningHours struct {
	Weekday   int    `json:"weekday"` // 0=Sunday … 6=Saturday
	OpenLocal string `json:"open_local"`
	CloseLocal string `json:"close_local"`
}

// CreateRestaurantRequest is POST /restaurants body.
type CreateRestaurantRequest struct {
	Name        string         `json:"name"`
	Region      string         `json:"region"`
	Status      string         `json:"status,omitempty"`
	Cuisines    []string       `json:"cuisines"`
	Timezone    string         `json:"timezone"`
	CountryCode string         `json:"country_code"`
	Location    Location       `json:"location"`
	Hours       []OpeningHours `json:"hours,omitempty"`
}

// PatchRestaurantRequest is PATCH /restaurants/{id} body (partial).
type PatchRestaurantRequest struct {
	Name     *string         `json:"name,omitempty"`
	Status   *string         `json:"status,omitempty"`
	Cuisines []string        `json:"cuisines,omitempty"`
	Location *Location       `json:"location,omitempty"`
	Hours    []OpeningHours  `json:"hours,omitempty"`
	Timezone *string         `json:"timezone,omitempty"`
}

// EventEnvelope is Kafka JSON (snake_case).
type EventEnvelope struct {
	EventID      string         `json:"event_id"`
	EventType    string         `json:"event_type"`
	OccurredAt   time.Time      `json:"occurred_at"`
	TenantID     string         `json:"tenant_id"`
	Region       string         `json:"region"`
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
