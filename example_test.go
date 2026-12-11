package sc_test

import (
	"context"
	"fmt"
	"time"

	"github.com/motoki317/sc"
)

type HeavyData struct {
	Data string
}

func retrieveHeavyData(_ context.Context, name string) (*HeavyData, error) {
	return &HeavyData{
		Data: "my-data-" + name,
	}, nil
}

func Example() {
	cache := sc.NewMust(retrieveHeavyData, time.Minute, 2*time.Minute, sc.WithLRUBackend(500))
	for _, name := range []string{"foo", "bar", "foo", "bar"} {
		data, err := cache.Get(context.Background(), name)
		if err != nil {
			panic(err)
		}
		fmt.Println(data.Data)
	}
	// Output:
	// my-data-foo
	// my-data-bar
	// my-data-foo
	// my-data-bar
}
