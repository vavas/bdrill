package order

import (
	"context"
	"fmt"
	"sync"
	"time"
)

// MemoryStore is an in-memory Repository for unit tests.
type MemoryStore struct {
	mu     sync.Mutex
	orders map[string]*Order
	outbox []OutboxRow
	nextID int64
}

func NewMemoryStore() *MemoryStore {
	return &MemoryStore{orders: make(map[string]*Order)}
}

func (m *MemoryStore) CreateWithOutbox(_ context.Context, o *Order, env EventEnvelope) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, exists := m.orders[o.OrderID]; exists {
		return fmt.Errorf("duplicate order_id")
	}
	cp := *o
	items := make([]OrderItem, len(o.Items))
	copy(items, o.Items)
	cp.Items = items
	m.orders[o.OrderID] = &cp
	m.nextID++
	m.outbox = append(m.outbox, OutboxRow{
		ID:           m.nextID,
		EventID:      env.EventID,
		EventType:    env.EventType,
		Topic:        "orders.events",
		PartitionKey: o.RestaurantID,
		CreatedAt:    time.Now().UTC(),
	})
	return nil
}

func (m *MemoryStore) Get(_ context.Context, orderID string) (*Order, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	o, ok := m.orders[orderID]
	if !ok {
		return nil, ErrNotFound
	}
	cp := *o
	return &cp, nil
}

func (m *MemoryStore) List(_ context.Context, userID, restaurantID, status string) ([]Order, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Order
	for _, o := range m.orders {
		if userID != "" && o.UserID != userID {
			continue
		}
		if restaurantID != "" && o.RestaurantID != restaurantID {
			continue
		}
		if status != "" && o.Status != status {
			continue
		}
		out = append(out, *o)
	}
	return out, nil
}

func (m *MemoryStore) Transition(_ context.Context, orderID, toStatus string, env EventEnvelope) (*Order, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	o, ok := m.orders[orderID]
	if !ok {
		return nil, ErrNotFound
	}
	if !CanTransition(o.Status, toStatus) {
		return nil, fmt.Errorf("%w: %s → %s", ErrConflict, o.Status, toStatus)
	}
	o.Status = toStatus
	o.UpdatedAt = time.Now().UTC()
	m.nextID++
	m.outbox = append(m.outbox, OutboxRow{
		ID:           m.nextID,
		EventID:      env.EventID,
		EventType:    env.EventType,
		Topic:        "orders.events",
		PartitionKey: o.RestaurantID,
		CreatedAt:    time.Now().UTC(),
	})
	cp := *o
	return &cp, nil
}

func (m *MemoryStore) CancelFromDeliveryFailure(_ context.Context, orderID string, env EventEnvelope) (*Order, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	o, ok := m.orders[orderID]
	if !ok {
		return nil, ErrNotFound
	}
	if o.Status == StatusCancelled || o.Status == StatusDelivered {
		cp := *o
		return &cp, nil
	}
	if !CanFailFromDelivery(o.Status) && !CanTransition(o.Status, StatusCancelled) {
		return nil, fmt.Errorf("%w: %s → %s", ErrConflict, o.Status, StatusCancelled)
	}
	o.Status = StatusCancelled
	o.UpdatedAt = time.Now().UTC()
	m.nextID++
	m.outbox = append(m.outbox, OutboxRow{
		ID:           m.nextID,
		EventID:      env.EventID,
		EventType:    env.EventType,
		Topic:        "orders.events",
		PartitionKey: o.RestaurantID,
		CreatedAt:    time.Now().UTC(),
	})
	cp := *o
	return &cp, nil
}

func (m *MemoryStore) OutboxLen() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.outbox)
}
