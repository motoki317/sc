package sc

import (
	"context"
	"errors"
	"runtime"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"weak"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/motoki317/sc/lru"
	"github.com/motoki317/sc/tq"
)

func TestNewMust(t *testing.T) {
	t.Parallel()

	fn := func(ctx context.Context, s string) (string, error) { return "", nil }

	t.Run("success", func(t *testing.T) {
		t.Parallel()

		_ = NewMust(fn, 0, 0)
	})
	t.Run("fail", func(t *testing.T) {
		t.Parallel()

		assert.Panics(t, func() { NewMust(fn, -1, -1) })
	})
}

func TestNew(t *testing.T) {
	t.Parallel()

	fn := func(ctx context.Context, s string) (string, error) { return "", nil }

	mapCache := mapBackend[string, value[string]]{}
	lruCache := &lru.Cache[string, value[string]]{}
	twoQCache := &tq.Cache[string, value[string]]{}
	for _, tc := range []struct {
		name    string
		opts    []CacheOption
		backend backend[string, value[string]]
		strict  bool
	}{
		{"defaults to map", nil, mapCache, false},
		{"map cache", []CacheOption{WithMapBackend(0)}, mapCache, false},
		{"map cache with capacity", []CacheOption{WithMapBackend(10)}, mapCache, false},
		{"strict map cache", []CacheOption{WithMapBackend(0), EnableStrictCoalescing()}, mapCache, true},
		{"strict map cache with capacity", []CacheOption{WithMapBackend(10), EnableStrictCoalescing()}, mapCache, true},
		{"LRU cache", []CacheOption{WithLRUBackend(10)}, lruCache, false},
		{"strict LRU cache", []CacheOption{WithLRUBackend(10), EnableStrictCoalescing()}, lruCache, true},
		{"2Q cache", []CacheOption{With2QBackend(10)}, twoQCache, false},
		{"strict 2Q cache", []CacheOption{With2QBackend(10), EnableStrictCoalescing()}, twoQCache, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			c, err := New(fn, 0, 0, tc.opts...)
			require.NoError(t, err)
			assert.IsType(t, &Cache[string, string]{}, c)
			assert.IsType(t, tc.backend, c.values)
			assert.Equal(t, tc.strict, c.strictCoalescing)
		})
	}

	for _, tc := range []struct {
		name          string
		loader        replaceFunc[string, string]
		freshFor, ttl time.Duration
		opts          []CacheOption
	}{
		{"invalid backend", fn, 0, 0, []CacheOption{func(c *cacheConfig) { c.backend = -1 }}},
		{"invalid replaceFn", nil, 0, 0, nil},
		{"invalid freshFor", fn, -1, 0, nil},
		{"invalid ttl", fn, 0, -1, nil},
		{"invalid freshFor and ttl configuration", fn, 2 * time.Minute, 1 * time.Minute, nil},
		{"map cache with invalid capacity", fn, 0, 0, []CacheOption{WithMapBackend(-1)}},
		{"LRU needs capacity set", fn, 0, 0, []CacheOption{WithLRUBackend(0)}},
		{"LRU cache with invalid capacity", fn, 0, 0, []CacheOption{WithLRUBackend(-1)}},
		{"strict LRU needs capacity set", fn, 0, 0, []CacheOption{WithLRUBackend(-1), EnableStrictCoalescing()}},
		{"2Q needs capacity set", fn, 0, 0, []CacheOption{With2QBackend(0)}},
		{"2Q cache with invalid capacity", fn, 0, 0, []CacheOption{With2QBackend(-1)}},
		{"strict 2Q needs capacity set", fn, 0, 0, []CacheOption{With2QBackend(0), EnableStrictCoalescing()}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := New(tc.loader, tc.freshFor, tc.ttl, tc.opts...)
			assert.Error(t, err)
		})
	}
}

// TestCache_Get calls (*Cache).Get multiple times and ensures a value is reused.
func TestCache_Get(t *testing.T) {
	t.Parallel()

	for _, c := range allCaches(10) {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			var cnt int64
			replaceFn := func(ctx context.Context, key string) (string, error) {
				t.Log("replaceFn triggered")
				assert.Equal(t, "k1", key)
				atomic.AddInt64(&cnt, 1)
				time.Sleep(500 * time.Millisecond)
				return "result1", nil
			}
			cache, err := New[string, string](replaceFn, 1*time.Second, 1*time.Second, c.cacheOpts...)
			assert.NoError(t, err)

			t0 := time.Now()
			for x := 0; x < 5; x++ {
				var wg sync.WaitGroup
				for i := 0; i < 10; i++ {
					wg.Add(1)
					go func() {
						defer wg.Done()
						val, err := cache.Get(context.Background(), "k1")
						assert.NoError(t, err)
						assert.Equal(t, "result1", val)
					}()
				}
				wg.Wait()

				// ensure single call
				assert.EqualValues(t, 1, cnt)
				assert.InDelta(t, 500*time.Millisecond, time.Since(t0), float64(100*time.Millisecond))
			}
		})
	}
}

