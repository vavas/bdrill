package order

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	ErrNotFound       = errors.New("order not found")
	ErrConflict       = errors.New("invalid status transition")
	ErrInvalidRequest = errors.New("invalid request")
)

// Store persists orders and the transactional outbox.
type Store struct {
	pool *pgxpool.Pool
}

func NewStore(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool}
}

func (s *Store) EnsureSchema(ctx context.Context) error {
	_, err := s.pool.Exec(ctx, `
CREATE TABLE IF NOT EXISTS orders (
  order_id       TEXT PRIMARY KEY,
  tenant_id      TEXT NOT NULL,
  user_id        TEXT NOT NULL,
  restaurant_id  TEXT NOT NULL,
  region         TEXT NOT NULL,
  status         TEXT NOT NULL,
  fulfillment    TEXT NOT NULL,
  currency       TEXT NOT NULL,
  subtotal       TEXT NOT NULL,
  tax            TEXT NOT NULL,
  delivery_fee   TEXT NOT NULL,
  total          TEXT NOT NULL,
  items_json     JSONB NOT NULL,
  dropoff_json   JSONB,
  pickup_json    JSONB,
  created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);
ALTER TABLE orders ADD COLUMN IF NOT EXISTS pickup_json JSONB;
CREATE INDEX IF NOT EXISTS orders_user_id_idx ON orders (user_id);
CREATE INDEX IF NOT EXISTS orders_restaurant_id_idx ON orders (restaurant_id);
CREATE INDEX IF NOT EXISTS orders_status_idx ON orders (status);

CREATE TABLE IF NOT EXISTS order_outbox (
  id             BIGSERIAL PRIMARY KEY,
  event_id       TEXT NOT NULL UNIQUE,
  event_type     TEXT NOT NULL,
  topic          TEXT NOT NULL,
  partition_key  TEXT NOT NULL,
  payload_json   JSONB NOT NULL,
  created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
  published_at   TIMESTAMPTZ
);
CREATE INDEX IF NOT EXISTS order_outbox_unpublished_idx
  ON order_outbox (id) WHERE published_at IS NULL;
`)
	return err
}

