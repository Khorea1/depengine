package platform

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/Khorea1/depengine/internal/native"
	"github.com/Khorea1/depengine/internal/run"
)

type detectorRunner struct {
	commands map[string]string
	paths    map[string]bool
}

func (r *detectorRunner) ExecutionAllowed() bool { return true }

func (r *detectorRunner) LookPath(_ context.Context, name string) bool {
	return r.paths[name]
}

func (r *detectorRunner) Run(_ context.Context, name string, args ...string) run.Result {
	key := strings.Join(append([]string{name}, args...), " ")
	out, ok := r.commands[key]
	if !ok {
		return run.Result{ExitCode: 127}
	}
	return run.Result{Stdout: []byte(out)}
}

func fixtureDetector(files map[string]string, env map[string]string, commands map[string]string, paths map[string]bool) hostDetector {
	return hostDetector{
		runner: &detectorRunner{commands: commands, paths: paths},
		goos:   "linux",
		goarch: "amd64",
		getenv: func(key string) string { return env[key] },
		readFile: func(path string) ([]byte, error) {
			if value, ok := files[path]; ok {
				return []byte(value), nil
			}
			return nil, errors.New("not found")
		},
		exists: func(path string) bool {
			_, ok := files[path]
			return ok
		},
		isDir:        func(path string) bool { return files[path] == "<dir>" },
		isExecutable: func(path string) bool { return files[path] == "<exe>" },
		readlink: func(path string) (string, error) {
			if value, ok := files[path]; ok && strings.HasPrefix(value, "->") {
				return strings.TrimPrefix(value, "->"), nil
			}
			return "", errors.New("not a link")
		},
	}
}

func baseCommands() map[string]string {
	return map[string]string{
		"uname -s": "Linux\n",
		"uname -r": "6.12.0\n",
		"uname -m": "x86_64\n",
	}
}

func TestDetectorLinuxOSReleaseAndRuntimeTraits(t *testing.T) {
	commands := baseCommands()
	commands["ldd --version"] = "ldd (GNU C Library) 2.40\n"
	d := fixtureDetector(
		map[string]string{
			"/etc/os-release":     "ID=ubuntu\nNAME=Ubuntu\nPRETTY_NAME=\"Ubuntu 24.04 LTS\"\nID_LIKE=debian\nVERSION_ID=24.04\n",
			"/proc/version":       "Linux version 6.12 Microsoft WSL2",
			"/.dockerenv":         "",
			"/run/systemd/system": "<dir>",
		},
		map[string]string{}, commands, map[string]bool{"ldd": true},
	)
	facts := d.detect(context.Background())
	if facts.DistroID != "ubuntu" || facts.DistroVersion != "24.04" || facts.DistroIDLike != "debian" {
		t.Fatalf("unexpected distro facts: %#v", facts)
	}
	if facts.TargetArch != "x86_64" || facts.OS != "linux" || facts.Libc != "glibc" || facts.InitSystem != "systemd" {
		t.Fatalf("unexpected runtime facts: %#v", facts)
	}
	if !facts.IsWSL || !facts.IsContainer {
		t.Fatalf("environment flags not detected: %#v", facts)
	}
}

func TestDetectorTermuxAndProotPrecedence(t *testing.T) {
	t.Run("bare termux", func(t *testing.T) {
		d := fixtureDetector(nil, map[string]string{"TERMUX_VERSION": "0.119"}, baseCommands(), nil)
		facts := d.detect(context.Background())
		if facts.DistroID != "termux" || (facts.IsAndroid == nil || !*facts.IsAndroid) || facts.DetectionMethod != "termux" {
			t.Fatalf("facts = %#v", facts)
		}
	})

	t.Run("proot guest wins", func(t *testing.T) {
		d := fixtureDetector(
			map[string]string{"/etc/os-release": "ID=debian\nNAME=Debian\nVERSION_ID=13\n"},
			map[string]string{"TERMUX_VERSION": "0.119", "PREFIX": "/data/data/com.termux/files/usr"},
			baseCommands(), nil,
		)
		facts := d.detect(context.Background())
		if facts.DistroID != "debian" || facts.IsAndroid == nil || *facts.IsAndroid || facts.DetectionMethod != "os-release" {
			t.Fatalf("facts = %#v", facts)
		}
	})
}