// TestCache_Get_Async ensures that (*Cache).Get will trigger background fetch if a stale value is found.
func TestCache_Get_Async(t *testing.T) {
	t.Parallel()

	for _, c := range allCaches(10) {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			var cnt int64
			replaceFn := func(ctx context.Context, key string) (string, error) {
				assert.Equal(t, "k1", key)
				atomic.AddInt64(&cnt, 1)
				time.Sleep(500 * time.Millisecond)
				return "result1", nil
			}
			cache, err := New[string, string](replaceFn, 250*time.Millisecond, 1*time.Second, c.cacheOpts...)
			assert.NoError(t, err)

			t0 := time.Now()
			// t=0ms, 1st call group
			var wg sync.WaitGroup
			for i := 0; i < 10; i++ {
				wg.Add(1)
				go func() {
					defer wg.Done()
					val, err := cache.Get(context.Background(), "k1")
					assert.NoError(t, err)
					assert.Equal(t, "result1", val)
				}()
			}
			wg.Wait()
			assert.EqualValues(t, 1, atomic.LoadInt64(&cnt))
			assert.InDelta(t, 500*time.Millisecond, time.Since(t0), float64(100*time.Millisecond))

			// t=500ms, 2nd call group -> returns stale values, one goroutine is launched in the background to trigger replaceFn
			for i := 0; i < 10; i++ {
				wg.Add(1)
				go func() {
					defer wg.Done()
					val, err := cache.Get(context.Background(), "k1")
					assert.NoError(t, err)
					assert.Equal(t, "result1", val)
				}()
			}
			wg.Wait()
			assert.InDelta(t, 500*time.Millisecond, time.Since(t0), float64(100*time.Millisecond))
			// Sleep for some time to make sure the background goroutine triggers replaceFn
			time.Sleep(250 * time.Millisecond)
			assert.EqualValues(t, 2, atomic.LoadInt64(&cnt))
		})
	}
}

// TestCache_Get_Error ensures (*Cache).Get returns an error if replaceFn returns an error.
func TestCache_Get_Error(t *testing.T) {
	t.Parallel()

	for _, c := range allCaches(10) {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			targetErr := errors.New("test error")
			replaceFn := func(ctx context.Context, key string) (string, error) {
				assert.Equal(t, "k1", key)
				return "", targetErr
			}
			cache, err := New[string, string](replaceFn, 1*time.Second, 1*time.Second, c.cacheOpts...)
			assert.NoError(t, err)

			val, err := cache.Get(context.Background(), "k1")
			assert.Zero(t, val)
			assert.Error(t, err)
			assert.Equal(t, targetErr, err)
		})
	}
}

func TestCache_GetIfExists(t *testing.T) {
	t.Parallel()

	for _, c := range allCaches(10) {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			var cnt int64
			replaceFn := func(ctx context.Context, key string) (string, error) {
				t.Log("replaceFn triggered")
				atomic.AddInt64(&cnt, 1)
				return "result-" + key, nil
			}
			cache, err := New[string, string](replaceFn, 500*time.Millisecond, 1*time.Second, c.cacheOpts...)
			assert.NoError(t, err)

			// Check empty
			_, ok := cache.GetIfExists("k1")
			assert.False(t, ok)
			_, ok = cache.GetIfExists("k2")
			assert.False(t, ok)
			_, ok = cache.GetIfExists("k3")
			assert.False(t, ok)
			assert.EqualValues(t, 0, cnt)

			// trigger value replacement
			val, err := cache.Get(context.Background(), "k1")
			assert.NoError(t, err)
			assert.Equal(t, "result-k1", val)
			assert.EqualValues(t, 1, cnt)
			val, err = cache.Get(context.Background(), "k2")
			assert.NoError(t, err)
			assert.Equal(t, "result-k2", val)
			assert.EqualValues(t, 2, cnt)

			// Check k1 and k2 are present
			val, ok = cache.GetIfExists("k1")
			assert.True(t, ok)
			assert.Equal(t, "result-k1", val)
			val, ok = cache.GetIfExists("k2")
			assert.True(t, ok)
			assert.Equal(t, "result-k2", val)
			_, ok = cache.GetIfExists("k3")
			assert.False(t, ok)
			assert.EqualValues(t, 2, cnt)

			// test graceful hit
			time.Sleep(750 * time.Millisecond)
			val, ok = cache.GetIfExists("k1")
			assert.True(t, ok)
			assert.Equal(t, "result-k1", val)
			val, ok = cache.GetIfExists("k2")
			assert.True(t, ok)
			assert.Equal(t, "result-k2", val)
			_, ok = cache.GetIfExists("k3")
			assert.False(t, ok)
			assert.EqualValues(t, 2, cnt)

			// test forget
			cache.Forget("k2")

			val, ok = cache.GetIfExists("k1")
			assert.True(t, ok)
			assert.Equal(t, "result-k1", val)
			_, ok = cache.GetIfExists("k2")
			assert.False(t, ok)
			_, ok = cache.GetIfExists("k3")
			assert.False(t, ok)
			assert.EqualValues(t, 2, cnt)

			// test expiration
			time.Sleep(500 * time.Millisecond)
			_, ok = cache.GetIfExists("k1")
			assert.False(t, ok)
			_, ok = cache.GetIfExists("k2")
			assert.False(t, ok)
			_, ok = cache.GetIfExists("k3")
			assert.False(t, ok)
			assert.EqualValues(t, 2, cnt)
		})
	}
}

