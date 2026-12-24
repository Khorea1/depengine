// Package native describes package-manager commands and installed-state
// protocols used by native adapters. Manager command data lives in this file;
// structured observation logic lives alongside the command builders.
//
// Two-tier keying (addresses a friction the README itself flags):
//
//   - A "clan" is what ResolveFamily returns and what schema clauses
//     `when = { distro_family = [...] }` compare against. It is a
//     distro-clan predicate: "debian", "arch", "fedora", "suse"...
//     Clans evolve slowly — they describe which roots distros descend
//     from.
//
//   - A "manager key" is what the manager map is indexed by. Today it
//     usually matches the clan but may be finer ("windows-winget") while
//     the clan stays "windows" for `when` matching. This key selects one
//     default native provider, not a list of competing managers. Alternatives
//     such as Scoop and Chocolatey stay explicit method candidates.
//
// Lookup translates clan -> manager entry. Nothing else in the engine
// should read the manager map directly; that foraging pattern is how
// main.go got a second path to the same fact.
package native

import "sort"

// Manager describes one native package manager. Its command fields are
// declarative inputs to the command builders; structured observation protocols
// are implemented separately when exit-code checks cannot prove installed state.
type Manager struct {
	Name string // display/log name: "apt", "pacman", "dnf"...
	// Executable is the concrete binary to probe when it differs from the
	// logical manager name (e.g. Void exposes xbps-install, not xbps).
	Executable string

	SudoRequired bool // prefix sudo when the process is not root

	// NeedsSync marks managers that require synchronizing the package
	// index before the first install of a session (e.g. apt-get update).
	// The engine runs this once per execution, not per package.
	NeedsSync bool
	SyncCmd   []string

	// InstallCmd contains "{pkg}" as a placeholder for the package name.
	InstallCmd []string

	// CheckCmd is an exit-code check using "{pkg}". It is empty for dpkg-backed
	// clans, whose installed state is observed through structured dpkg-query.
	CheckCmd []string

	// SearchCmd uses "{pkg}" as well; exit code 0 means the package exists
	// as an installable target in this manager's repo/index — independent
	// of whether it is already installed. This is what lets the engine
	// distinguish "not installed yet" from "does not exist at all" (e.g.
	// an AUR-only or cargo-only tool that a `simple = [...]` entry
	// otherwise turns into a phantom native candidate — see schema.go
	// normalizeTools and internal/exec's CheckAvailable).
	//
	// Left empty for managers where no exit-code-only, shell-free query
	// is known to be reliable; CheckAvailable then fails open (assumes
	// the package is available) rather than guessing.
	SearchCmd []string

	// RemoveCmd uses "{pkg}" as a placeholder for the package name.
	// Empty means the manager has no standard remove command and the
	// engine will fall back to manual-removal instructions.
	RemoveCmd []string

	// AtomicBatch marks managers whose multi-package install is truly
	// all-or-nothing — either every package installs or the system state
	// is unchanged (transactional rollback on failure). When true, the
	// executor batches same-clan packages into one install step.
	// Set false for managers that install item-at-a-time without rollback
	// (brew, emerge), even if they accept multiple package arguments.
	AtomicBatch bool
}

