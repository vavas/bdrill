package store

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/vavas/bdrill/internal/models"
)

var (
	ErrNotFound      = errors.New("not found")
	ErrInsufficient  = errors.New("insufficient balance")
	ErrInvalidInput  = errors.New("invalid input")
	ErrEmailConflict = errors.New("email already exists")
)

type Store struct {
	pool *pgxpool.Pool
}

func New(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool}
}

func (s *Store) CreateUser(ctx context.Context, name, email, balance string) (models.User, error) {
	if name == "" || email == "" {
		return models.User{}, ErrInvalidInput
	}
	if balance == "" {
		balance = "0"
	}

	var u models.User
	err := s.pool.QueryRow(ctx, `
		INSERT INTO users (name, email, balance)
		VALUES ($1, $2, $3::numeric)
		RETURNING id, name, email, balance::text, created_at
	`, name, email, balance).Scan(&u.ID, &u.Name, &u.Email, &u.Balance, &u.CreatedAt)
	if err != nil {
		if isUniqueViolation(err) {
			return models.User{}, ErrEmailConflict
		}
		return models.User{}, err
	}
	return u, nil
}

func (s *Store) GetUser(ctx context.Context, id int64) (models.User, error) {
	var u models.User
	err := s.pool.QueryRow(ctx, `
		SELECT id, name, email, balance::text, created_at
		FROM users WHERE id = $1
	`, id).Scan(&u.ID, &u.Name, &u.Email, &u.Balance, &u.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return models.User{}, ErrNotFound
	}
	return u, err
}

func (s *Store) ListProducts(ctx context.Context) ([]models.Product, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, name, price::text, created_at
		FROM products
		ORDER BY id
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var products []models.Product
	for rows.Next() {
		var p models.Product
		if err := rows.Scan(&p.ID, &p.Name, &p.Price, &p.CreatedAt); err != nil {
			return nil, err
		}
		products = append(products, p)
	}
	return products, rows.Err()
}

func (s *Store) CreatePurchase(ctx context.Context, userID, productID int64) (models.Purchase, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return models.Purchase{}, err
	}
	defer tx.Rollback(ctx)

	var price string
	var productName string
	err = tx.QueryRow(ctx, `
		SELECT name, price::text FROM products WHERE id = $1 FOR SHARE
	`, productID).Scan(&productName, &price)
	if errors.Is(err, pgx.ErrNoRows) {
		return models.Purchase{}, fmt.Errorf("%w: product", ErrNotFound)
	}
	if err != nil {
		return models.Purchase{}, err
	}

	var balance string
	err = tx.QueryRow(ctx, `
		SELECT balance::text FROM users WHERE id = $1 FOR UPDATE
	`, userID).Scan(&balance)
	if errors.Is(err, pgx.ErrNoRows) {
		return models.Purchase{}, fmt.Errorf("%w: user", ErrNotFound)
	}
	if err != nil {
		return models.Purchase{}, err
	}

	tag, err := tx.Exec(ctx, `
		UPDATE users
		SET balance = balance - $1::numeric
		WHERE id = $2 AND balance >= $1::numeric
	`, price, userID)
	if err != nil {
		return models.Purchase{}, err
	}
	if tag.RowsAffected() == 0 {
		return models.Purchase{}, ErrInsufficient
	}

	var p models.Purchase
	err = tx.QueryRow(ctx, `
		INSERT INTO purchases (user_id, product_id, amount)
		VALUES ($1, $2, $3::numeric)
		RETURNING id, user_id, product_id, amount::text, created_at
	`, userID, productID, price).Scan(&p.ID, &p.UserID, &p.ProductID, &p.Amount, &p.CreatedAt)
	if err != nil {
		return models.Purchase{}, err
	}
	p.ProductName = productName

	if err := tx.Commit(ctx); err != nil {
		return models.Purchase{}, err
	}
	return p, nil
}

func (s *Store) ListPurchasesByUser(ctx context.Context, userID int64) ([]models.Purchase, string, error) {
	if _, err := s.GetUser(ctx, userID); err != nil {
		return nil, "", err
	}

	rows, err := s.pool.Query(ctx, `
		SELECT p.id, p.user_id, p.product_id, pr.name, p.amount::text, p.created_at
		FROM purchases p
		JOIN products pr ON pr.id = p.product_id
		WHERE p.user_id = $1
		ORDER BY p.created_at DESC
	`, userID)
	if err != nil {
		return nil, "", err
	}
	defer rows.Close()

	purchases := make([]models.Purchase, 0)
	for rows.Next() {
		var p models.Purchase
		if err := rows.Scan(&p.ID, &p.UserID, &p.ProductID, &p.ProductName, &p.Amount, &p.CreatedAt); err != nil {
			return nil, "", err
		}
		purchases = append(purchases, p)
	}
	if err := rows.Err(); err != nil {
		return nil, "", err
	}

	var spent string
	err = s.pool.QueryRow(ctx, `
		SELECT COALESCE(SUM(amount), 0)::text FROM purchases WHERE user_id = $1
	`, userID).Scan(&spent)
	if err != nil {
		return nil, "", err
	}
	return purchases, spent, nil
}

func isUniqueViolation(err error) bool {
	msg := err.Error()
	return strings.Contains(msg, "duplicate key") || strings.Contains(msg, "unique constraint")
}
