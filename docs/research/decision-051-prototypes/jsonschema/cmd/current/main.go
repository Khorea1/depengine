package main

import (
	"fmt"
	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/validate"
	"os"
)

func main() {
	s, e := config.ParseProjectSchema(os.Args[1], nil)
	if e != nil {
		fmt.Println(e)
		return
	}
	fmt.Println(validate.ValidateSchema(s, nil).HasErrors())
}
