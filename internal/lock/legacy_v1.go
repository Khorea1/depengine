package lock

// Legacy lock-envelope v1 compatibility. This file is the retirement boundary:
// new execution paths must consume the v2 LockDocument instead of extending
// anything here.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"
	"unicode"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/containerref"
	"github.com/Khorea1/depengine/internal/containerregistry"
	"github.com/Khorea1/depengine/internal/ecosystem"
	"github.com/Khorea1/depengine/internal/exec"
	"github.com/Khorea1/depengine/internal/ghrelease"
	gitadapter "github.com/Khorea1/depengine/internal/git"
	"github.com/Khorea1/depengine/internal/localartifact"
	"github.com/Khorea1/depengine/internal/log"
	"github.com/Khorea1/depengine/internal/plan"
	"github.com/Khorea1/depengine/internal/run"
	"github.com/Khorea1/depengine/internal/secret"
)

var (
	resolveLatestReleaseTag   = ghrelease.ResolveLatestReleaseTag
	resolveContainerTagDigest = containerregistry.ResolveTagDigest
)

// ResolveLegacyV1 resolves every selector class supported by legacy lock v1 and
// returns their immutable pins plus method/source identity hashes. Empty lock
// (no tools needing resolution) is still valid.
// This compatibility resolver is for lock envelope v1 only. New v2 code must
// resolve through internal/exec AdapterV2.ResolvePlan.
//
// Compatibility-only: do not extend lock v1 with new selector classes.
func ResolveLegacyV1(ctx context.Context, s *config.Schema, rn run.Runner) (*Lock, error) {
	return resolveLegacyV1(ctx, s, rn, "")
}

// ResolveLegacyV1Candidate resolves only key while retaining the declaration's
// original candidate indices and intent metadata.
func ResolveLegacyV1Candidate(ctx context.Context, s *config.Schema, rn run.Runner, key string) (*Lock, error) {
	if !isCanonicalKey(key) {
		return nil, fmt.Errorf("lock: invalid candidate key %q", key)
	}
	return resolveLegacyV1(ctx, s, rn, key)
}

