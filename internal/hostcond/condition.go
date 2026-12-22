// Package hostcond defines the host predicate shared by schema parsing,
// planning, and execution. It is deliberately free of config and plan types so
// both layers can use one representation instead of projecting between
// parallel structs.
package hostcond

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/Khorea1/depengine/internal/platform"
)

// Condition is the parsed form of `when = { ... }`. All fields are honored by
// Match with AND semantics across fields and OR semantics within slices.
type Condition struct {
	DistroFamily     []string `cfg:"distro_family" json:"distro_family,omitempty"`
	DistroFamilyNot  []string `cfg:"distro_family_not" json:"distro_family_not,omitempty"`
	TargetFamily     []string `cfg:"target_family" json:"target_family,omitempty"`
	DistroID         []string `cfg:"distro_id" json:"distro_id,omitempty"`
	DistroVersion    []string `cfg:"distro_version" json:"distro_version,omitempty"`
	DistroVersionMin string   `cfg:"distro_version_min" json:"distro_version_min,omitempty"`
	DistroVersionMax string   `cfg:"distro_version_max" json:"distro_version_max,omitempty"`
	Arch             []string `cfg:"arch" json:"arch,omitempty"`
	OS               []string `cfg:"os" json:"os,omitempty"`
	Kernel           []string `cfg:"kernel" json:"kernel,omitempty"`
	KernelMin        string   `cfg:"kernel_min" json:"kernel_min,omitempty"`
	KernelMax        string   `cfg:"kernel_max" json:"kernel_max,omitempty"`
	Libc             []string `cfg:"libc" json:"libc,omitempty"`
	InitSystem       []string `cfg:"init_system" json:"init_system,omitempty"`
	IsWSL            *bool    `cfg:"is_wsl" json:"is_wsl,omitempty"`
	IsContainer      *bool    `cfg:"is_container" json:"is_container,omitempty"`
	// Facts.OS reports "linux" on Termux, so IsAndroid is the reliable way
	// to target Android.
	IsAndroid *bool `cfg:"is_android" json:"is_android,omitempty"`
}

// Clone returns a deep copy. It is the single clone implementation shared by
// config and plan.
func Clone(in *Condition) *Condition {
	if in == nil {
		return nil
	}
	out := *in
	out.DistroFamily = append([]string(nil), in.DistroFamily...)
	out.DistroFamilyNot = append([]string(nil), in.DistroFamilyNot...)
	out.TargetFamily = append([]string(nil), in.TargetFamily...)
	out.DistroID = append([]string(nil), in.DistroID...)
	out.DistroVersion = append([]string(nil), in.DistroVersion...)
	out.Arch = append([]string(nil), in.Arch...)
	out.OS = append([]string(nil), in.OS...)
	out.Kernel = append([]string(nil), in.Kernel...)
	out.Libc = append([]string(nil), in.Libc...)
	out.InitSystem = append([]string(nil), in.InitSystem...)
	if in.IsWSL != nil {
		v := *in.IsWSL
		out.IsWSL = &v
	}
	if in.IsContainer != nil {
		v := *in.IsContainer
		out.IsContainer = &v
	}
	if in.IsAndroid != nil {
		v := *in.IsAndroid
		out.IsAndroid = &v
	}
	return &out
}

// IsZero reports whether the condition constrains nothing.
func (c *Condition) IsZero() bool {
	return len(c.DistroFamily) == 0 &&
		len(c.DistroFamilyNot) == 0 &&
		len(c.TargetFamily) == 0 &&
		len(c.DistroID) == 0 &&
		len(c.DistroVersion) == 0 &&
		c.DistroVersionMin == "" &&
		c.DistroVersionMax == "" &&
		len(c.Arch) == 0 &&
		len(c.OS) == 0 &&
		len(c.Kernel) == 0 &&
		c.KernelMin == "" &&
		c.KernelMax == "" &&
		len(c.Libc) == 0 &&
		len(c.InitSystem) == 0 &&
		c.IsWSL == nil &&
		c.IsContainer == nil &&
		c.IsAndroid == nil
}