func TestDetectorAndroidAndProotPrecedence(t *testing.T) {
	t.Run("android", func(t *testing.T) {
		commands := baseCommands()
		commands["getprop ro.build.version.release"] = "16\n"
		d := fixtureDetector(map[string]string{"/system/build.prop": "present"}, nil, commands, map[string]bool{"getprop": true})
		facts := d.detect(context.Background())
		if facts.DistroID != "android" || facts.DistroVersion != "16" || (facts.IsAndroid == nil || !*facts.IsAndroid) {
			t.Fatalf("facts = %#v", facts)
		}
	})

	t.Run("linux guest wins", func(t *testing.T) {
		d := fixtureDetector(
			map[string]string{"/system/build.prop": "present", "/etc/os-release": "ID=arch\nNAME=Arch Linux\n"},
			nil, baseCommands(), map[string]bool{"getprop": true},
		)
		facts := d.detect(context.Background())
		if facts.DistroID != "arch" || facts.IsAndroid == nil || *facts.IsAndroid {
			t.Fatalf("facts = %#v", facts)
		}
	})
}

func TestDetectorDarwinBSDAndWindows(t *testing.T) {
	t.Run("darwin", func(t *testing.T) {
		commands := map[string]string{
			"uname -s": "Darwin", "uname -r": "25.0.0", "uname -m": "arm64",
			"sw_vers -productName": "macOS", "sw_vers -productVersion": "16.0",
		}
		d := fixtureDetector(nil, nil, commands, nil)
		d.goos, d.goarch = "darwin", "arm64"
		facts := d.detect(context.Background())
		if facts.DistroID != "macos" || facts.DistroVersion != "16.0" || facts.TargetArch != "arm64" {
			t.Fatalf("facts = %#v", facts)
		}
	})

	t.Run("freebsd", func(t *testing.T) {
		commands := map[string]string{"uname -s": "FreeBSD", "uname -r": "15.0", "uname -m": "amd64"}
		d := fixtureDetector(nil, nil, commands, nil)
		d.goos = "freebsd"
		facts := d.detect(context.Background())
		if facts.DistroID != "freebsd" || facts.DetectionMethod != "bsd" {
			t.Fatalf("facts = %#v", facts)
		}
	})

	t.Run("native windows", func(t *testing.T) {
		commands := map[string]string{"cmd.exe /d /c ver": "Microsoft Windows [Version 10.0.26100.4652]"}
		d := fixtureDetector(nil, nil, commands, nil)
		d.goos, d.goarch = "windows", "amd64"
		facts := d.detect(context.Background())
		if facts.DistroID != "windows" || facts.DistroVersion != "10.0.26100.4652" || facts.DetectionMethod != "go-builtin+cmd-ver" {
			t.Fatalf("facts = %#v", facts)
		}
	})
}

