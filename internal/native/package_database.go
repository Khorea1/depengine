package native

// Declared method kinds whose mutation can land in a native package database.
// The cross-root registry compares them by database instead of by label, so a
// tool installed as `aur` is not treated as disjoint from the same pacman
// package installed as `native`.
var databaseBackedKinds = []string{"aur", "deb", "native"}

// packageDatabase names the physical package database a declared kind mutates
// on a host of the given clan. The empty string means the kind does not write a
// native database, or the host's database cannot be named, and callers must not
// infer sharing from the kind name alone.
func packageDatabase(kind, clan string) string {
	switch kind {
	case "aur":
		// AUR helpers install into pacman's database wherever they run.
		return "pacman"
	case "deb":
		// The dedicated method installs the archive through dpkg.
		return "dpkg"
	case "native":
		switch {
		case IsDpkgClan(clan):
			return "dpkg"
		case IsRpmClan(clan):
			return "rpm"
		}
		if manager, ok := Lookup(clan); ok && manager.Name == "pacman" {
			return "pacman"
		}
	}
	return ""
}

// PackageDatabaseKinds returns the declared kinds that mutate the same
// physical package database as kind on this host. A kind without a named
// database returns only itself, so a language manager or a sandboxed backend
// never becomes "the same resource" through a label. Callers must still treat
// different databases as unknown overlap, not as proof of disjointness.
func PackageDatabaseKinds(kind, clan string) []string {
	database := packageDatabase(kind, clan)
	if database == "" {
		return []string{kind}
	}
	kinds := []string{kind}
	for _, candidate := range databaseBackedKinds {
		if candidate == kind {
			continue
		}
		if packageDatabase(candidate, clan) == database {
			kinds = append(kinds, candidate)
		}
	}
	return kinds
}
