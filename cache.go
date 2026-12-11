package sc

import (
	"context"
	"errors"
	"runtime"
	"sync"
	"time"
)

type replaceFunc[K comparable, V any] func(ctx context.Context, key K) (V, error)

// NewMust is similar to New, but panics on error.
func NewMust[K comparable, V any](replaceFn replaceFunc[K, V], freshFor, ttl time.Duration, options ...CacheOption) *Cache[K, V] {
	c, err := New(replaceFn, freshFor, ttl, options...)
	if err != nil {
		panic(err)
	}
	return c
}

// New caches successful results of replaceFn, which must not be nil. Durations must satisfy 0 <= freshFor <= ttl.
// Get serves stale values during the interval between freshFor and ttl while refreshing in the background.
func New[K comparable, V any](replaceFn replaceFunc[K, V], freshFor, ttl time.Duration, options ...CacheOption) (*Cache[K, V], error) {
	if replaceFn == nil {
		return nil, errors.New("replaceFn cannot be nil")
	}
	if freshFor < 0 || ttl < 0 {
		return nil, errors.New("freshFor and ttl needs to be non-negative")
	}
	if freshFor > ttl {
		return nil, errors.New("freshFor cannot be longer than ttl")
	}

	config := defaultConfig(ttl)
	for _, option := range options {
		option(&config)
	}

	b, err := newBackend[K, value[V]](config.backend, config.capacity)
	if err != nil {
		return nil, err
	}

	c := &Cache[K, V]{
		cache: &cache[K, V]{
			values:           b,
			calls:            make(map[K]*call[V]),
			fn:               replaceFn,
			freshFor:         freshFor,
			ttl:              ttl,
			strictCoalescing: config.enableStrictCoalescing,
		},
	}

	if config.cleanupInterval > 0 {
		startCleaner(c, config.cleanupInterval)
	}

	return c, nil
}

// Cache loads and stores values by key. Its methods are safe for concurrent use.
// Each key must compare equal to itself. A NaN, or a key containing a NaN that participates in equality, does not.
type Cache[K comparable, V any] struct {
	*cache[K, V]
	// The cleaner registers runtime.AddCleanup on the wrapper, not on the embedded cache.
}

type cache[K comparable, V any] struct {
	values           backend[K, value[V]]
	calls            map[K]*call[V]
	mu               sync.Mutex // mu protects values and calls
	fn               replaceFunc[K, V]
	freshFor, ttl    time.Duration
	strictCoalescing bool
	stats            HitStats
}

// Get returns a fresh value, serves a stale value while refreshing it, or loads a missing or expired value.
// If the loader panics, callers waiting for it panic with the same value. If it calls runtime.Goexit, they exit too.
// A panic in a background refresh is not suppressed.
// Callers share loads by key. The loader receives ctx without cancellation, and Get propagates synchronous load errors.
func (c *cache[K, V]) Get(ctx context.Context, key K) (V, error) {
	// Lock contention must not age the value past the time of the lookup.
	calledAt := monoTimeNow()
	c.mu.Lock()
	val, ok := c.values.Get(key)

	firstLookup := true
retry:
	if ok && val.isFresh(calledAt, c.freshFor) {
		if firstLookup {
			c.stats.Hits++
		}
		c.mu.Unlock()
		return val.v, nil
	}

	if ok && !val.isExpired(calledAt, c.ttl) {
		_, ok := c.calls[key]
		if !ok {
			cl := &call[V]{}
			cl.wg.Add(1)
			c.calls[key] = cl
			go c.set(context.WithoutCancel(ctx), cl, key)
		}
		if firstLookup {
			c.stats.GraceHits++
		}
		c.mu.Unlock()
		return val.v, nil
	}

	// value doesn't exist or is expired, or is stale, and we need it fresh - sync update
	if firstLookup {
		c.stats.Misses++
	}
	cl, ok := c.calls[key]
	if ok {
		c.mu.Unlock()
		cl.wg.Wait() // make sure not to hold lock while waiting for value
		if cl.abort != nil {
			cl.abort()
		}
		if c.strictCoalescing && cl.err == nil {
			// Strict request coalescing: compare with the time replaceFn was executed to make sure we are always
			// serving fresh values when needed
			val, ok = cl.val, true // make sure the variables are not shadowed
			c.mu.Lock()            // careful with goto statement - retry is inside critical section
			firstLookup = false
			goto retry
		}
		return cl.val.v, cl.err
	}

	cl = &call[V]{}
	cl.wg.Add(1)
	c.calls[key] = cl
	c.mu.Unlock()

	// Run the loader unlocked: set takes the lock again to publish its result.
	// Ignore caller cancellation just as background refreshes do.
	c.set(context.WithoutCancel(ctx), cl, key)
	return cl.val.v, cl.err
}

