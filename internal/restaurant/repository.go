package restaurant

import "context"

// Repository persists restaurants and outbox rows.
type Repository interface {
	CreateWithOutbox(ctx context.Context, r *Restaurant, env EventEnvelope) error
	Get(ctx context.Context, restaurantID string) (*Restaurant, error)
	List(ctx context.Context, tenantID, region, city, cuisine string) ([]Restaurant, error)
	UpdateWithOutbox(ctx context.Context, r *Restaurant, env EventEnvelope) error
}

var _ Repository = (*Store)(nil)
