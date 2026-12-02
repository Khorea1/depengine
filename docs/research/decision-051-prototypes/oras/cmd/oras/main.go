package main

import (
	"context"
	"fmt"
	"oras.land/oras-go/v2/registry/remote"
	"os"
)

func main() {
	r, e := remote.NewRepository(os.Args[1])
	if e != nil {
		panic(e)
	}
	d, e := r.Resolve(context.Background(), "latest")
	fmt.Println(d.Digest, e)
}