// String returns a deterministic, human-readable condition expression.
//
// Slice values are sorted because their matching semantics are OR-based; this
// makes equivalent conditions render identically regardless of declaration
// order. Quoted values keep the representation unambiguous for graph labels.
func (c *Condition) String() string {
	if c == nil {
		return ""
	}

	parts := make([]string, 0, 14)
	appendList := func(name string, values []string) {
		if len(values) == 0 {
			return
		}
		ordered := append([]string(nil), values...)
		sort.Strings(ordered)
		for i := range ordered {
			ordered[i] = strconv.Quote(ordered[i])
		}
		parts = append(parts, name+" in ["+strings.Join(ordered, ",")+"]")
	}
	appendBool := func(name string, value *bool) {
		if value != nil {
			parts = append(parts, name+" == "+strconv.FormatBool(*value))
		}
	}

	appendList("distro_family", c.DistroFamily)
	appendList("distro_family_not", c.DistroFamilyNot)
	appendList("target_family", c.TargetFamily)
	appendList("distro_id", c.DistroID)
	appendList("distro_version", c.DistroVersion)
	if c.DistroVersionMin != "" {
		parts = append(parts, "distro_version >= "+strconv.Quote(c.DistroVersionMin))
	}
	if c.DistroVersionMax != "" {
		parts = append(parts, "distro_version <= "+strconv.Quote(c.DistroVersionMax))
	}
	appendList("arch", c.Arch)
	appendList("os", c.OS)
	appendList("kernel", c.Kernel)
	if c.KernelMin != "" {
		parts = append(parts, "kernel >= "+strconv.Quote(c.KernelMin))
	}
	if c.KernelMax != "" {
		parts = append(parts, "kernel <= "+strconv.Quote(c.KernelMax))
	}
	appendList("libc", c.Libc)
	appendList("init_system", c.InitSystem)
	appendBool("is_wsl", c.IsWSL)
	appendBool("is_container", c.IsContainer)
	appendBool("is_android", c.IsAndroid)

	return strings.Join(parts, " && ")
}

// Match reports whether this condition is satisfied by the given system facts.
// A nil condition always matches; a non-empty condition cannot match nil facts.
func (c *Condition) Match(facts *platform.Facts) bool {
	if c == nil {
		return true
	}
	if facts == nil {
		return c.IsZero()
	}

	if len(c.DistroFamily) > 0 {
		clan := platform.ResolveFamily(facts)
		if !platform.MatchesDistroFamily(clan, c.DistroFamily) {
			return false
		}
	}
	if len(c.DistroFamilyNot) > 0 {
		clan := platform.ResolveFamily(facts)
		if clan == "unknown" || platform.MatchesDistroFamily(clan, c.DistroFamilyNot) {
			return false
		}
	}
	if len(c.DistroID) > 0 && !matchExact(c.DistroID, facts.DistroID) {
		return false
	}
	if len(c.DistroVersion) > 0 && !matchVersion(c.DistroVersion, facts.DistroVersion) {
		return false
	}
	if c.DistroVersionMin != "" && (facts.DistroVersion == "" || platform.CompareVersion(facts.DistroVersion, c.DistroVersionMin) < 0) {
		return false
	}
	if c.DistroVersionMax != "" && (facts.DistroVersion == "" || platform.CompareVersion(facts.DistroVersion, c.DistroVersionMax) > 0) {
		return false
	}
	if len(c.TargetFamily) > 0 && !matchExact(c.TargetFamily, facts.TargetFamily) {
		return false
	}
	if len(c.Arch) > 0 && !matchExact(c.Arch, facts.TargetArch) {
		return false
	}
	if len(c.OS) > 0 && !matchExact(c.OS, facts.OS) {
		return false
	}
	if len(c.Kernel) > 0 && !matchExact(c.Kernel, facts.Kernel) {
		return false
	}
	if c.KernelMin != "" && (facts.Kernel == "" || platform.CompareVersion(facts.Kernel, c.KernelMin) < 0) {
		return false
	}
	if c.KernelMax != "" && (facts.Kernel == "" || platform.CompareVersion(facts.Kernel, c.KernelMax) > 0) {
		return false
	}
	if len(c.InitSystem) > 0 && !matchExact(c.InitSystem, facts.InitSystem) {
		return false
	}
	if len(c.Libc) > 0 && !matchLibc(c.Libc, facts.Libc) {
		return false
	}
	if c.IsWSL != nil && !matchTrait(*c.IsWSL, facts.IsWSL, facts.IsWSLUnknown) {
		return false
	}
	if c.IsContainer != nil && !matchTrait(*c.IsContainer, facts.IsContainer, facts.IsContainerUnknown) {
		return false
	}
	if c.IsAndroid != nil && (facts.IsAndroid == nil || *c.IsAndroid != *facts.IsAndroid) {
		return false
	}
	return true
}

