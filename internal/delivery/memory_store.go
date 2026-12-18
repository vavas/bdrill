package delivery

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"time"
)

// MemoryStore is an in-memory Repository for unit tests.
type MemoryStore struct {
	mu         sync.Mutex
	deliveries map[string]*Delivery
	byOrder    map[string]string
	couriers   map[string]*Courier
	outbox     []OutboxRow
	nextID     int64
}

func NewMemoryStore() *MemoryStore {
	return &MemoryStore{
		deliveries: make(map[string]*Delivery),
		byOrder:    make(map[string]string),
		couriers:   make(map[string]*Courier),
	}
}

func (m *MemoryStore) CreateDeliveryWithOutbox(_ context.Context, d *Delivery, env EventEnvelope) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.deliveries[d.DeliveryID]; ok {
		return fmt.Errorf("duplicate delivery_id")
	}
	if _, ok := m.byOrder[d.OrderID]; ok {
		return fmt.Errorf("duplicate order_id delivery")
	}
	m.deliveries[d.DeliveryID] = cloneDelivery(d)
	m.byOrder[d.OrderID] = d.DeliveryID
	m.appendOutboxLocked(env, d.RestaurantID)
	return nil
}

func (m *MemoryStore) UpdateDeliveryWithOutbox(_ context.Context, d *Delivery, env EventEnvelope) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.deliveries[d.DeliveryID]; !ok {
		return ErrNotFound
	}
	m.deliveries[d.DeliveryID] = cloneDelivery(d)
	m.appendOutboxLocked(env, d.RestaurantID)
	return nil
}

func (m *MemoryStore) GetDelivery(_ context.Context, deliveryID string) (*Delivery, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	d, ok := m.deliveries[deliveryID]
	if !ok {
		return nil, ErrNotFound
	}
	return cloneDelivery(d), nil
}

func (m *MemoryStore) GetDeliveryByOrder(_ context.Context, orderID string) (*Delivery, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	id, ok := m.byOrder[orderID]
	if !ok {
		return nil, ErrNotFound
	}
	return cloneDelivery(m.deliveries[id]), nil
}

func (m *MemoryStore) CreateCourier(_ context.Context, c *Courier) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.couriers[c.CourierID]; ok {
		return fmt.Errorf("duplicate courier_id")
	}
	m.couriers[c.CourierID] = cloneCourier(c)
	return nil
}

func (m *MemoryStore) GetCourier(_ context.Context, courierID string) (*Courier, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.couriers[courierID]
	if !ok {
		return nil, ErrNotFound
	}
	return cloneCourier(c), nil
}

func (m *MemoryStore) ListCouriers(_ context.Context, restaurantID, status string) ([]Courier, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Courier
	for _, c := range m.couriers {
		if restaurantID != "" && c.RestaurantID != restaurantID {
			continue
		}
		if status != "" && c.Status != status {
			continue
		}
		out = append(out, *cloneCourier(c))
	}
	return out, nil
}

func (m *MemoryStore) UpdateCourier(_ context.Context, c *Courier) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.couriers[c.CourierID]; !ok {
		return ErrNotFound
	}
	m.couriers[c.CourierID] = cloneCourier(c)
	return nil
}

func (m *MemoryStore) ListUnpublishedOutbox(_ context.Context, limit int) ([]OutboxRow, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []OutboxRow
	for _, row := range m.outbox {
		if row.PublishedAt != nil {
			continue
		}
		out = append(out, row)
		if len(out) >= limit {
			break
		}
	}
	return out, nil
}

func (m *MemoryStore) MarkOutboxPublished(_ context.Context, id int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now().UTC()
	for i := range m.outbox {
		if m.outbox[i].ID == id {
			m.outbox[i].PublishedAt = &now
			return nil
		}
	}
	return ErrNotFound
}

// OutboxLen returns unpublished+published count for tests.
func (m *MemoryStore) OutboxLen() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.outbox)
}

func (m *MemoryStore) appendOutboxLocked(env EventEnvelope, restaurantID string) {
	payload, _ := json.Marshal(env)
	m.nextID++
	m.outbox = append(m.outbox, OutboxRow{
		ID:           m.nextID,
		EventID:      env.EventID,
		EventType:    env.EventType,
		Topic:        "delivery.events",
		PartitionKey: restaurantID,
		PayloadJSON:  payload,
		CreatedAt:    time.Now().UTC(),
	})
}

func cloneDelivery(d *Delivery) *Delivery {
	cp := *d
	return &cp
}

func cloneCourier(c *Courier) *Courier {
	cp := *c
	return &cp
}