func TestDetectorCoversEveryKnownNativeClan(t *testing.T) {
	type fixture struct {
		files    map[string]string
		env      map[string]string
		commands map[string]string
		paths    map[string]bool
		goos     string
		goarch   string
	}

	osRelease := func(id string) map[string]string {
		return map[string]string{"/etc/os-release": "ID=" + id + "\nNAME=" + id + "\n"}
	}

	cases := map[string]fixture{
		"debian":  {files: osRelease("ubuntu")},
		"arch":    {files: osRelease("arch")},
		"fedora":  {files: osRelease("fedora")},
		"suse":    {files: osRelease("opensuse-tumbleweed")},
		"alpine":  {files: osRelease("alpine")},
		"void":    {files: osRelease("void")},
		"gentoo":  {files: osRelease("gentoo")},
		"mint":    {files: osRelease("linuxmint")},
		"opkg":    {files: map[string]string{"/etc/os-release": "ID=openwrt\nNAME=OpenWrt\nVERSION_ID=24.10\n"}},
		"openwrt": {files: map[string]string{"/etc/os-release": "ID=openwrt\nNAME=OpenWrt\nVERSION_ID=25.12\n"}},
		"termux":  {env: map[string]string{"TERMUX_VERSION": "0.119"}},
		"macos": {
			commands: map[string]string{
				"uname -s": "Darwin",
				"uname -r": "25.0.0",
				"uname -m": "arm64",
			},
			goos: "darwin", goarch: "arm64",
		},
		"freebsd": {
			commands: map[string]string{"uname -s": "FreeBSD", "uname -r": "15.0", "uname -m": "amd64"},
			goos:     "freebsd",
		},
		"openbsd": {
			commands: map[string]string{"uname -s": "OpenBSD", "uname -r": "7.8", "uname -m": "amd64"},
			goos:     "openbsd",
		},
		"netbsd": {
			commands: map[string]string{"uname -s": "NetBSD", "uname -r": "10.1", "uname -m": "amd64"},
			goos:     "netbsd",
		},
		"windows": {
			commands: map[string]string{"cmd.exe /d /c ver": "Microsoft Windows [Version 10.0.26100.4652]"},
			goos:     "windows", goarch: "amd64",
		},
	}

	for _, clan := range native.KnownClans() {
		tc, ok := cases[clan]
		if !ok {
			t.Fatalf("native clan %q has no host-detection fixture", clan)
		}
		t.Run(clan, func(t *testing.T) {
			commands := tc.commands
			if commands == nil {
				commands = baseCommands()
			}
			d := fixtureDetector(tc.files, tc.env, commands, tc.paths)
			if tc.goos != "" {
				d.goos = tc.goos
			}
			if tc.goarch != "" {
				d.goarch = tc.goarch
			}
			facts := d.detect(context.Background())
			if got := ResolveFamily(facts); got != clan {
				t.Fatalf("ResolveFamily(%#v) = %q, want %q", facts, got, clan)
			}
		})
	}
}

func TestKnownFamiliesCoverResolveFamilyOutputs(t *testing.T) {
	known := make(map[string]bool)
	for _, family := range KnownFamilies() {
		known[family] = true
	}

	for id, want := range idToFamily {
		got := ResolveFamily(&Facts{DistroID: id})
		if got != want {
			t.Fatalf("ResolveFamily(%q) = %q, want %q", id, got, want)
		}
		if !known[got] {
			t.Fatalf("ResolveFamily(%q) produced family %q missing from KnownFamilies", id, got)
		}
	}
	for _, rule := range likeTokenPriority {
		got := ResolveFamily(&Facts{DistroID: "derivative", DistroIDLike: rule.Token})
		if !known[got] {
			t.Fatalf("ID_LIKE %q produced family %q missing from KnownFamilies", rule.Token, got)
		}
	}
	for _, facts := range []*Facts{nil, &Facts{IsAndroid: new(true)}} {
		got := ResolveFamily(facts)
		if !known[got] {
			t.Fatalf("ResolveFamily(%#v) produced family %q missing from KnownFamilies", facts, got)
		}
	}
}

func TestDetectorAndroidRuntimeWithoutMarkers(t *testing.T) {
	d := fixtureDetector(nil, nil, baseCommands(), nil)
	d.goos = "android"
	facts := d.detect(context.Background())
	if facts.IsAndroid == nil || !*facts.IsAndroid {
		t.Fatalf("android runtime without markers: %#v", facts)
	}

	guest := fixtureDetector(
		map[string]string{"/etc/os-release": "ID=debian\nNAME=Debian\n"},
		nil, baseCommands(), nil,
	)
	guest.goos = "android"
	facts = guest.detect(context.Background())
	if facts.DistroID != "debian" || facts.IsAndroid == nil || *facts.IsAndroid {
		t.Fatalf("identified guest on android runtime: %#v", facts)
	}
}

