package menu

import (
	"context"
	"fmt"
	"sync"
	"time"
)

// MemoryStore is an in-memory Repository for unit tests.
type MemoryStore struct {
	mu      sync.Mutex
	menus   map[string]*Menu
	items   map[string]*MenuItem
	outbox  []OutboxRow
	nextID  int64
}

func NewMemoryStore() *MemoryStore {
	return &MemoryStore{
		menus: make(map[string]*Menu),
		items: make(map[string]*MenuItem),
	}
}

func (m *MemoryStore) CreateMenuWithOutbox(_ context.Context, menu *Menu, env EventEnvelope) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.menus[menu.MenuID]; ok {
		return fmt.Errorf("duplicate menu_id")
	}
	m.menus[menu.MenuID] = cloneMenu(menu)
	m.appendOutbox(env, menu.RestaurantID)
	return nil
}

func (m *MemoryStore) GetMenu(_ context.Context, menuID string) (*Menu, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	menu, ok := m.menus[menuID]
	if !ok {
		return nil, ErrNotFound
	}
	return m.hydrateLocked(menu), nil
}

func (m *MemoryStore) GetMenuByRestaurant(_ context.Context, restaurantID string) (*Menu, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, menu := range m.menus {
		if menu.RestaurantID == restaurantID {
			return m.hydrateLocked(menu), nil
		}
	}
	return nil, ErrNotFound
}

func (m *MemoryStore) ListMenus(_ context.Context, restaurantID string) ([]Menu, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Menu
	for _, menu := range m.menus {
		if menu.RestaurantID == restaurantID {
			out = append(out, *m.hydrateLocked(menu))
		}
	}
	return out, nil
}

func (m *MemoryStore) AddItemWithOutbox(_ context.Context, item *MenuItem, env EventEnvelope) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	menu, ok := m.menus[item.MenuID]
	if !ok {
		return ErrNotFound
	}
	foundCat := false
	for _, c := range menu.Categories {
		if c.CategoryID == item.CategoryID {
			foundCat = true
			break
		}
	}
	if !foundCat {
		return fmt.Errorf("%w: category not found", ErrInvalidRequest)
	}
	cp := *item
	cp.Modifiers = append([]Modifier(nil), item.Modifiers...)
	m.items[item.ItemID] = &cp
	menu.UpdatedAt = time.Now().UTC()
	m.appendOutbox(env, item.RestaurantID)
	return nil
}

func (m *MemoryStore) UpdateItemWithOutbox(_ context.Context, item *MenuItem, env EventEnvelope) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	cur, ok := m.items[item.ItemID]
	if !ok || cur.MenuID != item.MenuID {
		return ErrNotFound
	}
	cp := *item
	cp.Modifiers = append([]Modifier(nil), cur.Modifiers...)
	m.items[item.ItemID] = &cp
	if menu, ok := m.menus[item.MenuID]; ok {
		menu.UpdatedAt = time.Now().UTC()
	}
	m.appendOutbox(env, item.RestaurantID)
	return nil
}

func (m *MemoryStore) DeleteItemWithOutbox(_ context.Context, menuID, itemID, restaurantID string, env EventEnvelope) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	cur, ok := m.items[itemID]
	if !ok || cur.MenuID != menuID {
		return ErrNotFound
	}
	delete(m.items, itemID)
	if menu, ok := m.menus[menuID]; ok {
		menu.UpdatedAt = time.Now().UTC()
	}
	m.appendOutbox(env, restaurantID)
	return nil
}

func (m *MemoryStore) GetItem(_ context.Context, itemID string) (*MenuItem, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	it, ok := m.items[itemID]
	if !ok {
		return nil, ErrNotFound
	}
	cp := *it
	cp.Modifiers = append([]Modifier(nil), it.Modifiers...)
	return &cp, nil
}

func (m *MemoryStore) OutboxLen() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.outbox)
}

func (m *MemoryStore) appendOutbox(env EventEnvelope, restaurantID string) {
	m.nextID++
	m.outbox = append(m.outbox, OutboxRow{
		ID:           m.nextID,
		EventID:      env.EventID,
		EventType:    env.EventType,
		Topic:        "menus.events",
		PartitionKey: restaurantID,
		CreatedAt:    time.Now().UTC(),
	})
}

func (m *MemoryStore) hydrateLocked(menu *Menu) *Menu {
	cp := cloneMenu(menu)
	for i := range cp.Categories {
		cp.Categories[i].Items = nil
		for _, it := range m.items {
			if it.MenuID == cp.MenuID && it.CategoryID == cp.Categories[i].CategoryID {
				item := *it
				item.Modifiers = append([]Modifier(nil), it.Modifiers...)
				cp.Categories[i].Items = append(cp.Categories[i].Items, item)
			}
		}
		if cp.Categories[i].Items == nil {
			cp.Categories[i].Items = []MenuItem{}
		}
	}
	return cp
}
