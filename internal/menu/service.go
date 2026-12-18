package menu

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// Service holds menu business logic with read-through cache.
type Service struct {
	store Repository
	cache MenuCache
}

func NewService(store Repository, cache MenuCache) *Service {
	if cache == nil {
		cache = NewMemoryMenuCache(5 * time.Minute)
	}
	return &Service{store: store, cache: cache}
}

func (s *Service) Create(ctx context.Context, tenantID string, req CreateMenuRequest) (*Menu, error) {
	if !strings.HasPrefix(strings.TrimSpace(req.RestaurantID), "rst_") {
		return nil, fmt.Errorf("%w: restaurant_id must start with rst_", ErrInvalidRequest)
	}
	if strings.TrimSpace(req.Name) == "" {
		return nil, fmt.Errorf("%w: name is required", ErrInvalidRequest)
	}
	currency := req.Currency
	if currency == "" {
		currency = "EUR"
	}
	menuID, err := NewMenuID(req.RestaurantID)
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	m := &Menu{
		MenuID:       menuID,
		RestaurantID: req.RestaurantID,
		TenantID:     tenantID,
		Name:         strings.TrimSpace(req.Name),
		Currency:     currency,
		CreatedAt:    now,
		UpdatedAt:    now,
		Categories:   []Category{},
	}
	for _, c := range req.Categories {
		cid, err := NewCategoryID(req.RestaurantID)
		if err != nil {
			return nil, err
		}
		m.Categories = append(m.Categories, Category{
			CategoryID: cid,
			MenuID:     menuID,
			Name:       c.Name,
			SortOrder:  c.SortOrder,
			Items:      []MenuItem{},
		})
	}
	env, err := s.menuEvent("MenuUpdated", tenantID, m, map[string]any{"action": "create"})
	if err != nil {
		return nil, err
	}
	if err := s.store.CreateMenuWithOutbox(ctx, m, env); err != nil {
		return nil, err
	}
	s.cache.InvalidateRestaurant(m.RestaurantID)
	return m, nil
}

func (s *Service) Get(ctx context.Context, menuID string) (*Menu, error) {
	return s.store.GetMenu(ctx, menuID)
}

func (s *Service) ListByRestaurant(ctx context.Context, restaurantID string) ([]Menu, error) {
	if restaurantID == "" {
		return nil, fmt.Errorf("%w: restaurant_id is required", ErrInvalidRequest)
	}
	if cached, ok := s.cache.GetByRestaurant(restaurantID); ok {
		return []Menu{*cached}, nil
	}
	list, err := s.store.ListMenus(ctx, restaurantID)
	if err != nil {
		return nil, err
	}
	if len(list) > 0 {
		s.cache.PutByRestaurant(restaurantID, &list[0])
	}
	return list, nil
}

func (s *Service) GetByRestaurantCached(ctx context.Context, restaurantID string) (*Menu, error) {
	if cached, ok := s.cache.GetByRestaurant(restaurantID); ok {
		return cached, nil
	}
	m, err := s.store.GetMenuByRestaurant(ctx, restaurantID)
	if err != nil {
		return nil, err
	}
	s.cache.PutByRestaurant(restaurantID, m)
	return m, nil
}

