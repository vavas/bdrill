package delivery

import (
	"crypto/rand"
	"fmt"
	"strings"
	"time"

	"github.com/oklog/ulid/v2"
)

// NewDeliveryID builds del_{region}_{restaurant_id}_{ulid} for sharding locality.
func NewDeliveryID(region, restaurantID string) (string, error) {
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
	return fmt.Sprintf("del_%s_%s_%s", region, restaurantID, id.String()), nil
}

// ParseDeliveryID extracts region, restaurant_id, and ULID from a delivery_id.
func ParseDeliveryID(deliveryID string) (region, restaurantID, ulidPart string, err error) {
	if !strings.HasPrefix(deliveryID, "del_") {
		return "", "", "", fmt.Errorf("delivery_id must start with del_")
	}
	rest := strings.TrimPrefix(deliveryID, "del_")
	if len(rest) < 28 {
		return "", "", "", fmt.Errorf("malformed delivery_id")
	}
	ulidPart = rest[len(rest)-26:]
	mid := rest[:len(rest)-27]
	i := strings.IndexByte(mid, '_')
	if i <= 0 || i == len(mid)-1 {
		return "", "", "", fmt.Errorf("malformed delivery_id region/restaurant")
	}
	region = mid[:i]
	restaurantID = mid[i+1:]
	if region == "" || restaurantID == "" {
		return "", "", "", fmt.Errorf("malformed delivery_id region/restaurant")
	}
	return region, restaurantID, ulidPart, nil
}

// NewCourierID builds cr_{ulid} for in-house courier fleet members.
func NewCourierID() (string, error) {
	entropy := ulid.Monotonic(rand.Reader, 0)
	id, err := ulid.New(ulid.Timestamp(time.Now().UTC()), entropy)
	if err != nil {
		return "", fmt.Errorf("ulid: %w", err)
	}
	return "cr_" + id.String(), nil
}

// NewEventULID returns a standalone ULID for Kafka event_id.
func NewEventULID() (string, error) {
	entropy := ulid.Monotonic(rand.Reader, 0)
	id, err := ulid.New(ulid.Timestamp(time.Now().UTC()), entropy)
	if err != nil {
		return "", err
	}
	return id.String(), nil
}
