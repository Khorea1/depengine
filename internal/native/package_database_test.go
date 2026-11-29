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
		{name: "native pacman sees aur", kind: "native", clan: "arch", want: []string{"native", "aur"}},
		{name: "aur sees native pacman", kind: "aur", clan: "arch", want: []string{"aur", "native"}},
		{name: "native dpkg sees deb", kind: "native", clan: "debian", want: []string{"native", "deb"}},
		{name: "deb sees native dpkg", kind: "deb", clan: "debian", want: []string{"deb", "native"}},
		{name: "termux pkg is dpkg", kind: "native", clan: "termux", want: []string{"native", "deb"}},
		{name: "native rpm stays alone", kind: "native", clan: "fedora", want: []string{"native"}},
		{name: "aur on dpkg host stays alone", kind: "aur", clan: "debian", want: []string{"aur"}},
		{name: "deb on pacman host stays alone", kind: "deb", clan: "arch", want: []string{"deb"}},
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
