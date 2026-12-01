package cache

import (
	"context"
	"time"

	"github.com/rapide-go/rapide/support/singleflight"
)

// Store is the contract implemented by cache backends (Memory, SQLStore, etc.).
type Store interface {
	Get(ctx context.Context, key string) (any, bool)
	Put(ctx context.Context, key string, value any, ttl time.Duration) error
	Delete(ctx context.Context, key string) error
	Flush(ctx context.Context) error
}

// TouchableStore is optionally implemented by stores supporting in-place TTL extension.
type TouchableStore interface {
	Touch(ctx context.Context, key string, ttl time.Duration) bool
}

// Cache is a context-first, zero-global cache client with Go 1.27 generic methods
// and built-in singleflight stampede protection.
type Cache struct {
	store  Store
	flight singleflight.Group[string, any]
}

// New constructs a Cache backed by store (defaults to NewMemory() if nil).
func New(store Store) *Cache {
	if store == nil {
		store = NewMemory()
	}
	return &Cache{store: store}
}

// Store returns the underlying Store backend.
func (c *Cache) Store() Store { return c.store }

// Get fetches a strongly-typed value of type T from the cache.
func (c *Cache) Get[T any](ctx context.Context, key string) (T, bool) {
	var zero T
	raw, ok := c.store.Get(ctx, key)
	if !ok {
		return zero, false
	}
	v, ok := raw.(T)
	return v, ok
}

// Has reports whether key currently exists in the cache.
func (c *Cache) Has(ctx context.Context, key string) bool {
	_, ok := c.store.Get(ctx, key)
	return ok
}

// Put stores value under key for ttl.
func (c *Cache) Put(ctx context.Context, key string, value any, ttl time.Duration) error {
	return c.store.Put(ctx, key, value, ttl)
}

// Delete removes key from the cache.
func (c *Cache) Delete(ctx context.Context, key string) error {
	return c.store.Delete(ctx, key)
}

// Flush clears all entries from the cache.
func (c *Cache) Flush(ctx context.Context) error {
	return c.store.Flush(ctx)
}

// Touch extends key's TTL in place if the backend supports TouchableStore.
func (c *Cache) Touch(ctx context.Context, key string, ttl time.Duration) bool {
	if t, ok := c.store.(TouchableStore); ok {
		return t.Touch(ctx, key, ttl)
	}
	return false
}

// Remember returns the cached value for key if present; otherwise it coalesces concurrent
// misses via singleflight, invokes fn(ctx), stores the result for ttl, and returns it.
func (c *Cache) Remember[T any](ctx context.Context, key string, ttl time.Duration, fn func(context.Context) (T, error)) (T, error) {
	if v, ok := c.Get[T](ctx, key); ok {
		return v, nil
	}

	raw, err := c.flight.Do(key, func() (any, error) {
		if v, ok := c.Get[T](ctx, key); ok {
			return v, nil
		}
		val, err := fn(ctx)
		if err != nil {
			return val, err
		}
		_ = c.store.Put(ctx, key, val, ttl)
		return val, nil
	})
	if err != nil {
		var zero T
		return zero, err
	}
	v, _ := raw.(T)
	return v, nil
}
