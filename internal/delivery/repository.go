package delivery

import (
	"context"
	"errors"
)

var (
	ErrNotFound       = errors.New("not found")
	ErrConflict       = errors.New("invalid status transition")
	ErrInvalidRequest = errors.New("invalid request")
	ErrNoCourier      = errors.New("no available courier in zone")
)

// Repository persists deliveries, couriers, and outbox rows.
type Repository interface {
	CreateDeliveryWithOutbox(ctx context.Context, d *Delivery, env EventEnvelope) error
	UpdateDeliveryWithOutbox(ctx context.Context, d *Delivery, env EventEnvelope) error
	GetDelivery(ctx context.Context, deliveryID string) (*Delivery, error)
	GetDeliveryByOrder(ctx context.Context, orderID string) (*Delivery, error)

	CreateCourier(ctx context.Context, c *Courier) error
	GetCourier(ctx context.Context, courierID string) (*Courier, error)
	ListCouriers(ctx context.Context, restaurantID, status string) ([]Courier, error)
	UpdateCourier(ctx context.Context, c *Courier) error

	ListUnpublishedOutbox(ctx context.Context, limit int) ([]OutboxRow, error)
	MarkOutboxPublished(ctx context.Context, id int64) error
}

var _ Repository = (*Store)(nil)
var _ Repository = (*MemoryStore)(nil)
