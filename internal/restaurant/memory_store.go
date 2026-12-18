package restaurant

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"
)

// MemoryStore is an in-memory Repository for unit tests.
type MemoryStore struct {
	mu          sync.Mutex
	restaurants map[string]*Restaurant
	outbox      []OutboxRow
	nextID      int64
}

func NewMemoryStore() *MemoryStore {
	return &MemoryStore{restaurants: make(map[string]*Restaurant)}
}

func (m *MemoryStore) CreateWithOutbox(_ context.Context, r *Restaurant, env EventEnvelope) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.restaurants[r.RestaurantID]; ok {
		return fmt.Errorf("duplicate restaurant_id")
	}
	cp := cloneRestaurant(r)
	m.restaurants[r.RestaurantID] = cp
	m.nextID++
	m.outbox = append(m.outbox, OutboxRow{
		ID:           m.nextID,
		EventID:      env.EventID,
		EventType:    env.EventType,
		Topic:        "restaurants.events",
		PartitionKey: r.Region,
		CreatedAt:    time.Now().UTC(),
	})
	return nil
}

func (m *MemoryStore) Get(_ context.Context, restaurantID string) (*Restaurant, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r, ok := m.restaurants[restaurantID]
	if !ok {
		return nil, ErrNotFound
	}
	return cloneRestaurant(r), nil
}

func (m *MemoryStore) List(_ context.Context, tenantID, region, city, cuisine string) ([]Restaurant, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Restaurant
	for _, r := range m.restaurants {
		if tenantID != "" && r.TenantID != tenantID {
			continue
		}
		if region != "" && r.Region != region {
			continue
		}
		if city != "" && !strings.EqualFold(r.Location.City, city) {
			continue
		}
		if cuisine != "" {
			found := false
			for _, c := range r.Cuisines {
				if strings.EqualFold(c, cuisine) {
					found = true
					break
				}
			}
			if !found {
				continue
			}
		}
		out = append(out, *cloneRestaurant(r))
	}
	return out, nil
}

func (m *MemoryStore) UpdateWithOutbox(_ context.Context, r *Restaurant, env EventEnvelope) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.restaurants[r.RestaurantID]; !ok {
		return ErrNotFound
	}
	m.restaurants[r.RestaurantID] = cloneRestaurant(r)
	m.nextID++
	m.outbox = append(m.outbox, OutboxRow{
		ID:           m.nextID,
		EventID:      env.EventID,
		EventType:    env.EventType,
		Topic:        "restaurants.events",
		PartitionKey: r.Region,
		CreatedAt:    time.Now().UTC(),
	})
	return nil
}

func (m *MemoryStore) OutboxLen() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.outbox)
}

func cloneRestaurant(r *Restaurant) *Restaurant {
	cp := *r
	cp.Cuisines = append([]string(nil), r.Cuisines...)
	cp.Hours = append([]OpeningHours(nil), r.Hours...)
	return &cp
}
