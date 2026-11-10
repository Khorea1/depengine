package main

import (
	"io"
	"os"

	"github.com/klauspost/compress/zstd"
)

func main() {
	r, err := zstd.NewReader(os.Stdin)
	if err != nil {
		panic(err)
	}
	defer r.Close()
	if _, err := io.Copy(os.Stdout, r); err != nil {
		panic(err)
	}
}
