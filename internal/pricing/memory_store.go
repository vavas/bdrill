package pricing

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"time"
)

// MemoryStore is an in-memory Repository for unit tests.
type MemoryStore struct {
	mu        sync.Mutex
	prices    map[string]*Price
	byItem    map[string]string // restaurantID|itemID -> priceID
	promos    map[string]*Promotion
	overrides map[string]*RegionalOverride // restaurantID|region
	outbox    []OutboxRow
	nextID    int64
}

func NewMemoryStore() *MemoryStore {
	return &MemoryStore{
		prices:    make(map[string]*Price),
		byItem:    make(map[string]string),
		promos:    make(map[string]*Promotion),
		overrides: make(map[string]*RegionalOverride),
	}
}

func itemKey(restaurantID, itemID string) string {
	return restaurantID + "|" + itemID
}

func overrideKey(restaurantID, region string) string {
	return restaurantID + "|" + region
}

func (m *MemoryStore) UpsertPriceWithOutbox(_ context.Context, p *Price, env EventEnvelope) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.prices[p.PriceID] = clonePrice(p)
	m.byItem[itemKey(p.RestaurantID, p.ItemID)] = p.PriceID
	m.appendOutboxLocked(env, p.RestaurantID)
	return nil
}

func (m *MemoryStore) GetPrice(_ context.Context, priceID string) (*Price, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	p, ok := m.prices[priceID]
	if !ok {
		return nil, ErrNotFound
	}
	return clonePrice(p), nil
}

func (m *MemoryStore) FindActivePrice(_ context.Context, restaurantID, itemID string) (*Price, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	id, ok := m.byItem[itemKey(restaurantID, itemID)]
	if !ok {
		return nil, ErrNotFound
	}
	p := m.prices[id]
	if p == nil || !p.Active {
		return nil, ErrNotFound
	}
	return clonePrice(p), nil
}

func (m *MemoryStore) CreatePromoWithOutbox(_ context.Context, promo *Promotion, env EventEnvelope) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.promos[promo.PromoID]; ok {
		return fmt.Errorf("duplicate promo_id")
	}
	m.promos[promo.PromoID] = clonePromo(promo)
	m.appendOutboxLocked(env, promo.RestaurantID)
	return nil
}

func (m *MemoryStore) ListActivePromos(_ context.Context, restaurantID, itemID, region string, at time.Time) ([]Promotion, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Promotion
	for _, p := range m.promos {
		if p.RestaurantID != restaurantID || p.ItemID != itemID {
			continue
		}
		if p.Region != "" && region != "" && p.Region != region {
			continue
		}
		// active when starts_at <= at <= ends_at
		if at.Before(p.StartsAt) || at.After(p.EndsAt) {
			continue
		}
		out = append(out, *clonePromo(p))
	}
	return out, nil
}

func (m *MemoryStore) UpsertOverrideWithOutbox(_ context.Context, o *RegionalOverride, env EventEnvelope) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.overrides[overrideKey(o.RestaurantID, o.Region)] = cloneOverride(o)
	m.appendOutboxLocked(env, o.RestaurantID)
	return nil
}

func (m *MemoryStore) GetOverride(_ context.Context, restaurantID, region string) (*RegionalOverride, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	o, ok := m.overrides[overrideKey(restaurantID, region)]
	if !ok {
		return nil, ErrNotFound
	}
	return cloneOverride(o), nil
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

// OutboxLen returns outbox size for tests.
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
		Topic:        "pricing.events",
		PartitionKey: restaurantID,
		PayloadJSON:  payload,
		CreatedAt:    time.Now().UTC(),
	})
}

func clonePrice(p *Price) *Price {
	cp := *p
	return &cp
}

func clonePromo(p *Promotion) *Promotion {
	cp := *p
	return &cp
}

func cloneOverride(o *RegionalOverride) *RegionalOverride {
	cp := *o
	return &cp
}
