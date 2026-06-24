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
	IsDuplicate(ctx context.Context, key string, ttl time.Duration) (bool, error)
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
