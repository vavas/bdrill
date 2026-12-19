-- +goose Up
CREATE TABLE IF NOT EXISTS delivery_cancelled (
  order_id      TEXT PRIMARY KEY,
  cancelled_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE IF EXISTS delivery_cancelled;