// Mismatch explains the first dimension that rejected the host. It returns an
// empty string when the condition matches. Diagnostic callers use it only after
// Match fails, so the fast path stays allocation-free.
func (c *Condition) Mismatch(facts *platform.Facts) string {
	if c == nil || c.Match(facts) {
		return ""
	}
	if facts == nil {
		if c.IsAndroid != nil {
			return "missing host fact is_android"
		}
		return "no host facts were detected"
	}
	if c.NeedsAndroid(facts) {
		return "missing host fact is_android"
	}
	if len(c.DistroFamily) > 0 {
		clan := platform.ResolveFamily(facts)
		if !platform.MatchesDistroFamily(clan, c.DistroFamily) {
			return fmt.Sprintf("distro family %q is not in %v", clan, c.DistroFamily)
		}
	}
	if len(c.DistroFamilyNot) > 0 {
		clan := platform.ResolveFamily(facts)
		if clan == "unknown" {
			return "distro family is unknown"
		}
		if platform.MatchesDistroFamily(clan, c.DistroFamilyNot) {
			return fmt.Sprintf("distro family %q is excluded by %v", clan, c.DistroFamilyNot)
		}
	}
	if len(c.DistroID) > 0 && !matchExact(c.DistroID, facts.DistroID) {
		return fmt.Sprintf("distro id %q is not in %v", facts.DistroID, c.DistroID)
	}
	if len(c.DistroVersion) > 0 && !matchVersion(c.DistroVersion, facts.DistroVersion) {
		return fmt.Sprintf("distro version %q is not in %v", facts.DistroVersion, c.DistroVersion)
	}
	if c.DistroVersionMin != "" && (facts.DistroVersion == "" || platform.CompareVersion(facts.DistroVersion, c.DistroVersionMin) < 0) {
		return fmt.Sprintf("distro version %q is below the inclusive minimum %q", facts.DistroVersion, c.DistroVersionMin)
	}
	if c.DistroVersionMax != "" && (facts.DistroVersion == "" || platform.CompareVersion(facts.DistroVersion, c.DistroVersionMax) > 0) {
		return fmt.Sprintf("distro version %q is above the inclusive maximum %q", facts.DistroVersion, c.DistroVersionMax)
	}
	if len(c.TargetFamily) > 0 && !matchExact(c.TargetFamily, facts.TargetFamily) {
		return fmt.Sprintf("target family %q is not in %v", facts.TargetFamily, c.TargetFamily)
	}
	if len(c.Arch) > 0 && !matchExact(c.Arch, facts.TargetArch) {
		return fmt.Sprintf("architecture %q is not in %v", facts.TargetArch, c.Arch)
	}
	if len(c.OS) > 0 && !matchExact(c.OS, facts.OS) {
		return fmt.Sprintf("os %q is not in %v", facts.OS, c.OS)
	}
	if len(c.Kernel) > 0 && !matchExact(c.Kernel, facts.Kernel) {
		return fmt.Sprintf("kernel %q is not an exact match for %v", facts.Kernel, c.Kernel)
	}
	if c.KernelMin != "" && (facts.Kernel == "" || platform.CompareVersion(facts.Kernel, c.KernelMin) < 0) {
		return fmt.Sprintf("kernel %q is below the inclusive minimum %q", facts.Kernel, c.KernelMin)
	}
	if c.KernelMax != "" && (facts.Kernel == "" || platform.CompareVersion(facts.Kernel, c.KernelMax) > 0) {
		return fmt.Sprintf("kernel %q is above the inclusive maximum %q", facts.Kernel, c.KernelMax)
	}
	if len(c.InitSystem) > 0 && !matchExact(c.InitSystem, facts.InitSystem) {
		return fmt.Sprintf("init system %q is not in %v", facts.InitSystem, c.InitSystem)
	}
	if len(c.Libc) > 0 && !matchLibc(c.Libc, facts.Libc) {
		return fmt.Sprintf("libc %q does not match %v", facts.Libc, c.Libc)
	}
	if c.IsWSL != nil && !matchTrait(*c.IsWSL, facts.IsWSL, facts.IsWSLUnknown) {
		return traitMismatch("is_wsl", *c.IsWSL, facts.IsWSL, facts.IsWSLUnknown)
	}
	if c.IsContainer != nil && !matchTrait(*c.IsContainer, facts.IsContainer, facts.IsContainerUnknown) {
		return traitMismatch("is_container", *c.IsContainer, facts.IsContainer, facts.IsContainerUnknown)
	}
	if c.IsAndroid != nil && (facts.IsAndroid == nil || *c.IsAndroid != *facts.IsAndroid) {
		if facts.IsAndroid == nil {
			return "missing host fact is_android"
		}
		return fmt.Sprintf("is_android is %v, want %v", *facts.IsAndroid, *c.IsAndroid)
	}
	return "condition did not match the host"
}