// TestCache_Notify tests that (*Cache).Notify will replace the value in background.
func TestCache_Notify(t *testing.T) {
	t.Parallel()

	for _, c := range allCaches(10) {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			var cnt int64
			replaceFn := func(ctx context.Context, key string) (string, error) {
				assert.Equal(t, "k1", key)
				atomic.AddInt64(&cnt, 1)
				time.Sleep(500 * time.Millisecond)
				return "result1", nil
			}
			cache, err := New[string, string](replaceFn, 1*time.Second, 1*time.Second, c.cacheOpts...)
			assert.NoError(t, err)

			// Start test t=0ms
			t0 := time.Now()

			// Notify value retrieval - this should launch goroutine in background
			cache.Notify(context.Background(), "k1")
			// Test that value is still not here
			_, ok := cache.GetIfExists("k1")
			assert.False(t, ok)

			time.Sleep(750 * time.Millisecond)
			// t=750ms, value should be cached
			// Check that both GetIfExists and Get returns value immediately
			v, ok := cache.GetIfExists("k1")
			assert.True(t, ok)
			assert.Equal(t, "result1", v)
			assert.InDelta(t, 750*time.Millisecond, time.Since(t0), float64(100*time.Millisecond))
			assert.EqualValues(t, 1, cnt)

			v, err = cache.Get(context.Background(), "k1")
			assert.NoError(t, err)
			assert.Equal(t, "result1", v)
			assert.InDelta(t, 750*time.Millisecond, time.Since(t0), float64(100*time.Millisecond))
			assert.EqualValues(t, 1, cnt)

			// t=750ms, notify once again - this should do *nothing*
			cache.Notify(context.Background(), "k1")

			time.Sleep(750 * time.Millisecond)
			// t=1500ms, assert that value was replaced only once
			assert.EqualValues(t, 1, cnt)
		})
	}
}

// TestCache_Forget_Interrupt ensures that calling (*Cache).Forget will make later Get calls trigger replaceFn.
func TestCache_Forget_Interrupt(t *testing.T) {
	t.Parallel()

	for _, c := range allCaches(10) {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			var cnt int64
			replaceFn := func(ctx context.Context, key string) (string, error) {
				assert.Equal(t, "k1", key)
				atomic.AddInt64(&cnt, 1)
				time.Sleep(750 * time.Millisecond)
				return "result1", nil
			}
			cache, err := New[string, string](replaceFn, 1*time.Second, 1*time.Second, c.cacheOpts...)
			assert.NoError(t, err)

			t0 := time.Now()
			var wg sync.WaitGroup
			// t=0ms, 1st call
			wg.Add(1)
			go func() {
				defer wg.Done()
				v, err := cache.Get(context.Background(), "k1")
				assert.NoError(t, err)
				assert.Equal(t, "result1", v)
			}()
			time.Sleep(500 * time.Millisecond)
			// t=500ms, Forget, then 2nd call
			cache.Forget("k1")
			wg.Add(1)
			go func() {
				defer wg.Done()
				v, err := cache.Get(context.Background(), "k1")
				assert.NoError(t, err)
				assert.Equal(t, "result1", v)
			}()
			wg.Wait()
			// t=1250ms, assert replaceFn was triggered twice
			assert.EqualValues(t, 2, cnt)
			assert.InDelta(t, 1250*time.Millisecond, time.Since(t0), float64(100*time.Millisecond))
		})
	}
}

// TestCache_Forget_NoInterrupt is similar to TestCache_Forget_Interrupt, but there are no ongoing calls of replaceFn.
func TestCache_Forget_NoInterrupt(t *testing.T) {
	t.Parallel()

	for _, c := range allCaches(10) {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			var cnt int64
			replaceFn := func(ctx context.Context, key string) (string, error) {
				assert.Equal(t, "k1", key)
				atomic.AddInt64(&cnt, 1)
				time.Sleep(250 * time.Millisecond)
				return "result1", nil
			}
			cache, err := New[string, string](replaceFn, 1*time.Second, 1*time.Second, c.cacheOpts...)
			assert.NoError(t, err)

			t0 := time.Now()
			var wg sync.WaitGroup
			// t=0ms, 1st call
			wg.Add(1)
			go func() {
				defer wg.Done()
				v, err := cache.Get(context.Background(), "k1")
				assert.NoError(t, err)
				assert.Equal(t, "result1", v)
			}()
			time.Sleep(500 * time.Millisecond)
			// t=500ms, Forget, then 2nd call
			cache.Forget("k1")
			wg.Add(1)
			go func() {
				defer wg.Done()
				v, err := cache.Get(context.Background(), "k1")
				assert.NoError(t, err)
				assert.Equal(t, "result1", v)
			}()
			wg.Wait()
			// t=750ms, assert replaceFn was triggered twice
			assert.EqualValues(t, 2, cnt)
			assert.InDelta(t, 750*time.Millisecond, time.Since(t0), float64(100*time.Millisecond))
		})
	}
}

