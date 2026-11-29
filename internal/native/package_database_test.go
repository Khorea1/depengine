package native

import (
	"slices"
	"testing"
)

func TestPackageDatabaseKindsGroupsKnownDatabases(t *testing.T) {
	for _, tc := range []struct {
		name string
		kind string
		clan string
		want []string
	}{
		{name: "native pacman sees aur and aliases", kind: "native", clan: "arch", want: []string{"native", "aur", "pacman", "paru", "yay"}},
		{name: "aur sees native and pacman", kind: "aur", clan: "arch", want: []string{"aur", "native", "pacman", "paru", "yay"}},
		{name: "paru alias is pacman", kind: "paru", clan: "arch", want: []string{"paru", "aur", "native", "pacman", "yay"}},
		{name: "explicit pacman sees native", kind: "pacman", clan: "arch", want: []string{"pacman", "aur", "native", "paru", "yay"}},
		{name: "native dpkg sees apt, deb and pacstall", kind: "native", clan: "debian", want: []string{"native", "apt", "deb", "pacstall"}},
		{name: "deb sees native dpkg, apt and pacstall", kind: "deb", clan: "debian", want: []string{"deb", "apt", "native", "pacstall"}},
		{name: "explicit apt sees deb and pacstall", kind: "apt", clan: "debian", want: []string{"apt", "deb", "native", "pacstall"}},
		{name: "pacstall sees the dpkg kinds", kind: "pacstall", clan: "debian", want: []string{"pacstall", "apt", "deb", "native"}},
		{name: "termux pkg is dpkg", kind: "native", clan: "termux", want: []string{"native", "apt", "deb", "pacstall"}},
		{name: "native rpm sees dnf aliases", kind: "native", clan: "fedora", want: []string{"native", "dnf", "dnf5", "yum", "zypper"}},
		{name: "aur still sees pacman on a dpkg host", kind: "aur", clan: "debian", want: []string{"aur", "pacman", "paru", "yay"}},
		{name: "deb still sees apt on a pacman host", kind: "deb", clan: "arch", want: []string{"deb", "apt", "pacstall"}},
		{name: "freebsd pkg is not a declared kind", kind: "native", clan: "freebsd", want: []string{"native"}},
		{name: "windows native is winget", kind: "native", clan: "windows", want: []string{"native", "winget"}},
		{name: "macos native is homebrew", kind: "native", clan: "macos", want: []string{"native", "brew"}},
		{name: "macports is separate from homebrew", kind: "port", clan: "macos", want: []string{"port"}},
		{name: "unknown native clan", kind: "native", clan: "unknown", want: []string{"native"}},
		{name: "language manager is not a database", kind: "npm", clan: "arch", want: []string{"npm"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := PackageDatabaseKinds(tc.kind, tc.clan); !slices.Equal(got, tc.want) {
				t.Fatalf("PackageDatabaseKinds(%q, %q) = %v, want %v", tc.kind, tc.clan, got, tc.want)
			}
		})
	}
}
