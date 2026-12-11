package sc

import (
	"math/rand"
	"slices"
	"strconv"
	"strings"
	"time"
)

type testCase struct {
	name      string
	cacheOpts []CacheOption
}

func nonStrictCaches(cap int) []testCase {
	return []testCase{
		{name: "map cache", cacheOpts: []CacheOption{WithMapBackend(cap)}},
		{name: "LRU cache", cacheOpts: []CacheOption{WithLRUBackend(cap)}},
		{name: "2Q cache", cacheOpts: []CacheOption{With2QBackend(cap)}},
	}
}

func strictCaches(cap int) []testCase {
	cases := nonStrictCaches(cap)
	for i := range cases {
		cases[i].name = "strict " + cases[i].name
		cases[i].cacheOpts = append(cases[i].cacheOpts, EnableStrictCoalescing())
	}
	return cases
}

func allCaches(cap int) []testCase {
	return append(nonStrictCaches(cap), strictCaches(cap)...)
}

func evictingCaches(cap int) []testCase {
	return slices.DeleteFunc(allCaches(cap), func(c testCase) bool { return strings.HasSuffix(c.name, "map cache") })
}

func newZipfian(s, v float64, size uint64) func() string {
	zipf := rand.NewZipf(rand.New(rand.NewSource(time.Now().UnixNano())), s, v, size)
	return func() string {
		return strconv.Itoa(int(zipf.Uint64()))
	}
}

func newKeys(next func() string, size int) []string {
	keys := make([]string, size)
	for i := 0; i < size; i++ {
		keys[i] = next()
	}
	return keys
}
