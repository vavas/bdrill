package restaurant

import (
	"crypto/rand"
	"fmt"
	"strings"
	"time"

	"github.com/oklog/ulid/v2"
)

// NewRestaurantID builds rst_{region}_{ulid} embedding region for sharding.
func NewRestaurantID(region string) (string, error) {
	region = strings.TrimSpace(strings.ToLower(region))
	if region == "" {
		return "", fmt.Errorf("region is required")
	}
	entropy := ulid.Monotonic(rand.Reader, 0)
	id, err := ulid.New(ulid.Timestamp(time.Now().UTC()), entropy)
	if err != nil {
		return "", fmt.Errorf("ulid: %w", err)
	}
	return fmt.Sprintf("rst_%s_%s", region, id.String()), nil
}

// ParseRestaurantID extracts region and ULID from restaurant_id.
func ParseRestaurantID(restaurantID string) (region, ulidPart string, err error) {
	if !strings.HasPrefix(restaurantID, "rst_") {
		return "", "", fmt.Errorf("restaurant_id must start with rst_")
	}
	rest := strings.TrimPrefix(restaurantID, "rst_")
	if len(rest) < 28 { // region + '_' + 26-char ULID
		return "", "", fmt.Errorf("malformed restaurant_id")
	}
	ulidPart = rest[len(rest)-26:]
	if rest[len(rest)-27] != '_' {
		return "", "", fmt.Errorf("malformed restaurant_id")
	}
	region = rest[:len(rest)-27]
	if region == "" {
		return "", "", fmt.Errorf("malformed restaurant_id region")
	}
	if _, err := ulid.Parse(ulidPart); err != nil {
		return "", "", fmt.Errorf("malformed restaurant_id ulid: %w", err)
	}
	return region, ulidPart, nil
}

func newEventULID() (string, error) {
	entropy := ulid.Monotonic(rand.Reader, 0)
	id, err := ulid.New(ulid.Timestamp(time.Now().UTC()), entropy)
	if err != nil {
		return "", err
	}
	return id.String(), nil
}
