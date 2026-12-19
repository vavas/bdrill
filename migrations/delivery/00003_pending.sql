-- +goose Up
CREATE TABLE IF NOT EXISTS delivery_pending (
  order_id      TEXT PRIMARY KEY,
  request_json  JSONB NOT NULL,
  created_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE IF EXISTS delivery_pending;