// Ratified 2026-12-21: native detection that identifies nothing records
// is_android as unknown (nil), not an explicit false. False requires
// conclusive evidence: an identified guest/branch or a non-Linux kernel.
func TestDetectorUnidentifiedLinuxRecordsAndroidUnknown(t *testing.T) {
	t.Run("linux uname fallback without os-release or markers", func(t *testing.T) {
		d := fixtureDetector(nil, nil, baseCommands(), nil)
		facts := d.detect(context.Background())
		if facts.DetectionMethod != "uname-fallback" {
			t.Fatalf("detection method = %q, want uname-fallback (%#v)", facts.DetectionMethod, facts)
		}
		if facts.IsAndroid != nil {
			t.Fatalf("unidentified Linux host: is_android = %v, want unknown (nil)", *facts.IsAndroid)
		}
	})

	t.Run("linux with unidentifying os-release", func(t *testing.T) {
		d := fixtureDetector(
			map[string]string{"/etc/os-release": "VERSION_ID=1\n"},
			nil, baseCommands(), nil,
		)
		facts := d.detect(context.Background())
		if facts.IsAndroid != nil {
			t.Fatalf("unidentifying os-release: is_android = %v, want unknown (nil)", *facts.IsAndroid)
		}
	})

	t.Run("identified guest is conclusive false", func(t *testing.T) {
		d := fixtureDetector(
			map[string]string{"/etc/os-release": "ID=debian\nNAME=Debian\n"},
			nil, baseCommands(), nil,
		)
		facts := d.detect(context.Background())
		if facts.IsAndroid == nil || *facts.IsAndroid {
			t.Fatalf("identified guest: %#v, want is_android=false", facts)
		}
	})

	t.Run("os-release identifying android is conclusive true", func(t *testing.T) {
		d := fixtureDetector(
			map[string]string{"/etc/os-release": "ID=android\nNAME=Android\n"},
			nil, baseCommands(), nil,
		)
		facts := d.detect(context.Background())
		if facts.IsAndroid == nil || !*facts.IsAndroid {
			t.Fatalf("os-release ID=android: %#v, want is_android=true", facts)
		}
	})

	t.Run("non-linux kernel fallback is conclusive false", func(t *testing.T) {
		commands := map[string]string{"uname -s": "SunOS\n", "uname -r": "5.11\n", "uname -m": "sun4v\n"}
		d := fixtureDetector(nil, nil, commands, nil)
		facts := d.detect(context.Background())
		if facts.IsAndroid == nil || *facts.IsAndroid {
			t.Fatalf("non-Linux kernel: %#v, want is_android=false", facts)
		}
	})

	t.Run("identified non-android branches are conclusive false", func(t *testing.T) {
		darwin := fixtureDetector(nil, nil, map[string]string{
			"uname -s": "Darwin", "uname -r": "25.0.0", "uname -m": "arm64",
		}, nil)
		darwin.goos, darwin.goarch = "darwin", "arm64"
		if facts := darwin.detect(context.Background()); facts.IsAndroid == nil || *facts.IsAndroid {
			t.Fatalf("darwin: %#v, want is_android=false", facts)
		}

		posixWindows := fixtureDetector(nil, nil, map[string]string{
			"uname -s": "MINGW64_NT-10.0", "uname -r": "3.4", "uname -m": "x86_64",
		}, nil)
		posixWindows.goos = "windows"
		if facts := posixWindows.detect(context.Background()); facts.IsAndroid == nil || *facts.IsAndroid {
			t.Fatalf("posix windows: %#v, want is_android=false", facts)
		}

		nativeWindows := fixtureDetector(nil, nil, map[string]string{
			"cmd.exe /d /c ver": "Microsoft Windows [Version 10.0.26100.4652]",
		}, nil)
		nativeWindows.goos, nativeWindows.goarch = "windows", "amd64"
		if facts := nativeWindows.detect(context.Background()); facts.IsAndroid == nil || *facts.IsAndroid {
			t.Fatalf("native windows: %#v, want is_android=false", facts)
		}
	})
}

func TestDetectorPOSIXWindowsReportsWindowsOS(t *testing.T) {
	for _, kernel := range []string{"MINGW64_NT-10.0-26100", "MSYS_NT-10.0-26100", "CYGWIN_NT-10.0-26100"} {
		t.Run(kernel, func(t *testing.T) {
			d := fixtureDetector(nil, nil, map[string]string{
				"uname -s": kernel, "uname -r": "3.4", "uname -m": "x86_64",
			}, nil)
			d.goos = "windows"
			facts := d.detect(context.Background())
			if facts.OS != "windows" {
				t.Fatalf("OS = %q, want windows so when={os=[windows]} matches (facts=%#v)", facts.OS, facts)
			}
			if facts.DistroID != "windows" || facts.TargetFamily != "windows" || facts.DetectionMethod != "windows-posix-layer" {
				t.Fatalf("unexpected POSIX windows facts: %#v", facts)
			}
		})
	}
}
