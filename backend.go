package sc

import (
	"errors"

	"github.com/motoki317/sc/lru"
	"github.com/motoki317/sc/tq"
)

// backend represents a cache backend.
// Backend implementations does NOT need to be goroutine-safe.
type backend[K comparable, V any] interface {
	// Get the value for key.
	Get(key K) (v V, ok bool)
	// Set the value for key.
	Set(key K, v V)
	// Delete the value for key.
	Delete(key K)
	// DeleteIf deletes all values that match the predicate.
	DeleteIf(predicate func(key K, value V) bool)
	// Purge all values.
	Purge()

	// Size returns the number of items currently stored.
	Size() int
	// Capacity returns the maximum number of items that can be stored.
	Capacity() int
}

func newBackend[K comparable, V any](kind cacheBackendType, capacity int) (backend[K, V], error) {
	switch kind {
	case cacheBackendMap:
		if capacity < 0 {
			return nil, errors.New("capacity needs to be non-negative for map cache")
		}
		return make(mapBackend[K, V], capacity), nil
	case cacheBackendLRU:
		if capacity <= 0 {
			return nil, errors.New("capacity needs to be greater than 0 for LRU cache")
		}
		return lru.New[K, V](lru.WithCapacity(capacity)), nil
	case cacheBackend2Q:
		if capacity <= 0 {
			return nil, errors.New("capacity needs to be greater than 0 for 2Q cache")
		}
		return tq.New[K, V](capacity), nil
	default:
		return nil, errors.New("unknown cache backend")
	}
}

type mapBackend[K comparable, V any] map[K]V

func (m mapBackend[K, V]) Get(key K) (v V, ok bool) {
	v, ok = m[key]
	return
}

func (m mapBackend[K, V]) Set(key K, v V) {
	m[key] = v
}

func (m mapBackend[K, V]) Delete(key K) {
	delete(m, key)
}

func (m mapBackend[K, V]) DeleteIf(predicate func(key K, value V) bool) {
	for k, v := range m {
		if predicate(k, v) {
			delete(m, k)
		}
	}
}

func (m mapBackend[K, V]) Purge() {
	// This form is optimized by the Go-compiler; it calls faster internal mapclear() instead of looping, and avoids
	// allocating new memory.
	// https://go.dev/doc/go1.11#performance
	for key := range m {
		delete(m, key)
	}
}

func (m mapBackend[K, V]) Size() int {
	return len(m)
}

func (m mapBackend[K, V]) Capacity() int {
	return -1
}
