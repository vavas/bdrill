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
	ErrOrderCancelled = errors.New("order cancelled")
)

// Repository persists deliveries, couriers, and outbox rows.
type Repository interface {
	CreateDeliveryWithOutbox(ctx context.Context, d *Delivery, env EventEnvelope) error
	UpdateDeliveryWithOutboxIfStatus(ctx context.Context, d *Delivery, env EventEnvelope, fromStatus string) error
	GetDelivery(ctx context.Context, deliveryID string) (*Delivery, error)
	GetDeliveryByOrder(ctx context.Context, orderID string) (*Delivery, error)
	HasActiveDeliveryForCourier(ctx context.Context, courierID string) (bool, error)

	CreateCourier(ctx context.Context, c *Courier) error
	GetCourier(ctx context.Context, courierID string) (*Courier, error)
	ListCouriers(ctx context.Context, tenantID, restaurantID, status string) ([]Courier, error)
	UpdateCourier(ctx context.Context, c *Courier) error
	ClaimCourierBusy(ctx context.Context, courierID string, now time.Time) error
	// ReleaseCourierIfIdle sets available only when the courier has no active delivery.
	ReleaseCourierIfIdle(ctx context.Context, courierID string, now time.Time) error
	// PatchCourierIfIdle updates status/location only if no concurrent assignment left an active delivery
	// when requesting available/offline, and CAS on current status.
	PatchCourierIfIdle(ctx context.Context, courierID, fromStatus string, next *Courier) error

	AssignCreateAtomic(ctx context.Context, d *Delivery, courierID string, env EventEnvelope, now time.Time) error
	AssignUpdateAtomic(ctx context.Context, d *Delivery, fromStatus, newCourierID, prevCourierID string, env EventEnvelope, now time.Time) error
	// TerminateAndRelease CAS-updates delivery to a terminal status and releases the courier in one txn.
	TerminateAndRelease(ctx context.Context, d *Delivery, env EventEnvelope, fromStatus string, now time.Time) error

	ListUnpublishedOutbox(ctx context.Context, limit int) ([]OutboxRow, error)
	MarkOutboxPublished(ctx context.Context, id int64) error

	UpsertPendingAssignment(ctx context.Context, req CreateDeliveryRequest) error
	DeletePendingAssignment(ctx context.Context, orderID string) error
	// ListPendingAssignments returns parked orders oldest-first. limit<=0 returns every row.
	ListPendingAssignments(ctx context.Context, limit int) ([]CreateDeliveryRequest, error)

	MarkOrderCancelled(ctx context.Context, orderID string) error
	IsOrderCancelled(ctx context.Context, orderID string) (bool, error)
}

var _ Repository = (*Store)(nil)
var _ Repository = (*MemoryStore)(nil)
