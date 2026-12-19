package order

import "fmt"

// Order status values for the order-service FSM.
const (
	StatusPlaced         = "placed"
	StatusConfirmed      = "confirmed"
	StatusPreparing      = "preparing"
	StatusReady          = "ready"
	StatusOutForDelivery = "out_for_delivery"
	StatusDelivered      = "delivered"
	StatusCancelled      = "cancelled"
)

// allowedTransitions maps current status → set of valid next statuses.
var allowedTransitions = map[string]map[string]struct{}{
	StatusPlaced: {
		StatusConfirmed: {},
		StatusCancelled: {},
	},
	StatusConfirmed: {
		StatusPreparing: {},
		StatusCancelled: {},
	},
	StatusPreparing: {
		StatusReady:     {},
		StatusCancelled: {},
	},
	StatusReady: {
		StatusOutForDelivery: {},
		StatusCancelled:      {},
	},
	StatusOutForDelivery: {
		StatusDelivered: {},
	},
	StatusDelivered: {},
	StatusCancelled: {},
}

// CanTransition reports whether moving from → to is allowed by the FSM.
func CanTransition(from, to string) bool {
	next, ok := allowedTransitions[from]
	if !ok {
		return false
	}
	_, ok = next[to]
	return ok
}

// CanFailFromDelivery reports whether DeliveryFailed may cancel the order.
// Customer/payment cancel stays blocked after out_for_delivery.
func CanFailFromDelivery(from string) bool {
	switch from {
	case StatusReady, StatusOutForDelivery:
		return true
	default:
		return false
	}
}

// TransitionEventType returns the Kafka event_type for a status change.
func TransitionEventType(to string) string {
	switch to {
	case StatusConfirmed:
		return "OrderConfirmed"
	case StatusPreparing:
		return "OrderPreparing"
	case StatusReady:
		return "OrderReady"
	case StatusOutForDelivery:
		return "OrderOutForDelivery"
	case StatusDelivered:
		return "OrderDelivered"
	case StatusCancelled:
		return "OrderCancelled"
	default:
		return "OrderUpdated"
	}
}

// ValidateStatus returns an error if status is unknown.
func ValidateStatus(status string) error {
	if _, ok := allowedTransitions[status]; !ok {
		return fmt.Errorf("unknown order status %q", status)
	}
	return nil
}
