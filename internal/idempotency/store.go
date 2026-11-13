package idempotency

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
)

// Store suppresses duplicate webhook deliveries.
type Store interface {
	// IsDuplicate atomically marks key as seen and reports whether it was already seen.
	IsDuplicate(ctx context.Context, key string, ttl time.Duration) (bool, error)
	// Release forgets key so a redelivery of the same event is processed again.
	// Used when the event could not be published after being marked.
	Release(ctx context.Context, key string) error
}

// MemoryStore is an in-process idempotency store for tests and local dev.
type MemoryStore struct {
	mu   sync.Mutex
	keys map[string]time.Time
}

func NewMemoryStore() *MemoryStore {
	return &MemoryStore{keys: make(map[string]time.Time)}
}

func (m *MemoryStore) IsDuplicate(ctx context.Context, key string, ttl time.Duration) (bool, error) {
	_ = ctx
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now().UTC()
	if exp, ok := m.keys[key]; ok && exp.After(now) {
		return true, nil
	}
	m.keys[key] = now.Add(ttl)
	return false, nil
}

func (m *MemoryStore) Release(ctx context.Context, key string) error {
	_ = ctx
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.keys, key)
	return nil
}

// RedisStore uses Redis SET NX for distributed deduplication.
type RedisStore struct {
	client *redis.Client
	prefix string
}

func NewRedisStore(client *redis.Client) *RedisStore {
	return &RedisStore{client: client, prefix: "wh:idemp:"}
}

func (r *RedisStore) IsDuplicate(ctx context.Context, key string, ttl time.Duration) (bool, error) {
	ok, err := r.client.SetNX(ctx, r.prefix+key, "1", ttl).Result()
	if err != nil {
		return false, fmt.Errorf("idempotency setnx: %w", err)
	}
	return !ok, nil
}

func (r *RedisStore) Release(ctx context.Context, key string) error {
	if err := r.client.Del(ctx, r.prefix+key).Err(); err != nil {
		return fmt.Errorf("idempotency release: %w", err)
	}
	return nil
}