func resolveLegacyV1(ctx context.Context, s *config.Schema, rn run.Runner, selectedKey string) (*Lock, error) {
	methodsHash, sourceHash, err := SnapshotIntentMetadata(s)
	if err != nil {
		return nil, err
	}
	l := &Lock{
		Version:              1,
		Tools:                make(map[string]ToolPin),
		MethodsHash:          methodsHash,
		SourceHash:           sourceHash,
		clearGitRevision:     make(map[string]struct{}),
		clearContainerDigest: make(map[string]struct{}),
		clearPackageVersion:  make(map[string]struct{}),
	}

	found := selectedKey == ""
	for name, tool := range s.Tools {
		kindCount := make(map[string]int)
		for _, method := range tool.Methods {
			idx := kindCount[method.Kind]
			kindCount[method.Kind] = idx + 1
			key := toolKey(name, method.Kind, idx)
			if selectedKey != "" && key != selectedKey {
				continue
			}
			found = true
			pin := ToolPin{}

			// Resolve {latest} in URL fields (git and http methods only).
			// Pin the bare version tag, not a fully-baked URL — see the
			// ToolPin.Latest doc comment for why.
			if urlRaw, ok := method.Config["url"].(string); ok && strings.Contains(urlRaw, "{latest}") {
				tag, err := ghrelease.ResolveLatestTag(ctx, urlRaw, rn)
				if err != nil {
					return nil, fmt.Errorf("lock: resolve %s/%s: %w", name, method.Kind, err)
				}
				pin.Latest = tag
			}
			if usesGitHubReleasePin(method) && githubUsesLatest(method.Config) {
				repo, _ := method.Config["repo"].(string)
				tag, err := resolveLatestReleaseTag(ctx, repo, rn)
				if err != nil {
					return nil, fmt.Errorf("lock: resolve %s/%s release: %w", name, method.Kind, err)
				}
				pin.Latest = tag
			}

			// Capture concrete checksum (prefer adapter-resolved hash over manual pin).
			if method.ResolvedChecksum != "" {
				pin.Checksum = method.ResolvedChecksum
			} else if checksum, ok := method.Config["checksum"].(string); ok && checksum != "" && !strings.HasSuffix(checksum, ":auto") {
				pin.Checksum = checksum
			}

			// Local artifacts are content-addressed during lock resolution even when
			// the schema omitted an explicit checksum. The absolute project root is
			// execution-local and never enters the lock; only the resulting digest
			// is persisted.
			if localPath, ok := method.Config["local_path"].(string); ok && localPath != "" {
				expected, _ := method.Config["checksum"].(string)
				resolved, err := localartifact.Resolve(method.ProjectRoot, localPath, expected)
				if err != nil {
					return nil, fmt.Errorf("lock: resolve %s/local artifact: %w", name, err)
				}
				pin.Checksum = resolved.Artifact.Checksum
			}

			if selector, mutable := gitMutableSelector(method); mutable {
				pin.Selector = selector
				if method.LockedRevision != "" {
					pin.Revision = method.LockedRevision
				} else {
					resolveCtx, err := gitLockResolutionContext(ctx, method)
					if err != nil {
						return nil, fmt.Errorf("lock: resolve %s/%s credential: %w", name, method.Kind, err)
					}
					revision, err := resolveMutableGitRevision(resolveCtx, rn, tool, method)
					if err != nil {
						return nil, fmt.Errorf("lock: resolve %s/%s selector: %w", name, method.Kind, err)
					}
					pin.Revision = revision
				}
			} else if method.Kind == "git" || method.Kind == "cargo" {
				l.clearGitRevision[key] = struct{}{}
			}

			if tag, mutable := containerMutableTag(method); mutable {
				pin.ContainerTag = tag
				if method.LockedDigest != "" {
					pin.ContainerDigest = strings.ToLower(method.LockedDigest)
				} else {
					credentials, err := containerLockCredentials(ctx, method)
					if err != nil {
						return nil, fmt.Errorf("lock: resolve %s/container credential: %w", name, err)
					}
					source, _ := method.Config["source"].(string)
					digest, err := resolveContainerTagDigest(ctx, source, tag, credentials)
					if err != nil {
						return nil, fmt.Errorf("lock: resolve %s/container tag: %w", name, err)
					}
					pin.ContainerDigest = digest
				}
			} else if method.Kind == "container" {
				l.clearContainerDigest[key] = struct{}{}
			}

			if selector, mutable := packageMutableSelector(name, method); mutable && tool.Version == "" {
				pin.PackageSelector = selector
				if method.LockedVersion != "" {
					pin.PackageVersion = method.LockedVersion
				} else {
					pkg, _ := method.Config["pkg"].(string)
					if pkg == "" {
						pkg = name
					}
					registry, _ := method.Config["registry"].(string)
					var version string
					var err error
					switch method.Kind {
					case "pnpm":
						version, err = ecosystem.ResolveLatestPNPMVersion(ctx, rn, pkg)
					case "yarn":
						version, err = ecosystem.ResolveLatestYarnVersion(ctx, rn, pkg)
					default:
						version, err = ecosystem.ResolveLatestNPMVersion(ctx, rn, pkg, registry)
					}
					if err != nil {
						return nil, fmt.Errorf("lock: resolve %s/%s latest: %w", name, method.Kind, err)
					}
					pin.PackageVersion = version
				}
			} else if method.Kind == "npm" || method.Kind == "pnpm" || method.Kind == "yarn" {
				l.clearPackageVersion[key] = struct{}{}
			}

			if !toolPinEmpty(pin) {
				l.Tools[key] = pin
			}
		}
	}

	if !found {
		return nil, fmt.Errorf("lock: candidate %q not found", selectedKey)
	}
	return l, nil
}

