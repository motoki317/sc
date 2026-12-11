package sc

import (
	"context"
	"math"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestCache_PurgeNaN(t *testing.T) {
	for _, tc := range nonStrictCaches(10) {
		t.Run(tc.name, func(t *testing.T) {
			c := NewMust(func(context.Context, float64) (int, error) { return 0, nil }, 0, 0, append(tc.cacheOpts, WithCleanupInterval(0))...)
			key := math.NaN()
			c.calls[key] = &call[int]{}
			c.values.Set(key, value[int]{})
			c.Purge()
			assert.Empty(t, c.calls)
			c.values.DeleteIf(func(float64, value[int]) bool {
				t.Error("purged key remains in backend")
				return false
			})
		})
	}
}