// CreateWithOutbox inserts the order and outbox row in one transaction.
func (s *Store) CreateWithOutbox(ctx context.Context, o *Order, env EventEnvelope) error {
	itemsJSON, err := json.Marshal(o.Items)
	if err != nil {
		return err
	}
	var dropoffJSON []byte
	if o.Dropoff != nil {
		dropoffJSON, err = json.Marshal(o.Dropoff)
		if err != nil {
			return err
		}
	}
	var pickupJSON []byte
	if o.Pickup != nil {
		pickupJSON, err = json.Marshal(o.Pickup)
		if err != nil {
			return err
		}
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
INSERT INTO orders (
  order_id, tenant_id, user_id, restaurant_id, region, status, fulfillment,
  currency, subtotal, tax, delivery_fee, total, items_json, dropoff_json, pickup_json, created_at, updated_at
) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17)`,
		o.OrderID, o.TenantID, o.UserID, o.RestaurantID, o.Region, o.Status, o.Fulfillment,
		o.Currency, o.Subtotal, o.Tax, o.DeliveryFee, o.Total, itemsJSON, dropoffJSON, pickupJSON, o.CreatedAt, o.UpdatedAt,
	)
	if err != nil {
		return fmt.Errorf("insert order: %w", err)
	}

	_, err = tx.Exec(ctx, `
INSERT INTO order_outbox (event_id, event_type, topic, partition_key, payload_json)
VALUES ($1,$2,$3,$4,$5)`,
		env.EventID, env.EventType, "orders.events", o.RestaurantID, payload,
	)
	if err != nil {
		return fmt.Errorf("insert outbox: %w", err)
	}
	return tx.Commit(ctx)
}

func (s *Store) Get(ctx context.Context, orderID string) (*Order, error) {
	row := s.pool.QueryRow(ctx, `
SELECT order_id, tenant_id, user_id, restaurant_id, region, status, fulfillment,
       currency, subtotal, tax, delivery_fee, total, items_json, dropoff_json, pickup_json, created_at, updated_at
FROM orders WHERE order_id = $1`, orderID)
	return scanOrder(row)
}

func (s *Store) List(ctx context.Context, userID, restaurantID, status string) ([]Order, error) {
	q := `
SELECT order_id, tenant_id, user_id, restaurant_id, region, status, fulfillment,
       currency, subtotal, tax, delivery_fee, total, items_json, dropoff_json, pickup_json, created_at, updated_at
FROM orders WHERE 1=1`
	args := make([]any, 0, 3)
	n := 1
	if userID != "" {
		q += fmt.Sprintf(" AND user_id = $%d", n)
		args = append(args, userID)
		n++
	}
	if restaurantID != "" {
		q += fmt.Sprintf(" AND restaurant_id = $%d", n)
		args = append(args, restaurantID)
		n++
	}
	if status != "" {
		q += fmt.Sprintf(" AND status = $%d", n)
		args = append(args, status)
	}
	q += " ORDER BY created_at DESC LIMIT 100"

	rows, err := s.pool.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Order
	for rows.Next() {
		o, err := scanOrder(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *o)
	}
	return out, rows.Err()
}

// Transition updates status when the FSM allows it and writes an outbox event.
func (s *Store) Transition(ctx context.Context, orderID, toStatus string, env EventEnvelope) (*Order, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)

	row := tx.QueryRow(ctx, `
SELECT order_id, tenant_id, user_id, restaurant_id, region, status, fulfillment,
       currency, subtotal, tax, delivery_fee, total, items_json, dropoff_json, pickup_json, created_at, updated_at
FROM orders WHERE order_id = $1 FOR UPDATE`, orderID)
	o, err := scanOrder(row)
	if err != nil {
		return nil, err
	}
	if !CanTransition(o.Status, toStatus) {
		return nil, fmt.Errorf("%w: %s → %s", ErrConflict, o.Status, toStatus)
	}

	now := time.Now().UTC()
	_, err = tx.Exec(ctx, `UPDATE orders SET status = $1, updated_at = $2 WHERE order_id = $3`, toStatus, now, orderID)
	if err != nil {
		return nil, err
	}
	o.Status = toStatus
	o.UpdatedAt = now

	payload, err := json.Marshal(env)
	if err != nil {
		return nil, err
	}
	_, err = tx.Exec(ctx, `
INSERT INTO order_outbox (event_id, event_type, topic, partition_key, payload_json)
VALUES ($1,$2,$3,$4,$5)`,
		env.EventID, env.EventType, "orders.events", o.RestaurantID, payload,
	)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return o, nil
}

func (s *Store) ListUnpublishedOutbox(ctx context.Context, limit int) ([]OutboxRow, error) {
	rows, err := s.pool.Query(ctx, `
SELECT id, event_id, event_type, topic, partition_key, payload_json, created_at, published_at
FROM order_outbox WHERE published_at IS NULL ORDER BY id ASC LIMIT $1`, limit)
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
	_, err := s.pool.Exec(ctx, `UPDATE order_outbox SET published_at = now() WHERE id = $1`, id)
	return err
}

type scannable interface {
	Scan(dest ...any) error
}

func scanOrder(row scannable) (*Order, error) {
	var o Order
	var itemsJSON []byte
	var dropoffJSON []byte
	var pickupJSON []byte
	err := row.Scan(
		&o.OrderID, &o.TenantID, &o.UserID, &o.RestaurantID, &o.Region, &o.Status, &o.Fulfillment,
		&o.Currency, &o.Subtotal, &o.Tax, &o.DeliveryFee, &o.Total, &itemsJSON, &dropoffJSON, &pickupJSON, &o.CreatedAt, &o.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(itemsJSON, &o.Items); err != nil {
		return nil, err
	}
	if len(dropoffJSON) > 0 && string(dropoffJSON) != "null" {
		var d Dropoff
		if err := json.Unmarshal(dropoffJSON, &d); err != nil {
			return nil, err
		}
		o.Dropoff = &d
	}
	if len(pickupJSON) > 0 && string(pickupJSON) != "null" {
		var p Dropoff
		if err := json.Unmarshal(pickupJSON, &p); err != nil {
			return nil, err
		}
		o.Pickup = &p
	}
	return &o, nil
}

func (s *Store) CancelFromDeliveryFailure(ctx context.Context, orderID string, env EventEnvelope) (*Order, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)

	row := tx.QueryRow(ctx, `
SELECT order_id, tenant_id, user_id, restaurant_id, region, status, fulfillment,
       currency, subtotal, tax, delivery_fee, total, items_json, dropoff_json, pickup_json, created_at, updated_at
FROM orders WHERE order_id = $1 FOR UPDATE`, orderID)
	o, err := scanOrder(row)
	if err != nil {
		return nil, err
	}
	if o.Status == StatusCancelled || o.Status == StatusDelivered {
		return o, nil
	}
	if !CanFailFromDelivery(o.Status) && !CanTransition(o.Status, StatusCancelled) {
		return nil, fmt.Errorf("%w: %s → %s", ErrConflict, o.Status, StatusCancelled)
	}

	now := time.Now().UTC()
	_, err = tx.Exec(ctx, `UPDATE orders SET status = $1, updated_at = $2 WHERE order_id = $3`, StatusCancelled, now, orderID)
	if err != nil {
		return nil, err
	}
	o.Status = StatusCancelled
	o.UpdatedAt = now

	payload, err := json.Marshal(env)
	if err != nil {
		return nil, err
	}
	_, err = tx.Exec(ctx, `
INSERT INTO order_outbox (event_id, event_type, topic, partition_key, payload_json)
VALUES ($1,$2,$3,$4,$5)`,
		env.EventID, env.EventType, "orders.events", o.RestaurantID, payload,
	)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return o, nil
}
