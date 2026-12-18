// Package luadata evaluates text-only Lua chunks into bounded, plain data.
// It has no knowledge of tools, adapters, host facts or filesystem paths.
package luadata

import (
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
	"unicode/utf8"

	rt "github.com/arnodel/golua/runtime"
)

const (
	MaxSource = 256 << 10
	maxDepth  = 32
	maxNodes  = 32768
	maxBytes  = 2 << 20
)

// Eval requires exactly one returned table. Empty tables stay maps until
// the schema knows the destination type. No library or host binding is loaded.
func Eval(src []byte) (map[string]any, error) {
	return EvalWithInput(src, nil)
}

// EvalWithInput passes a private record as the chunk's sole vararg. Expose
// only scalar data, never Go objects, host callbacks or a shared Lua VM.
func EvalWithInput(src []byte, input map[string]any) (out map[string]any, err error) {
	if !rt.QuotasAvailable {
		return nil, errors.New("runtime quotas required for Lua")
	}
	if len(src) > MaxSource {
		return nil, fmt.Errorf("declaration source exceeds %d bytes", MaxSource)
	}
	if !utf8.Valid(src) {
		return nil, errors.New("declaration source must be UTF-8")
	}
	// A malformed input must not turn a compiler panic into a CLI crash.
	defer func() {
		if recover() != nil {
			out = nil
			err = errors.New("failed to evaluate Lua declaration")
		}
	}()
	r := rt.New(io.Discard)
	defer r.Close(&err)
	thread := r.MainThread()
	_, err = thread.CallContext(rt.RuntimeContextDef{
		HardLimits: rt.RuntimeResources{Cpu: 2_000_000, Memory: 32 << 20, Millis: 2000},
	}, func() error {
		if err := lint(r, src); err != nil {
			return err
		}
		// A nil _ENV makes even reads of undeclared globals fail instead of
		// silently dropping misspelled optional fields.
		chunk, err := r.CompileAndLoadLuaChunk("declaration", src, rt.NilValue)
		if err != nil {
			return err
		}
		result := rt.NewTerminationWith(nil, 0, true)
		var args []rt.Value
		if input != nil {
			t := rt.NewTable()
			for k, v := range input {
				r.RequireBytes(len(k))
				var value rt.Value
				switch x := v.(type) {
				case string:
					r.RequireBytes(len(x))
					value = rt.StringValue(x)
				case bool:
					value = rt.BoolValue(x)
				default:
					return fmt.Errorf("unsupported Lua input field %q", k)
				}
				r.SetTable(t, rt.StringValue(k), value)
			}
			args = []rt.Value{rt.TableValue(t)}
		}
		if err := rt.Call(thread, rt.FunctionValue(chunk), args, result); err != nil {
			return err
		}
		if len(result.Etc()) != 1 {
			return errors.New("expected exactly one returned table")
		}
		d := decoder{active: make(map[*rt.Table]bool)}
		root, err := d.value(result.Etc()[0], "$")
		if err != nil {
			return err
		}
		var ok bool
		out, ok = root.(map[string]any)
		if !ok {
			return errors.New("expected a returned record")
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

type decoder struct {
	active       map[*rt.Table]bool
	nodes, bytes int
}

func (d *decoder) value(v rt.Value, path string) (any, error) {
	d.nodes++
	if d.nodes > maxNodes {
		return nil, fmt.Errorf("%s: expanded node limit exceeded", path)
	}
	switch v.Type() {
	case rt.BoolType:
		return v.AsBool(), nil
	case rt.IntType:
		return v.AsInt(), nil
	case rt.StringType:
		s := v.AsString()
		d.bytes += len(s)
		if d.bytes > maxBytes {
			return nil, fmt.Errorf("%s: expanded byte limit exceeded", path)
		}
		if !utf8.ValidString(s) || strings.IndexByte(s, 0) >= 0 {
			return nil, fmt.Errorf("%s: expected UTF-8 text without NUL", path)
		}
		return s, nil
	case rt.TableType:
		return d.table(v.AsTable(), path)
	default:
		return nil, fmt.Errorf("%s: expected plain data (text, boolean, integer or table)", path)
	}
}

func (d *decoder) table(t *rt.Table, path string) (any, error) {
	if t.Metatable() != nil {
		return nil, fmt.Errorf("%s: metatable is forbidden", path)
	}
	if d.active[t] {
		return nil, fmt.Errorf("%s: cyclic table", path)
	}
	if len(d.active) >= maxDepth {
		return nil, fmt.Errorf("%s: depth limit exceeded", path)
	}
	d.active[t] = true
	defer delete(d.active, t)
	// Inspect raw keys, never #, pairs or __index. Count before allocating:
	// a single huge numeric index must not determine the size of the list.
	var keys []string
	n := 0
	for k, _, _ := t.Next(rt.NilValue); !k.IsNil(); k, _, _ = t.Next(k) {
		if s, ok := k.TryString(); ok {
			d.bytes += len(s)
			if d.bytes > maxBytes || len(s) > 512 || s == "" || !utf8.ValidString(s) || strings.ContainsAny(s, "\x00\r\n") {
				return nil, fmt.Errorf("%s: invalid or oversized table key", path)
			}
			keys = append(keys, s)
		} else if i, ok := k.TryInt(); ok && i > 0 {
			n++
		} else {
			return nil, fmt.Errorf("%s: expected string keys or positive integer indices", path)
		}
		if n+len(keys)+d.nodes > maxNodes {
			return nil, fmt.Errorf("%s: expanded node limit exceeded", path)
		}
	}
	if n > 0 {
		if len(keys) > 0 {
			return nil, fmt.Errorf("%s: mixed list and record keys", path)
		}
		list := make([]any, n)
		for i := range list {
			p := fmt.Sprintf("%s[%d]", path, i+1)
			raw := t.Get(rt.IntValue(int64(i + 1)))
			if raw.IsNil() {
				return nil, fmt.Errorf("%s: missing list element", p)
			}
			item, err := d.value(raw, p)
			if err != nil {
				return nil, err
			}
			list[i] = item
		}
		return list, nil
	}
	sort.Strings(keys)
	record := make(map[string]any, len(keys))
	for _, key := range keys {
		item, err := d.value(t.Get(rt.StringValue(key)), path+"."+key)
		if err != nil {
			return nil, err
		}
		record[key] = item
	}
	return record, nil
}
