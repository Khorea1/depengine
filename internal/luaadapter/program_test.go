package luaadapter

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadVerifiesSourceBeforeEvaluation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "adapter.lua")
	for _, tc := range []struct{ name, source string }{
		{"wrong kind", `return {api=1,kind="pip"}`},
		{"wrong api", `return {api=2,kind="npm"}`},
		{"extra capability", `return {api=1,kind="npm",shell=true}`},
		{"host access", `return {api=1,kind=os.getenv("NAME")}`},
		{"unbounded", `while true do end`},
		{"oversize", strings.Repeat(" ", (256<<10)+1)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := os.WriteFile(path, []byte(tc.source), 0600); err != nil {
				t.Fatal(err)
			}
			digest := fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(tc.source)))
			if _, err := Load(path, digest, "npm"); err == nil {
				t.Fatal("accepted invalid adapter")
			}
		})
	}
	if err := os.WriteFile(path, []byte("not valid Lua"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path, "sha256:"+strings.Repeat("0", 64), "npm"); err == nil || !strings.Contains(err.Error(), "SHA-256 mismatch") {
		t.Fatalf("unverified input reached evaluator: %v", err)
	}
	if _, err := Load("adapter.lua", "sha256:abc", "npm"); err == nil || !strings.Contains(err.Error(), "absolute") {
		t.Fatalf("relative path not rejected: %v", err)
	}
}
