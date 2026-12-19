-- +goose Up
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

-- +goose Down
DROP TABLE IF EXISTS order_outbox;
DROP TABLE IF EXISTS orders;
