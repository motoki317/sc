package sc

import (
	"time"
)

// CacheOption configures a cache created by [New] or [NewMust].
type CacheOption func(c *cacheConfig)

type cacheConfig struct {
	enableStrictCoalescing bool
	backend                cacheBackendType
	capacity               int
	cleanupInterval        time.Duration
}

type cacheBackendType int

const (
	cacheBackendMap cacheBackendType = iota
	cacheBackendLRU
	cacheBackend2Q
)

func defaultConfig(ttl time.Duration) cacheConfig {
	cleanupInterval := 2 * ttl
	if ttl == 0 {
		cleanupInterval = 60 * time.Second
	}
	return cacheConfig{
		enableStrictCoalescing: false,
		backend:                cacheBackendMap,
		capacity:               0,
		cleanupInterval:        cleanupInterval,
	}
}

// WithMapBackend selects the default, unbounded map. initialCapacity is an allocation hint
// and must be non-negative. [WithCleanupInterval] controls removal of expired entries.
func WithMapBackend(initialCapacity int) CacheOption {
	return func(c *cacheConfig) {
		c.backend = cacheBackendMap
		c.capacity = initialCapacity
	}
}

// WithLRUBackend evicts the least recently used entry at capacity. Capacity must be positive.
func WithLRUBackend(capacity int) CacheOption {
	return func(c *cacheConfig) {
		c.backend = cacheBackendLRU
		c.capacity = capacity
	}
}

// With2QBackend tracks recent and frequent entries separately. Capacity must be positive.
func With2QBackend(capacity int) CacheOption {
	return func(c *cacheConfig) {
		c.backend = cacheBackend2Q
		c.capacity = capacity
	}
}

// EnableStrictCoalescing makes Get recheck a successful shared load against the time Get began.
// By default a waiter accepts the result without checking its age.
func EnableStrictCoalescing() CacheOption {
	return func(c *cacheConfig) {
		c.enableStrictCoalescing = true
	}
}

// WithCleanupInterval specifies cleanup interval of expired items.
//
// Setting interval of 0 (or negative) will disable the cleaner.
// This means if you use non-evicting cache backend (that is, the default, built-in map backend),
// the cache keeps holding key-value pairs indefinitely.
// If cardinality of key is very large, this leads to memory leak.
//
// By default, a cleaner runs every once in 2x ttl (or every 60s if ttl == 0).
// Try tuning your cache size (and using non-map backend) before tuning this option.
// Using cleanup interval on a cache with many items may decrease the through-put,
// since the cleaner has to acquire the lock to iterate through all items.
func WithCleanupInterval(interval time.Duration) CacheOption {
	return func(c *cacheConfig) {
		c.cleanupInterval = interval
	}
}