// managers maps a manager key (NOT directly a clan — see package doc) to
// its Manager entry. Use Lookup to go from clan to Manager; never index
// this map from outside the package.
var managers = map[string]Manager{
	"debian": {
		Name:         "apt",
		SudoRequired: true,
		NeedsSync:    true,
		SyncCmd:      []string{"apt-get", "update"},
		InstallCmd:   []string{"apt-get", "install", "-y", "{pkg}"},
		// apt-cache show exits non-zero (100) when no package by this
		// exact name exists in any configured source.
		SearchCmd:   []string{"apt-cache", "show", "{pkg}"},
		RemoveCmd:   []string{"apt-get", "remove", "-y", "{pkg}"},
		AtomicBatch: true,
	},
	"arch": {
		Name:         "pacman",
		SudoRequired: true,
		InstallCmd:   []string{"pacman", "-S", "--noconfirm", "--needed", "{pkg}"},
		CheckCmd:     []string{"pacman", "-Qi", "{pkg}"},
		// pacman -Si queries the sync (repo) databases, not the local
		// install db; exits 1 when the package isn't in any repo.
		SearchCmd:   []string{"pacman", "-Si", "{pkg}"},
		RemoveCmd:   []string{"pacman", "-R", "--noconfirm", "{pkg}"},
		AtomicBatch: true,
	},
	"fedora": {
		Name:         "dnf",
		SudoRequired: true,
		InstallCmd:   []string{"dnf", "install", "-y", "{pkg}"},
		// CheckCmd: installed state uses the shared structured rpm-query
		// observation protocol (see rpm_observe.go); an exit-code-only
		// `rpm -q` cannot distinguish absent from unreadable database.
		// dnf list exits non-zero ("Error: No matching Packages to
		// list.") when the package isn't in any enabled repo.
		SearchCmd:   []string{"dnf", "list", "{pkg}"},
		RemoveCmd:   []string{"dnf", "remove", "-y", "{pkg}"},
		AtomicBatch: true,
	},
	"suse": {
		Name:         "zypper",
		SudoRequired: true,
		InstallCmd:   []string{"zypper", "--non-interactive", "install", "{pkg}"},
		// CheckCmd: see fedora; installed state uses the rpm observation
		// protocol, not exit-code checks.
		RemoveCmd:   []string{"zypper", "--non-interactive", "remove", "{pkg}"},
		AtomicBatch: true,
	},
	"alpine": {
		Name:         "apk",
		SudoRequired: true,
		NeedsSync:    true,
		SyncCmd:      []string{"apk", "update"},
		InstallCmd:   []string{"apk", "add", "{pkg}"},
		CheckCmd:     []string{"apk", "info", "-e", "{pkg}"},
		RemoveCmd:    []string{"apk", "del", "{pkg}"},
		AtomicBatch:  true,
	},
	// void installs with -Sy, but the repository index must exist before the
	// availability probe (xbps-query -R) can see a package on a fresh rootfs.
	"void": {
		Name:         "xbps",
		Executable:   "xbps-install",
		SudoRequired: true,
		NeedsSync:    true,
		SyncCmd:      []string{"xbps-install", "-S"},
		InstallCmd:   []string{"xbps-install", "-Sy", "{pkg}"},
		CheckCmd:     []string{"xbps-query", "{pkg}"},
		// xbps-query -R queries the (synced) repo index rather than the
		// local install db; exits 1 when the package isn't in any repo
		// at all. This is what catches AUR/cargo-only tools that a
		// `simple = [...]` entry would otherwise report as installable.
		SearchCmd:   []string{"xbps-query", "-R", "{pkg}"},
		RemoveCmd:   []string{"xbps-remove", "-y", "{pkg}"},
		AtomicBatch: true,
	},
	// gentoo: emerge installs sequentially — if one package fails, earlier ones
	// are already on disk. Not all-or-nothing, so AtomicBatch is false.
	"gentoo": {
		Name:         "emerge",
		SudoRequired: true,
		InstallCmd:   []string{"emerge", "--quiet", "{pkg}"},
		CheckCmd:     []string{"equery", "list", "{pkg}"},
		RemoveCmd:    []string{"emerge", "--unmerge", "{pkg}"},
		AtomicBatch:  false,
	},
	// macos: brew installs packages sequentially without rollback on failure.
	// Not atomic, so AtomicBatch is false.
	"macos": {
		Name:         "brew",
		SudoRequired: false,
		InstallCmd:   []string{"brew", "install", "{pkg}"},
		CheckCmd:     []string{"brew", "list", "{pkg}"},
		// brew info exits 1 ("Error: No available formula/cask...") when
		// no formula or cask by this name exists.
		SearchCmd:   []string{"brew", "info", "{pkg}"},
		RemoveCmd:   []string{"brew", "uninstall", "{pkg}"},
		AtomicBatch: false,
	},
	// MacPorts is an explicit alternative manager on macOS, not an OS clan.
	// Its installed query is parsed by the native executor because port
	// installed may exit 0 even when the requested port is absent.
	"macports": {
		Name:         "port",
		SudoRequired: true,
		InstallCmd:   []string{"port", "install", "{pkg}"},
		CheckCmd:     []string{"port", "installed", "{pkg}", "and", "active"},
		SearchCmd:    []string{"port", "info", "{pkg}"},
		RemoveCmd:    []string{"port", "uninstall", "{pkg}"},
		AtomicBatch:  false,
	},
	"termux": {
		Name:         "pkg",
		SudoRequired: false,
		NeedsSync:    true,
		SyncCmd:      []string{"pkg", "update", "-y"},
		InstallCmd:   []string{"pkg", "install", "-y", "{pkg}"},
		// Installed state uses the shared structured dpkg-query protocol.
		// Termux's pkg wraps apt, so apt-cache show works the same way
		// as on debian: non-zero exit when the package isn't in any
		// configured Termux repo (catches AUR-equivalent/cargo-only tools).
		SearchCmd:   []string{"apt-cache", "show", "{pkg}"},
		RemoveCmd:   []string{"pkg", "uninstall", "-y", "{pkg}"},
		AtomicBatch: true,
	},
	"freebsd": {
		Name:         "pkg",
		SudoRequired: true,
		InstallCmd:   []string{"pkg", "install", "-y", "{pkg}"},
		CheckCmd:     []string{"pkg", "info", "-e", "{pkg}"},
		RemoveCmd:    []string{"pkg", "delete", "-y", "{pkg}"},
		AtomicBatch:  true,
	},
	"openbsd": {
		Name:         "pkg_add",
		SudoRequired: true,
		InstallCmd:   []string{"pkg_add", "{pkg}"},
		// pkg_info -e expects a package specification, while pkg_add accepts
		// a bare stem. Installed packages include a version suffix
		// (stem-version[-flavor]), so match any installed version of the stem.
		CheckCmd:    []string{"pkg_info", "-e", "{pkg}-*"},
		RemoveCmd:   []string{"pkg_delete", "{pkg}"},
		AtomicBatch: true,
	},
	"netbsd": {
		Name:         "pkgin",
		SudoRequired: true,
		InstallCmd:   []string{"pkgin", "-y", "install", "{pkg}"},
		CheckCmd:     []string{"pkg_info", "-e", "{pkg}"},
		RemoveCmd:    []string{"pkgin", "-y", "remove", "{pkg}"},
		AtomicBatch:  true,
	},
	// Windows managers.
	// winget is built into Windows 10 1709+ and Windows 11.
	// choco/scoop are third-party; they use native adapter aliases or exec.Adapter-s.
	//
	// Every winget invocation below pairs --id with --exact: winget's
	// default query matching is a case-insensitive substring against
	// name/ID/moniker, so an unqualified "{pkg}" can silently install,
	// report installed, or remove the wrong application. --exact forces
	// exact, case-sensitive ID matching instead (confirmed against
	// Microsoft Learn's install/list/show/uninstall command references).
	//
	// --disable-interactivity plus the --accept-*-agreements flags keep
	// every command non-interactive end to end: without them, a first
	// run against a source can block on a source- or package-license
	// prompt with no TTY to answer it. --silent additionally suppresses
	// the install/uninstall installer UI itself; list/show are already
	// silent (they only print structured results).
	//
	// `winget list --id {pkg} --exact` and `winget show --id {pkg}
	// --exact` are read-only queries (no privilege or state change).
	// A list query reports no matches with HRESULT 0x8A150014
	// (APPINSTALLER_CLI_ERROR_NO_APPLICATIONS_FOUND); other nonzero
	// results do not establish absence and must not be treated as such.
	// `show` is the id-lookup
	// counterpart of `list`: it queries the configured source(s)
	// instead of the local install DB, which is exactly the "does this
	// exist at all" query CheckAvailable needs, and unlike `search` it
	// takes the same --id/--exact pair as install/list/uninstall
	// instead of a fuzzy positional query.
	//
	// AtomicBatch stays false and SudoRequired stays false: winget has
	// no all-or-nothing multi-package transaction, and elevation (UAC)
	// is each package installer's own decision, not something this
	// engine should force.
	"windows-winget": {
		Name:         "winget",
		SudoRequired: false,
		InstallCmd: []string{
			"winget", "install", "--id", "{pkg}", "--exact",
			"--silent", "--accept-package-agreements", "--accept-source-agreements",
			"--disable-interactivity",
		},
		CheckCmd: []string{
			"winget", "list", "--id", "{pkg}", "--exact",
			"--accept-source-agreements", "--disable-interactivity",
		},
		SearchCmd: []string{
			"winget", "show", "--id", "{pkg}", "--exact",
			"--accept-source-agreements", "--disable-interactivity",
		},
		RemoveCmd: []string{
			"winget", "uninstall", "--id", "{pkg}", "--exact",
			"--silent", "--disable-interactivity",
		},
		AtomicBatch: false,
	},
	"mint": {
		Name:         "apt",
		SudoRequired: true,
		NeedsSync:    true,
		SyncCmd:      []string{"apt-get", "update"},
		InstallCmd:   []string{"apt-get", "install", "-y", "{pkg}"},
		// Mint sits on the same apt/dpkg base as debian; apt-cache show
		// exits non-zero when no package by this exact name exists in
		// any configured source.
		SearchCmd:   []string{"apt-cache", "show", "{pkg}"},
		RemoveCmd:   []string{"apt-get", "remove", "-y", "{pkg}"},
		AtomicBatch: true,
	},

	// opkg — embedded Linux package manager used by OpenWrt 24.10 and older.
	// `opkg status` exits 0 for an absent package, so installed state uses the
	// structured observer in opkg_observe.go instead of CheckCmd.
	"opkg": {
		Name:         "opkg",
		SudoRequired: true,
		NeedsSync:    true,
		SyncCmd:      []string{"opkg", "update"},
		InstallCmd:   []string{"opkg", "install", "{pkg}"},
		RemoveCmd:    []string{"opkg", "remove", "{pkg}"},
		AtomicBatch:  true,
	},

	// openwrt — OpenWrt 25.12 and later, which replaced opkg with apk. OpenWrt
	// normally runs as root and does not ship sudo, so SudoRequired is false.
	"openwrt": {
		Name:         "apk",
		SudoRequired: false,
		NeedsSync:    true,
		SyncCmd:      []string{"apk", "update"},
		InstallCmd:   []string{"apk", "add", "{pkg}"},
		CheckCmd:     []string{"apk", "info", "-e", "{pkg}"},
		RemoveCmd:    []string{"apk", "del", "{pkg}"},
		AtomicBatch:  true,
	},
}