// TestCache_ForgetIf ensures that calling (*Cache).ForgetIf will make later Get calls trigger replaceFn.
func TestCache_ForgetIf(t *testing.T) {
	t.Parallel()

	for _, c := range allCaches(10) {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			var cnt int64
			replaceFn := func(ctx context.Context, key string) (string, error) {
				atomic.AddInt64(&cnt, 1)
				time.Sleep(750 * time.Millisecond)
				return "result-" + key, nil
			}
			cache, err := New[string, string](replaceFn, 5*time.Second, 5*time.Second, c.cacheOpts...)
			assert.NoError(t, err)

			var wg sync.WaitGroup

			callAndAssert := func(key string) {
				defer wg.Done()
				v, err := cache.Get(context.Background(), key)
				assert.NoError(t, err)
				assert.Equal(t, "result-"+key, v)
			}
			assertInCache := func(key string) {
				v, err := cache.Get(context.Background(), key)
				assert.NoError(t, err)
				assert.Equal(t, "result-"+key, v)
			}

			// k1: Do not forget
			// k2: Forget, no interrupt
			// k3: Do not forget
			// k4: Forget, interrupt
			t0 := time.Now()
			// t=0ms, call to k1, k2
			wg.Add(2)
			go callAndAssert("k1")
			go callAndAssert("k2")
			wg.Wait()
			// t=750ms, assert k1 and k2 are in cache, and replaceFn is called twice
			assert.InDelta(t, 750*time.Millisecond, time.Since(t0), float64(100*time.Millisecond))
			assert.EqualValues(t, 2, cnt)
			assertInCache("k1")
			assertInCache("k2")
			assert.EqualValues(t, 2, cnt)

			// t=750ms, call to k3, k4
			wg.Add(2)
			go callAndAssert("k3")
			go callAndAssert("k4")
			time.Sleep(500 * time.Millisecond)

			// t=1250ms, Forget k2, k4 then 2nd call to k2, k4
			cache.ForgetIf(func(key string) bool { return key == "k2" || key == "k4" })
			wg.Add(2)
			go callAndAssert("k2")
			go callAndAssert("k4")
			wg.Wait()

			// t=2000ms, assert replaceFn was triggered 6 times
			assert.InDelta(t, 2000*time.Millisecond, time.Since(t0), float64(100*time.Millisecond))
			assert.EqualValues(t, 6, cnt)
			assertInCache("k1")
			assertInCache("k2")
			assertInCache("k3")
			assertInCache("k4")
			assert.EqualValues(t, 6, cnt)
		})
	}
}

func TestCache_ForgetIf_PredicatePanic(t *testing.T) {
	cache := NewMust(func(context.Context, string) (int, error) { return 1, nil }, time.Hour, time.Hour, WithCleanupInterval(0))
	_, err := cache.Get(t.Context(), "key")
	assert.NoError(t, err)

	assert.PanicsWithValue(t, "predicate panic", func() {
		cache.ForgetIf(func(string) bool { panic("predicate panic") })
	})
	if !cache.mu.TryLock() {
		t.Fatal("ForgetIf left the cache locked after the predicate panicked")
	}
	cache.mu.Unlock()
}

// TestCache_Purge_Interrupt ensures that calling Cache.Purge will make all later Get calls trigger replaceFn.
func TestCache_Purge_Interrupt(t *testing.T) {
	t.Parallel()

	for _, c := range allCaches(10) {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			var cnt int64
			replaceFn := func(ctx context.Context, key string) (string, error) {
				atomic.AddInt64(&cnt, 1)
				time.Sleep(750 * time.Millisecond)
				return "result-" + key, nil
			}
			cache, err := New[string, string](replaceFn, 1*time.Second, 1*time.Second, c.cacheOpts...)
			assert.NoError(t, err)

			t0 := time.Now()
			var wg sync.WaitGroup
			// t=0ms, 1st call
			wg.Add(2)
			go func() {
				defer wg.Done()
				v, err := cache.Get(context.Background(), "k1")
				assert.NoError(t, err)
				assert.Equal(t, "result-k1", v)
			}()
			go func() {
				defer wg.Done()
				v, err := cache.Get(context.Background(), "k2")
				assert.NoError(t, err)
				assert.Equal(t, "result-k2", v)
			}()
			time.Sleep(500 * time.Millisecond)
			// t=500ms, Purge, then 2nd call
			cache.Purge()
			wg.Add(2)
			go func() {
				defer wg.Done()
				v, err := cache.Get(context.Background(), "k1")
				assert.NoError(t, err)
				assert.Equal(t, "result-k1", v)
			}()
			go func() {
				defer wg.Done()
				v, err := cache.Get(context.Background(), "k2")
				assert.NoError(t, err)
				assert.Equal(t, "result-k2", v)
			}()
			wg.Wait()
			// t=1250ms, assert replaceFn was triggered 4 times
			assert.EqualValues(t, 4, cnt)
			assert.InDelta(t, 1250*time.Millisecond, time.Since(t0), float64(100*time.Millisecond))
		})
	}
}

