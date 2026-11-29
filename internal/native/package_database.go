package native

import "sort"

// managerDatabase names the physical package database a manager mutates.
// Managers that share one database must be compared as one namespace: apt,
// dpkg and Termux's pkg all write dpkg, and yum/dnf/zypper share rpm. The clan
// disambiguates binary names that mean different databases on different hosts
// (FreeBSD's pkg versus Termux's dpkg-backed pkg).
func managerDatabase(name, clan string) string {
	switch name {
	case "apt", "apt-get", "dpkg":
		return "dpkg"
	case "pacman":
		return "pacman"
	case "dnf", "dnf5", "yum", "zypper", "rpm":
		return "rpm"
	case "emerge", "portage":
		return "portage"
	case "brew":
		return "homebrew"
	case "port":
		return "macports"
	case "pkg":
		if IsDpkgClan(clan) {
			return "dpkg"
		}
		return "freebsd-pkg"
	case "apk":
		return "apk"
	case "xbps", "xbps-install":
		return "xbps"
	case "winget":
		return "winget"
	}
	return ""
}

// packageDatabase names the physical database a declared method kind mutates on
// a host of the given clan. The empty string means the kind does not write a
// named native database; callers must not infer sharing from the kind name.
func packageDatabase(kind, clan string) string {
	switch kind {
	case "aur", "paru", "yay":
		// AUR helpers, including the named aliases, install into pacman's
		// database wherever they run.
		return "pacman"
	case "deb":
		// The dedicated method installs the archive through dpkg.
		return "dpkg"
	case "pacstall":
		// Pacstall installs Debian packages through apt/dpkg.
		return "dpkg"
	case "native":
		switch {
		case IsDpkgClan(clan):
			return "dpkg"
		case IsRpmClan(clan):
			return "rpm"
		}
		if manager, ok := Lookup(clan); ok {
			return managerDatabase(manager.Name, clan)
		}
		return ""
	}
	if IsNativeManagerName(kind) {
		return managerDatabase(kind, clan)
	}
	return ""
}

// databaseKindNames returns every declared kind that can name a native package
// database, sorted for deterministic diagnostics: the native method, the
// dedicated aur/deb methods, and every explicit manager kind or alias.
func databaseKindNames() []string {
	seen := map[string]bool{"native": true, "aur": true, "paru": true, "yay": true, "deb": true, "pacstall": true}
	kinds := []string{"aur", "paru", "yay", "deb", "native", "pacstall"}
	for name := range nativeManagerNames {
		if seen[name] {
			continue
		}
		seen[name] = true
		kinds = append(kinds, name)
	}
	sort.Strings(kinds)
	return kinds
}

// PackageDatabase returns the physical database a declared kind mutates on a
// host of the given clan. The empty string means the kind does not write a
// named native database, so callers must not infer sharing from the kind name.
func PackageDatabase(kind, clan string) string {
	return packageDatabase(kind, clan)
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
	for _, candidate := range databaseKindNames() {
		if candidate == kind {
			continue
		}
		if packageDatabase(candidate, clan) == database {
			kinds = append(kinds, candidate)
		}
	}
	return kinds
}
