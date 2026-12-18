package order

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
)

const idempotencyTTL = 24 * time.Hour

// IdempotencyStore caches POST /orders responses by Idempotency-Key.
type IdempotencyStore interface {
	Get(ctx context.Context, key string) (body []byte, statusCode int, ok bool, err error)
	Put(ctx context.Context, key string, statusCode int, body []byte) error
}

// RedisIdempotency stores response bodies in Redis with a 24h TTL.
type RedisIdempotency struct {
	client *redis.Client
	prefix string
}

func NewRedisIdempotency(client *redis.Client) *RedisIdempotency {
	return &RedisIdempotency{client: client, prefix: "order:idem:"}
}

func (r *RedisIdempotency) Get(ctx context.Context, key string) ([]byte, int, bool, error) {
	vals, err := r.client.HGetAll(ctx, r.prefix+key).Result()
	if err != nil {
		return nil, 0, false, err
	}
	if len(vals) == 0 {
		return nil, 0, false, nil
	}
	var code int
	_, _ = fmt.Sscanf(vals["status"], "%d", &code)
	return []byte(vals["body"]), code, true, nil
}

func (r *RedisIdempotency) Put(ctx context.Context, key string, statusCode int, body []byte) error {
	k := r.prefix + key
	pipe := r.client.TxPipeline()
	pipe.HSet(ctx, k, map[string]interface{}{
		"status": statusCode,
		"body":   string(body),
	})
	pipe.Expire(ctx, k, idempotencyTTL)
	_, err := pipe.Exec(ctx)
	return err
}

// MemoryIdempotency is an in-process store for unit tests.
type MemoryIdempotency struct {
	mu   sync.Mutex
	data map[string]idemEntry
}

type idemEntry struct {
	status int
	body   []byte
}

func NewMemoryIdempotency() *MemoryIdempotency {
	return &MemoryIdempotency{data: make(map[string]idemEntry)}
}

func (m *MemoryIdempotency) Get(_ context.Context, key string) ([]byte, int, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	e, ok := m.data[key]
	if !ok {
		return nil, 0, false, nil
	}
	out := make([]byte, len(e.body))
	copy(out, e.body)
	return out, e.status, true, nil
}

func (m *MemoryIdempotency) Put(_ context.Context, key string, statusCode int, body []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	cp := make([]byte, len(body))
	copy(cp, body)
	m.data[key] = idemEntry{status: statusCode, body: cp}
	return nil
}
