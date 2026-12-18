-- +goose Up
CREATE TABLE IF NOT EXISTS menus (
  menu_id        TEXT PRIMARY KEY,
  restaurant_id  TEXT NOT NULL,
  tenant_id      TEXT NOT NULL,
  name           TEXT NOT NULL,
  currency       TEXT NOT NULL,
  created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS menus_restaurant_id_idx ON menus (restaurant_id);

CREATE TABLE IF NOT EXISTS menu_categories (
  category_id    TEXT PRIMARY KEY,
  menu_id        TEXT NOT NULL REFERENCES menus(menu_id) ON DELETE CASCADE,
  restaurant_id  TEXT NOT NULL,
  name           TEXT NOT NULL,
  sort_order     INT NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS menu_categories_menu_id_idx ON menu_categories (menu_id);

CREATE TABLE IF NOT EXISTS menu_items (
  item_id        TEXT PRIMARY KEY,
  menu_id        TEXT NOT NULL REFERENCES menus(menu_id) ON DELETE CASCADE,
  category_id    TEXT NOT NULL REFERENCES menu_categories(category_id) ON DELETE CASCADE,
  restaurant_id  TEXT NOT NULL,
  name           TEXT NOT NULL,
  description    TEXT NOT NULL DEFAULT '',
  unit_price     TEXT NOT NULL,
  available      BOOLEAN NOT NULL DEFAULT true,
  stop_listed    BOOLEAN NOT NULL DEFAULT false,
  sort_order     INT NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS menu_items_menu_id_idx ON menu_items (menu_id);
CREATE INDEX IF NOT EXISTS menu_items_restaurant_id_idx ON menu_items (restaurant_id);

CREATE TABLE IF NOT EXISTS menu_modifiers (
  modifier_id    TEXT PRIMARY KEY,
  item_id        TEXT NOT NULL REFERENCES menu_items(item_id) ON DELETE CASCADE,
  restaurant_id  TEXT NOT NULL,
  name           TEXT NOT NULL,
  price_delta    TEXT NOT NULL DEFAULT '0.00',
  available      BOOLEAN NOT NULL DEFAULT true
);
CREATE INDEX IF NOT EXISTS menu_modifiers_item_id_idx ON menu_modifiers (item_id);

CREATE TABLE IF NOT EXISTS menu_outbox (
  id             BIGSERIAL PRIMARY KEY,
  event_id       TEXT NOT NULL UNIQUE,
  event_type     TEXT NOT NULL,
  topic          TEXT NOT NULL,
  partition_key  TEXT NOT NULL,
  payload_json   JSONB NOT NULL,
  created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
  published_at   TIMESTAMPTZ
);
CREATE INDEX IF NOT EXISTS menu_outbox_unpublished_idx
  ON menu_outbox (id) WHERE published_at IS NULL;

-- +goose Down
DROP TABLE IF EXISTS menu_outbox;
DROP TABLE IF EXISTS menu_modifiers;
DROP TABLE IF EXISTS menu_items;
DROP TABLE IF EXISTS menu_categories;
DROP TABLE IF EXISTS menus;