func (s *Service) AddItem(ctx context.Context, menuID string, req AddItemRequest) (*MenuItem, error) {
	menu, err := s.store.GetMenu(ctx, menuID)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(req.Name) == "" || strings.TrimSpace(req.UnitPrice) == "" {
		return nil, fmt.Errorf("%w: name and unit_price are required", ErrInvalidRequest)
	}
	if req.CategoryID == "" {
		return nil, fmt.Errorf("%w: category_id is required", ErrInvalidRequest)
	}
	itemID, err := NewItemID(menu.RestaurantID)
	if err != nil {
		return nil, err
	}
	available := true
	if req.Available != nil {
		available = *req.Available
	}
	stopListed := false
	if req.StopListed != nil {
		stopListed = *req.StopListed
	}
	item := &MenuItem{
		ItemID:       itemID,
		MenuID:       menuID,
		CategoryID:   req.CategoryID,
		RestaurantID: menu.RestaurantID,
		Name:         req.Name,
		Description:  req.Description,
		UnitPrice:    req.UnitPrice,
		Available:    available && !stopListed,
		StopListed:   stopListed,
		SortOrder:    req.SortOrder,
		Modifiers:    []Modifier{},
	}
	for _, mi := range req.Modifiers {
		mid, err := NewModifierID(menu.RestaurantID)
		if err != nil {
			return nil, err
		}
		modAvail := true
		if mi.Available != nil {
			modAvail = *mi.Available
		}
		delta := mi.PriceDelta
		if delta == "" {
			delta = "0.00"
		}
		item.Modifiers = append(item.Modifiers, Modifier{
			ModifierID: mid,
			ItemID:     itemID,
			Name:       mi.Name,
			PriceDelta: delta,
			Available:  modAvail,
		})
	}
	env, err := s.menuEvent("MenuUpdated", menu.TenantID, menu, map[string]any{
		"action":  "add_item",
		"item_id": itemID,
	})
	if err != nil {
		return nil, err
	}
	if err := s.store.AddItemWithOutbox(ctx, item, env); err != nil {
		return nil, err
	}
	s.cache.InvalidateRestaurant(menu.RestaurantID)
	return item, nil
}

func (s *Service) PatchItem(ctx context.Context, menuID, itemID string, req PatchItemRequest) (*MenuItem, error) {
	menu, err := s.store.GetMenu(ctx, menuID)
	if err != nil {
		return nil, err
	}
	cur, err := s.store.GetItem(ctx, itemID)
	if err != nil {
		return nil, err
	}
	if cur.MenuID != menuID {
		return nil, ErrNotFound
	}
	if req.Name != nil {
		cur.Name = strings.TrimSpace(*req.Name)
	}
	if req.Description != nil {
		cur.Description = *req.Description
	}
	if req.UnitPrice != nil {
		cur.UnitPrice = strings.TrimSpace(*req.UnitPrice)
	}
	if req.StopListed != nil {
		cur.StopListed = *req.StopListed
	}
	if req.Available != nil {
		cur.Available = *req.Available
	}
	if cur.StopListed {
		cur.Available = false
	}
	env, err := s.menuEvent("MenuUpdated", menu.TenantID, menu, map[string]any{
		"action":      "patch_item",
		"item_id":     itemID,
		"unit_price":  cur.UnitPrice,
		"available":   cur.Available,
		"stop_listed": cur.StopListed,
	})
	if err != nil {
		return nil, err
	}
	if err := s.store.UpdateItemWithOutbox(ctx, cur, env); err != nil {
		return nil, err
	}
	s.cache.InvalidateRestaurant(menu.RestaurantID)
	return cur, nil
}

func (s *Service) DeleteItem(ctx context.Context, menuID, itemID string) error {
	menu, err := s.store.GetMenu(ctx, menuID)
	if err != nil {
		return err
	}
	env, err := s.menuEvent("MenuUpdated", menu.TenantID, menu, map[string]any{
		"action":  "delete_item",
		"item_id": itemID,
	})
	if err != nil {
		return err
	}
	if err := s.store.DeleteItemWithOutbox(ctx, menuID, itemID, menu.RestaurantID, env); err != nil {
		return err
	}
	s.cache.InvalidateRestaurant(menu.RestaurantID)
	return nil
}

func (s *Service) GetItem(ctx context.Context, itemID string) (*MenuItem, error) {
	it, err := s.store.GetItem(ctx, itemID)
	if err != nil {
		return nil, err
	}
	// expose available considering stop-list for order-service client
	avail := it.Available && !it.StopListed
	it.Available = avail
	return it, nil
}

func (s *Service) menuEvent(eventType, tenantID string, m *Menu, payload map[string]any) (EventEnvelope, error) {
	eventID, err := newEventULID()
	if err != nil {
		return EventEnvelope{}, err
	}
	return EventEnvelope{
		EventID:      eventID,
		EventType:    eventType,
		OccurredAt:   time.Now().UTC(),
		TenantID:     tenantID,
		RestaurantID: m.RestaurantID,
		MenuID:       m.MenuID,
		Payload:      payload,
	}, nil
}
