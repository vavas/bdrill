package menu

import "time"

// Menu is the top-level catalog for a restaurant (prices live here, not restaurant-service).
type Menu struct {
	MenuID       string         `json:"menu_id"`
	RestaurantID string         `json:"restaurant_id"`
	TenantID     string         `json:"tenant_id"`
	Name         string         `json:"name"`
	Currency     string         `json:"currency"`
	Categories   []Category     `json:"categories"`
	CreatedAt    time.Time      `json:"created_at"`
	UpdatedAt    time.Time      `json:"updated_at"`
}

// Category groups items.
type Category struct {
	CategoryID string     `json:"category_id"`
	MenuID     string     `json:"menu_id"`
	Name       string     `json:"name"`
	SortOrder  int        `json:"sort_order"`
	Items      []MenuItem `json:"items"`
}

// MenuItem is a sellable dish with price and availability.
type MenuItem struct {
	ItemID       string     `json:"item_id"`
	MenuID       string     `json:"menu_id"`
	CategoryID   string     `json:"category_id"`
	RestaurantID string     `json:"restaurant_id"`
	Name         string     `json:"name"`
	Description  string     `json:"description,omitempty"`
	UnitPrice    string     `json:"unit_price"`
	Available    bool       `json:"available"`
	StopListed   bool       `json:"stop_listed"`
	SortOrder    int        `json:"sort_order"`
	Modifiers    []Modifier `json:"modifiers"`
}

// Modifier is an optional add-on / choice for an item.
type Modifier struct {
	ModifierID string `json:"modifier_id"`
	ItemID     string `json:"item_id"`
	Name       string `json:"name"`
	PriceDelta string `json:"price_delta"`
	Available  bool   `json:"available"`
}

// CreateMenuRequest is POST /menus.
type CreateMenuRequest struct {
	RestaurantID string            `json:"restaurant_id"`
	Name         string            `json:"name"`
	Currency     string            `json:"currency"`
	Categories   []CategoryInput   `json:"categories,omitempty"`
}

// CategoryInput is used on create.
type CategoryInput struct {
	Name      string `json:"name"`
	SortOrder int    `json:"sort_order"`
}

// AddItemRequest is POST /menus/{id}/items.
type AddItemRequest struct {
	CategoryID  string          `json:"category_id"`
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	UnitPrice   string          `json:"unit_price"`
	Available   *bool           `json:"available,omitempty"`
	StopListed  *bool           `json:"stop_listed,omitempty"`
	SortOrder   int             `json:"sort_order"`
	Modifiers   []ModifierInput `json:"modifiers,omitempty"`
}

// ModifierInput is used when adding an item.
type ModifierInput struct {
	Name       string `json:"name"`
	PriceDelta string `json:"price_delta"`
	Available  *bool  `json:"available,omitempty"`
}

// PatchItemRequest is PATCH /menus/{id}/items/{item_id}.
type PatchItemRequest struct {
	Name       *string `json:"name,omitempty"`
	UnitPrice  *string `json:"unit_price,omitempty"`
	Available  *bool   `json:"available,omitempty"`
	StopListed *bool   `json:"stop_listed,omitempty"`
	Description *string `json:"description,omitempty"`
}

// EventEnvelope is Kafka JSON (snake_case).
type EventEnvelope struct {
	EventID      string         `json:"event_id"`
	EventType    string         `json:"event_type"`
	OccurredAt   time.Time      `json:"occurred_at"`
	TenantID     string         `json:"tenant_id"`
	RestaurantID string         `json:"restaurant_id"`
	MenuID       string         `json:"menu_id"`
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
