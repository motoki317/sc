package sc

import (
	"runtime"
	"time"
	"weak"
)

// Cleaner ownership follows https://github.com/patrickmn/go-cache/blob/46f407853014144407b6c2ec7ccc76bf67958d93/cache.go#L1115.
type cleaner[K comparable, V any] struct {
	closer chan struct{}
	// A cached value can point back to the wrapper. A strong reference here would keep that cycle alive.
	c weak.Pointer[cache[K, V]]
}

func startCleaner[K comparable, V any](c *Cache[K, V], interval time.Duration) {
	closer := make(chan struct{})
	cl := &cleaner[K, V]{
		closer: closer,
		c:      weak.Make(c.cache),
	}
	go cl.run(interval)
	runtime.AddCleanup(c, stopCleaner, closer)
}

func (cl *cleaner[K, V]) run(interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			c := cl.c.Value()
			if c == nil {
				return
			}
			c.cleanup()
		case <-cl.closer:
			return
		}
	}
}

func stopCleaner(closer chan<- struct{}) {
	close(closer)
}