// GetIfExists returns a fresh or stale value without starting or waiting for a load.
func (c *cache[K, V]) GetIfExists(key K) (v V, ok bool) {
	// Lock contention must not age the value past the time of the lookup.
	calledAt := monoTimeNow()
	c.mu.Lock()
	defer c.mu.Unlock()
	val, ok := c.values.Get(key)

	if ok && !val.isExpired(calledAt, c.ttl) {
		if val.isFresh(calledAt, c.freshFor) {
			c.stats.Hits++
		} else {
			c.stats.GraceHits++
		}
		return val.v, true
	}

	c.stats.Misses++
	return val.v, false
}

// Notify starts a background load if the key is missing, stale, or expired and no load is pending.
func (c *cache[K, V]) Notify(ctx context.Context, key K) {
	// Lock contention must not age the value past the time of the lookup.
	calledAt := monoTimeNow()
	c.mu.Lock()
	val, ok := c.values.Get(key)

	if ok && val.isFresh(calledAt, c.freshFor) {
		c.mu.Unlock()
		return
	}

	_, ok = c.calls[key]
	if !ok {
		cl := &call[V]{}
		cl.wg.Add(1)
		c.calls[key] = cl
		go c.set(context.WithoutCancel(ctx), cl, key)
	}
	c.mu.Unlock()
}

// Forget removes key and detaches its pending load. That load can finish but cannot populate the cache.
func (c *cache[K, V]) Forget(key K) {
	c.mu.Lock()
	delete(c.calls, key)
	c.values.Delete(key)
	c.mu.Unlock()
}

// ForgetIf instructs the cache to Forget about all keys that match the predicate.
// The predicate runs under the cache lock and must not call back into the same cache.
func (c *cache[K, V]) ForgetIf(predicate func(key K) bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for key := range c.calls {
		if predicate(key) {
			delete(c.calls, key)
		}
	}
	c.values.DeleteIf(func(key K, _ value[V]) bool { return predicate(key) })
}

// Purge forgets every key and detaches all pending loads.
func (c *cache[K, V]) Purge() {
	c.mu.Lock()
	clear(c.calls)
	c.values.Purge()
	c.mu.Unlock()
}

func (c *cache[K, V]) set(ctx context.Context, cl *call[V], key K) {
	// Age starts when the load starts, so a slow load cannot extend its own freshness.
	cl.val.created = monoTimeNow()
	defer func() {
		c.mu.Lock()
		c.stats.Replacements++
		// Forget can detach this load and let a new one claim the key.
		if c.calls[key] == cl {
			if cl.abort == nil && cl.err == nil {
				c.values.Set(key, cl.val)
			}
			delete(c.calls, key)
		}
		c.mu.Unlock()
		cl.wg.Done()
	}()
	cl.abort = runtime.Goexit
	func() {
		defer func() {
			if p := recover(); p != nil {
				cl.abort = func() { panic(p) }
				panic(p)
			}
		}()
		cl.val.v, cl.err = c.fn(ctx, key)
		cl.abort = nil
	}()
	// With GODEBUG=panicnil=1, recover returns nil for panic(nil). Unlike Goexit, it returns here.
	if cl.abort != nil {
		cl.abort = func() { panic(nil) }
		cl.abort()
	}
}

func (c *cache[K, V]) cleanup() {
	c.mu.Lock()
	now := monoTimeNow() // Record time after acquiring the lock to maximize freeing of expired items
	c.values.DeleteIf(func(key K, value value[V]) bool {
		return value.isExpired(now, c.ttl)
	})
	c.mu.Unlock()
}
