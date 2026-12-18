-- +goose Up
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

-- +goose Down
DROP TABLE IF EXISTS pricing_outbox;
DROP TABLE IF EXISTS promotions;
DROP TABLE IF EXISTS regional_overrides;
DROP TABLE IF EXISTS prices;
