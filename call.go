package sc

import (
	"sync"
)

// call is an in-flight or completed cache replacement call.
type call[V any] struct {
	wg sync.WaitGroup

	// Waiters read the loader's outcome only after wg.Wait returns.
	val   value[V]
	err   error
	abort func()
}
