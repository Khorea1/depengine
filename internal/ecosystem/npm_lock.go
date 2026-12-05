package ecosystem

import "regexp"

var npmRegistryPackage = regexp.MustCompile(`^(?:[a-z0-9][a-z0-9._~-]*|@[a-z0-9][a-z0-9._~-]*/[a-z0-9][a-z0-9._~-]*)$`)
var npmConcreteVersion = regexp.MustCompile(`^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-([0-9]*[A-Za-z-][0-9A-Za-z-]*|0|[1-9][0-9]*)(\.([0-9]*[A-Za-z-][0-9A-Za-z-]*|0|[1-9][0-9]*))*)?(\+[0-9A-Za-z-]+(\.[0-9A-Za-z-]+)*)?$`)

// ValidNPMVersion accepts concrete SemVer package versions, not dist-tags or
// version ranges that could resolve differently on a later install.
func ValidNPMVersion(version string) bool {
	return npmConcreteVersion.MatchString(version)
}

// IsNPMRegistryPackage excludes aliases, URLs, paths, and already-versioned
// package specs whose install semantics cannot be replayed as pkg@version.
func IsNPMRegistryPackage(pkg string) bool { return npmRegistryPackage.MatchString(pkg) }
