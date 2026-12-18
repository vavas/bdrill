package restaurant

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	ErrNotFound       = errors.New("restaurant not found")
	ErrInvalidRequest = errors.New("invalid request")
	ErrForbidden      = errors.New("forbidden")
	ErrUnauthorized   = errors.New("unauthorized")
)

// Store is the Postgres repository.
type Store struct {
	pool *pgxpool.Pool
}

func NewStore(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool}
}

func (s *Store) EnsureSchema(ctx context.Context) error {
	_, err := s.pool.Exec(ctx, `
CREATE TABLE IF NOT EXISTS restaurants (
  restaurant_id  TEXT PRIMARY KEY,
  tenant_id      TEXT NOT NULL,
  name           TEXT NOT NULL,
  region         TEXT NOT NULL,
  status         TEXT NOT NULL,
  cuisines_json  JSONB NOT NULL DEFAULT '[]',
  timezone       TEXT NOT NULL DEFAULT '',
  country_code   TEXT NOT NULL DEFAULT '',
  location_json  JSONB NOT NULL,
  hours_json     JSONB NOT NULL DEFAULT '[]',
  created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS restaurants_region_idx ON restaurants (region);
CREATE INDEX IF NOT EXISTS restaurants_status_idx ON restaurants (status);

CREATE TABLE IF NOT EXISTS restaurant_outbox (
  id             BIGSERIAL PRIMARY KEY,
  event_id       TEXT NOT NULL UNIQUE,
  event_type     TEXT NOT NULL,
  topic          TEXT NOT NULL,
  partition_key  TEXT NOT NULL,
  payload_json   JSONB NOT NULL,
  created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
  published_at   TIMESTAMPTZ
);
CREATE INDEX IF NOT EXISTS restaurant_outbox_unpublished_idx
  ON restaurant_outbox (id) WHERE published_at IS NULL;
`)
	return err
}

func (s *Store) CreateWithOutbox(ctx context.Context, r *Restaurant, env EventEnvelope) error {
	cuisines, location, hours, err := marshalParts(r)
	if err != nil {
		return err
	}
	payload, err := json.Marshal(env)
	if err != nil {
		return err
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	_, err = tx.Exec(ctx, `
INSERT INTO restaurants (
  restaurant_id, tenant_id, name, region, status, cuisines_json, timezone, country_code,
  location_json, hours_json, created_at, updated_at
) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)`,
		r.RestaurantID, r.TenantID, r.Name, r.Region, r.Status, cuisines, r.Timezone, r.CountryCode,
		location, hours, r.CreatedAt, r.UpdatedAt,
	)
	if err != nil {
		return fmt.Errorf("insert restaurant: %w", err)
	}
	_, err = tx.Exec(ctx, `
INSERT INTO restaurant_outbox (event_id, event_type, topic, partition_key, payload_json)
VALUES ($1,$2,$3,$4,$5)`,
		env.EventID, env.EventType, "restaurants.events", r.Region, payload,
	)
	if err != nil {
		return fmt.Errorf("insert outbox: %w", err)
	}
	return tx.Commit(ctx)
}

func (s *Store) Get(ctx context.Context, restaurantID string) (*Restaurant, error) {
	row := s.pool.QueryRow(ctx, `
SELECT restaurant_id, tenant_id, name, region, status, cuisines_json, timezone, country_code,
       location_json, hours_json, created_at, updated_at
FROM restaurants WHERE restaurant_id = $1`, restaurantID)
	return scanRestaurant(row)
}

func (s *Store) List(ctx context.Context, tenantID, region, city, cuisine string) ([]Restaurant, error) {
	q := `
SELECT restaurant_id, tenant_id, name, region, status, cuisines_json, timezone, country_code,
       location_json, hours_json, created_at, updated_at
FROM restaurants WHERE 1=1`
	args := make([]any, 0, 4)
	n := 1
	if tenantID != "" {
		q += fmt.Sprintf(" AND tenant_id = $%d", n)
		args = append(args, tenantID)
		n++
	}
	if region != "" {
		q += fmt.Sprintf(" AND region = $%d", n)
		args = append(args, region)
		n++
	}
	if city != "" {
		q += fmt.Sprintf(" AND location_json->>'city' ILIKE $%d", n)
		args = append(args, city)
		n++
	}
	if cuisine != "" {
		q += fmt.Sprintf(" AND cuisines_json ? $%d", n)
		args = append(args, cuisine)
	}
	q += " ORDER BY name ASC LIMIT 200"

	rows, err := s.pool.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Restaurant
	for rows.Next() {
		r, err := scanRestaurant(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *r)
	}
	return out, rows.Err()
}

func (s *Store) UpdateWithOutbox(ctx context.Context, r *Restaurant, env EventEnvelope) error {
	cuisines, location, hours, err := marshalParts(r)
	if err != nil {
		return err
	}
	payload, err := json.Marshal(env)
	if err != nil {
		return err
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	tag, err := tx.Exec(ctx, `
UPDATE restaurants SET
  name = $1, status = $2, cuisines_json = $3, timezone = $4, country_code = $5,
  location_json = $6, hours_json = $7, updated_at = $8
WHERE restaurant_id = $9`,
		r.Name, r.Status, cuisines, r.Timezone, r.CountryCode, location, hours, r.UpdatedAt, r.RestaurantID,
	)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	_, err = tx.Exec(ctx, `
INSERT INTO restaurant_outbox (event_id, event_type, topic, partition_key, payload_json)
VALUES ($1,$2,$3,$4,$5)`,
		env.EventID, env.EventType, "restaurants.events", r.Region, payload,
	)
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *Store) ListUnpublishedOutbox(ctx context.Context, limit int) ([]OutboxRow, error) {
	rows, err := s.pool.Query(ctx, `
SELECT id, event_id, event_type, topic, partition_key, payload_json, created_at, published_at
FROM restaurant_outbox WHERE published_at IS NULL ORDER BY id ASC LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []OutboxRow
	for rows.Next() {
		var r OutboxRow
		if err := rows.Scan(&r.ID, &r.EventID, &r.EventType, &r.Topic, &r.PartitionKey, &r.PayloadJSON, &r.CreatedAt, &r.PublishedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) MarkOutboxPublished(ctx context.Context, id int64) error {
	_, err := s.pool.Exec(ctx, `UPDATE restaurant_outbox SET published_at = now() WHERE id = $1`, id)
	return err
}

func marshalParts(r *Restaurant) (cuisines, location, hours []byte, err error) {
	if r.Cuisines == nil {
		r.Cuisines = []string{}
	}
	if r.Hours == nil {
		r.Hours = []OpeningHours{}
	}
	cuisines, err = json.Marshal(r.Cuisines)
	if err != nil {
		return
	}
	location, err = json.Marshal(r.Location)
	if err != nil {
		return
	}
	hours, err = json.Marshal(r.Hours)
	return
}

type scannable interface {
	Scan(dest ...any) error
}

func scanRestaurant(row scannable) (*Restaurant, error) {
	var r Restaurant
	var cuisines, location, hours []byte
	err := row.Scan(
		&r.RestaurantID, &r.TenantID, &r.Name, &r.Region, &r.Status, &cuisines, &r.Timezone, &r.CountryCode,
		&location, &hours, &r.CreatedAt, &r.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(cuisines, &r.Cuisines); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(location, &r.Location); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(hours, &r.Hours); err != nil {
		return nil, err
	}
	return &r, nil
}
