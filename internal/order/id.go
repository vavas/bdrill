package order

import (
	"crypto/rand"
	"fmt"
	"strings"
	"time"

	"github.com/oklog/ulid/v2"
)

// NewOrderID builds a Stripe-style prefixed ID embedding region and restaurant_id
// for sharding locality: ord_{region}_{restaurant_id}_{ulid}.
func NewOrderID(region, restaurantID string) (string, error) {
	region = strings.TrimSpace(strings.ToLower(region))
	restaurantID = strings.TrimSpace(restaurantID)
	if region == "" {
		return "", fmt.Errorf("region is required")
	}
	if restaurantID == "" {
		return "", fmt.Errorf("restaurant_id is required")
	}
	entropy := ulid.Monotonic(rand.Reader, 0)
	id, err := ulid.New(ulid.Timestamp(time.Now().UTC()), entropy)
	if err != nil {
		return "", fmt.Errorf("ulid: %w", err)
	}
	return fmt.Sprintf("ord_%s_%s_%s", region, restaurantID, id.String()), nil
}

// ParseOrderID extracts region, restaurant_id, and ULID from an order_id.
func ParseOrderID(orderID string) (region, restaurantID, ulidPart string, err error) {
	if !strings.HasPrefix(orderID, "ord_") {
		return "", "", "", fmt.Errorf("order_id must start with ord_")
	}
	rest := strings.TrimPrefix(orderID, "ord_")
	// region_restaurantID_ulid — ULID is always 26 chars at the end.
	if len(rest) < 28 { // at least "x_y_" + 26
		return "", "", "", fmt.Errorf("malformed order_id")
	}
	ulidPart = rest[len(rest)-26:]
	mid := rest[:len(rest)-27] // strip trailing '_' + ulid
	i := strings.IndexByte(mid, '_')
	if i <= 0 || i == len(mid)-1 {
		return "", "", "", fmt.Errorf("malformed order_id region/restaurant")
	}
	region = mid[:i]
	restaurantID = mid[i+1:]
	if region == "" || restaurantID == "" {
		return "", "", "", fmt.Errorf("malformed order_id region/restaurant")
	}
	return region, restaurantID, ulidPart, nil
}

// NewEventULID returns a standalone ULID string for Idempotency-Key / event_id.
func NewEventULID() (string, error) {
	entropy := ulid.Monotonic(rand.Reader, 0)
	id, err := ulid.New(ulid.Timestamp(time.Now().UTC()), entropy)
	if err != nil {
		return "", err
	}
	return id.String(), nil
}

// ValidateULID checks that s is a valid Crockford Base32 ULID.
func ValidateULID(s string) error {
	_, err := ulid.Parse(s)
	if err != nil {
		return fmt.Errorf("Idempotency-Key must be a ULID: %w", err)
	}
	return nil
}