func validateFrozenV1(s *config.Schema, l *Lock) error {
	names := make([]string, 0, len(s.Tools))
	for name := range s.Tools {
		names = append(names, name)
	}
	sort.Strings(names)

	for _, name := range names {
		tool := s.Tools[name]
		if tool == nil {
			return fmt.Errorf("lock: frozen validation requires a valid tool %q", name)
		}
		for _, method := range tool.Methods {
			if method == nil {
				return fmt.Errorf("lock: frozen validation requires a valid method for tool %q", name)
			}
		}

		if len(tool.Methods) > 0 {
			stored, ok := l.MethodsHash[name]
			if !ok || stored == "" {
				return fmt.Errorf("lock: frozen lock needs update: missing method identity for tool %q", name)
			}
			if current := computeMethodsHash(tool.Methods); stored != current {
				return fmt.Errorf("lock: frozen lock needs update: methods changed for tool %q", name)
			}
		}

		kindCount := make(map[string]int)
		for _, method := range tool.Methods {
			idx := kindCount[method.Kind]
			kindCount[method.Kind] = idx + 1
			key := toolKey(name, method.Kind, idx)
			currentSourceHash := computeSourceHash(method)
			storedSourceHash, hasStoredSourceHash := l.SourceHash[key]
			if currentSourceHash != "" {
				if !hasStoredSourceHash || storedSourceHash == "" {
					return fmt.Errorf("lock: frozen lock needs update: missing package-source identity for %q", key)
				}
				if storedSourceHash != currentSourceHash {
					return fmt.Errorf("lock: frozen lock needs update: package sources changed for %q", key)
				}
			} else if hasStoredSourceHash && storedSourceHash != "" {
				return fmt.Errorf("lock: frozen lock needs update: package sources changed for %q", key)
			}
			pin := l.Tools[key]

			if requiresLatestPin(method) && pin.Latest == "" {
				return fmt.Errorf("lock: frozen lock needs update: missing resolved release pin for %q", key)
			}
			if requiresChecksumPin(method) && pin.Checksum == "" {
				checksum, _ := method.Config["checksum"].(string)
				if strings.HasSuffix(checksum, ":auto") {
					return fmt.Errorf("lock: frozen lock needs update: missing resolved checksum pin for %q (materialize the auto checksum with a non-frozen install first)", key)
				}
				return fmt.Errorf("lock: frozen lock needs update: missing resolved checksum pin for %q", key)
			}
			if selector, mutable := gitMutableSelector(method); mutable {
				if pin.Revision == "" || pin.Selector == "" {
					return fmt.Errorf("lock: frozen lock needs update: missing resolved Git revision pin for %q", key)
				}
				if err := validateGitPin(pin); err != nil {
					return fmt.Errorf("lock: frozen lock needs update: invalid Git revision pin for %q: %w", key, err)
				}
				if pin.Selector != selector {
					return fmt.Errorf("lock: frozen lock needs update: Git selector changed for %q", key)
				}
			}
			if tag, mutable := containerMutableTag(method); mutable {
				if pin.ContainerTag == "" || pin.ContainerDigest == "" {
					return fmt.Errorf("lock: frozen lock needs update: missing resolved container digest pin for %q", key)
				}
				if err := validateContainerPin(pin); err != nil {
					return fmt.Errorf("lock: frozen lock needs update: invalid container digest pin for %q: %w", key, err)
				}
				if pin.ContainerTag != tag {
					return fmt.Errorf("lock: frozen lock needs update: container tag changed for %q", key)
				}
			}
			if selector, mutable := packageMutableSelector(name, method); mutable && tool.Version == "" {
				if pin.PackageVersion == "" || pin.PackageSelector == "" {
					return fmt.Errorf("lock: frozen lock needs update: missing resolved package version for %q", key)
				}
				if err := validatePackagePin(pin); err != nil {
					return fmt.Errorf("lock: frozen lock needs update: invalid package pin for %q: %w", key, err)
				}
				if pin.PackageSelector != selector {
					return fmt.Errorf("lock: frozen lock needs update: package or registry changed for %q", key)
				}
			} else if (method.Kind == "npm" || method.Kind == "pnpm" || method.Kind == "yarn") && (pin.PackageVersion != "" || pin.PackageSelector != "") {
				return fmt.Errorf("lock: frozen lock needs update: package version request changed for %q", key)
			}
		}
	}
	return nil
}

func requiresLatestPin(method *config.MethodCandidate) bool {
	if method == nil {
		return false
	}
	if raw, ok := method.Config["url"].(string); ok && strings.Contains(raw, "{latest}") {
		return true
	}
	return usesGitHubReleasePin(method) && githubUsesLatest(method.Config)
}

