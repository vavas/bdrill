-- +goose Up
ALTER TABLE orders ADD COLUMN IF NOT EXISTS pickup_json JSONB;

-- +goose Down
ALTER TABLE orders DROP COLUMN IF EXISTS pickup_json;
