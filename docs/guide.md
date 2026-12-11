# Using the cache

## Choose how long readers can wait for fresh data

The cache measures a value's age from the start of its load. Set `freshFor` to the age at which a reader can start a refresh, and `ttl` to the maximum age for reusing a stored entry. A [caller waiting on a load](#decide-whether-a-waiter-can-reuse-an-older-load) follows a different rule. For example, with `freshFor` of one minute and `ttl` of two:

- Through the first minute, `Get` returns the cached value.
- After one minute and through the second, `Get` returns the old value without waiting and starts a refresh if none is running.
- After two minutes, or if the key is missing, `Get` waits for a load. The cache does not store loader errors.

Set the durations equal to skip the stale interval. The loader receives the initiating caller's context values, but not its cancellation or deadline. Set a timeout inside the loader if the data source needs one.

## Limit the number of entries

The default map has no capacity limit. For a bounded cache, pass `sc.WithLRUBackend(capacity)` to `New` to evict the least recently used entry, or `sc.With2QBackend(capacity)` to track recent and frequent entries separately. With sc v1.8.2, use a capacity of at least two for 2Q. Expiration determines what a lookup can reuse. A periodic cleaner removes expired entries from storage. See the [cache options](https://pkg.go.dev/github.com/motoki317/sc#CacheOption) for capacity and cleanup settings.

## Invalidate after a write

There is no `Set`: the loader is the one path from the data source into the cache, so concurrent misses do not each need to fetch and store their own copy. Write to the data source first. Once the write succeeds, call `cache.Forget(key)`. The next `cache.Get(ctx, key)` can start a new load even if the old one is still running. Callers already waiting on the old load can receive its result, but it cannot repopulate the cache.

## Decide whether a waiter can reuse an older load

By default, a caller waiting on a load returns its result. With `sc.EnableStrictCoalescing()`, the caller checks a successful result against the time it called `Get`. If the result was already expired then, the caller starts or joins another load. This does not disable serving stale values during the refresh interval.

The `Get()` row identifies each caller. The `returned value` row shows which load supplied its value. With `freshFor` and `ttl` both zero, compare strict mode:

```text
Get() is called....: 1  2     3 4
returned value.....: 1  2     3 3
replaceFn is called: 1---->12---->23---->3
```

with the default:

```text
Get() is called....: 1  2     3 4
returned value.....: 1  1     2 2
replaceFn is called: 1---->1  2---->2
```

With both durations set to one second, the fourth caller arrives after the first value expires. In strict mode:

```text
Elapsed time (s)...: 0         1         2
Get() is called....: 1  2    3   4    5
returned value.....: 1  1    1   2    2
replaceFn is called: 1------------>12------------>2
```

With the default:

```text
Elapsed time (s)...: 0         1         2
Get() is called....: 1  2    3   4    5
returned value.....: 1  1    1   1    2
replaceFn is called: 1------------>1  2------------>2
```

The [zero-time cache article](https://qiita.com/methane/items/27ccaee5b989fb5fca72) (Japanese) describes the zero-duration case.
