package menu

import "context"

// Repository persists menus and outbox rows.
type Repository interface {
	CreateMenuWithOutbox(ctx context.Context, m *Menu, env EventEnvelope) error
	GetMenu(ctx context.Context, menuID string) (*Menu, error)
	GetMenuByRestaurant(ctx context.Context, restaurantID string) (*Menu, error)
	ListMenus(ctx context.Context, restaurantID string) ([]Menu, error)
	AddItemWithOutbox(ctx context.Context, item *MenuItem, env EventEnvelope) error
	UpdateItemWithOutbox(ctx context.Context, item *MenuItem, env EventEnvelope) error
	DeleteItemWithOutbox(ctx context.Context, menuID, itemID, restaurantID string, env EventEnvelope) error
	GetItem(ctx context.Context, itemID string) (*MenuItem, error)
}

var _ Repository = (*Store)(nil)
