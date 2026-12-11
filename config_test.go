package sc

import (
	"math"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestDefaultCleanupInterval(t *testing.T) {
	const maxTTL = time.Duration(math.MaxInt64)
	for _, tt := range []struct{ ttl, want time.Duration }{
		{0, time.Minute},
		{maxTTL / 2, maxTTL - 1},
		{maxTTL/2 + 1, maxTTL},
		{maxTTL, maxTTL},
	} {
		assert.Equalf(t, tt.want, defaultConfig(tt.ttl).cleanupInterval, "ttl=%v", tt.ttl)
	}
}
