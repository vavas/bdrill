package order

import "context"

// Repository is the persistence port used by Service (allows in-memory tests).
type Repository interface {
	CreateWithOutbox(ctx context.Context, o *Order, env EventEnvelope) error
	Get(ctx context.Context, orderID string) (*Order, error)
	List(ctx context.Context, userID, restaurantID, status string) ([]Order, error)
	Transition(ctx context.Context, orderID, toStatus string, env EventEnvelope) (*Order, error)
	CancelFromDeliveryFailure(ctx context.Context, orderID string, env EventEnvelope) (*Order, error)
}

// Ensure *Store implements Repository.
var _ Repository = (*Store)(nil)
