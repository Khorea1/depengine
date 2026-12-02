//go:build windows

package msi

import (
	"fmt"
	"os"
	"testing"

	"golang.org/x/sys/windows/registry"
)

func testRegistryKey(t *testing.T) registry.Key {
	t.Helper()
	path := fmt.Sprintf(`Software\depengine-registry-test-%d`, os.Getpid())
	key, _, err := registry.CreateKey(registry.CURRENT_USER, path, registry.READ|registry.SET_VALUE)
	if err != nil {
		t.Fatalf("CreateKey: %v", err)
	}
	t.Cleanup(func() {
		_ = key.Close()
		_ = registry.DeleteKey(registry.CURRENT_USER, path)
	})
	return key
}

func TestRegistryStringHandlesEmptyAndUnexpectedTypes(t *testing.T) {
	key := testRegistryKey(t)
	if err := key.SetStringValue("Empty", ""); err != nil {
		t.Fatalf("SetStringValue: %v", err)
	}
	if err := key.SetDWordValue("Unexpected", 1); err != nil {
		t.Fatalf("SetDWordValue: %v", err)
	}

	got, err := registryString(key, "Empty")
	if err != nil || got != "" {
		t.Fatalf("empty REG_SZ = (%q, %v), want empty string without error", got, err)
	}
	if _, err := registryString(key, "Unexpected"); err == nil {
		t.Fatal("REG_DWORD accepted as a string")
	}
}