// TestCache_Purge_NoInterrupt is similar to TestCache_Purge_Interrupt, but there are no ongoing calls of replaceFn.
func TestCache_Purge_NoInterrupt(t *testing.T) {
	t.Parallel()

	for _, c := range allCaches(10) {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			var cnt int64
			replaceFn := func(ctx context.Context, key string) (string, error) {
				atomic.AddInt64(&cnt, 1)
				return "result-" + key, nil
			}
			cache, err := New[string, string](replaceFn, 1*time.Second, 1*time.Second, c.cacheOpts...)
			assert.NoError(t, err)

			// 1st call group
			v, err := cache.Get(context.Background(), "k1")
			assert.NoError(t, err)
			assert.Equal(t, "result-k1", v)
			assert.EqualValues(t, cnt, 1)
			v, err = cache.Get(context.Background(), "k2")
			assert.NoError(t, err)
			assert.Equal(t, "result-k2", v)
			assert.EqualValues(t, cnt, 2)

			// 2nd call group - values are reused
			v, err = cache.Get(context.Background(), "k1")
			assert.NoError(t, err)
			assert.Equal(t, "result-k1", v)
			assert.EqualValues(t, cnt, 2)
			v, err = cache.Get(context.Background(), "k2")
			assert.NoError(t, err)
			assert.Equal(t, "result-k2", v)
			assert.EqualValues(t, cnt, 2)

			cache.Purge()

			// 3rd call group - all values are forgotten
			v, err = cache.Get(context.Background(), "k1")
			assert.NoError(t, err)
			assert.Equal(t, "result-k1", v)
			assert.EqualValues(t, cnt, 3)
			v, err = cache.Get(context.Background(), "k2")
			assert.NoError(t, err)
			assert.Equal(t, "result-k2", v)
			assert.EqualValues(t, cnt, 4)
		})
	}
}

// TestCache_ParallelReplacement ensures parallel call to replaceFn per key, not per cache instance.
func TestCache_ParallelReplacement(t *testing.T) {
	t.Parallel()

	for _, c := range allCaches(10) {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			var cnt int64
			replaceFn := func(ctx context.Context, key string) (string, error) {
				atomic.AddInt64(&cnt, 1)
				time.Sleep(500 * time.Millisecond)
				return "result-" + key, nil
			}
			cache, err := New[string, string](replaceFn, 1*time.Second, 1*time.Second, c.cacheOpts...)
			assert.NoError(t, err)

			t0 := time.Now()
			var wg sync.WaitGroup
			wg.Add(2)
			go func() {
				defer wg.Done()
				v, err := cache.Get(context.Background(), "k1")
				assert.NoError(t, err)
				assert.Equal(t, "result-k1", v)
			}()
			go func() {
				defer wg.Done()
				v, err := cache.Get(context.Background(), "k2")
				assert.NoError(t, err)
				assert.Equal(t, "result-k2", v)
			}()
			wg.Wait()
			// t=500ms, assert replaceFn was triggered twice
			assert.EqualValues(t, 2, cnt)
			assert.InDelta(t, 500*time.Millisecond, time.Since(t0), float64(100*time.Millisecond))
		})
	}
}

// TestCache_MultipleValues calls (*Cache).Get with some different keys, and ensures correct values are returned.
func TestCache_MultipleValues(t *testing.T) {
	t.Parallel()

	for _, c := range allCaches(10) {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			var cnt int64
			replaceFn := func(ctx context.Context, key string) (string, error) {
				atomic.AddInt64(&cnt, 1)
				time.Sleep(500 * time.Millisecond)
				return "result-" + key, nil
			}
			cache, err := New[string, string](replaceFn, 1*time.Second, 1*time.Second, c.cacheOpts...)
			assert.NoError(t, err)

			t0 := time.Now()
			var wg sync.WaitGroup
			// t=0ms, 1st group call
			for i := 0; i < 50; i++ {
				k := "k" + strconv.Itoa(i%5)
				wg.Add(1)
				go func() {
					defer wg.Done()
					v, err := cache.Get(context.Background(), k)
					assert.NoError(t, err)
					assert.Equal(t, "result-"+k, v)
					assert.InDelta(t, 500*time.Millisecond, time.Since(t0), float64(100*time.Millisecond))
				}()
			}
			wg.Wait()
			// assert replaceFn was triggered exactly 5 times
			assert.EqualValues(t, 5, cnt)
			assert.InDelta(t, 500*time.Millisecond, time.Since(t0), float64(100*time.Millisecond))

			time.Sleep(1 * time.Second)
			// t=1500ms, 2nd group call
			for i := 0; i < 50; i++ {
				k := "k" + strconv.Itoa(i%6)
				wg.Add(1)
				go func() {
					defer wg.Done()
					v, err := cache.Get(context.Background(), k)
					assert.NoError(t, err)
					assert.Equal(t, "result-"+k, v)
					assert.InDelta(t, 2000*time.Millisecond, time.Since(t0), float64(100*time.Millisecond))
				}()
			}
			wg.Wait()
			// assert replaceFn was triggered exactly 11 times
			assert.EqualValues(t, 11, cnt)
			assert.InDelta(t, 2000*time.Millisecond, time.Since(t0), float64(100*time.Millisecond))
		})
	}
}