// managerNameToClan records manager aliases and intentional disambiguations.
// Callers consult it before the deterministic KnownClans fallback. A shared
// name may be mapped when one clan is the canonical choice (for example
// apt → debian); genuinely ambiguous names such as pkg stay omitted.
var managerNameToClan = map[string]string{
	// Disambiguate managers with the same binary name across clans.
	"apt":     "debian", // debian and mint both use "apt"; debian is the primary
	"apk":     "alpine", // alpine and openwrt both use "apk"; alpine is the primary
	"emerge":  "gentoo", // gentoo package manager
	"portage": "gentoo", // backward compat for schema entries using "portage"
	"yum":     "fedora", // yum is a symlink to dnf on modern systems
	"dnf5":    "fedora", // dnf5 is the new default in Fedora 41+
	"port":    "macos",  // explicit MacPorts manager on the macos clan
}

// ManagerNameToClan returns an explicit alias or disambiguation for a manager
// binary name. Callers may fall back to KnownClans when no mapping exists.
func ManagerNameToClan(name string) (string, bool) {
	clan, ok := managerNameToClan[name]
	return clan, ok
}

// Binary returns the executable to probe for this manager. Most managers use
// their logical name; Void is the current exception (xbps-install).
func (m Manager) Binary() string {
	if m.Executable != "" {
		return m.Executable
	}
	return m.Name
}

