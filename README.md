# sc

[![GitHub release](https://img.shields.io/github/release/motoki317/sc.svg)](https://github.com/motoki317/sc/releases/)
![CI main](https://github.com/motoki317/sc/actions/workflows/main.yaml/badge.svg)
[![codecov](https://codecov.io/gh/motoki317/sc/branch/master/graph/badge.svg)](https://codecov.io/gh/motoki317/sc)
[![Go Reference](https://pkg.go.dev/badge/github.com/motoki317/sc.svg)](https://pkg.go.dev/github.com/motoki317/sc)

sc caches the results of a Go function in memory. Concurrent callers can share a load for the same key. If your data can be a little out of date, the cache can serve the previous result while it refreshes in the background.

- [Quickstart](docs/quickstart.md): see two reads use one load. Requires Go 1.24 or newer.
- [Guide](docs/guide.md): choose a refresh policy, bound the cache, and invalidate an entry after a write.
- [Go reference](https://pkg.go.dev/github.com/motoki317/sc): constructors, options, methods, stats, and a [worked example](example_test.go).
- [Introduction slides](https://speakerdeck.com/motoki317/effective-generic-cache-in-golang) (Japanese).

## License and acknowledgements

sc uses the [MIT License](LICENSE). The [LRU](lru/doc.go) and [2Q](tq/doc.go) packages credit their upstream sources.

- [go-chi/stampede](https://github.com/go-chi/stampede) inspired the cache layer and request coalescing.
- [singleflight](https://pkg.go.dev/golang.org/x/sync/singleflight) informed the implementation of shared loads.
- [Songmu/smartcache](https://github.com/Songmu/smartcache) inspired graceful replacement. The term “graceful” comes from [Varnish](https://varnish-cache.org/).
- [methane/zerotimecache](https://github.com/methane/zerotimecache) inspired zero-duration caching.