// TestCache_NoStrictCoalescing tests "no strict coalescing" behavior, which is similar to singleflight.
// "No strict coalescing" cache may return expired values.
func TestCache_NoStrictCoalescing(t *testing.T) {
	t.Parallel()

	for _, c := range nonStrictCaches(10) {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			var cnt int64
			replaceFn := func(ctx context.Context, key string) (string, error) {
				atomic.AddInt64(&cnt, 1)
				assert.Equal(t, "k1", key)
				time.Sleep(1 * time.Second)
				return "value1", nil
			}
			cache, err := New[string, string](replaceFn, 500*time.Millisecond, 500*time.Millisecond, c.cacheOpts...)
			assert.NoError(t, err)

			t0 := time.Now()
			var wg sync.WaitGroup
			// t=0ms, 1st call -> triggers replaceFn
			wg.Add(1)
			go func() {
				defer wg.Done()
				v, err := cache.Get(context.Background(), "k1")
				assert.NoError(t, err)
				assert.Equal(t, "value1", v)
				t.Log("1st call return")
				assert.InDelta(t, 1000*time.Millisecond, time.Since(t0), float64(100*time.Millisecond))
			}()
			time.Sleep(250 * time.Millisecond)
			// t=250ms, assert replaceFn was called only once
			assert.EqualValues(t, 1, atomic.LoadInt64(&cnt))
			// t=250ms, 2nd call -> should not trigger replaceFn, to be coalesced with the 1st call
			wg.Add(1)
			go func() {
				defer wg.Done()
				v, err := cache.Get(context.Background(), "k1")
				assert.NoError(t, err)
				assert.Equal(t, "value1", v)
				t.Log("2nd call return")
				assert.InDelta(t, 1000*time.Millisecond, time.Since(t0), float64(100*time.Millisecond))
			}()
			time.Sleep(500 * time.Millisecond)
			// t=750ms, assert replaceFn was called only once
			assert.EqualValues(t, 1, atomic.LoadInt64(&cnt))
			// t=750ms, 3rd call -> returns stale value, to be coalesced with the 1st and 2nd call
			wg.Add(1)
			go func() {
				defer wg.Done()
				v, err := cache.Get(context.Background(), "k1")
				assert.NoError(t, err)
				assert.Equal(t, "value1", v)
				t.Log("3rd call return")
				assert.InDelta(t, 1000*time.Millisecond, time.Since(t0), float64(100*time.Millisecond))
			}()
			time.Sleep(500 * time.Millisecond)
			wg.Wait()
			assert.InDelta(t, 1250*time.Millisecond, time.Since(t0), float64(100*time.Millisecond))
			// t=1250ms, assert replaceFn was called only once
			assert.EqualValues(t, 1, atomic.LoadInt64(&cnt))
			// t=1250ms, 4th call -> should trigger replaceFn
			wg.Add(1)
			go func() {
				defer wg.Done()
				v, err := cache.Get(context.Background(), "k1")
				assert.NoError(t, err)
				assert.Equal(t, "value1", v)
				t.Log("4th call return")
				assert.InDelta(t, 2250*time.Millisecond, time.Since(t0), float64(100*time.Millisecond))
			}()
			time.Sleep(1250 * time.Millisecond)
			wg.Wait()
			// t=2500ms, all calls should have finished
			assert.EqualValues(t, 2, atomic.LoadInt64(&cnt))
			assert.InDelta(t, 2500*time.Millisecond, time.Since(t0), float64(100*time.Millisecond))
		})
	}
}

// TestCache_StrictCoalescing ensures "strict coalescing" cache will never return expired items.
func TestCache_StrictCoalescing(t *testing.T) {
	t.Parallel()

	for _, c := range strictCaches(10) {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			var cnt int64
			replaceFn := func(ctx context.Context, key string) (string, error) {
				atomic.AddInt64(&cnt, 1)
				assert.Equal(t, "k1", key)
				time.Sleep(1 * time.Second)
				return "value1", nil
			}
			cache, err := New[string, string](replaceFn, 500*time.Millisecond, 500*time.Millisecond, c.cacheOpts...)
			assert.NoError(t, err)

			t0 := time.Now()
			var wg sync.WaitGroup
			// t=0ms, 1st call -> triggers replaceFn
			wg.Add(1)
			go func() {
				defer wg.Done()
				v, err := cache.Get(context.Background(), "k1")
				assert.NoError(t, err)
				assert.Equal(t, "value1", v)
				t.Log("1st call return")
				assert.InDelta(t, 1000*time.Millisecond, time.Since(t0), float64(100*time.Millisecond))
			}()
			time.Sleep(250 * time.Millisecond)
			// t=250ms, assert replaceFn was called only once
			assert.EqualValues(t, 1, atomic.LoadInt64(&cnt))
			// t=250ms, 2nd call -> should not trigger replaceFn, to be coalesced with the 1st call
			wg.Add(1)
			go func() {
				defer wg.Done()
				v, err := cache.Get(context.Background(), "k1")
				assert.NoError(t, err)
				assert.Equal(t, "value1", v)
				t.Log("2nd call return")
				assert.InDelta(t, 1000*time.Millisecond, time.Since(t0), float64(100*time.Millisecond))
			}()
			time.Sleep(500 * time.Millisecond)
			// t=750ms, assert replaceFn was called only once
			assert.EqualValues(t, 1, atomic.LoadInt64(&cnt))
			// t=750ms, 3rd call -> should trigger replaceFn after the first call returns
			wg.Add(1)
			go func() {
				defer wg.Done()
				v, err := cache.Get(context.Background(), "k1")
				assert.NoError(t, err)
				assert.Equal(t, "value1", v)
				t.Log("3rd call return")
				assert.InDelta(t, 2000*time.Millisecond, time.Since(t0), float64(100*time.Millisecond))
			}()
			time.Sleep(500 * time.Millisecond)
			// t=1250ms, assert replaceFn was called twice
			assert.EqualValues(t, 2, atomic.LoadInt64(&cnt))
			// t=1250ms, 4th call -> should be coalesced with the 3rd call
			wg.Add(1)
			go func() {
				defer wg.Done()
				v, err := cache.Get(context.Background(), "k1")
				assert.NoError(t, err)
				assert.Equal(t, "value1", v)
				t.Log("4th call return")
				assert.InDelta(t, 2000*time.Millisecond, time.Since(t0), float64(100*time.Millisecond))
			}()
			time.Sleep(1 * time.Second)
			wg.Wait()
			// t=2250ms, all calls should have finished
			assert.EqualValues(t, 2, atomic.LoadInt64(&cnt))
			assert.Equal(t, HitStats{Misses: 4, Replacements: 2}, cache.Stats().HitStats)
			// assert t=2250ms
			assert.InDelta(t, 2250*time.Millisecond, time.Since(t0), float64(100*time.Millisecond))
		})
	}
}

