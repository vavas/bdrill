-- +goose Up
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

-- +goose Down
DROP TABLE IF EXISTS restaurant_outbox;
DROP TABLE IF EXISTS restaurants;