// NeedsAndroid distinguishes an undecidable guard from a definite exclusion.
// The rest of the guard is evaluated under the hypothetical fact that would
// satisfy the Android clause, because family resolution itself depends on
// that fact: with no distro identity, is_android=true is what makes the clan
// "android", so distro_family=[android] must not read as a definite
// exclusion while the fact is missing. A clause that still fails under the
// hypothetical fact excludes the candidate either way and stays definite.
func (c *Condition) NeedsAndroid(f *platform.Facts) bool {
	if c == nil || c.IsAndroid == nil || (f != nil && f.IsAndroid != nil) {
		return false
	}
	rest := *c
	rest.IsAndroid = nil
	if f == nil {
		return rest.Match(nil)
	}
	hypothetical := *f
	want := *c.IsAndroid
	hypothetical.IsAndroid = &want
	return rest.Match(&hypothetical)
}

func traitMismatch(name string, want, actual, unknown bool) string {
	if unknown && !want {
		return fmt.Sprintf("%s is %v but detection is inconclusive; use is_%s = true or omit the condition", name, want, strings.TrimPrefix(name, "is_"))
	}
	return fmt.Sprintf("%s is %v, want %v", name, actual, want)
}

func matchExact(allowed []string, actual string) bool {
	for _, value := range allowed {
		if strings.EqualFold(value, actual) {
			return true
		}
	}
	return false
}

func matchVersion(allowed []string, actual string) bool {
	if actual == "" {
		return false
	}
	for _, value := range allowed {
		if platform.CompareVersion(actual, value) == 0 {
			return true
		}
	}
	return false
}

// matchLibc compares the detected libc family token by prefix. Detection emits
// a family token (glibc, musl, uClibc, freebsd-libc) without a version, so
// "glibc" matches and "glibc 2.35" cannot. Values are trimmed and compared
// case-insensitively.
func matchLibc(allowed []string, actual string) bool {
	actual = strings.ToLower(strings.TrimSpace(actual))
	if actual == "" {
		return false
	}
	for _, value := range allowed {
		if strings.HasPrefix(actual, strings.ToLower(strings.TrimSpace(value))) {
			return true
		}
	}
	return false
}

// matchTrait implements the three-state boolean contract: true requires a
// positive detection, false requires a conclusive negative, and an inconclusive
// probe matches neither.
func matchTrait(want, actual, unknown bool) bool {
	if want {
		return actual
	}
	return !actual && !unknown
}
