package sc

import (
	"fmt"
)

// HitStats counts each Get and GetIfExists by its first lookup.
type HitStats struct {
	// Hits is the number of fresh cache hits.
	Hits uint64
	// GraceHits is the number of stale cache hits.
	GraceHits uint64
	// Misses is the number of cache misses.
	Misses uint64
	// Replacements is the number of times replaceFn is called.
	// Note that this field is incremented after replaceFn finishes to reduce lock time.
	Replacements uint64
}

type SizeStats struct {
	// Size is the current number of items in the cache.
	Size int
	// Capacity is the entry limit, or -1 for the unbounded map.
	Capacity int
}

// Stats represents cache metrics.
type Stats struct {
	HitStats
	SizeStats
}

// String returns formatted string.
func (s Stats) String() string {
	return fmt.Sprintf(
		"Hits: %d, GraceHits: %d, Misses: %d, Replacements: %d, Hit Ratio: %f, Size: %d, Capacity: %d",
		s.Hits, s.GraceHits, s.Misses, s.Replacements,
		s.HitRatio(),
		s.Size, s.Capacity,
	)
}

// HitRatio is the fraction of lookups that hit, including stale hits. It is zero before the first lookup.
func (s Stats) HitRatio() float64 {
	total := s.Hits + s.GraceHits + s.Misses
	if total == 0 {
		return 0
	}
	return float64(s.Hits+s.GraceHits) / float64(total)
}

// Stats returns a snapshot of lookup counters and cache size.
func (c *cache[K, V]) Stats() Stats {
	c.mu.Lock()
	defer c.mu.Unlock()
	return Stats{
		HitStats: c.stats,
		SizeStats: SizeStats{
			Size:     c.values.Size(),
			Capacity: c.values.Capacity(),
		},
	}
}