// ManagerBinaryNames returns binary-name aliases accepted as native method
// kinds (for example, "yum" and "dnf5"). The result is deterministic.
func ManagerBinaryNames() []string {
	out := make([]string, 0, len(managerNameToClan))
	for name := range managerNameToClan {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

// ManagerExecutableNames returns the concrete executables used to perform
// native installs. Unlike ManagerNames/ManagerBinaryNames, this is runtime
// environment data rather than schema method vocabulary.
func ManagerExecutableNames() []string {
	seen := make(map[string]bool, len(managers)*3)
	for _, manager := range managers {
		if binary := manager.Binary(); binary != "" {
			seen[binary] = true
		}
		if len(manager.SyncCmd) > 0 && manager.SyncCmd[0] != "" {
			seen[manager.SyncCmd[0]] = true
		}
		if len(manager.InstallCmd) > 0 && manager.InstallCmd[0] != "" {
			seen[manager.InstallCmd[0]] = true
		}
	}
	out := make([]string, 0, len(seen))
	for name := range seen {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

// clanToManagerKey maps a resolved clan to a manager key. Today identity;
// the indirection exists so a future windows/rhel-AUR split can re-key the
// manager map without touching any caller (ResolveFamily, when-clauses).
var clanToManagerKey = map[string]string{
	"debian":  "debian",
	"arch":    "arch",
	"fedora":  "fedora",
	"suse":    "suse",
	"alpine":  "alpine",
	"void":    "void",
	"gentoo":  "gentoo",
	"macos":   "macos",
	"termux":  "termux",
	"freebsd": "freebsd",
	"openbsd": "openbsd",
	"netbsd":  "netbsd",
	"windows": "windows-winget",
	"mint":    "mint",
	"opkg":    "opkg",
	"openwrt": "openwrt",
}

// IsDpkgClan reports whether this clan uses dpkg structured status queries.
func IsDpkgClan(clan string) bool {
	switch clan {
	case "debian", "mint", "termux":
		return true
	default:
		return false
	}
}

// IsRpmClan reports whether this clan uses rpm structured database queries.
func IsRpmClan(clan string) bool {
	switch clan {
	case "fedora", "suse":
		return true
	default:
		return false
	}
}

// Lookup returns the Manager for a resolved clan and whether the clan has
// a known native manager. Unknown clans return the zero Manager and
// false; the caller then falls through to the next entry in
// method_order (cargo/go/pip/...).
func Lookup(clan string) (Manager, bool) {
	key, ok := clanToManagerKey[clan]
	if !ok {
		return Manager{}, false
	}
	m, ok := managers[key]
	if !ok {
		return Manager{}, false
	}
	return m, true
}

// LookupManager resolves an explicit manager name. Duplicate names require a
// canonical mapping in managerNameToClan; otherwise the name is ambiguous.
// Alternative managers do not change the provider selected by Lookup(clan).
func LookupManager(name string) (Manager, bool) {
	var match Manager
	matches := 0
	for _, manager := range managers {
		if manager.Name == name {
			match = manager
			matches++
		}
	}
	if matches == 1 {
		return match, true
	}
	if clan, ok := managerNameToClan[name]; ok {
		manager, ok := Lookup(clan)
		if ok && manager.Name == name {
			return manager, true
		}
	}
	return Manager{}, false
}

// ManagerNames returns the set of unique manager binary names across all
// known clans (e.g., "apt", "pacman", "dnf", "brew"). Used by the executor
// to register manager-specific adapter aliases so that schema method kinds
// like `apt = "fd-find"` are resolved correctly.
func ManagerNames() []string {
	seen := map[string]bool{}
	for _, manager := range managers {
		seen[manager.Name] = true
	}
	out := make([]string, 0, len(seen))
	for name := range seen {
		if _, ok := LookupManager(name); ok {
			out = append(out, name)
		}
	}
	sort.Strings(out)
	return out
}

// KnownClans returns every clan that maps to a functioning native manager (a
// clan in clanToManagerKey whose key also exists in the managers map).
// Used by schema validation to warn on unreachable when.distro_family.
func KnownClans() []string {
	out := make([]string, 0, len(clanToManagerKey))
	for clan := range clanToManagerKey {
		if _, ok := Lookup(clan); ok {
			out = append(out, clan)
		}
	}
	// Deterministic order: internal/exec's detectClan probes clans in this order
	// via LookPath and stops at the first match. Two clans can share the
	// same manager binary name (e.g. "pkg" for both termux and freebsd),
	// so an unordered, per-process-random iteration could resolve to a
	// different — and for that binary, behaviorally different — clan
	// between runs on the same machine.
	sort.Strings(out)
	return out
}

// nativeManagerNames holds globally addressable manager names and curated
// binary aliases, precomputed so method-kind lookups do not rescan the registry.
var nativeManagerNames = buildNativeManagerNames()

func buildNativeManagerNames() map[string]bool {
	set := make(map[string]bool, len(managers)+len(managerNameToClan))
	for _, name := range ManagerNames() {
		set[name] = true
	}
	for _, name := range ManagerBinaryNames() {
		set[name] = true
	}
	return set
}

// IsNativeManagerName reports whether name is a known native package-manager
// identifier — either a Manager.Name (apt, pacman, dnf, …) or an entry in
// the reverse alias map (emerge, portage, yum, …). Used by the schema parser
// to distinguish native-manager overrides from language/method kinds.
func IsNativeManagerName(name string) bool {
	if nativeManagerNames[name] {
		return true
	}
	if _, ok := managerNameToClan[name]; ok {
		return true
	}
	return false
}

// IsPkgOverrideManagerName reports whether name is a recognized
// pkg_overrides key. The vocabulary is wider than IsNativeManagerName:
// it includes every name ManagerNamesForClan can match on some clan
// (pkg on freebsd/termux), explicit alternative managers shipped
// recipes key by (port, choco, scoop), and the alias map. Clan names
// (arch, debian) and typos are not keys and never match a host.
func IsPkgOverrideManagerName(name string) bool {
	if IsNativeManagerName(name) {
		return true
	}
	switch name {
	case "pkg", "choco", "scoop":
		return true
	}
	for _, clan := range KnownClans() {
		for _, candidate := range ManagerNamesForClan(clan) {
			if candidate == name {
				return true
			}
		}
	}
	return false
}

// ManagerNamesForClan returns every binary name that can refer to the given
// clan's native manager. This is the Manager.Name (e.g. "apt" for debian,
// "pacman" for arch) plus any aliases from managerNameToClan (e.g. "portage"
// and "emerge" both mapping to gentoo). Used by exec adapters to match
// pkg_overrides keys against the current clan.
func ManagerNamesForClan(clan string) []string {
	var names []string
	seen := map[string]bool{}
	mgr, ok := Lookup(clan)
	if ok && mgr.Name != "" {
		names = append(names, mgr.Name)
		seen[mgr.Name] = true
	}

	// Aliases come from a map, so collect and sort them before appending. The
	// order is semantically observable: pkgFromConfig uses the first matching
	// pkg_override. Keeping the primary Manager.Name first and aliases sorted
	// makes conflicting alias overrides deterministic across processes.
	var aliases []string
	for binName, c := range managerNameToClan {
		if c == clan && !seen[binName] {
			// Explicit alternative managers do not override the clan's
			// default provider (e.g. MacPorts must not change brew's pkg).
			if alternative, ok := LookupManager(binName); ok && alternative.Name != mgr.Name {
				continue
			}
			aliases = append(aliases, binName)
		}
	}
	sort.Strings(aliases)
	names = append(names, aliases...)
	return names
}