func requiresChecksumPin(method *config.MethodCandidate) bool {
	if method == nil {
		return false
	}
	checksum, _ := method.Config["checksum"].(string)
	if strings.HasSuffix(checksum, ":auto") {
		return true
	}
	localPath, _ := method.Config["local_path"].(string)
	return localPath != "" && checksum == ""
}

// ApplyLegacyV1 projects lock-envelope v1 pins onto the parsed schema before
// planning. It is a compatibility operation only; non-v1 envelopes are left
// unchanged. Artifact pins patch Config, while Git revisions and container
// digests stay transient so mutable intent remains visible for drift reporting.
//
// Compatibility-only: new execution paths consume the v2 LockDocument.
func ApplyLegacyV1(s *config.Schema, l *Lock) {
	if l == nil {
		return
	}
	if l.Version != 1 {
		return
	}
	for name, tool := range s.Tools {
		kindCount := make(map[string]int)
		// Warn if method ordering has changed since lock was created.
		if l.MethodsHash != nil {
			currentHash := computeMethodsHash(tool.Methods)
			if storedHash, ok := l.MethodsHash[name]; ok && storedHash != currentHash {
				log.Default.Warn("method ordering changed since lock was created",
					"tool", name,
					"action", "run 'depengine update' to refresh pins")
			}
		}

		for _, method := range tool.Methods {
			idx := kindCount[method.Kind]
			kindCount[method.Kind] = idx + 1
			key := toolKey(name, method.Kind, idx)
			if l.SourceHash != nil {
				if storedHash, ok := l.SourceHash[key]; ok {
					if currentHash := computeSourceHash(method); currentHash != storedHash {
						log.Default.Warn("package sources changed since lock was created",
							"tool", name,
							"method", method.Kind,
							"action", "run 'depengine update' to accept the source change")
					}
				}
			}
			pin, ok := l.Tools[key]
			if !ok {
				continue
			}

			if selector, mutable := gitMutableSelector(method); mutable && pin.Revision != "" && pin.Selector != "" {
				if err := validateGitPin(pin); err == nil && pin.Selector == selector {
					method.LockedRevision = pin.Revision
				} else if pin.Selector != selector {
					log.Default.Warn("Git selector changed since lock was created",
						"tool", name, "method", method.Kind,
						"action", "run 'depengine update' to refresh the revision pin")
				}
			}

			if tag, mutable := containerMutableTag(method); mutable && pin.ContainerTag != "" && pin.ContainerDigest != "" {
				if err := validateContainerPin(pin); err == nil && pin.ContainerTag == tag {
					method.LockedDigest = strings.ToLower(pin.ContainerDigest)
				} else if pin.ContainerTag != tag {
					log.Default.Warn("container tag changed since lock was created",
						"tool", name, "method", method.Kind,
						"action", "run 'depengine update' to refresh the digest pin")
				}
			}

			if selector, mutable := packageMutableSelector(name, method); mutable && tool.Version == "" && pin.PackageVersion != "" && pin.PackageSelector != "" {
				if err := validatePackagePin(pin); err == nil && pin.PackageSelector == selector {
					method.LockedVersion = pin.PackageVersion
				} else if pin.PackageSelector != selector {
					log.Default.Warn("package or registry changed since lock was created",
						"tool", name, "method", method.Kind,
						"action", "run 'depengine update' to refresh the package version pin")
				}
			}

			// Substitute {latest} in the current URL template with the
			// pinned version tag.
			if pin.Latest != "" {
				// Preserve the concrete version as internal resolved metadata so
				// dry-run/reporting can expose the pin even after {latest} has been
				// substituted out of the URL template.
				method.ResolvedVersion = pin.Latest
				if usesGitHubReleasePin(method) && githubUsesLatest(method.Config) {
					method.Config["release"] = pin.Latest
				}
				if urlRaw, ok := method.Config["url"].(string); ok && strings.Contains(urlRaw, "{latest}") {
					method.Config["url"] = strings.ReplaceAll(urlRaw, "{latest}", pin.Latest)
				}
			}

			// Apply pinned checksum. Remote :auto values are replaced as before;
			// an unpinned local declaration receives the lock's content digest so
			// later install/check resolution verifies exactly the locked bytes.
			if pin.Checksum != "" {
				if v, ok := method.Config["checksum"].(string); ok && strings.HasSuffix(v, ":auto") {
					method.Config["checksum"] = pin.Checksum
				} else if _, local := method.Config["local_path"]; local {
					if v, _ := method.Config["checksum"].(string); v == "" {
						method.Config["checksum"] = pin.Checksum
					}
				}
			}
		}
	}
}