// TestCache_ZeroTimeCache ensures "strict coalescing" cache will never return expired items, even with zero freshFor/ttl values.
func TestCache_ZeroTimeCache(t *testing.T) {
	t.Parallel()

	for _, c := range strictCaches(10) {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			var cnt int64
			replaceFn := func(ctx context.Context, key string) (string, error) {
				atomic.AddInt64(&cnt, 1)
				assert.Equal(t, "k1", key)
				time.Sleep(1 * time.Second)
				return "value1", nil
			}
			cache, err := New[string, string](replaceFn, 0, 0, c.cacheOpts...)
			assert.NoError(t, err)

			t0 := time.Now()
			var wg sync.WaitGroup
			// t=0ms, 1st call -> triggers replaceFn
			wg.Add(1)
			go func() {
				defer wg.Done()
				v, err := cache.Get(context.Background(), "k1")
				assert.NoError(t, err)
				assert.Equal(t, "value1", v)
				t.Log("1st call return")
				assert.InDelta(t, 1000*time.Millisecond, time.Since(t0), float64(100*time.Millisecond))
			}()
			time.Sleep(250 * time.Millisecond)
			// t=250ms, assert replaceFn was called only once
			assert.EqualValues(t, 1, atomic.LoadInt64(&cnt))
			// t=250ms, 2nd call -> should NOT be coalesced with the 1st call
			wg.Add(1)
			go func() {
				defer wg.Done()
				v, err := cache.Get(context.Background(), "k1")
				assert.NoError(t, err)
				assert.Equal(t, "value1", v)
				t.Log("2nd call return")
				assert.InDelta(t, 2000*time.Millisecond, time.Since(t0), float64(100*time.Millisecond))
			}()
			time.Sleep(500 * time.Millisecond)
			// t=750ms, assert replaceFn was called only once
			assert.EqualValues(t, 1, atomic.LoadInt64(&cnt))
			// t=750ms, 3rd call -> should be coalesced with the 2nd call
			wg.Add(1)
			go func() {
				defer wg.Done()
				v, err := cache.Get(context.Background(), "k1")
				assert.NoError(t, err)
				assert.Equal(t, "value1", v)
				t.Log("3rd call return")
				assert.InDelta(t, 2000*time.Millisecond, time.Since(t0), float64(100*time.Millisecond))
			}()
			time.Sleep(500 * time.Millisecond)
			// t=1250ms, assert replaceFn was called twice
			assert.EqualValues(t, 2, atomic.LoadInt64(&cnt))
			// t=1250ms, 4th call -> should NOT be coalesced with the 3rd call
			wg.Add(1)
			go func() {
				defer wg.Done()
				v, err := cache.Get(context.Background(), "k1")
				assert.NoError(t, err)
				assert.Equal(t, "value1", v)
				t.Log("4th call return")
				assert.InDelta(t, 3000*time.Millisecond, time.Since(t0), float64(100*time.Millisecond))
			}()
			time.Sleep(2 * time.Second)
			wg.Wait()
			// t=3250ms, all calls should have finished
			assert.EqualValues(t, 3, atomic.LoadInt64(&cnt))
			assert.InDelta(t, 3250*time.Millisecond, time.Since(t0), float64(100*time.Millisecond))
		})
	}
}

