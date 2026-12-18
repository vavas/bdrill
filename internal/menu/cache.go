package menu

import (
	"sync"
	"time"
)

// MenuCache caches full menus keyed by restaurant_id for read-heavy lookups.
type MenuCache interface {
	GetByRestaurant(restaurantID string) (*Menu, bool)
	PutByRestaurant(restaurantID string, menu *Menu)
	InvalidateRestaurant(restaurantID string)
}

// MemoryMenuCache is a process-local TTL cache.
type MemoryMenuCache struct {
	mu      sync.RWMutex
	entries map[string]cacheEntry
	ttl     time.Duration
}

type cacheEntry struct {
	menu      *Menu
	expiresAt time.Time
}

func NewMemoryMenuCache(ttl time.Duration) *MemoryMenuCache {
	if ttl <= 0 {
		ttl = 5 * time.Minute
	}
	return &MemoryMenuCache{entries: make(map[string]cacheEntry), ttl: ttl}
}

func (c *MemoryMenuCache) GetByRestaurant(restaurantID string) (*Menu, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	e, ok := c.entries[restaurantID]
	if !ok || time.Now().After(e.expiresAt) {
		return nil, false
	}
	return cloneMenu(e.menu), true
}

func (c *MemoryMenuCache) PutByRestaurant(restaurantID string, menu *Menu) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.entries[restaurantID] = cacheEntry{
		menu:      cloneMenu(menu),
		expiresAt: time.Now().Add(c.ttl),
	}
}

func (c *MemoryMenuCache) InvalidateRestaurant(restaurantID string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.entries, restaurantID)
}

func (c *MemoryMenuCache) Len() int {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return len(c.entries)
}

func cloneMenu(m *Menu) *Menu {
	if m == nil {
		return nil
	}
	cp := *m
	cp.Categories = make([]Category, len(m.Categories))
	for i, cat := range m.Categories {
		cp.Categories[i] = cat
		cp.Categories[i].Items = make([]MenuItem, len(cat.Items))
		for j, it := range cat.Items {
			cp.Categories[i].Items[j] = it
			cp.Categories[i].Items[j].Modifiers = append([]Modifier(nil), it.Modifiers...)
		}
	}
	return &cp
}
