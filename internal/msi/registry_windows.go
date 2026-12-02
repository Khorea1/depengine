//go:build windows

package msi

import (
	"errors"
	"strings"

	"golang.org/x/sys/windows/registry"
)

const uninstallKey = `SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall`

type windowsRegistry struct{}

func newProductFinder() productFinder { return windowsRegistry{} }

func (windowsRegistry) Find(name, publisher string) (string, bool, error) {
	for _, root := range []registry.Key{registry.CURRENT_USER, registry.LOCAL_MACHINE} {
		for _, view := range []uint32{registry.WOW64_64KEY, registry.WOW64_32KEY} {
			code, ok, err := findInRegistry(root, view, name, publisher)
			if err != nil && !errors.Is(err, registry.ErrNotExist) {
				return "", false, err
			}
			if ok {
				return code, true, nil
			}
		}
	}
	return "", false, nil
}

func findInRegistry(root registry.Key, view uint32, name, publisher string) (string, bool, error) {
	key, err := registry.OpenKey(root, uninstallKey, registry.READ|view)
	if err != nil {
		return "", false, err
	}
	defer func() { _ = key.Close() }()
	subNames, err := key.ReadSubKeyNames(-1)
	if err != nil {
		return "", false, err
	}
	for _, subName := range subNames {
		if !strings.HasPrefix(subName, "{") || !strings.HasSuffix(subName, "}") {
			continue
		}
		sub, err := registry.OpenKey(key, subName, registry.READ|view)
		if err != nil {
			if errors.Is(err, registry.ErrNotExist) {
				continue
			}
			return "", false, err
		}
		display, displayErr := registryString(sub, "DisplayName")
		vendor, vendorErr := registryString(sub, "Publisher")
		code := subName
		if productCode, err := registryString(sub, "ProductCode"); err == nil && productCode != "" {
			code = productCode
		} else if err != nil && !errors.Is(err, registry.ErrNotExist) {
			_ = sub.Close()
			return "", false, err
		}
		_ = sub.Close()
		if displayErr != nil && !errors.Is(displayErr, registry.ErrNotExist) {
			return "", false, displayErr
		}
		if vendorErr != nil && !errors.Is(vendorErr, registry.ErrNotExist) {
			return "", false, vendorErr
		}
		if displayErr == nil && display == name && strings.HasPrefix(code, "{") && strings.HasSuffix(code, "}") && (publisher == "" || (vendorErr == nil && vendor == publisher)) {
			return code, true, nil
		}
	}
	return "", false, nil
}

func registryString(key registry.Key, name string) (string, error) {
	value, _, err := key.GetStringValue(name)
	return value, err
}
