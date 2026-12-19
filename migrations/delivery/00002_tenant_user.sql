-- +goose Up
ALTER TABLE couriers ADD COLUMN IF NOT EXISTS tenant_id TEXT NOT NULL DEFAULT '';
CREATE INDEX IF NOT EXISTS couriers_tenant_restaurant_status_idx ON couriers (tenant_id, restaurant_id, status);

ALTER TABLE deliveries ADD COLUMN IF NOT EXISTS user_id TEXT NOT NULL DEFAULT '';
CREATE INDEX IF NOT EXISTS deliveries_user_id_idx ON deliveries (user_id);

-- +goose Down
DROP INDEX IF EXISTS deliveries_user_id_idx;
ALTER TABLE deliveries DROP COLUMN IF EXISTS user_id;
DROP INDEX IF EXISTS couriers_tenant_restaurant_status_idx;
ALTER TABLE couriers DROP COLUMN IF EXISTS tenant_id;