func containerMutableTag(method *config.MethodCandidate) (string, bool) {
	if method == nil || method.Kind != "container" {
		return "", false
	}
	if digest, _ := method.Config["digest"].(string); digest != "" {
		return "", false
	}
	tag, _ := method.Config["tag"].(string)
	if tag == "" {
		tag = "latest"
	}
	return tag, true
}

func packageMutableSelector(toolName string, method *config.MethodCandidate) (string, bool) {
	if method == nil || (method.Kind != "npm" && method.Kind != "pnpm" && method.Kind != "yarn") {
		return "", false
	}
	if version, _ := method.Config["version"].(string); version != "" {
		return "", false
	}
	pkg, _ := method.Config["pkg"].(string)
	if pkg == "" {
		pkg = toolName
	}
	if !ecosystem.IsNPMRegistryPackage(pkg) {
		return "", false
	}
	registry, _ := method.Config["registry"].(string)
	hash := sha256.Sum256([]byte(pkg + "\x00" + registry))
	return hex.EncodeToString(hash[:]), true
}

// MatchesPackagePin checks the requested npm-registry package and registry against a
// persisted pin before callers use that pin for status or upgrade decisions.
func MatchesPackagePin(toolName string, method *config.MethodCandidate, pin ToolPin) bool {
	selector, ok := packageMutableSelector(toolName, method)
	return ok && pin.PackageVersion != "" && pin.PackageSelector == selector
}

func containerLockCredentials(ctx context.Context, method *config.MethodCandidate) (*containerregistry.Credentials, error) {
	if method == nil || method.SecretRef == nil {
		return nil, nil
	}
	username, _ := method.Config["auth_username"].(string)
	if username == "" || username != strings.TrimSpace(username) || strings.ContainsRune(username, ':') || strings.IndexFunc(username, unicode.IsControl) >= 0 {
		return nil, fmt.Errorf("container secret_ref requires a valid auth_username without colons or control characters")
	}
	ref := plan.SecretReference{Provider: method.SecretRef.Provider, Name: method.SecretRef.Name}
	credential, err := (secret.EnvResolver{}).Resolve(ctx, ref)
	if err != nil || credential == "" {
		return nil, fmt.Errorf("declared registry credential is unavailable")
	}
	return &containerregistry.Credentials{Username: username, Secret: credential}, nil
}

func gitMutableSelector(method *config.MethodCandidate) (string, bool) {
	if method == nil || (method.Kind != "git" && method.Kind != "cargo") {
		return "", false
	}
	if method.Kind == "cargo" {
		source, _ := method.Config["git"].(string)
		if source == "" {
			return "", false
		}
	}
	if branch, _ := method.Config["branch"].(string); branch != "" {
		return "branch:" + branch, true
	}
	if tag, _ := method.Config["tag"].(string); tag != "" {
		return "tag:" + tag, true
	}
	return "", false
}

func resolveMutableGitRevision(ctx context.Context, rn run.Runner, tool *config.Tool, method *config.MethodCandidate) (string, error) {
	if method.Kind == "git" {
		return gitadapter.ResolveMutableRevision(ctx, rn, tool, method)
	}
	if method.Kind != "cargo" {
		return "", fmt.Errorf("method %q is not Git-backed", method.Kind)
	}
	source, _ := method.Config["git"].(string)
	if source == "" {
		return "", fmt.Errorf("cargo git source is required")
	}
	gitMethod := &config.MethodCandidate{
		Kind:           "git",
		LockedRevision: method.LockedRevision,
		SecretRef:      method.SecretRef,
		Config:         map[string]any{"url": source},
	}
	if branch, _ := method.Config["branch"].(string); branch != "" {
		gitMethod.Config["branch"] = branch
	}
	if tag, _ := method.Config["tag"].(string); tag != "" {
		gitMethod.Config["tag"] = tag
	}
	return gitadapter.ResolveMutableRevision(ctx, rn, tool, gitMethod)
}

