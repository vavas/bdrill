package order

import (
	"context"
	"encoding/json"
	"fmt"
	"time"
)

// Service contains order business logic.
type Service struct {
	store   Repository
	idem    IdempotencyStore
	menu    MenuClient
	pricing PricingClient
}

func NewService(store Repository, idem IdempotencyStore, menu MenuClient, pricing PricingClient) *Service {
	return &Service{store: store, idem: idem, menu: menu, pricing: pricing}
}

// CreateOrderResult is returned to the HTTP layer.
type CreateOrderResult struct {
	Order      *Order
	StatusCode int
	Cached     bool
	Body       []byte // when Cached, original response body
}

func (s *Service) Create(ctx context.Context, idemKey, tenantID, userID string, req CreateOrderRequest) (*CreateOrderResult, error) {
	if err := ValidateULID(idemKey); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidRequest, err)
	}
	if body, code, ok, err := s.idem.Get(ctx, idemKey); err != nil {
		return nil, err
	} else if ok {
		return &CreateOrderResult{StatusCode: code, Cached: true, Body: body}, nil
	}

	if req.RestaurantID == "" || req.Region == "" {
		return nil, fmt.Errorf("%w: restaurant_id and region are required", ErrInvalidRequest)
	}
	if len(req.Items) == 0 {
		return nil, fmt.Errorf("%w: items required", ErrInvalidRequest)
	}
	if req.Fulfillment != "delivery" && req.Fulfillment != "pickup" {
		return nil, fmt.Errorf("%w: fulfillment must be delivery or pickup", ErrInvalidRequest)
	}
	if req.Fulfillment == "delivery" {
		if req.Pickup == nil || (req.Pickup.Lat == 0 && req.Pickup.Lng == 0) {
			return nil, fmt.Errorf("%w: pickup coordinates required for delivery", ErrInvalidRequest)
		}
		if req.Dropoff == nil || (req.Dropoff.Lat == 0 && req.Dropoff.Lng == 0) {
			return nil, fmt.Errorf("%w: dropoff coordinates required for delivery", ErrInvalidRequest)
		}
	}
	currency := req.Currency
	if currency == "" {
		currency = "EUR"
	}

	items, err := s.menu.ValidateItems(ctx, req.RestaurantID, req.Items)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidRequest, err)
	}
	quote, err := s.pricing.Quote(ctx, req.RestaurantID, req.Region, currency, req.Fulfillment, items)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidRequest, err)
	}

	orderID, err := NewOrderID(req.Region, req.RestaurantID)
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	o := &Order{
		OrderID:      orderID,
		TenantID:     tenantID,
		UserID:       userID,
		RestaurantID: req.RestaurantID,
		Region:       req.Region,
		Status:       StatusPlaced,
		Fulfillment:  req.Fulfillment,
		Currency:     quote.Currency,
		Subtotal:     quote.Subtotal,
		Tax:          quote.Tax,
		DeliveryFee:  quote.DeliveryFee,
		Total:        quote.Total,
		Items:        items,
		Dropoff:      req.Dropoff,
		Pickup:       req.Pickup,
		CreatedAt:    now,
		UpdatedAt:    now,
	}

	itemIDs := make([]string, 0, len(items))
	for _, it := range items {
		itemIDs = append(itemIDs, it.MenuItemID)
	}
	env := EventEnvelope{
		EventID:      idemKey, // same ULID as Idempotency-Key / Kafka event_id
		EventType:    "OrderCreated",
		OccurredAt:   now,
		TenantID:     tenantID,
		Region:       req.Region,
		RestaurantID: req.RestaurantID,
		OrderID:      orderID,
		Payload: map[string]any{
			"user_id":     userID,
			"status":      StatusPlaced,
			"item_ids":    itemIDs,
			"total":       quote.Total,
			"currency":    quote.Currency,
			"fulfillment": req.Fulfillment,
			"dropoff":     req.Dropoff,
			"pickup":      req.Pickup,
		},
	}

	if err := s.store.CreateWithOutbox(ctx, o, env); err != nil {
		return nil, err
	}

	body, err := json.Marshal(o)
	if err != nil {
		return nil, err
	}
	if err := s.idem.Put(ctx, idemKey, 201, body); err != nil {
		return nil, err
	}
	return &CreateOrderResult{Order: o, StatusCode: 201, Body: body}, nil
}

func (s *Service) Get(ctx context.Context, orderID string) (*Order, error) {
	return s.store.Get(ctx, orderID)
}

func (s *Service) List(ctx context.Context, userID, restaurantID, status string) ([]Order, error) {
	return s.store.List(ctx, userID, restaurantID, status)
}

func (s *Service) Transition(ctx context.Context, orderID, toStatus, tenantHint string) (*Order, error) {
	if err := ValidateStatus(toStatus); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidRequest, err)
	}
	cur, err := s.store.Get(ctx, orderID)
	if err != nil {
		return nil, err
	}
	if !CanTransition(cur.Status, toStatus) {
		return nil, fmt.Errorf("%w: %s → %s", ErrConflict, cur.Status, toStatus)
	}
	eventID, err := NewEventULID()
	if err != nil {
		return nil, err
	}
	tenant := cur.TenantID
	if tenant == "" {
		tenant = tenantHint
	}
	env := EventEnvelope{
		EventID:      eventID,
		EventType:    TransitionEventType(toStatus),
		OccurredAt:   time.Now().UTC(),
		TenantID:     tenant,
		Region:       cur.Region,
		RestaurantID: cur.RestaurantID,
		OrderID:      orderID,
		Payload: map[string]any{
			"user_id":  cur.UserID,
			"status":   toStatus,
			"from":     cur.Status,
			"total":    cur.Total,
			"currency": cur.Currency,
		},
	}
	return s.store.Transition(ctx, orderID, toStatus, env)
}
