package pricing

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Store persists pricing data and the transactional outbox.
type Store struct {
	pool *pgxpool.Pool
}

func NewStore(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool}
}

func (s *Store) EnsureSchema(ctx context.Context) error {
	_, err := s.pool.Exec(ctx, `
CREATE TABLE IF NOT EXISTS prices (
  price_id       TEXT PRIMARY KEY,
  restaurant_id  TEXT NOT NULL,
  item_id        TEXT NOT NULL,
  base_amount    TEXT NOT NULL,
  currency       TEXT NOT NULL,
  active         BOOLEAN NOT NULL DEFAULT true,
  created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX IF NOT EXISTS prices_restaurant_item_active_uidx
  ON prices (restaurant_id, item_id) WHERE active = true;
CREATE INDEX IF NOT EXISTS prices_restaurant_item_idx ON prices (restaurant_id, item_id);

CREATE TABLE IF NOT EXISTS regional_overrides (
  override_id    TEXT PRIMARY KEY,
  restaurant_id  TEXT NOT NULL,
  region         TEXT NOT NULL,
  multiplier     TEXT NOT NULL,
  currency       TEXT NOT NULL,
  created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (restaurant_id, region)
);

CREATE TABLE IF NOT EXISTS promotions (
  promo_id          TEXT PRIMARY KEY,
  restaurant_id     TEXT NOT NULL,
  item_id           TEXT NOT NULL,
  region            TEXT NOT NULL DEFAULT '',
  promo_amount      TEXT NOT NULL DEFAULT '',
  discount_percent  TEXT NOT NULL DEFAULT '',
  starts_at         TIMESTAMPTZ NOT NULL,
  ends_at           TIMESTAMPTZ NOT NULL,
  created_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at        TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS promotions_lookup_idx
  ON promotions (restaurant_id, item_id, starts_at, ends_at);

CREATE TABLE IF NOT EXISTS pricing_outbox (
  id             BIGSERIAL PRIMARY KEY,
  event_id       TEXT NOT NULL UNIQUE,
  event_type     TEXT NOT NULL,
  topic          TEXT NOT NULL,
  partition_key  TEXT NOT NULL,
  payload_json   JSONB NOT NULL,
  created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
  published_at   TIMESTAMPTZ
);
CREATE INDEX IF NOT EXISTS pricing_outbox_unpublished_idx
  ON pricing_outbox (id) WHERE published_at IS NULL;
`)
	return err
}

func (s *Store) UpsertPriceWithOutbox(ctx context.Context, p *Price, env EventEnvelope) error {
	payload, err := json.Marshal(env)
	if err != nil {
		return err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	_, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext($1))`, p.RestaurantID+"|"+p.ItemID)
	if err != nil {
		return err
	}

	// Deactivate prior active rows for same restaurant+item when upserting active price.
	if p.Active {
		_, err = tx.Exec(ctx, `
UPDATE prices SET active=false, updated_at=$3
WHERE restaurant_id=$1 AND item_id=$2 AND active=true AND price_id<>$4`,
			p.RestaurantID, p.ItemID, p.UpdatedAt, p.PriceID)
		if err != nil {
			return err
		}
	}
	_, err = tx.Exec(ctx, `
INSERT INTO prices (price_id, restaurant_id, item_id, base_amount, currency, active, created_at, updated_at)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8)
ON CONFLICT (price_id) DO UPDATE SET
  base_amount=EXCLUDED.base_amount,
  currency=EXCLUDED.currency,
  active=EXCLUDED.active,
  updated_at=EXCLUDED.updated_at`,
		p.PriceID, p.RestaurantID, p.ItemID, p.BaseAmount, p.Currency, p.Active, p.CreatedAt, p.UpdatedAt,
	)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return ErrConflict
		}
		return fmt.Errorf("upsert price: %w", err)
	}
	if err := insertOutbox(ctx, tx, env, p.RestaurantID, payload); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *Store) GetPrice(ctx context.Context, priceID string) (*Price, error) {
	row := s.pool.QueryRow(ctx, `
SELECT price_id, restaurant_id, item_id, base_amount, currency, active, created_at, updated_at
FROM prices WHERE price_id=$1`, priceID)
	return scanPrice(row)
}

func (s *Store) FindActivePrice(ctx context.Context, restaurantID, itemID string) (*Price, error) {
	row := s.pool.QueryRow(ctx, `
