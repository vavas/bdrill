package delivery

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Store persists deliveries, couriers, and the transactional outbox.
type Store struct {
	pool *pgxpool.Pool
}

func NewStore(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool}
}

func (s *Store) EnsureSchema(ctx context.Context) error {
	_, err := s.pool.Exec(ctx, `
CREATE TABLE IF NOT EXISTS couriers (
  courier_id     TEXT PRIMARY KEY,
  tenant_id      TEXT NOT NULL DEFAULT '',
  name           TEXT NOT NULL,
  phone          TEXT NOT NULL,
  status         TEXT NOT NULL,
  restaurant_id  TEXT NOT NULL,
  lat            DOUBLE PRECISION NOT NULL,
  lng            DOUBLE PRECISION NOT NULL,
  created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);
ALTER TABLE couriers ADD COLUMN IF NOT EXISTS tenant_id TEXT NOT NULL DEFAULT '';
CREATE INDEX IF NOT EXISTS couriers_restaurant_status_idx ON couriers (restaurant_id, status);
CREATE INDEX IF NOT EXISTS couriers_tenant_restaurant_status_idx ON couriers (tenant_id, restaurant_id, status);

CREATE TABLE IF NOT EXISTS deliveries (
  delivery_id    TEXT PRIMARY KEY,
  order_id       TEXT NOT NULL UNIQUE,
  tenant_id      TEXT NOT NULL,
  user_id        TEXT NOT NULL DEFAULT '',
  restaurant_id  TEXT NOT NULL,
  region         TEXT NOT NULL,
  courier_id     TEXT,
  status         TEXT NOT NULL,
  pickup_json    JSONB NOT NULL,
  dropoff_json   JSONB NOT NULL,
  eta_seconds    INT NOT NULL DEFAULT 0,
  zone_radius_m  DOUBLE PRECISION NOT NULL DEFAULT 15000,
  created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);
ALTER TABLE deliveries ADD COLUMN IF NOT EXISTS user_id TEXT NOT NULL DEFAULT '';
CREATE INDEX IF NOT EXISTS deliveries_restaurant_id_idx ON deliveries (restaurant_id);
CREATE INDEX IF NOT EXISTS deliveries_status_idx ON deliveries (status);
CREATE INDEX IF NOT EXISTS deliveries_user_id_idx ON deliveries (user_id);

CREATE TABLE IF NOT EXISTS delivery_outbox (
  id             BIGSERIAL PRIMARY KEY,
  event_id       TEXT NOT NULL UNIQUE,
  event_type     TEXT NOT NULL,
  topic          TEXT NOT NULL,
  partition_key  TEXT NOT NULL,
  payload_json   JSONB NOT NULL,
  created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
  published_at   TIMESTAMPTZ
);
CREATE INDEX IF NOT EXISTS delivery_outbox_unpublished_idx
  ON delivery_outbox (id) WHERE published_at IS NULL;

CREATE TABLE IF NOT EXISTS delivery_pending (
  order_id      TEXT PRIMARY KEY,
  request_json  JSONB NOT NULL,
  created_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS delivery_cancelled (
  order_id      TEXT PRIMARY KEY,
  cancelled_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
`)
	return err
}

func (s *Store) CreateDeliveryWithOutbox(ctx context.Context, d *Delivery, env EventEnvelope) error {
	pickupJSON, err := json.Marshal(d.Pickup)
	if err != nil {
		return err
	}
	dropoffJSON, err := json.Marshal(d.Dropoff)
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

	var courier any
	if d.CourierID != "" {
		courier = d.CourierID
	}
	_, err = tx.Exec(ctx, `
INSERT INTO deliveries (
  delivery_id, order_id, tenant_id, user_id, restaurant_id, region, courier_id, status,
  pickup_json, dropoff_json, eta_seconds, zone_radius_m, created_at, updated_at
) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14)`,
		d.DeliveryID, d.OrderID, d.TenantID, d.UserID, d.RestaurantID, d.Region, courier, d.Status,
		pickupJSON, dropoffJSON, d.ETASeconds, d.ZoneRadiusM, d.CreatedAt, d.UpdatedAt,
	)
	if err != nil {
		return fmt.Errorf("insert delivery: %w", err)
	}
	_, err = tx.Exec(ctx, `
INSERT INTO delivery_outbox (event_id, event_type, topic, partition_key, payload_json)
VALUES ($1,$2,$3,$4,$5)`,
		env.EventID, env.EventType, "delivery.events", d.RestaurantID, payload,
	)
	if err != nil {
		return fmt.Errorf("insert outbox: %w", err)
	}
	return tx.Commit(ctx)
}

