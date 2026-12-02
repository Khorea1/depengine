package main

import (
	"context"
	"fmt"
	"github.com/Khorea1/depengine/internal/containerregistry"
	"os"
)

func main() {
	d, e := containerregistry.ResolveTagDigest(context.Background(), os.Args[1], "latest", nil)
	fmt.Println(d, e)
}
