package luadata

import (
	"errors"
	"fmt"
	"reflect"

	"github.com/arnodel/golua/ast"
	rt "github.com/arnodel/golua/runtime"
)

// Literal duplicates disappear after evaluation. Check constructors, including
// ones in helper functions, without treating later assignments as duplicates.
func lint(r *rt.Runtime, src []byte) error {
	block, size, err := r.ParseLuaChunk("declaration", src)
	if err != nil {
		return err
	}
	defer r.ReleaseMem(size)
	return walk(reflect.ValueOf(block), 0)
}

// The AST has separate visitor interfaces per statement and expression, with
// no recursive walker. Descend exported child nodes, skipping token locations.
func walk(v reflect.Value, depth int) error {
	if depth > 256 {
		return errors.New("declaration syntax nesting limit exceeded")
	}
	switch v.Kind() {
	case reflect.Interface, reflect.Pointer:
		return walk(v.Elem(), depth+1)
	case reflect.Slice:
		if v.Type().Elem().Kind() == reflect.Uint8 {
			return nil
		}
		for i := 0; i < v.Len(); i++ {
			if err := walk(v.Index(i), depth+1); err != nil {
				return err
			}
		}
	case reflect.Struct:
		switch node := v.Interface().(type) {
		case ast.Location:
			return nil
		case ast.TableConstructor:
			if err := checkKeys(node); err != nil {
				return err
			}
		}
		for i := 0; i < v.NumField(); i++ {
			if field := v.Field(i); field.CanInterface() {
				if err := walk(field, depth+1); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func checkKeys(node ast.TableConstructor) error {
	seen := map[any]int{}
	var next uint64
	for _, field := range node.Fields {
		var key any
		switch k := field.Key.(type) {
		case ast.String:
			key = string(k.Val)
		case ast.Int:
			key = k.Val
		case ast.NoTableKey:
			next++
			key = next
		default:
			continue
		}
		pos := field.StartPos()
		if pos == nil {
			continue
		}
		if first, ok := seen[key]; ok {
			return fmt.Errorf("line %d: duplicate key %v (first declared on line %d)", pos.Line, key, first)
		}
		seen[key] = pos.Line
	}
	return nil
}
