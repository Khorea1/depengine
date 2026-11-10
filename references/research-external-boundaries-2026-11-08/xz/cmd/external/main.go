package main

import (
	"os"
	"os/exec"
)

func main() {
	cmd := exec.Command("xz", "-d", "-c")
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		panic(err)
	}
}
