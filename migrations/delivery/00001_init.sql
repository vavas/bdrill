-- +goose Up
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
CREATE INDEX IF NOT EXISTS deliveries_restaurant_id_idx ON deliveries (restaurant_id);
CREATE INDEX IF NOT EXISTS deliveries_status_idx ON deliveries (status);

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

-- +goose Down
DROP TABLE IF EXISTS delivery_outbox;
DROP TABLE IF EXISTS deliveries;
DROP TABLE IF EXISTS couriers;
