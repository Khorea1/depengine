package platform

import (
	"sort"
	"strconv"
	"strings"
)

// idToFamily covers the common case: the distro_id is recognized directly.
// Keys are lowercase (Facts.DistroID already comes lowercase from the
// fetcher).
var idToFamily = map[string]string{
	// debian family (apt)
	"ubuntu": "debian", "debian": "debian",
	"pop": "debian", "elementary": "debian", "raspbian": "debian",
	"kali": "debian", "zorin": "debian", "neon": "debian",

	// arch family (pacman)
	"arch": "arch", "manjaro": "arch", "endeavouros": "arch",
	"garuda": "arch", "artix": "arch", "cachyos": "arch",

	// fedora/rhel family (dnf) — treated as one clan today; both use dnf.
	// If we ever need a distinct rhel/yum path, it splits here while the
	// macos/termux/... entries stay put (and `when.distro_family`
	// compares against clans, not manager keys).
	"fedora": "fedora", "rhel": "fedora", "centos": "fedora",
	"rocky": "fedora", "almalinux": "fedora",

	// mint family (apt) — Linux Mint uses apt but has mint-specific metadata.
	"linuxmint": "mint",

	// suse family (zypper)
	"opensuse-leap": "suse", "opensuse-tumbleweed": "suse", "sles": "suse",

	"alpine": "alpine", // apk
	"void":   "void",   // xbps
	"gentoo": "gentoo", // portage/emerge
	// OpenWrt/LEDE are version-split below: 25.12 replaced opkg with apk.
	// The legacy `opkg` clan remains for 24.10 and older.

	"macos":  "macos",  // brew
	"termux": "termux", // pkg (Termux's apt wrapper)

	"freebsd":   "freebsd", // pkg
	"openbsd":   "openbsd", // pkg_add
	"netbsd":    "netbsd",  // pkgin
	"dragonfly": "freebsd", // uses FreeBSD's pkg
	"windows":   "windows", // stub clan — no native manager yet; Lookup returns false
}

// likeTokenPriority is the fallback: when the distro_id is an unknown
// derivative (a new or niche distro), we try matching against ID_LIKE,
// which in os-release usually lists "who this distro descends from"
// (e.g. ID_LIKE="ubuntu debian" or ID_LIKE="rhel fedora"). Order matters:
// we check the more specific tokens first.
var likeTokenPriority = []struct {
	Token  string
	Family string
}{
	{"arch", "arch"},
	{"debian", "debian"},
	{"ubuntu", "debian"},
	{"fedora", "fedora"},
	{"rhel", "fedora"},
	{"suse", "suse"},
	{"alpine", "alpine"},
	{"opkg", "opkg"},
}

// NormalizeFamily applies the same case normalization used by
// MatchesDistroFamily. Whitespace is intentionally not trimmed here because
// runtime matching does not trim configured family values either.
func NormalizeFamily(family string) string {
	return strings.ToLower(family)
}

// KnownFamilies returns every value ResolveFamily can produce. Validation
// consumes this list so accepted schema vocabulary cannot drift from runtime
// classification when a new family is added.
func KnownFamilies() []string {
	set := map[string]struct{}{
		"android": {},
		"unknown": {},
		"openwrt": {},
		"opkg":    {},
	}
	for _, family := range idToFamily {
		set[family] = struct{}{}
	}
	for _, rule := range likeTokenPriority {
		set[rule.Family] = struct{}{}
	}

	out := make([]string, 0, len(set))
	for family := range set {
		out = append(out, family)
	}
	sort.Strings(out)
	return out
}

// ResolveFamily translates raw Facts (distro_id / distro_id_like) into the
// "clan" used both to select the native manager (via native.Lookup) and
// to evaluate `when = { distro_family = [...] }` in schema.toml.
//
// ResolveFamily is pure: same Facts in, same name out, no mutation. Callers
// that need the clan keep it as a local — see GatherFacts's caller in
// main.go. Returns "unknown" if nothing matches; the engine then skips to
// the next entry in method_order (cargo/go/pip/...) rather than blocking.
func ResolveFamily(f *Facts) string {
	if f == nil {
		return "unknown"
	}
	id := strings.ToLower(strings.TrimSpace(f.DistroID))

	// OpenWrt 25.12 migrated its package manager from opkg to apk. Keep a
	// distinct clan so the native manager is selected correctly while
	// distro_family matching still accepts the legacy opkg name below.
	if id == "openwrt" || id == "lede" {
		if openwrtUsesApk(f.DistroVersion) {
			return "openwrt"
		}
		return "opkg"
	}

	if fam, ok := idToFamily[id]; ok {
		return fam
	}

	likeTokens := strings.Fields(strings.ToLower(f.DistroIDLike))
	for _, rule := range likeTokenPriority {
		for _, t := range likeTokens {
			if t == rule.Token {
				return rule.Family
			}
		}
	}

	if f.IsAndroid != nil && *f.IsAndroid {
		return "android"
	}

	return "unknown"
}

// MatchesDistroFamily implements the semantics of
// `when = { distro_family = ["arch", "debian"] }`: true if the resolved
// clan of the current system is in the list.
//
// Takes the clan explicitly (no cross-file hidden state): the caller has
// already run ResolveFamily once and keeps reusing the same value across
// every `when` clause it evaluates this run. This is the C2 seam — what
// `when` compares against stays a clan even when the manager side grows
// finer keys.
func MatchesDistroFamily(clan string, allowed []string) bool {
	normalizedClan := NormalizeFamily(clan)
	for _, fam := range allowed {
		normalized := NormalizeFamily(fam)
		if normalized == normalizedClan {
			return true
		}
		// `opkg` was the historical clan name for OpenWrt. Treat it as an
		// alias so a schema written before the 25.12 apk split keeps matching
		// the same distro lineage, and the new name matches older releases.
		if (normalizedClan == "openwrt" && normalized == "opkg") ||
			(normalizedClan == "opkg" && normalized == "openwrt") {
			return true
		}
	}
	return false
}

// openwrtUsesApk reports whether an OpenWrt version ships apk instead of opkg.
// 25.12 is the first release with apk; a bare "snapshot" is the main branch
// after that switch. An unparseable or empty version stays on the legacy opkg
// path rather than guessing.
func openwrtUsesApk(version string) bool {
	v := strings.ToLower(strings.TrimSpace(version))
	if v == "snapshot" {
		return true
	}
	major, rest, ok := leadingNumber(v)
	if !ok {
		return false
	}
	minor := 0
	if dot := strings.IndexByte(rest, '.'); dot >= 0 {
		if parsed, _, ok := leadingNumber(rest[dot+1:]); ok {
			minor = parsed
		}
	}
	return major > 25 || (major == 25 && minor >= 12)
}

func leadingNumber(value string) (int, string, bool) {
	i := 0
	for i < len(value) && value[i] >= '0' && value[i] <= '9' {
		i++
	}
	if i == 0 {
		return 0, value, false
	}
	n, err := strconv.Atoi(value[:i])
	if err != nil {
		return 0, value, false
	}
	return n, value[i:], true
}
