package cache

import (
	"context"
	"sync"
	"time"
)

type item struct {
	value     any
	expiresAt time.Time
}

// Memory is a thread-safe in-memory cache Store with TTL expiration and periodic eviction.
type Memory struct {
	mu      sync.RWMutex
	data    map[string]item
	stopCh  chan struct{}
	stopped sync.Once
}

func NewMemory() *Memory {
	return &Memory{
		data:   make(map[string]item),
		stopCh: make(chan struct{}),
	}
}

// RunJanitor periodically purges expired keys until ctx is cancelled.
func (m *Memory) RunJanitor(ctx context.Context, interval time.Duration) error {
	if interval <= 0 {
		interval = time.Minute
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-m.stopCh:
			return nil
		case <-ticker.C:
			m.Sweep()
		}
	}
}

// Sweep removes all currently expired entries.
func (m *Memory) Sweep() {
	now := time.Now()
	m.mu.Lock()
	for k, it := range m.data {
		if !it.expiresAt.IsZero() && now.After(it.expiresAt) {
			delete(m.data, k)
		}
	}
	m.mu.Unlock()
}

// Close stops the background janitor and satisfies io.Closer.
func (m *Memory) Close() error {
	m.stopped.Do(func() {
		close(m.stopCh)
	})
	return nil
}

func (m *Memory) Get(ctx context.Context, key string) (any, bool) {
	m.mu.RLock()
	it, ok := m.data[key]
	m.mu.RUnlock()
	if !ok {
		return nil, false
	}
	if !it.expiresAt.IsZero() && time.Now().After(it.expiresAt) {
		_ = m.Delete(ctx, key)
		return nil, false
	}
	return it.value, true
}

func (m *Memory) Put(_ context.Context, key string, value any, ttl time.Duration) error {
	var exp time.Time
	if ttl > 0 {
		exp = time.Now().Add(ttl)
	}
	m.mu.Lock()
	m.data[key] = item{value: value, expiresAt: exp}
	m.mu.Unlock()
	return nil
}

// Touch extends key's expiration in place without copying or decoding the value.
func (m *Memory) Touch(_ context.Context, key string, ttl time.Duration) bool {
	now := time.Now()
	m.mu.Lock()
	defer m.mu.Unlock()
	it, ok := m.data[key]
	if !ok {
		return false
	}
	if !it.expiresAt.IsZero() && now.After(it.expiresAt) {
		delete(m.data, key)
		return false
	}
	if ttl > 0 {
		it.expiresAt = now.Add(ttl)
	} else {
		it.expiresAt = time.Time{}
	}
	m.data[key] = it
	return true
}

func (m *Memory) Delete(_ context.Context, key string) error {
	m.mu.Lock()
	delete(m.data, key)
	m.mu.Unlock()
	return nil
}

func (m *Memory) Flush(_ context.Context) error {
	m.mu.Lock()
	m.data = make(map[string]item)
	m.mu.Unlock()
	return nil
}
