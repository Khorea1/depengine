package httpdownload

import (
	"strings"
	"testing"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/plan"
	"github.com/Khorea1/depengine/internal/platform"
)

func debCandidate(when *config.Condition) *config.MethodCandidate {
	return &config.MethodCandidate{
		Kind: "http",
		When: when,
		Config: map[string]any{
			"url": "https://example.test/tool-linux-amd64.deb",
		},
	}
}

func TestDebHostCompatibilityAllowsDebianFamilies(t *testing.T) {
	for _, clan := range []string{"debian", "mint"} {
		t.Run(clan, func(t *testing.T) {
			if err := checkDebHostCompatibility(debCandidate(nil), &platform.Facts{DistroID: clan}, clan); err != nil {
				t.Fatalf("checkDebHostCompatibility() = %v", err)
			}
		})
	}
}

func TestDebHostCompatibilityRejectsUnscopedTermuxPackage(t *testing.T) {
	err := checkDebHostCompatibility(debCandidate(nil), &platform.Facts{DistroID: "termux", IsAndroid: new(true)}, "termux")
	if err == nil {
		t.Fatal("checkDebHostCompatibility() accepted unscoped .deb on native Termux")
	}
	if got := err.Error(); !strings.Contains(got, "not assumed Debian-compatible on native Termux") {
		t.Fatalf("error = %q", got)
	}
}

func TestDebHostCompatibilityAllowsExplicitTermuxPackage(t *testing.T) {
	facts := &platform.Facts{DistroID: "termux", IsAndroid: new(true)}
	for name, when := range map[string]*config.Condition{
		"family": {DistroFamily: []string{"termux"}},
		"id":     {DistroID: []string{"termux"}},
	} {
		t.Run(name, func(t *testing.T) {
			if err := checkDebHostCompatibility(debCandidate(when), facts, "termux"); err != nil {
				t.Fatalf("checkDebHostCompatibility() = %v", err)
			}
		})
	}
}

func TestDebHostCompatibilityRejectsUnrelatedLinuxFamily(t *testing.T) {
	err := checkDebHostCompatibility(debCandidate(nil), &platform.Facts{DistroID: "void", OS: "linux"}, "void")
	if err == nil {
		t.Fatal("checkDebHostCompatibility() accepted generic .deb on Void")
	}
	if got := err.Error(); !strings.Contains(got, `distro family "void"`) {
		t.Fatalf("error = %q", got)
	}
}

func TestDebHostCompatibilityAllowsExplicitNonDebianOverride(t *testing.T) {
	mc := debCandidate(&config.Condition{DistroFamily: []string{"void"}})
	if err := checkDebHostCompatibility(mc, &platform.Facts{DistroID: "void", OS: "linux"}, "void"); err != nil {
		t.Fatalf("explicit target override rejected: %v", err)
	}
}

func TestPortableExecutableHostCompatibilityRequiresWindowsAndResolvedExe(t *testing.T) {
	mc := &config.MethodCandidate{Kind: "http", Config: map[string]any{"portable_executable": true, "url": "https://example.test/cli.exe"}}
	for _, tc := range []struct {
		name     string
		facts    *platform.Facts
		resolved string
		wantErr  bool
	}{
		{name: "Windows .exe", facts: &platform.Facts{OS: "windows"}, resolved: "https://example.test/cli.exe"},
		{name: "non-Windows", facts: &platform.Facts{OS: "linux"}, resolved: "https://example.test/cli.exe", wantErr: true},
		{name: "installer MSI", facts: &platform.Facts{OS: "windows"}, resolved: "https://example.test/setup.msi", wantErr: true},
		{name: "package PKG", facts: &platform.Facts{OS: "windows"}, resolved: "https://example.test/setup.pkg", wantErr: true},
		{name: "disk image DMG", facts: &platform.Facts{OS: "windows"}, resolved: "https://example.test/setup.dmg", wantErr: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := plan.New("cli", "http", true)
			p.Artifacts = []plan.Artifact{{URL: tc.resolved}}
			err := checkPortableExecutableHostCompatibility(mc, &p, tc.facts)
			if (err != nil) != tc.wantErr {
				t.Fatalf("compatibility error = %v, wantErr=%v", err, tc.wantErr)
			}
		})
	}
}

func TestDownloadCompatibilityUsesResolvedPlanArtifact(t *testing.T) {
	mc := &config.MethodCandidate{Kind: "github", Config: map[string]any{"repo": "owner/repo", "asset": "tool"}}
	p := plan.New("tool", "github", true)
	p.Artifacts = []plan.Artifact{{URL: "https://github.com/owner/repo/releases/download/v1/tool.deb"}}
	err := checkDownloadHostCompatibility(mc, &p, &platform.Facts{DistroID: "arch", OS: "linux"}, "arch")
	if err == nil {
		t.Fatal("resolved .deb artifact was not rejected on Arch")
	}
}

func TestPinnedArchiveNeedsEntrypointsBeforeMutation(t *testing.T) {
	for _, tc := range []struct {
		name        string
		entrypoints any
		checksum    string
		wantError   bool
	}{
		{name: "missing", checksum: "sha256:1234", wantError: true},
		{name: "untyped map", checksum: "sha256:1234", entrypoints: map[string]any{"tool": "bin/tool"}},
		{name: "typed map", checksum: "sha256:1234", entrypoints: map[string]string{"tool": "bin/tool"}},
		{name: "unpinned"},
		{name: "unresolved checksum", checksum: "sha256:auto"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			method := &config.MethodCandidate{Config: map[string]any{"entrypoints": tc.entrypoints}}
			resolved := &plan.ResolvedInstallPlan{Artifacts: []plan.Artifact{{URL: "https://example.test/tool.tar.gz", Checksum: tc.checksum}}}
			for _, check := range []func(*config.Tool, *config.MethodCandidate, *plan.ResolvedInstallPlan, *platform.Facts, string) error{
				NewHTTPAdapter().CheckHostCompatibility, NewGitHubAdapter().CheckHostCompatibility,
			} {
				err := check(nil, method, resolved, nil, "")
				if (err != nil) != tc.wantError {
					t.Fatalf("compatibility error = %v, want error %v", err, tc.wantError)
				}
			}
		})
	}
}