SELECT price_id, restaurant_id, item_id, base_amount, currency, active, created_at, updated_at
FROM prices WHERE restaurant_id=$1 AND item_id=$2 AND active=true
ORDER BY updated_at DESC LIMIT 1`, restaurantID, itemID)
	return scanPrice(row)
}

func (s *Store) CreatePromoWithOutbox(ctx context.Context, promo *Promotion, env EventEnvelope) error {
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
INSERT INTO promotions (
  promo_id, restaurant_id, item_id, region, promo_amount, discount_percent,
  starts_at, ends_at, created_at, updated_at
) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`,
		promo.PromoID, promo.RestaurantID, promo.ItemID, promo.Region,
		promo.PromoAmount, promo.DiscountPercent, promo.StartsAt, promo.EndsAt,
		promo.CreatedAt, promo.UpdatedAt,
	)
	if err != nil {
		return fmt.Errorf("insert promo: %w", err)
	}
	if err := insertOutbox(ctx, tx, env, promo.RestaurantID, payload); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *Store) ListActivePromos(ctx context.Context, restaurantID, itemID, region string, at time.Time) ([]Promotion, error) {
	rows, err := s.pool.Query(ctx, `
SELECT promo_id, restaurant_id, item_id, region, promo_amount, discount_percent,
       starts_at, ends_at, created_at, updated_at
FROM promotions
WHERE restaurant_id=$1 AND item_id=$2
  AND starts_at <= $3 AND ends_at >= $3
  AND (region = '' OR region = $4)
ORDER BY created_at DESC`, restaurantID, itemID, at, region)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Promotion
	for rows.Next() {
		p, err := scanPromo(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *p)
	}
	return out, rows.Err()
}

func (s *Store) UpsertOverrideWithOutbox(ctx context.Context, o *RegionalOverride, env EventEnvelope) error {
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
INSERT INTO regional_overrides (override_id, restaurant_id, region, multiplier, currency, created_at, updated_at)
VALUES ($1,$2,$3,$4,$5,$6,$7)
ON CONFLICT (restaurant_id, region) DO UPDATE SET
  override_id=EXCLUDED.override_id,
  multiplier=EXCLUDED.multiplier,
  currency=EXCLUDED.currency,
  updated_at=EXCLUDED.updated_at`,
		o.OverrideID, o.RestaurantID, o.Region, o.Multiplier, o.Currency, o.CreatedAt, o.UpdatedAt,
	)
	if err != nil {
		return fmt.Errorf("upsert override: %w", err)
	}
	if err := insertOutbox(ctx, tx, env, o.RestaurantID, payload); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *Store) GetOverride(ctx context.Context, restaurantID, region string) (*RegionalOverride, error) {
	row := s.pool.QueryRow(ctx, `
SELECT override_id, restaurant_id, region, multiplier, currency, created_at, updated_at
FROM regional_overrides WHERE restaurant_id=$1 AND region=$2`, restaurantID, region)
	return scanOverride(row)
}

func (s *Store) ListUnpublishedOutbox(ctx context.Context, limit int) ([]OutboxRow, error) {
	rows, err := s.pool.Query(ctx, `
SELECT id, event_id, event_type, topic, partition_key, payload_json, created_at, published_at
FROM pricing_outbox WHERE published_at IS NULL ORDER BY id ASC LIMIT $1`, limit)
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

func (s *Store) MarkOutboxPublished(ctx context.Context, id int64) error {
	tag, err := s.pool.Exec(ctx, `UPDATE pricing_outbox SET published_at=now() WHERE id=$1`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func insertOutbox(ctx context.Context, tx pgx.Tx, env EventEnvelope, restaurantID string, payload []byte) error {
	_, err := tx.Exec(ctx, `
INSERT INTO pricing_outbox (event_id, event_type, topic, partition_key, payload_json)
VALUES ($1,$2,$3,$4,$5)`,
		env.EventID, env.EventType, "pricing.events", restaurantID, payload,
	)
	if err != nil {
		return fmt.Errorf("insert outbox: %w", err)
	}
	return nil
}

type scannable interface {
	Scan(dest ...any) error
}

func scanPrice(row scannable) (*Price, error) {
	var p Price
	err := row.Scan(&p.PriceID, &p.RestaurantID, &p.ItemID, &p.BaseAmount, &p.Currency, &p.Active, &p.CreatedAt, &p.UpdatedAt)
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return &p, nil
}

func scanPromo(row scannable) (*Promotion, error) {
	var p Promotion
	err := row.Scan(&p.PromoID, &p.RestaurantID, &p.ItemID, &p.Region, &p.PromoAmount, &p.DiscountPercent,
		&p.StartsAt, &p.EndsAt, &p.CreatedAt, &p.UpdatedAt)
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return &p, nil
}

func scanOverride(row scannable) (*RegionalOverride, error) {
	var o RegionalOverride
	err := row.Scan(&o.OverrideID, &o.RestaurantID, &o.Region, &o.Multiplier, &o.Currency, &o.CreatedAt, &o.UpdatedAt)
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return &o, nil
}