func gitLockResolutionContext(ctx context.Context, method *config.MethodCandidate) (context.Context, error) {
	if method == nil || method.SecretRef == nil {
		return ctx, nil
	}
	ref := plan.SecretReference{Provider: method.SecretRef.Provider, Name: method.SecretRef.Name}
	credential, err := (secret.EnvResolver{}).Resolve(ctx, ref)
	if err != nil || credential == "" {
		return nil, fmt.Errorf("declared git credential is unavailable")
	}
	if ref.Provider == "env" && ref.Name != "" {
		ctx = run.WithOmittedEnv(ctx, ref.Name)
	}
	return exec.WithGitCredential(ctx, credential), nil
}

func githubUsesLatest(cfg map[string]any) bool {
	if branch, _ := cfg["branch"].(string); branch != "" {
		return false
	}
	release, _ := cfg["release"].(string)
	return release == "" || release == "latest"
}

// usesGitHubReleasePin reports whether a method resolves its release through
// the GitHub releases API. Every method carrying a repo reference does: the
// github method requires repo, and url-less http/msi/appimage/android methods
// address their asset the same way. Dispatching on the repo reference instead
// of the method kind keeps release resolution open to every current and
// future repo-backed method without a kind switch.
func usesGitHubReleasePin(method *config.MethodCandidate) bool {
	if method == nil {
		return false
	}
	_, hasRepo := method.Config["repo"]
	return hasRepo
}

func validateContainerPin(pin ToolPin) error {
	if pin.ContainerTag == "" && pin.ContainerDigest == "" {
		return nil
	}
	if pin.ContainerTag == "" || pin.ContainerDigest == "" {
		return fmt.Errorf("container tag and digest must be present together")
	}
	if err := containerref.ValidateTag(pin.ContainerTag); err != nil {
		return fmt.Errorf("invalid container tag: %w", err)
	}
	if err := containerref.ValidateDigest(pin.ContainerDigest); err != nil {
		return fmt.Errorf("invalid container digest: %w", err)
	}
	if pin.Revision != "" || pin.Selector != "" {
		return fmt.Errorf("container and Git selector pins cannot be combined")
	}
	return nil
}

func validatePackagePin(pin ToolPin) error {
	if pin.PackageVersion == "" && pin.PackageSelector == "" {
		return nil
	}
	if !ecosystem.ValidNPMVersion(pin.PackageVersion) {
		return fmt.Errorf("package version must be concrete")
	}
	if len(pin.PackageSelector) != 64 {
		return fmt.Errorf("package selector must be a SHA-256 hash")
	}
	if _, err := hex.DecodeString(pin.PackageSelector); err != nil {
		return fmt.Errorf("package selector must be hexadecimal")
	}
	return nil
}

func validateGitPin(pin ToolPin) error {
	if pin.Revision == "" && pin.Selector == "" {
		return nil
	}
	if pin.Revision == "" || pin.Selector == "" {
		return fmt.Errorf("git revision and selector must be present together")
	}
	if !strings.HasPrefix(pin.Selector, "branch:") && !strings.HasPrefix(pin.Selector, "tag:") {
		return fmt.Errorf("unsupported git selector %q", pin.Selector)
	}
	_, value, _ := strings.Cut(pin.Selector, ":")
	if value == "" || strings.ContainsRune(value, '\x00') {
		return fmt.Errorf("git selector must be non-empty and contain no NUL")
	}
	if len(pin.Revision) != 40 && len(pin.Revision) != 64 {
		return fmt.Errorf("git revision must be a 40- or 64-hex commit")
	}
	if _, err := hex.DecodeString(pin.Revision); err != nil {
		return fmt.Errorf("git revision must be hexadecimal")
	}
	return nil
}

func toolPinEmpty(pin ToolPin) bool {
	return pin.Latest == "" && pin.Checksum == "" && pin.Revision == "" && pin.Selector == "" && pin.ContainerTag == "" && pin.ContainerDigest == "" && pin.PackageVersion == "" && pin.PackageSelector == ""
}
