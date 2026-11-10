package main

import (
	"io"
	"os"

	"github.com/ulikunitz/xz"
)

func main() {
	r, err := xz.NewReader(os.Stdin)
	if err != nil {
		panic(err)
	}
	if _, err := io.Copy(os.Stdout, r); err != nil {
		panic(err)
	}
}
