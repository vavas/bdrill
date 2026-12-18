package delivery

import (
	"context"
	"errors"
	"time"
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
	// UpdateDeliveryWithOutboxIfStatus updates only when current status equals fromStatus (CAS).
	UpdateDeliveryWithOutboxIfStatus(ctx context.Context, d *Delivery, env EventEnvelope, fromStatus string) error
	GetDelivery(ctx context.Context, deliveryID string) (*Delivery, error)
	GetDeliveryByOrder(ctx context.Context, orderID string) (*Delivery, error)
	// HasActiveDeliveryForCourier reports non-terminal deliveries for a courier.
	HasActiveDeliveryForCourier(ctx context.Context, courierID string) (bool, error)

	CreateCourier(ctx context.Context, c *Courier) error
	GetCourier(ctx context.Context, courierID string) (*Courier, error)
	ListCouriers(ctx context.Context, restaurantID, status string) ([]Courier, error)
	UpdateCourier(ctx context.Context, c *Courier) error
	// ClaimCourierBusy sets status available→busy atomically; ErrConflict if not available.
	ClaimCourierBusy(ctx context.Context, courierID string, now time.Time) error
	// ReleaseCourierAvailable sets status busy→available atomically.
	ReleaseCourierAvailable(ctx context.Context, courierID string, now time.Time) error

	// AssignCreateAtomic creates delivery, claims courier, writes outbox in one critical section.
	AssignCreateAtomic(ctx context.Context, d *Delivery, courierID string, env EventEnvelope, now time.Time) error
	// AssignUpdateAtomic CAS-updates delivery, claims new courier, optionally releases previous.
	AssignUpdateAtomic(ctx context.Context, d *Delivery, fromStatus, newCourierID, prevCourierID string, env EventEnvelope, now time.Time) error

	ListUnpublishedOutbox(ctx context.Context, limit int) ([]OutboxRow, error)
	MarkOutboxPublished(ctx context.Context, id int64) error
}

var _ Repository = (*Store)(nil)
var _ Repository = (*MemoryStore)(nil)
