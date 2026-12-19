package pricing

import (
	"context"
	"errors"
	"time"
)

var (
	ErrNotFound       = errors.New("not found")
	ErrInvalidRequest = errors.New("invalid request")
	ErrConflict       = errors.New("conflict")
)

// Repository persists prices, promotions, overrides, and outbox rows.
type Repository interface {
	UpsertPriceWithOutbox(ctx context.Context, p *Price, env EventEnvelope) error
	GetPrice(ctx context.Context, priceID string) (*Price, error)
	FindActivePrice(ctx context.Context, restaurantID, itemID string) (*Price, error)

	CreatePromoWithOutbox(ctx context.Context, promo *Promotion, env EventEnvelope) error
	ListActivePromos(ctx context.Context, restaurantID, itemID, region string, at time.Time) ([]Promotion, error)

	UpsertOverrideWithOutbox(ctx context.Context, o *RegionalOverride, env EventEnvelope) error
	GetOverride(ctx context.Context, restaurantID, region string) (*RegionalOverride, error)

	ListUnpublishedOutbox(ctx context.Context, limit int) ([]OutboxRow, error)
	MarkOutboxPublished(ctx context.Context, id int64) error
}

var _ Repository = (*Store)(nil)
var _ Repository = (*MemoryStore)(nil)
