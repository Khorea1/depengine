package main

import (
	"encoding/json"
	"fmt"
	"github.com/pelletier/go-toml/v2"
	"github.com/santhosh-tekuri/jsonschema/v5"
	"os"
)

func main() {
	s, e := jsonschema.Compile(os.Args[1])
	if e != nil {
		fmt.Println(e)
		return
	}
	b, e := os.ReadFile(os.Args[2])
	if e != nil {
		fmt.Println(e)
		return
	}
	var m map[string]any
	e = toml.Unmarshal(b, &m)
	if e != nil {
		fmt.Println(e)
		return
	}
	b, e = json.Marshal(m)
	if e != nil {
		fmt.Println(e)
		return
	}
	var v any
	e = json.Unmarshal(b, &v)
	if e != nil {
		fmt.Println(e)
		return
	}
	fmt.Println(s.Validate(v))
}
