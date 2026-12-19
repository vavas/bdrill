package delivery

import "fmt"

// AllowedTransitions: assigned → picked_up → out_for_delivery → delivered | failed.
var allowedTransitions = map[string]map[string]bool{
	StatusAssigned: {
		StatusPickedUp: true,
		StatusFailed:   true,
	},
	StatusPickedUp: {
		StatusOutForDelivery: true,
		StatusFailed:         true,
	},
	StatusOutForDelivery: {
		StatusDelivered: true,
		StatusFailed:    true,
	},
}

// CanTransition reports whether from → to is a valid delivery status change.
func CanTransition(from, to string) bool {
	next, ok := allowedTransitions[from]
	if !ok {
		return false
	}
	return next[to]
}

// TransitionEventType maps a delivery status to a Kafka event_type.
func TransitionEventType(status string) string {
	switch status {
	case StatusAssigned:
		return "DeliveryAssigned"
	case StatusPickedUp:
		return "DeliveryPickedUp"
	case StatusOutForDelivery:
		return "DeliveryEnRoute"
	case StatusDelivered:
		return "DeliveryDelivered"
	case StatusFailed:
		return "DeliveryFailed"
	default:
		return "DeliveryUpdated"
	}
}

func validateStatus(status string) error {
	switch status {
	case StatusAssigned, StatusPickedUp, StatusOutForDelivery, StatusDelivered, StatusFailed:
		return nil
	default:
		return fmt.Errorf("%w: unknown status %q", ErrInvalidRequest, status)
	}
}

func validateCourierStatus(status string) error {
	switch status {
	case CourierAvailable, CourierBusy, CourierOffline:
		return nil
	default:
		return fmt.Errorf("%w: courier status must be available, busy, or offline", ErrInvalidRequest)
	}
}
