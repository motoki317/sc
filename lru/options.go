package lru

const (
	// DefaultCapacity is the default cache capacity
	DefaultCapacity = 10000
)

// CacheOption configures a lru cache.
type CacheOption interface {
	apply(*options)
}

type funcCacheOption func(o *options)

func (f funcCacheOption) apply(o *options) {
	f(o)
}

// WithCapacity configures how many items can be stored before old items begin
// to be deleted.
func WithCapacity(capacity int) CacheOption {
	return funcCacheOption(func(o *options) {
		o.capacity = capacity
	})
}

type options struct {
	capacity int
}

func defaultOptions() *options {
	return &options{
		capacity: DefaultCapacity,
	}
}
