package tq

import (
	"github.com/motoki317/sc/lru"
)

// Cache tracks recent and frequent entries separately so a burst of new keys need not displace frequently used ones.
// Each key must compare equal to itself. A NaN, or a key containing a NaN that participates in equality, does not.
type Cache[K comparable, V any] struct {
	size       int
	recentSize int

	recent      *lru.Cache[K, V]
	frequent    *lru.Cache[K, V]
	recentEvict *lru.Cache[K, struct{}]
}

// New creates a new Cache.
func New[K comparable, V any](size int) *Cache[K, V] {
	const (
		recentRatio = 0.5
		ghostRatio  = 0.5
	)

	recentSize := int(float64(size) * recentRatio)
	evictSize := int(float64(size) * ghostRatio)

	recent := lru.New[K, V](lru.WithCapacity(size))
	frequent := lru.New[K, V](lru.WithCapacity(size))
	recentEvict := lru.New[K, struct{}](lru.WithCapacity(evictSize))

	return &Cache[K, V]{
		size:        size,
		recentSize:  recentSize,
		recent:      recent,
		frequent:    frequent,
		recentEvict: recentEvict,
	}
}

// Get looks up a key's value from the cache.
func (c *Cache[K, V]) Get(key K) (value V, ok bool) {
	if value, ok = c.frequent.Get(key); ok {
		return
	}

	if value, ok = c.recent.Peek(key); ok {
		c.recent.Delete(key)
		c.frequent.Set(key, value)
		return
	}

	return
}

// Set adds a value to the cache.
func (c *Cache[K, V]) Set(key K, value V) {
	if _, ok := c.frequent.Peek(key); ok {
		c.frequent.Set(key, value)
		return
	}

	if _, ok := c.recent.Peek(key); ok {
		c.recent.Delete(key)
		c.frequent.Set(key, value)
		return
	}

	if _, ok := c.recentEvict.Peek(key); ok {
		c.ensureSpace(true)
		c.recentEvict.Delete(key)
		c.frequent.Set(key, value)
		return
	}

	c.ensureSpace(false)
	c.recent.Set(key, value)
}

func (c *Cache[K, V]) ensureSpace(recentEvict bool) {
	recentLen := c.recent.Len()
	freqLen := c.frequent.Len()
	if recentLen+freqLen < c.size {
		return
	}

	// At the recent target, a returning evictee displaces a frequent entry instead.
	if recentLen > 0 && (recentLen > c.recentSize || (recentLen == c.recentSize && !recentEvict)) {
		k, _, _ := c.recent.DeleteOldest()
		c.recentEvict.Set(k, struct{}{})
		return
	}

	c.frequent.DeleteOldest()
}

// Len returns the number of items in the cache.
func (c *Cache[K, V]) Len() int {
	return c.recent.Len() + c.frequent.Len()
}

// DeleteIf removes matching residents without recording an eviction. The predicate must not mutate the cache, including through Get, which can change eviction order.
func (c *Cache[K, V]) DeleteIf(predicate func(key K, value V) bool) {
	c.frequent.DeleteIf(predicate)
	c.recent.DeleteIf(predicate)
}

// Delete removes the provided key from the cache.
func (c *Cache[K, V]) Delete(key K) {
	c.frequent.Delete(key)
	c.recent.Delete(key)
	c.recentEvict.Delete(key)
}

// Purge removes all values from the cache.
func (c *Cache[K, V]) Purge() {
	c.frequent.Purge()
	c.recent.Purge()
	c.recentEvict.Purge()
}

func (c *Cache[K, V]) Size() int {
	return c.recent.Size() + c.frequent.Size()
}

func (c *Cache[K, V]) Capacity() int {
	return c.size
}
