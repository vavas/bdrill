package pricing

import (
	"crypto/rand"
	"fmt"
	"strings"
	"time"

	"github.com/oklog/ulid/v2"
)

// NewPriceID builds prc_{restaurant_id}_{ulid} embedding rst_ for sharding.
func NewPriceID(restaurantID string) (string, error) {
	return newPrefixedID("prc", restaurantID)
}

// NewPromoID builds prm_{restaurant_id}_{ulid}.
func NewPromoID(restaurantID string) (string, error) {
	return newPrefixedID("prm", restaurantID)
}

// NewOverrideID builds rgo_{restaurant_id}_{ulid} for regional overrides.
func NewOverrideID(restaurantID string) (string, error) {
	return newPrefixedID("rgo", restaurantID)
}

func newPrefixedID(prefix, restaurantID string) (string, error) {
	restaurantID = strings.TrimSpace(restaurantID)
	if restaurantID == "" {
		return "", fmt.Errorf("restaurant_id is required")
	}
	if !strings.HasPrefix(restaurantID, "rst_") {
		return "", fmt.Errorf("restaurant_id must start with rst_")
	}
	entropy := ulid.Monotonic(rand.Reader, 0)
	id, err := ulid.New(ulid.Timestamp(time.Now().UTC()), entropy)
	if err != nil {
		return "", fmt.Errorf("ulid: %w", err)
	}
	return fmt.Sprintf("%s_%s_%s", prefix, restaurantID, id.String()), nil
}

// ParsePrefixedID extracts restaurant_id and ULID from {prefix}_{restaurant_id}_{ulid}.
func ParsePrefixedID(prefix, id string) (restaurantID, ulidPart string, err error) {
	want := prefix + "_"
	if !strings.HasPrefix(id, want) {
		return "", "", fmt.Errorf("id must start with %s", want)
	}
	rest := strings.TrimPrefix(id, want)
	if len(rest) < 28 {
		return "", "", fmt.Errorf("malformed id")
	}
	ulidPart = rest[len(rest)-26:]
	if rest[len(rest)-27] != '_' {
		return "", "", fmt.Errorf("malformed id")
	}
	restaurantID = rest[:len(rest)-27]
	if !strings.HasPrefix(restaurantID, "rst_") {
		return "", "", fmt.Errorf("embedded restaurant_id must start with rst_")
	}
	if _, err := ulid.Parse(ulidPart); err != nil {
		return "", "", fmt.Errorf("malformed ulid: %w", err)
	}
	return restaurantID, ulidPart, nil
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