func (s *Store) UpdateDeliveryWithOutboxIfStatus(ctx context.Context, d *Delivery, env EventEnvelope, fromStatus string) error {
	pickupJSON, err := json.Marshal(d.Pickup)
	if err != nil {
		return err
	}
	dropoffJSON, err := json.Marshal(d.Dropoff)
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

	var courier any
	if d.CourierID != "" {
		courier = d.CourierID
	}
	tag, err := tx.Exec(ctx, `
UPDATE deliveries SET
  courier_id=$2, status=$3, pickup_json=$4, dropoff_json=$5,
  eta_seconds=$6, zone_radius_m=$7, updated_at=$8
WHERE delivery_id=$1 AND status=$9`,
		d.DeliveryID, courier, d.Status, pickupJSON, dropoffJSON,
		d.ETASeconds, d.ZoneRadiusM, d.UpdatedAt, fromStatus,
	)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrConflict
	}
	_, err = tx.Exec(ctx, `
INSERT INTO delivery_outbox (event_id, event_type, topic, partition_key, payload_json)
VALUES ($1,$2,$3,$4,$5)`,
		env.EventID, env.EventType, "delivery.events", d.RestaurantID, payload,
	)
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *Store) HasActiveDeliveryForCourier(ctx context.Context, courierID string) (bool, error) {
	var n int
	err := s.pool.QueryRow(ctx, `
SELECT COUNT(*) FROM deliveries
WHERE courier_id=$1 AND status IN ('assigned','picked_up','out_for_delivery')`, courierID).Scan(&n)
	if err != nil {
		return false, err
	}
	return n > 0, nil
}

func (s *Store) ClaimCourierBusy(ctx context.Context, courierID string, now time.Time) error {
	tag, err := s.pool.Exec(ctx, `
UPDATE couriers SET status=$2, updated_at=$3
WHERE courier_id=$1 AND status=$4`,
		courierID, CourierBusy, now, CourierAvailable,
	)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrConflict
	}
	return nil
}

func (s *Store) ReleaseCourierIfIdle(ctx context.Context, courierID string, now time.Time) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err := releaseCourierBusyIfIdle(ctx, tx, courierID, now); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

type dbTx interface {
	Exec(ctx context.Context, sql string, arguments ...any) (pgconn.CommandTag, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

func lockCourier(ctx context.Context, tx dbTx, courierID string) (string, error) {
	var status string
	err := tx.QueryRow(ctx, `SELECT status FROM couriers WHERE courier_id=$1 FOR UPDATE`, courierID).Scan(&status)
	if err != nil {
		if err == pgx.ErrNoRows {
			return "", ErrNotFound
		}
		return "", err
	}
	return status, nil
}

func releaseCourierBusyIfIdle(ctx context.Context, tx dbTx, courierID string, now time.Time) error {
	status, err := lockCourier(ctx, tx, courierID)
	if err != nil {
		if err == ErrNotFound {
			return nil
		}
		return err
	}
	if status != CourierBusy {
		return nil
	}
	var n int
	if err := tx.QueryRow(ctx, `
SELECT COUNT(*) FROM deliveries
WHERE courier_id=$1 AND status IN ('assigned','picked_up','out_for_delivery')`, courierID).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return nil
	}
	_, err = tx.Exec(ctx, `
UPDATE couriers SET status=$2, updated_at=$3
WHERE courier_id=$1 AND status=$4`,
		courierID, CourierAvailable, now, CourierBusy,
	)
	return err
}

func (s *Store) PatchCourierIfIdle(ctx context.Context, courierID, fromStatus string, next *Courier) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	var current string
	err = tx.QueryRow(ctx, `SELECT status FROM couriers WHERE courier_id=$1 FOR UPDATE`, courierID).Scan(&current)
	if err != nil {
		if err == pgx.ErrNoRows {
			return ErrNotFound
		}
		return err
	}
	if current != fromStatus {
		return ErrConflict
	}
	if next.Status == CourierAvailable || next.Status == CourierOffline {
		var n int
		if err := tx.QueryRow(ctx, `
SELECT COUNT(*) FROM deliveries
WHERE courier_id=$1 AND status IN ('assigned','picked_up','out_for_delivery')`, courierID).Scan(&n); err != nil {
			return err
		}
		if n > 0 {
			return fmt.Errorf("%w: courier has an active delivery", ErrConflict)
		}
	}
	tag, err := tx.Exec(ctx, `
UPDATE couriers SET name=$2, phone=$3, status=$4, restaurant_id=$5, lat=$6, lng=$7, updated_at=$8
WHERE courier_id=$1 AND status=$9`,
		courierID, next.Name, next.Phone, next.Status, next.RestaurantID, next.Lat, next.Lng, next.UpdatedAt, fromStatus,
	)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrConflict
	}
	return tx.Commit(ctx)
}

