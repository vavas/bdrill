package menu

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	ErrNotFound       = errors.New("not found")
	ErrInvalidRequest = errors.New("invalid request")
)

// Store is the Postgres repository.
type Store struct {
	pool *pgxpool.Pool
}

func NewStore(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool}
}

func (s *Store) EnsureSchema(ctx context.Context) error {
	_, err := s.pool.Exec(ctx, `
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
`)
	return err
}

func (s *Store) CreateMenuWithOutbox(ctx context.Context, m *Menu, env EventEnvelope) error {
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
INSERT INTO menus (menu_id, restaurant_id, tenant_id, name, currency, created_at, updated_at)
VALUES ($1,$2,$3,$4,$5,$6,$7)`,
		m.MenuID, m.RestaurantID, m.TenantID, m.Name, m.Currency, m.CreatedAt, m.UpdatedAt,
	)
	if err != nil {
		return fmt.Errorf("insert menu: %w", err)
	}
	for _, cat := range m.Categories {
		_, err = tx.Exec(ctx, `
INSERT INTO menu_categories (category_id, menu_id, restaurant_id, name, sort_order)
VALUES ($1,$2,$3,$4,$5)`,
			cat.CategoryID, m.MenuID, m.RestaurantID, cat.Name, cat.SortOrder,
		)
		if err != nil {
			return err
		}
	}
	if err := insertOutbox(tx, ctx, env, m.RestaurantID, payload); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *Store) GetMenu(ctx context.Context, menuID string) (*Menu, error) {
	row := s.pool.QueryRow(ctx, `
SELECT menu_id, restaurant_id, tenant_id, name, currency, created_at, updated_at
FROM menus WHERE menu_id = $1`, menuID)
	m, err := scanMenuHeader(row)
	if err != nil {
		return nil, err
	}
	return s.hydrateMenu(ctx, m)
}

func (s *Store) GetMenuByRestaurant(ctx context.Context, restaurantID string) (*Menu, error) {
	row := s.pool.QueryRow(ctx, `
SELECT menu_id, restaurant_id, tenant_id, name, currency, created_at, updated_at
FROM menus WHERE restaurant_id = $1 ORDER BY created_at ASC LIMIT 1`, restaurantID)
	m, err := scanMenuHeader(row)
	if err != nil {
		return nil, err
	}
	return s.hydrateMenu(ctx, m)
}

func (s *Store) ListMenus(ctx context.Context, restaurantID string) ([]Menu, error) {
	rows, err := s.pool.Query(ctx, `
SELECT menu_id, restaurant_id, tenant_id, name, currency, created_at, updated_at
FROM menus WHERE restaurant_id = $1 ORDER BY created_at ASC`, restaurantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var headers []*Menu
	for rows.Next() {
		m, err := scanMenuHeader(rows)
		if err != nil {
			return nil, err
		}
		headers = append(headers, m)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := make([]Menu, 0, len(headers))
	for _, h := range headers {
		full, err := s.hydrateMenu(ctx, h)
		if err != nil {
			return nil, err
		}
		out = append(out, *full)
	}
	return out, nil
}

func (s *Store) AddItemWithOutbox(ctx context.Context, item *MenuItem, env EventEnvelope) error {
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
INSERT INTO menu_items (item_id, menu_id, category_id, restaurant_id, name, description, unit_price, available, stop_listed, sort_order)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`,
		item.ItemID, item.MenuID, item.CategoryID, item.RestaurantID, item.Name, item.Description,
		item.UnitPrice, item.Available, item.StopListed, item.SortOrder,
	)
	if err != nil {
		return err
	}
	for _, mod := range item.Modifiers {
		_, err = tx.Exec(ctx, `
INSERT INTO menu_modifiers (modifier_id, item_id, restaurant_id, name, price_delta, available)
VALUES ($1,$2,$3,$4,$5,$6)`,
			mod.ModifierID, item.ItemID, item.RestaurantID, mod.Name, mod.PriceDelta, mod.Available,
		)
		if err != nil {
			return err
		}
	}
	_, err = tx.Exec(ctx, `UPDATE menus SET updated_at = $1 WHERE menu_id = $2`, time.Now().UTC(), item.MenuID)
	if err != nil {
		return err
	}
	if err := insertOutbox(tx, ctx, env, item.RestaurantID, payload); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *Store) UpdateItemWithOutbox(ctx context.Context, item *MenuItem, env EventEnvelope) error {
	payload, err := json.Marshal(env)
	if err != nil {
		return err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	tag, err := tx.Exec(ctx, `
UPDATE menu_items SET name=$1, description=$2, unit_price=$3, available=$4, stop_listed=$5
WHERE item_id=$6 AND menu_id=$7`,
		item.Name, item.Description, item.UnitPrice, item.Available, item.StopListed, item.ItemID, item.MenuID,
	)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	_, _ = tx.Exec(ctx, `UPDATE menus SET updated_at = $1 WHERE menu_id = $2`, time.Now().UTC(), item.MenuID)
	if err := insertOutbox(tx, ctx, env, item.RestaurantID, payload); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *Store) DeleteItemWithOutbox(ctx context.Context, menuID, itemID, restaurantID string, env EventEnvelope) error {
	payload, err := json.Marshal(env)
	if err != nil {
		return err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	tag, err := tx.Exec(ctx, `DELETE FROM menu_items WHERE item_id=$1 AND menu_id=$2`, itemID, menuID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	_, _ = tx.Exec(ctx, `UPDATE menus SET updated_at = $1 WHERE menu_id = $2`, time.Now().UTC(), menuID)
	if err := insertOutbox(tx, ctx, env, restaurantID, payload); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *Store) GetItem(ctx context.Context, itemID string) (*MenuItem, error) {
	row := s.pool.QueryRow(ctx, `
SELECT item_id, menu_id, category_id, restaurant_id, name, description, unit_price, available, stop_listed, sort_order
FROM menu_items WHERE item_id = $1`, itemID)
	item, err := scanItem(row)
	if err != nil {
		return nil, err
	}
	mods, err := s.loadModifiers(ctx, item.ItemID)
	if err != nil {
		return nil, err
	}
	item.Modifiers = mods
	return item, nil
}

func (s *Store) ListUnpublishedOutbox(ctx context.Context, limit int) ([]OutboxRow, error) {
	rows, err := s.pool.Query(ctx, `
SELECT id, event_id, event_type, topic, partition_key, payload_json, created_at, published_at
FROM menu_outbox WHERE published_at IS NULL ORDER BY id ASC LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []OutboxRow
	for rows.Next() {
		var r OutboxRow
		if err := rows.Scan(&r.ID, &r.EventID, &r.EventType, &r.Topic, &r.PartitionKey, &r.PayloadJSON, &r.CreatedAt, &r.PublishedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) MarkOutboxPublished(ctx context.Context, id int64) error {
	_, err := s.pool.Exec(ctx, `UPDATE menu_outbox SET published_at = now() WHERE id = $1`, id)
	return err
}

func (s *Store) hydrateMenu(ctx context.Context, m *Menu) (*Menu, error) {
	catRows, err := s.pool.Query(ctx, `
SELECT category_id, menu_id, name, sort_order FROM menu_categories
WHERE menu_id = $1 ORDER BY sort_order ASC, name ASC`, m.MenuID)
	if err != nil {
		return nil, err
	}
	defer catRows.Close()
	var cats []Category
	for catRows.Next() {
		var c Category
		if err := catRows.Scan(&c.CategoryID, &c.MenuID, &c.Name, &c.SortOrder); err != nil {
			return nil, err
		}
		c.Items = []MenuItem{}
		cats = append(cats, c)
	}
	if err := catRows.Err(); err != nil {
		return nil, err
	}

	itemRows, err := s.pool.Query(ctx, `
SELECT item_id, menu_id, category_id, restaurant_id, name, description, unit_price, available, stop_listed, sort_order
FROM menu_items WHERE menu_id = $1 ORDER BY sort_order ASC, name ASC`, m.MenuID)
	if err != nil {
		return nil, err
	}
	defer itemRows.Close()
	itemsByCat := map[string][]MenuItem{}
	for itemRows.Next() {
		it, err := scanItem(itemRows)
		if err != nil {
			return nil, err
		}
		mods, err := s.loadModifiers(ctx, it.ItemID)
		if err != nil {
			return nil, err
		}
		it.Modifiers = mods
		itemsByCat[it.CategoryID] = append(itemsByCat[it.CategoryID], *it)
	}
	if err := itemRows.Err(); err != nil {
		return nil, err
	}
	for i := range cats {
		cats[i].Items = itemsByCat[cats[i].CategoryID]
		if cats[i].Items == nil {
			cats[i].Items = []MenuItem{}
		}
	}
	m.Categories = cats
	if m.Categories == nil {
		m.Categories = []Category{}
	}
	return m, nil
}

func (s *Store) loadModifiers(ctx context.Context, itemID string) ([]Modifier, error) {
	rows, err := s.pool.Query(ctx, `
SELECT modifier_id, item_id, name, price_delta, available FROM menu_modifiers WHERE item_id = $1`, itemID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Modifier
	for rows.Next() {
		var m Modifier
		if err := rows.Scan(&m.ModifierID, &m.ItemID, &m.Name, &m.PriceDelta, &m.Available); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	if out == nil {
		out = []Modifier{}
	}
	return out, rows.Err()
}

type scannable interface {
	Scan(dest ...any) error
}

func scanMenuHeader(row scannable) (*Menu, error) {
	var m Menu
	err := row.Scan(&m.MenuID, &m.RestaurantID, &m.TenantID, &m.Name, &m.Currency, &m.CreatedAt, &m.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	m.Categories = []Category{}
	return &m, nil
}

func scanItem(row scannable) (*MenuItem, error) {
	var it MenuItem
	err := row.Scan(&it.ItemID, &it.MenuID, &it.CategoryID, &it.RestaurantID, &it.Name, &it.Description, &it.UnitPrice, &it.Available, &it.StopListed, &it.SortOrder)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	it.Modifiers = []Modifier{}
	return &it, nil
}

func insertOutbox(tx pgx.Tx, ctx context.Context, env EventEnvelope, restaurantID string, payload []byte) error {
	_, err := tx.Exec(ctx, `
INSERT INTO menu_outbox (event_id, event_type, topic, partition_key, payload_json)
VALUES ($1,$2,$3,$4,$5)`,
		env.EventID, env.EventType, "menus.events", restaurantID, payload,
	)
	return err
}
