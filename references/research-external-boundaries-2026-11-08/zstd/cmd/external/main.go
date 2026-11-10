package main

import (
	"os"
	"os/exec"
)

func main() {
	cmd := exec.Command("zstd", "-q", "-d", "-c")
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		panic(err)
	}
}
