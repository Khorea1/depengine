package luadata

import (
	"strings"
	"testing"

	rt "github.com/arnodel/golua/runtime"
)

func TestPlainData(t *testing.T) {
	for _, tc := range []struct{ source, want string }{
		{"return {}, nil", "exactly one"},
		{"return 42", "record"},
		{"return {a={ [1]=1,[3]=3 }}", "$.a[2]"},
		{"return {a={ [999999999]=1 }}", "$.a[1]"},
		{"return {a={1,x=2}}", "mixed"},
		{"return {a={[false]=1}}", "$.a"},
		{"return {a=function() end}", "$.a"},
		{"return {a=1.5}", "$.a"},
		{"local t={};t.a=t;return t", "$.a: cyclic"},
		{"local t={};for i=1,35 do t={t} end;return {t=t}", "depth limit"},
		{"local t={};for i=1,16 do t={t,t} end;return {t=t}", "node limit"},
		{"local s='a';for i=1,12 do s=s..s end;local t={};for i=1,600 do t[i]=s end;return {t=t}", "byte limit"},
		{"return {a={when=false,\n['when']=true}}", "line 2: duplicate key when (first declared on line 1)"},
		{"local function x() return {1,[1]=2} end;return x()", "duplicate key"},
		{strings.Repeat(" ", MaxSource+1), "source exceeds"},
	} {
		if out, err := Eval([]byte(tc.source)); err == nil || !strings.Contains(err.Error(), tc.want) || out != nil {
			t.Errorf("want %q, got %v, data=%t", tc.want, err, out != nil)
		}
	}
}

func TestIsolatedAndBounded(t *testing.T) {
	for _, src := range []string{
		"while true do end", "local s='x';while true do s=s..s end",
		"return {x=os.getenv('HOME')}", "return {x=io.open('file')}", "return {x=require('os')}", "return {x=debug}", "return {x=load('return 1')}", "return setmetatable({}, {})", "return {x=misspelled}", "x=1;return {}",
	} {
		if result, err := Eval([]byte(src)); err == nil || result != nil {
			t.Errorf("accepted %s", src)
		}
	}
	data, err := Eval([]byte("local t={x=1};t.x=2;return {a=t,b=t}"))
	if err != nil {
		t.Fatal(err)
	}
	data["a"].(map[string]any)["x"] = false
	if data["b"].(map[string]any)["x"] != int64(2) {
		t.Fatal("shared table not copied")
	}
}

func TestRejectMetatable(t *testing.T) {
	child := rt.NewTable()
	child.SetMetatable(rt.NewTable())
	root := rt.NewTable()
	root.Set(rt.StringValue("nested"), rt.TableValue(child))
	d := decoder{active: map[*rt.Table]bool{}}
	if _, err := d.table(root, "$"); err == nil || !strings.Contains(err.Error(), "$.nested: metatable") {
		t.Fatal(err)
	}
}
