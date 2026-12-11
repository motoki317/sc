# Cache a function result

With Go 1.24 or newer, create a module and add sc:

```sh
mkdir cache-demo
cd cache-demo
go mod init example.com/cache-demo
go get github.com/motoki317/sc
```

Save this as `main.go`:

```go
package main

import (
	"context"
	"fmt"
	"time"

	"github.com/motoki317/sc"
)

func main() {
	load := func(_ context.Context, key string) (int, error) {
		fmt.Println("loading", key)
		return len(key), nil
	}
	cache := sc.NewMust(load, time.Minute, time.Minute)
	for range 2 {
		size, err := cache.Get(context.Background(), "apple")
		if err != nil {
			panic(err)
		}
		fmt.Println(size)
	}
}
```

Run it:

```sh
go run .
```

```text
loading apple
5
5
```

The second read returns the stored result without calling `load`. To refresh without making the reader wait, see the [guide](guide.md).
