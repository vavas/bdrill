package menu

import (
	"crypto/rand"
	"fmt"
	"strings"
	"time"

	"github.com/oklog/ulid/v2"
)

// NewMenuID builds mnu_{restaurant_id}_{ulid} for restaurant-local sharding.
func NewMenuID(restaurantID string) (string, error) {
	return newPrefixedID("mnu", restaurantID)
}

// NewCategoryID builds mcat_{restaurant_id}_{ulid}.
func NewCategoryID(restaurantID string) (string, error) {
	return newPrefixedID("mcat", restaurantID)
}

// NewItemID builds mit_{restaurant_id}_{ulid}.
func NewItemID(restaurantID string) (string, error) {
	return newPrefixedID("mit", restaurantID)
}

// NewModifierID builds mmod_{restaurant_id}_{ulid}.
func NewModifierID(restaurantID string) (string, error) {
	return newPrefixedID("mmod", restaurantID)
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

func newEventULID() (string, error) {
	entropy := ulid.Monotonic(rand.Reader, 0)
	id, err := ulid.New(ulid.Timestamp(time.Now().UTC()), entropy)
	if err != nil {
		return "", err
	}
	return id.String(), nil
}