func (s *Store) AssignCreateAtomic(ctx context.Context, d *Delivery, courierID string, env EventEnvelope, now time.Time) error {
	pickupJSON, err := json.Marshal(d.Pickup)
	if err != nil {
		return err
	}
	dropoffJSON, err := json.Marshal(d.Dropoff)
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

	status, err := lockCourier(ctx, tx, courierID)
	if err != nil {
		return err
	}
	if status != CourierAvailable {
		return ErrConflict
	}
	tag, err := tx.Exec(ctx, `
UPDATE couriers SET status=$2, updated_at=$3
WHERE courier_id=$1 AND status=$4`,
		courierID, CourierBusy, now, CourierAvailable,
	)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrConflict
	}

	_, err = tx.Exec(ctx, `
INSERT INTO deliveries (
  delivery_id, order_id, tenant_id, user_id, restaurant_id, region, courier_id, status,
  pickup_json, dropoff_json, eta_seconds, zone_radius_m, created_at, updated_at
) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14)`,
		d.DeliveryID, d.OrderID, d.TenantID, d.UserID, d.RestaurantID, d.Region, courierID, d.Status,
		pickupJSON, dropoffJSON, d.ETASeconds, d.ZoneRadiusM, d.CreatedAt, d.UpdatedAt,
	)
	if err != nil {
		return fmt.Errorf("insert delivery: %w", err)
	}
	_, err = tx.Exec(ctx, `
INSERT INTO delivery_outbox (event_id, event_type, topic, partition_key, payload_json)
VALUES ($1,$2,$3,$4,$5)`,
		env.EventID, env.EventType, "delivery.events", d.RestaurantID, payload,
	)
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *Store) AssignUpdateAtomic(ctx context.Context, d *Delivery, fromStatus, newCourierID, prevCourierID string, env EventEnvelope, now time.Time) error {
	pickupJSON, err := json.Marshal(d.Pickup)
	if err != nil {
		return err
	}
	dropoffJSON, err := json.Marshal(d.Dropoff)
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

	if err := lockCouriersInOrder(ctx, tx, newCourierID, prevCourierID); err != nil {
		return err
	}
	if newCourierID != prevCourierID {
		tag, err := tx.Exec(ctx, `
UPDATE couriers SET status=$2, updated_at=$3
WHERE courier_id=$1 AND status=$4`,
			newCourierID, CourierBusy, now, CourierAvailable,
		)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrConflict
		}
	}

	tag, err := tx.Exec(ctx, `
UPDATE deliveries SET
  courier_id=$2, status=$3, pickup_json=$4, dropoff_json=$5,
  eta_seconds=$6, zone_radius_m=$7, updated_at=$8
WHERE delivery_id=$1 AND status=$9`,
		d.DeliveryID, newCourierID, d.Status, pickupJSON, dropoffJSON,
		d.ETASeconds, d.ZoneRadiusM, d.UpdatedAt, fromStatus,
	)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrConflict
	}
	_, err = tx.Exec(ctx, `
INSERT INTO delivery_outbox (event_id, event_type, topic, partition_key, payload_json)
VALUES ($1,$2,$3,$4,$5)`,
		env.EventID, env.EventType, "delivery.events", d.RestaurantID, payload,
	)
	if err != nil {
		return err
	}
	if prevCourierID != "" && prevCourierID != newCourierID {
		if err := releaseCourierBusyIfIdle(ctx, tx, prevCourierID, now); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

func (s *Store) TerminateAndRelease(ctx context.Context, d *Delivery, env EventEnvelope, fromStatus string, now time.Time) error {
	pickupJSON, err := json.Marshal(d.Pickup)
	if err != nil {
		return err
	}
	dropoffJSON, err := json.Marshal(d.Dropoff)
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

	if d.CourierID != "" {
		if _, err := lockCourier(ctx, tx, d.CourierID); err != nil && err != ErrNotFound {
			return err
		}
	}

	var courier any
	if d.CourierID != "" {
		courier = d.CourierID
	}
	tag, err := tx.Exec(ctx, `
UPDATE deliveries SET
  courier_id=$2, status=$3, pickup_json=$4, dropoff_json=$5,
  eta_seconds=$6, zone_radius_m=$7, updated_at=$8
WHERE delivery_id=$1 AND status=$9`,
		d.DeliveryID, courier, d.Status, pickupJSON, dropoffJSON,
		d.ETASeconds, d.ZoneRadiusM, d.UpdatedAt, fromStatus,
	)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrConflict
	}
	_, err = tx.Exec(ctx, `
INSERT INTO delivery_outbox (event_id, event_type, topic, partition_key, payload_json)
VALUES ($1,$2,$3,$4,$5)`,
		env.EventID, env.EventType, "delivery.events", d.RestaurantID, payload,
	)
	if err != nil {
		return err
	}
	if d.CourierID != "" {
		if err := releaseCourierBusyIfIdle(ctx, tx, d.CourierID, now); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

func lockCouriersInOrder(ctx context.Context, tx dbTx, a, b string) error {
	ids := []string{a}
	if b != "" && b != a {
		ids = append(ids, b)
	}
	if len(ids) == 2 && ids[1] < ids[0] {
		ids[0], ids[1] = ids[1], ids[0]
	}
	for _, id := range ids {
		if id == "" {
			continue
		}
		if _, err := lockCourier(ctx, tx, id); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) GetDelivery(ctx context.Context, deliveryID string) (*Delivery, error) {
	row := s.pool.QueryRow(ctx, `
SELECT delivery_id, order_id, tenant_id, user_id, restaurant_id, region, COALESCE(courier_id,''),
       status, pickup_json, dropoff_json, eta_seconds, zone_radius_m, created_at, updated_at
FROM deliveries WHERE delivery_id=$1`, deliveryID)
	return scanDelivery(row)
}

func (s *Store) GetDeliveryByOrder(ctx context.Context, orderID string) (*Delivery, error) {
	row := s.pool.QueryRow(ctx, `
SELECT delivery_id, order_id, tenant_id, user_id, restaurant_id, region, COALESCE(courier_id,''),
       status, pickup_json, dropoff_json, eta_seconds, zone_radius_m, created_at, updated_at
FROM deliveries WHERE order_id=$1`, orderID)
	return scanDelivery(row)
}

func (s *Store) CreateCourier(ctx context.Context, c *Courier) error {
	_, err := s.pool.Exec(ctx, `
INSERT INTO couriers (courier_id, tenant_id, name, phone, status, restaurant_id, lat, lng, created_at, updated_at)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`,
		c.CourierID, c.TenantID, c.Name, c.Phone, c.Status, c.RestaurantID, c.Lat, c.Lng, c.CreatedAt, c.UpdatedAt,
	)
	return err
}

func (s *Store) GetCourier(ctx context.Context, courierID string) (*Courier, error) {
	row := s.pool.QueryRow(ctx, `
SELECT courier_id, tenant_id, name, phone, status, restaurant_id, lat, lng, created_at, updated_at
FROM couriers WHERE courier_id=$1`, courierID)
	return scanCourier(row)
}

func (s *Store) ListCouriers(ctx context.Context, tenantID, restaurantID, status string) ([]Courier, error) {
	q := `
SELECT courier_id, tenant_id, name, phone, status, restaurant_id, lat, lng, created_at, updated_at
FROM couriers WHERE 1=1`
	args := make([]any, 0, 3)
	n := 1
	if tenantID != "" {
		q += fmt.Sprintf(" AND tenant_id=$%d", n)
		args = append(args, tenantID)
		n++
	}
	if restaurantID != "" {
		q += fmt.Sprintf(" AND restaurant_id=$%d", n)
		args = append(args, restaurantID)
		n++
	}
	if status != "" {
		q += fmt.Sprintf(" AND status=$%d", n)
		args = append(args, status)
	}
	q += " ORDER BY created_at DESC LIMIT 200"
	rows, err := s.pool.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Courier
	for rows.Next() {
		c, err := scanCourier(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *c)
	}
	return out, rows.Err()
}

func (s *Store) UpdateCourier(ctx context.Context, c *Courier) error {
	tag, err := s.pool.Exec(ctx, `
UPDATE couriers SET name=$2, phone=$3, status=$4, restaurant_id=$5, lat=$6, lng=$7, updated_at=$8
WHERE courier_id=$1`,
		c.CourierID, c.Name, c.Phone, c.Status, c.RestaurantID, c.Lat, c.Lng, c.UpdatedAt,
	)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) ListUnpublishedOutbox(ctx context.Context, limit int) ([]OutboxRow, error) {
	rows, err := s.pool.Query(ctx, `
SELECT id, event_id, event_type, topic, partition_key, payload_json, created_at, published_at
FROM delivery_outbox WHERE published_at IS NULL ORDER BY id ASC LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []OutboxRow
	for rows.Next() {
		var row OutboxRow
		if err := rows.Scan(&row.ID, &row.EventID, &row.EventType, &row.Topic, &row.PartitionKey,
			&row.PayloadJSON, &row.CreatedAt, &row.PublishedAt); err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

func (s *Store) UpsertPendingAssignment(ctx context.Context, req CreateDeliveryRequest) error {
	raw, err := json.Marshal(req)
	if err != nil {
		return err
	}
	_, err = s.pool.Exec(ctx, `
INSERT INTO delivery_pending (order_id, request_json)
VALUES ($1,$2)
ON CONFLICT (order_id) DO UPDATE SET request_json=EXCLUDED.request_json`,
		req.OrderID, raw,
	)
	return err
}

func (s *Store) DeletePendingAssignment(ctx context.Context, orderID string) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM delivery_pending WHERE order_id=$1`, orderID)
	return err
}

func (s *Store) ListPendingAssignments(ctx context.Context, limit int) ([]CreateDeliveryRequest, error) {
	q := `SELECT request_json FROM delivery_pending ORDER BY created_at ASC`
	var (
		rows pgx.Rows
		err  error
	)
	if limit > 0 {
		rows, err = s.pool.Query(ctx, q+` LIMIT $1`, limit)
	} else {
		rows, err = s.pool.Query(ctx, q)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []CreateDeliveryRequest
	for rows.Next() {
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		var req CreateDeliveryRequest
		if err := json.Unmarshal(raw, &req); err != nil {
			return nil, err
		}
		out = append(out, req)
	}
	return out, rows.Err()
}

func (s *Store) MarkOrderCancelled(ctx context.Context, orderID string) error {
	_, err := s.pool.Exec(ctx, `
INSERT INTO delivery_cancelled (order_id) VALUES ($1)
ON CONFLICT (order_id) DO NOTHING`, orderID)
	return err
}

func (s *Store) IsOrderCancelled(ctx context.Context, orderID string) (bool, error) {
	var n int
	err := s.pool.QueryRow(ctx, `SELECT COUNT(*) FROM delivery_cancelled WHERE order_id=$1`, orderID).Scan(&n)
	if err != nil {
		return false, err
	}
	return n > 0, nil
}

func (s *Store) MarkOutboxPublished(ctx context.Context, id int64) error {
	tag, err := s.pool.Exec(ctx, `UPDATE delivery_outbox SET published_at=now() WHERE id=$1`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

type scannable interface {
	Scan(dest ...any) error
}

func scanDelivery(row scannable) (*Delivery, error) {
	var d Delivery
	var pickupJSON, dropoffJSON []byte
	err := row.Scan(
		&d.DeliveryID, &d.OrderID, &d.TenantID, &d.UserID, &d.RestaurantID, &d.Region, &d.CourierID,
		&d.Status, &pickupJSON, &dropoffJSON, &d.ETASeconds, &d.ZoneRadiusM, &d.CreatedAt, &d.UpdatedAt,
	)
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if err := json.Unmarshal(pickupJSON, &d.Pickup); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(dropoffJSON, &d.Dropoff); err != nil {
		return nil, err
	}
	return &d, nil
}

func scanCourier(row scannable) (*Courier, error) {
	var c Courier
	err := row.Scan(&c.CourierID, &c.TenantID, &c.Name, &c.Phone, &c.Status, &c.RestaurantID, &c.Lat, &c.Lng, &c.CreatedAt, &c.UpdatedAt)
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return &c, nil
}
