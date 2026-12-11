package sc

import (
	"time"
)

var t0 = time.Now()

// monoTime measures elapsed nanoseconds on the monotonic clock.
type monoTime int64

func monoTimeNow() monoTime {
	return monoTime(time.Since(t0))
}

type value[V any] struct {
	v V
	// Age starts at the loader call. An integer timestamp keeps the entry pointer-free when V has no pointers.
	created monoTime
}

func (v *value[V]) isFresh(now monoTime, freshFor time.Duration) bool {
	return !v.isExpired(now, freshFor)
}

func (v *value[V]) isExpired(now monoTime, ttl time.Duration) bool {
	return time.Duration(now-v.created) > ttl
}