// TestCleaningCache tests caches with cleaner option, which will clean up expired items on a regular interval.
func TestCleaningCache(t *testing.T) {
	t.Parallel()

	for _, c := range allCaches(10) {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			var cnt int64
			replaceFn := func(ctx context.Context, key string) (string, error) {
				atomic.AddInt64(&cnt, 1)
				return "value-" + key, nil
			}
			cache, err := New(replaceFn, 700*time.Millisecond, 1000*time.Millisecond, append(c.cacheOpts, WithCleanupInterval(300*time.Millisecond))...)
			assert.NoError(t, err)

			// t=0ms, cache the value
			v, err := cache.Get(context.Background(), "k1")
			assert.NoError(t, err)
			assert.Equal(t, "value-k1", v)
			assert.EqualValues(t, 1, atomic.LoadInt64(&cnt))

			time.Sleep(400 * time.Millisecond)
			// t=400ms, value is still cached and fresh
			v, err = cache.Get(context.Background(), "k1")
			assert.NoError(t, err)
			assert.Equal(t, "value-k1", v)
			assert.EqualValues(t, 1, atomic.LoadInt64(&cnt))

			assert.Eventually(t, func() bool {
				return cache.Stats().Size == 0
			}, 5*time.Second, 20*time.Millisecond, "the cleaner must remove expired items before the next Get")
			v, err = cache.Get(context.Background(), "k1")
			assert.NoError(t, err)
			assert.Equal(t, "value-k1", v)
			assert.EqualValues(t, 2, atomic.LoadInt64(&cnt))
			runtime.KeepAlive(cache)
		})
	}
}

func TestCacheCanBeCollected(t *testing.T) {
	t.Parallel()

	for _, c := range allCaches(10) {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			replaceFn := func(_ context.Context, _ struct{}) (string, error) { return "value", nil }
			ca, err := New(replaceFn, time.Hour, time.Hour, append(c.cacheOpts, WithCleanupInterval(time.Second))...)
			assert.NoError(t, err)

			_, _ = ca.Get(context.Background(), struct{}{})
			assertCollected(t, weak.Make(ca.cache))
		})
	}
}

// Regression: https://github.com/motoki317/sc/issues/8
func TestCacheCanBeCollected_ReferenceCycle(t *testing.T) {
	t.Parallel()

	for _, c := range allCaches(10) {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			type dataType struct {
				cacheRef any
			}

			var ca *Cache[struct{}, *dataType]
			replaceFn := func(_ context.Context, _ struct{}) (*dataType, error) { return &dataType{&ca}, nil }
			ca, err := New(replaceFn, time.Hour, time.Hour, append(c.cacheOpts, WithCleanupInterval(time.Second))...)
			assert.NoError(t, err)

			_, _ = ca.Get(context.Background(), struct{}{})
			assertCollected(t, weak.Make(ca.cache))
		})
	}
}

func assertCollected[T any](t *testing.T, ref weak.Pointer[T]) {
	t.Helper()
	assert.Eventually(t, func() bool {
		runtime.GC()
		return ref.Value() == nil
	}, 5*time.Second, 20*time.Millisecond, "the cleaner must not keep an unreachable cache alive")
}

func TestLoaderPanic(t *testing.T) {
	for _, tc := range []struct {
		name string
		opts []CacheOption
	}{
		{"default", nil},
		{"strict", []CacheOption{EnableStrictCoalescing()}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const callers = 4
			release := make(chan struct{})
			boom := errors.New("load failed")
			var attempts atomic.Int32
			c := NewMust(func(context.Context, int) (int, error) {
				if attempts.Add(1) == 1 {
					<-release
					panic(boom)
				}
				return 42, nil
			}, time.Hour, time.Hour, tc.opts...)
			panics := make(chan any, callers)
			for range callers {
				go func() {
					defer func() { panics <- recover() }()
					_, _ = c.Get(t.Context(), 1)
				}()
			}
			// Each miss has joined the pending call before Stats can acquire the lock.
			joined := assert.Eventually(t, func() bool { return c.Stats().Misses == callers }, time.Second, time.Millisecond)
			close(release)
			if !joined {
				return
			}
			for range callers {
				select {
				case p := <-panics:
					require.Same(t, boom, p)
				case <-time.After(time.Second):
					t.Fatal("Get did not finish after the loader panicked")
				}
			}
			require.Zero(t, c.Stats().Size)
			v, err := c.Get(t.Context(), 1)
			require.NoError(t, err)
			require.Equal(t, 42, v)
		})
	}
}

func TestLoaderPanicNil(t *testing.T) {
	t.Setenv("GODEBUG", "panicnil=1")
	c := NewMust(func(context.Context, int) (int, error) { panic(nil) }, time.Hour, time.Hour)
	func() {
		defer func() { _ = recover() }()
		_, _ = c.Get(t.Context(), 1)
		t.Error("Get returned after panic(nil)")
	}()
	require.Zero(t, c.Stats().Size)
}

func TestLoaderGoexit(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	c := NewMust(func(context.Context, int) (int, error) {
		close(started)
		<-release
		runtime.Goexit()
		return 0, nil
	}, time.Hour, time.Hour)
	c.Notify(t.Context(), 1)
	<-started
	exited := make(chan struct{})
	go func() {
		defer close(exited)
		_, _ = c.Get(t.Context(), 1)
		t.Error("Get returned after Goexit")
	}()
	assert.Eventually(t, func() bool { return c.Stats().Misses == 1 }, time.Second, time.Millisecond)
	close(release)
	select {
	case <-exited:
	case <-time.After(time.Second):
		t.Fatal("Get did not exit with the loader")
	}
	require.Zero(t, c.Stats().Size)
}
