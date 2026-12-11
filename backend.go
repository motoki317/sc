package sc

import (
	"github.com/motoki317/sc/lru"
	"github.com/motoki317/sc/tq"
)

// The cache serializes backend operations. Implementations need not synchronize callers.
type backend[K comparable, V any] interface {
	Get(key K) (v V, ok bool)
	Set(key K, v V)
	Delete(key K)
	DeleteIf(predicate func(key K, value V) bool)
	Purge()

	// Size returns the number of items currently stored.
	Size() int
	// Capacity returns the maximum number of items that can be stored.
	Capacity() int
}

type mapBackend[K comparable, V any] map[K]V

func newMapBackend[K comparable, V any](cap int) backend[K, V] {
	return mapBackend[K, V](make(map[K]V, cap))
}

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

func newLRUBackend[K comparable, V any](cap int) backend[K, V] {
	return lru.New[K, V](lru.WithCapacity(cap))
}

func new2QBackend[K comparable, V any](cap int) backend[K, V] {
	return tq.New[K, V](cap)
}
