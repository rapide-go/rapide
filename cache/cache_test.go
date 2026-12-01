package cache_test

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rapide-go/rapide/cache"
)

func TestCacheGenericMethodsAndSingleflight(t *testing.T) {
	t.Parallel()

	c := cache.New(cache.NewMemory())
	ctx := t.Context()

	if err := c.Put(ctx, "greeting", "hello", time.Minute); err != nil {
		t.Fatal(err)
	}
	if v, ok := c.Get[string](ctx, "greeting"); !ok || v != "hello" {
		t.Fatalf("expected hello, got %q (ok=%v)", v, ok)
	}
	if !c.Touch(ctx, "greeting", 2*time.Minute) {
		t.Fatal("expected Touch to return true")
	}

	var calls atomic.Int32
	var wg sync.WaitGroup
	for range 10 {
		wg.Go(func() {
			v, err := c.Remember[int](ctx, "computed", time.Minute, func(_ context.Context) (int, error) {
				calls.Add(1)
				time.Sleep(10 * time.Millisecond)
				return 42, nil
			})
			if err != nil || v != 42 {
				t.Errorf("unexpected Remember result: %d (err=%v)", v, err)
			}
		})
	}
	wg.Wait()

	if calls.Load() != 1 {
		t.Fatalf("expected singleflight to coalesce into 1 call, got %d", calls.Load())
	}
}
