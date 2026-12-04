package httpdownload

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/Khorea1/depengine/internal/artifact"
	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/downloadcache"
	"github.com/Khorea1/depengine/internal/exec"
	"github.com/Khorea1/depengine/internal/ghrelease"
	"github.com/Khorea1/depengine/internal/integrity"
	"github.com/Khorea1/depengine/internal/log"
	"github.com/Khorea1/depengine/internal/methodkind"
	"github.com/Khorea1/depengine/internal/plan"
	"github.com/Khorea1/depengine/internal/run"
)

type bundlePayloadsKey struct{}

// BundleArtifactKey identifies the locked transport identity used by offline
// installation. It intentionally includes the tool and method as well as URL.
func BundleArtifactKey(tool, method, url, checksum string) string {
	return tool + "\x00" + method + "\x00" + url + "\x00" + strings.ToLower(checksum)
}

// WithBundlePayloads requires matching HTTP artifacts to come from payloads,
// never from the download cache or network.
func WithBundlePayloads(ctx context.Context, payloads map[string]string) context.Context {
	return context.WithValue(ctx, bundlePayloadsKey{}, payloads)
}

// HTTPAdapter implements exec.AdapterV2 for HTTP(S) downloads.
// Supports archive extraction, checksum verification, and {latest}
// resolution via GitHub releases API.
type HTTPAdapter struct {
	allowInstallerArtifacts bool
	allowDebArtifacts       bool
}

// NewHTTPAdapter creates an HTTP download adapter.
func NewHTTPAdapter() *HTTPAdapter {
	return &HTTPAdapter{}
}

// NewInstallerHTTPAdapter creates the shared HTTP transport used by dedicated
// platform-installer adapters. Those adapters own execution semantics for the
// otherwise-forbidden installer payload after HTTP transport and verification.
func NewInstallerHTTPAdapter() *HTTPAdapter {
	return &HTTPAdapter{allowInstallerArtifacts: true}
}

func (a *HTTPAdapter) Kind() string { return "http" }

// ResolvePlan performs the same artifact resolution Install uses, but without
// downloading or mutating anything. This makes dry-run an auditable resolved
// plan rather than only a method-selection preview.
func (a *HTTPAdapter) ResolvePlan(ctx context.Context, rn run.Runner, tool *config.Tool, mc *config.MethodCandidate, intent *plan.ResolvedInstallPlan) (*plan.ResolvedInstallPlan, error) {
	resolved, err := resolveDownloadPlan(ctx, rn, mc, intent)
	if err != nil {
		return resolved, err
	}
	if err := a.rejectUntrackedDebLifecycle(mc, resolved, ""); err != nil {
		return resolved, err
	}
	annotateInstallElevation(resolved, a.RequiresElevation(tool, mc))
	return resolved, nil
}

// annotateInstallElevation records the adapter's privilege decision on the
// install step. The concrete install argv (temporary paths, extraction) is only
// known during execution, so Preview stays absent and the step reports the
// decision without pretending to know the command.
func annotateInstallElevation(resolved *plan.ResolvedInstallPlan, required bool) {
	if resolved == nil {
		return
	}
	decision := plan.ElevationNone
	if required {
		decision = plan.ElevationRequired
	}
	for i := range resolved.Operations {
		if resolved.Operations[i].Kind == "install" {
			resolved.Operations[i].Elevation = decision
		}
	}
}

func resolveDownloadPlan(ctx context.Context, rn run.Runner, mc *config.MethodCandidate, intent *plan.ResolvedInstallPlan) (*plan.ResolvedInstallPlan, error) {
	if intent == nil {
		return nil, nil
	}
	var resolvedURL, version, resolvedChecksum string
	var err error
	if mc != nil && stringConfig(mc, "version_source") == "go-json" {
		resolvedURL, version, resolvedChecksum, err = resolveGoVersionedArtifact(ctx, rn, mc)
	} else {
		resolvedURL, version, err = ResolveArtifactDetails(ctx, mc, rn)
	}
	if err != nil {
		return intent, err
	}
	resolved := intent.Clone()
	if version == "" && mc != nil {
		version = mc.ResolvedVersion
	}
	if version != "" && resolved.Identity.Version == "" {
		resolved.Identity.Version = version
	}
	if len(resolved.Artifacts) == 0 {
		artifact := plan.Artifact{URL: resolvedURL}
		if mc != nil {
			artifact.Checksum = stringConfig(mc, "checksum")
			artifact.ChecksumURL = stringConfig(mc, "checksum_url")
			artifact.ChecksumFileFormat = stringConfig(mc, "checksum_file_format")
			artifact.SignatureURL = stringConfig(mc, "signature_url")
			artifact.SigningKey = stringConfig(mc, "signing_key")
		}
		resolved.Artifacts = []plan.Artifact{artifact}
	} else {
		resolved.Artifacts[0].URL = resolvedURL
	}
	if resolvedChecksum != "" {
		resolved.Artifacts[0].Checksum = resolvedChecksum
	}
	return &resolved, nil
}

// MaterializeIntegrity replaces a deferred ":auto" checksum with the concrete
// digest published by the artifact's sidecar. Lock projection needs a concrete
// identity, and a deferred checksum is exactly a mutable reference that only
// resolution can pin; install would otherwise re-verify as TOFU forever.
//
// Only metadata is fetched. A plan that already carries a concrete checksum,
// including one supplied by a frozen lock, is left untouched.
func (a *HTTPAdapter) MaterializeIntegrity(ctx context.Context, rn run.Runner, mc *config.MethodCandidate, resolved *plan.ResolvedInstallPlan) error {
	if mc == nil || resolved == nil {
		return nil
	}
	for i := range resolved.Artifacts {
		artifact := &resolved.Artifacts[i]
		if !strings.HasSuffix(artifact.Checksum, ":auto") {
			continue
		}
		cc := extractChecksumConfig(artifact.Checksum, mc.Config)
		if cc == nil {
			return fmt.Errorf("checksum: invalid checksum format %q", artifact.Checksum)
		}
		hash, err := resolvePublishedChecksum(ctx, rn, artifact.URL, cc, mc.Config)
		if err != nil {
			return err
		}
		artifact.Checksum = cc.algorithm + ":" + hash
		// Preserve the concrete checksum as typed transient resolution metadata
		// so legacy lock persistence can capture it without mutating Config.
		if mc.ResolvedChecksum == "" {
			mc.ResolvedChecksum = artifact.Checksum
		}
	}
	return nil
}

// assetSelectorIsRegex reports whether the candidate selects its GitHub
// asset with an explicit { regex = "..." } map instead of a filename. The
// selector text carries no format signal: only the resolved concrete URL
// (or persisted install state) can say whether the payload is an archive.
func assetSelectorIsRegex(mc *config.MethodCandidate) bool {
	if mc == nil {
		return false
	}
	_, ok := mc.Config["asset"].(map[string]any)
	return ok
}

// RequiresElevation applies the same path-derived default and explicit
// sudo_required override used by Install.
func (a *HTTPAdapter) RequiresElevation(tool *config.Tool, mc *config.MethodCandidate) bool {
	artifactName := stringConfig(mc, "url")
	if artifactName == "" {
		artifactName = stringConfig(mc, "asset")
	}
	if artifactName == "" && assetSelectorIsRegex(mc) {
		// The selector format is unknowable without release-API resolution,
		// which this probe must not trigger. Require elevation when either
		// the archive destination or the raw-binary placement would need
		// it; the exact gate is re-enforced at install time once the
		// concrete URL is known.
		return requiresElevationForUnknownArtifact(tool, mc)
	}
	extractTo := "/usr/local/bin"
	if configured, ok := mc.Config["extract_to"].(string); ok && configured != "" {
		extractTo = configured
	}
	if isArchive(fileExtension(artifactName)) {
		extractTo = archiveTarget(tool, mc)
	} else if scopeConfigured(mc) {
		extractTo = PlacementOrDefault(tool, mc, "/usr/local/bin", "").InstallRoot
	}
	extractTo = config.ExpandHomeDir(extractTo)
	required := defaultSudoRequired(extractTo)
	if configured, ok := mc.Config["sudo_required"].(bool); ok {
		required = configured
	}
	if isArchive(fileExtension(artifactName)) && len(entrypoints(mc)) > 0 {
		linkDir := linkTargetDir(mc, extractTo, tool)
		required = required || defaultSudoRequired(linkDir)
	}
	return required
}

// requiresElevationForUnknownArtifact answers elevation for a regex-selected
// artifact whose format is unknowable without release-API resolution (which
// this probe must not trigger). It requires elevation when either the
// archive destination or the raw-binary placement would need it, plus the
// launcher directory when entrypoints are declared. An explicit sudo_required
// value overrides payload placement defaults; a privileged launcher directory
// remains an independent elevation requirement, matching known archives.
func requiresElevationForUnknownArtifact(tool *config.Tool, mc *config.MethodCandidate) bool {
	archiveRoot := config.ExpandHomeDir(archiveTarget(tool, mc))
	rawRoot := config.ExpandHomeDir(PlacementOrDefault(tool, mc, "/usr/local/bin", "").InstallRoot)
	required := defaultSudoRequired(archiveRoot) || defaultSudoRequired(rawRoot)
	if configured, ok := mc.Config["sudo_required"].(bool); ok {
		required = configured
	}
	if len(entrypoints(mc)) > 0 {
		required = required || defaultSudoRequired(linkTargetDir(mc, archiveRoot, tool))
	}
	return required
}

// Available returns true — Go net/http is always available; curl/wget
// are detected lazily on actual download.
func (a *HTTPAdapter) Available(ctx context.Context, rn run.Runner) bool {
	return true
}

// Check verifies if the tool appears already installed. The check is
// file-based, never directory-based:
//   - extract_to configured → the extracted TARGET FILE must exist inside it
//     (extract_to/<binary> when the install record names a binary, otherwise
//     extract_to/<tool name>). A bare directory is NOT proof of installation:
//     an unrelated operation (e.g. another tool's clone) can create the
//     directory while this tool's file was never downloaded.
//   - binary configured without extract_to → binary must be reachable on PATH.
func (a *HTTPAdapter) Check(ctx context.Context, rn run.Runner, tool *config.Tool, mc *config.MethodCandidate) bool {
	if a.rejectUntrackedDebLifecycle(mc, nil, "") != nil {
		return false
	}
	extractTo, _ := mc.Config["extract_to"].(string)
	if extractTo == "" && scopeConfigured(mc) {
		// A scoped install targets the scope's platform-native install
		// root, so presence is checked there — never guessed from PATH or a
		// legacy /usr/local/bin default.
		extractTo = PlacementOrDefault(tool, mc, "", "").InstallRoot
	}
	extractTo = config.ExpandHomeDir(extractTo)
	binary, _ := mc.Config["binary"].(string)
	target := binary
	if target == "" && tool != nil {
		target = tool.Name
	}
	if validateBinaryName(target) != nil {
		return false
	}
	if len(entrypoints(mc)) > 0 {
		payload := archiveTarget(tool, mc)
		for name, relative := range entrypoints(mc) {
			if requirePayloadFile(payload, relative) != nil {
				return false
			}
			if !launcherValid(payload, linkTargetDir(mc, payload, tool), name, relative) {
				return false
			}
		}
		return true
	}

	if extractTo != "" {
		observation, _ := observeExplicitHTTPFile(tool, mc)
		return observation.Presence == plan.PresencePresent
	}

	if binary != "" {
		return run.LookPath(ctx, rn, binary)
	}
	return false
}

// Observe reports whether the tool is already installed, reaching the same
// verdict as Check on every detection strategy (owned-archive entrypoints,
// extract_to/<binary or tool name> as a regular file, binary on PATH). A
// present observation carries the tool name as known package identity so it
// reconciles with the resolved plan. An installed version is deliberately
// never reported: depengine cannot determine a version from a bare file on
// disk, so echoing the desired version here would fake verification.
func (a *HTTPAdapter) Observe(ctx context.Context, rn run.Runner, tool *config.Tool, mc *config.MethodCandidate) (plan.Observation, error) {
	if tool == nil || mc == nil {
		return plan.Observation{}, errors.New("http: tool and method are required")
	}
	if err := a.rejectUntrackedDebLifecycle(mc, nil, ""); err != nil {
		return plan.Observation{}, err
	}
	var placement plan.ScopePlacement
	if scopeConfigured(mc) {
		var err error
		placement, err = ArtifactPlacement(tool, mc, "/usr/local/bin", "")
		if err != nil {
			return plan.Observation{}, err
		}
	}
	if len(entrypoints(mc)) > 0 {
		payload := archiveTarget(tool, mc)
		info, err := os.Lstat(payload)
		if errors.Is(err, os.ErrNotExist) {
			return observeMissingHTTPFileParent(payload), nil
		}
		if err != nil {
			return plan.Observation{Presence: plan.PresenceUnknown, Detail: "cannot inspect archive payload: " + err.Error()}, nil
		}
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return plan.Observation{Presence: plan.PresenceBroken, Detail: "archive payload is not a real directory"}, nil
		}
		if ownsArchivePayload(mc) || scopeConfigured(mc) {
			owner, err := expectedArchiveOwnership(tool, mc)
			if err != nil {
				return plan.Observation{}, err
			}
			if err := verifyArchiveOwnership(payload, owner); err != nil {
				return plan.Observation{Presence: plan.PresenceBroken, Detail: err.Error()}, nil
			}
		}
		for name, relative := range entrypoints(mc) {
			if err := requirePayloadFile(payload, relative); err != nil {
				return plan.Observation{Presence: plan.PresenceBroken, Detail: "invalid archive entrypoint: " + err.Error()}, nil
			}
			if !launcherValid(payload, linkTargetDir(mc, payload, tool), name, relative) {
				return plan.Observation{Presence: plan.PresenceBroken, Detail: "archive launcher is missing or invalid: " + name}, nil
			}
		}
	} else if observed, handled := observeExplicitHTTPFile(tool, mc); handled {
		if observed.Presence != plan.PresencePresent {
			return observed, nil
		}
	} else if !a.Check(ctx, rn, tool, mc) {
		return plan.Observation{Presence: plan.PresenceAbsent}, nil
	}
	if len(entrypoints(mc)) == 0 && scopeConfigured(mc) {
		name, _ := mc.Config["binary"].(string)
		if name == "" {
			name = tool.Name
		}
		if placement.LinkDir != "" && !launcherValid(placement.InstallRoot, placement.LinkDir, name, name) {
			return plan.Observation{Presence: plan.PresenceBroken, Detail: "artifact launcher is missing or invalid: " + name}, nil
		}
	}
	// Presence is not sufficient evidence of an installed raw artifact when
	// the recipe pins its exact bytes. Verify the file that was installed,
	// not the download cache or the checksum of an unrelated archive.
	required, verified, err := a.verifyInstalledRawChecksum(tool, mc)
	if err != nil {
		return plan.Observation{
			Presence: plan.PresenceBroken,
			Detail:   "installed raw payload failed checksum verification: " + err.Error(),
		}, nil
	}
	if required && !verified {
		return plan.Observation{
			Presence: plan.PresenceUnknown,
			Detail:   "cannot verify pinned artifact from the observed installed payload",
		}, nil
	}
	observation := plan.Observation{Presence: plan.PresencePresent}
	if tool.Name != "" {
		observation.Identity = plan.ObservedIdentity{Package: tool.Name}
		observation.KnownFields = []plan.IdentityField{plan.FieldPackage}
	}
	if resource, ok := a.observedRawFileSlot(tool, mc); ok {
		observation.Resources = []plan.ObservedResource{resource}
	}
	return observation, nil
}

// Install downloads a file from URL, optionally verifies its checksum,
// and extracts it based on file type.
func (a *HTTPAdapter) Install(ctx context.Context, rn run.Runner, tool *config.Tool, mc *config.MethodCandidate) error {
	if mc != nil && stringConfig(mc, "version_source") == "go-json" {
		name := "go"
		if tool != nil {
			name = tool.Name
		}
		intent := plan.New(name, mc.Kind, !mc.Inferred)
		resolved, err := resolveDownloadPlan(ctx, rn, mc, &intent)
		if err != nil {
			return err
		}
		return a.InstallResolved(ctx, rn, tool, mc, resolved)
	}
	resolvedURL, err := ResolveArtifact(ctx, mc, rn)
	if err != nil {
		return fmt.Errorf("http: resolve artifact: %w", err)
	}
	if err := a.rejectUntrackedDebLifecycle(mc, nil, resolvedURL); err != nil {
		return err
	}
	return a.installResolvedURL(ctx, rn, tool, mc, resolvedURL)
}

// InstallResolved executes an already-resolved download plan. It never calls
// ResolveArtifact, ResolveArtifactDetails, ResolveLatest, or any release API:
// the concrete URL must already be present in resolved.Artifacts[0].URL.
func (a *HTTPAdapter) InstallResolved(ctx context.Context, rn run.Runner, tool *config.Tool, mc *config.MethodCandidate, resolved *plan.ResolvedInstallPlan) error {
	if resolved == nil || len(resolved.Artifacts) == 0 || resolved.Artifacts[0].URL == "" {
		return fmt.Errorf("http: resolved plan has no concrete artifact URL")
	}
	if err := a.rejectUntrackedDebLifecycle(mc, resolved, resolved.Artifacts[0].URL); err != nil {
		return err
	}
	effective := methodWithResolvedArtifact(mc, resolved.Artifacts[0])
	err := a.installResolvedURL(ctx, rn, tool, effective, resolved.Artifacts[0].URL)
	if mc != nil && err == nil {
		mc.OwnsArchivePayload = effective.OwnsArchivePayload
		mc.ResolvedChecksum = effective.ResolvedChecksum
	}
	return err
}

// methodWithResolvedArtifact keeps execution/layout knobs from the candidate
// while making the resolved artifact authoritative for transport and
// verification. This prevents InstallResolved from silently re-reading stale
// checksum/signature inputs after the plan has been resolved.
func methodWithResolvedArtifact(mc *config.MethodCandidate, artifact plan.Artifact) *config.MethodCandidate {
	effective := &config.MethodCandidate{Config: make(map[string]any)}
	if mc != nil {
		clone := *mc
		effective = &clone
		effective.Config = make(map[string]any, len(mc.Config)+1)
		for key, value := range mc.Config {
			effective.Config[key] = value
		}
	}
	effective.Config["url"] = artifact.URL
	for key, value := range map[string]string{
		"checksum":             artifact.Checksum,
		"checksum_url":         artifact.ChecksumURL,
		"checksum_file_format": artifact.ChecksumFileFormat,
		"signature_url":        artifact.SignatureURL,
		"signing_key":          artifact.SigningKey,
	} {
		if value == "" {
			delete(effective.Config, key)
			continue
		}
		effective.Config[key] = value
	}
	effective.ResolvedChecksum = ""
	effective.OwnsArchivePayload = false
	return effective
}

func ownsArchivePayload(mc *config.MethodCandidate) bool {
	return mc != nil && mc.OwnsArchivePayload
}

func portableExecutableArtifactAllowed(mc *config.MethodCandidate, resolvedURL string) bool {
	if mc == nil {
		return false
	}
	enabled, _ := mc.Config["portable_executable"].(bool)
	binary, _ := mc.Config["binary"].(string)
	methodTargetsWindows := mc.When != nil && len(mc.When.OS) == 1 && strings.EqualFold(mc.When.OS[0], "windows")
	distributionTargetsWindows := mc.Kind == "github" && mc.SelectedDistributionWhen != nil && len(mc.SelectedDistributionWhen.OS) == 1 && strings.EqualFold(mc.SelectedDistributionWhen.OS[0], "windows")
	return enabled && (methodTargetsWindows || distributionTargetsWindows) && strings.HasSuffix(strings.ToLower(binary), ".exe") && artifact.Extension(resolvedURL, []string{".exe"}) == ".exe"
}

func (a *HTTPAdapter) installResolvedURL(ctx context.Context, rn run.Runner, tool *config.Tool, mc *config.MethodCandidate, resolvedURL string) error {
	if mc == nil {
		return fmt.Errorf("http: method configuration is required")
	}
	if mc.Config == nil {
		mc.Config = make(map[string]any)
	}
	mc.OwnsArchivePayload = false
	mc.ResolvedChecksum = ""
	binary, _ := mc.Config["binary"].(string)
	if err := validateBinaryName(binary); err != nil {
		return fmt.Errorf("http: binary: %w", err)
	}
	if binary == "" && tool != nil {
		if err := validateBinaryName(tool.Name); err != nil {
			return fmt.Errorf("http: binary: %w", err)
		}
	}
	for _, purpose := range []exec.HTTPBearerPurpose{exec.HTTPBearerArtifact, exec.HTTPBearerChecksum, exec.HTTPBearerSignature} {
		if exec.HTTPBearerRequired(mc, purpose) {
			if _, ok := exec.HTTPBearer(ctx, purpose); !ok {
				return fmt.Errorf("http: authenticated %s request has no runtime credential", purpose)
			}
		}
	}
	bearerCredential, hasBearerCredential := exec.HTTPBearer(ctx, exec.HTTPBearerArtifact)
	// Re-enforce the shared artifact URL contract at the runtime boundary.
	// Normal CLI flows validate before execution, but adapters are also public
	// package APIs and must not leak embedded credentials when called directly.
	if err := artifact.ValidateURL(resolvedURL, []string{"http", "https"}); err != nil {
		return fmt.Errorf("http: artifact URL: %w", err)
	}

	// Determine file extension and re-enforce the same artifact-format contract
	// semantic validation uses. Dedicated installer adapters opt into transport
	// of otherwise-forbidden installer payloads through a typed adapter option.
	ext := fileExtension(resolvedURL)
	allowInstaller := a.allowInstallerArtifacts
	if contract, ok := methodkind.Lookup("http"); ok && contract.Artifact != nil {
		allowedForbiddenExtensions := []string(nil)
		if portableExecutableArtifactAllowed(mc, resolvedURL) {
			allowedForbiddenExtensions = []string{".exe"}
		}
		if err := contract.Artifact.ValidateArtifactAllowing(resolvedURL, allowedForbiddenExtensions); err != nil {
			var forbidden *artifact.ForbiddenExtensionError
			switch {
			case !errors.As(err, &forbidden):
				return fmt.Errorf("http: artifact: %w", err)
			case allowInstaller:
				// Dedicated installer adapter owns the execution semantics.
			case forbidden.Extension == ".msi":
				return fmt.Errorf("http: %s is a platform installer; use the msi method", forbidden.Extension)
			default:
				return fmt.Errorf("http: %s is a platform installer; no dedicated installer method is available for this format", forbidden.Extension)
			}
		}
	}
	tmpDir, err := os.MkdirTemp("", "depengine-http-*")
	if err != nil {
		return fmt.Errorf("http: temp dir: %w", err)
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	// Determine the actual filename from the download URL.
	fileName := resolvedFileName(resolvedURL, ext)
	tmpFile := tmpDir + "/" + fileName

	// --- Download cache ---
	// Authenticated artifacts bypass the URL-only cache. The same URL may
	// resolve to different content for different credentials, and the secret
	// value must never become part of a cache key.
	bundlePayloads, offline := ctx.Value(bundlePayloadsKey{}).(map[string]string)
	artifactChecksum, _ := mc.Config["checksum"].(string)
	payloadPath := ""
	if offline {
		payloadPath = bundlePayloads[BundleArtifactKey(tool.Name, mc.Kind, resolvedURL, artifactChecksum)]
		if payloadPath == "" {
			return fmt.Errorf("http: offline bundle has no payload for %s/%s", tool.Name, mc.Kind)
		}
	}
	cacheEnabled := !offline && mc.SecretRef == nil && !hasBearerCredential && (rn == nil || !ghrelease.IsGitHubURL(resolvedURL))
	cachedPath := ""
	if cacheEnabled {
		cachedPath = downloadcache.Lookup(resolvedURL)
	}
	fromCache := false
	if offline {
		if err := copyLocalFile(payloadPath, tmpFile); err != nil {
			return fmt.Errorf("http: read offline bundle payload for %s: %w", tool.Name, err)
		}
	} else if cachedPath != "" {
		if err := copyLocalFile(cachedPath, tmpFile); err == nil {
			fromCache = true
		}
	}
	if !offline && !fromCache {
		if err := downloadResolvedArtifact(ctx, rn, resolvedURL, tmpFile, bearerCredential, hasBearerCredential); err != nil {
			return fmt.Errorf("http: download %s: %w", tool.Name, err)
		}
	}
	if err := a.verifyDownloadedArtifact(ctx, rn, tool, mc, resolvedURL, tmpFile, fromCache, bearerCredential, hasBearerCredential); err != nil {
		return err
	}
	if err := a.materializeDownloadedArtifact(ctx, rn, tool, mc, tmpFile, ext, binary); err != nil {
		return err
	}

	// Store in cache after extraction (Store may move tmpFile via os.Rename).
	// Re-storing a cache hit is intentional: checksum recovery may have removed
	// the stale entry and downloaded a fresh copy while fromCache remains true.
	if cacheEnabled {
		if _, err := downloadcache.Store(resolvedURL, tmpFile); err != nil {
			// Cache write failure is non-fatal; the install continues.
			log.Default.Warn("cache write failed", "error", err, "url", resolvedURL)
		}
	}
	if isArchive(ext) {
		mc.OwnsArchivePayload = true
	}

	return nil
}

func downloadResolvedArtifact(ctx context.Context, rn run.Runner, resolvedURL, destination, bearerCredential string, hasBearerCredential bool) error {
	dl := NewGoDownloader(rn)
	return retryWithBackoff(ctx, 3, time.Second, 10*time.Second, func(retryCtx context.Context) error {
		if hasBearerCredential {
			return dl.DownloadWithBearer(retryCtx, resolvedURL, destination, bearerCredential)
		}
		return dl.Download(retryCtx, resolvedURL, destination)
	})
}

func (a *HTTPAdapter) verifyDownloadedArtifact(ctx context.Context, rn run.Runner, tool *config.Tool, mc *config.MethodCandidate, resolvedURL, filePath string, fromCache bool, bearerCredential string, hasBearerCredential bool) error {
	checksum, _ := mc.Config["checksum"].(string)
	if checksum == "" {
		return nil
	}
	if err := a.verifyChecksum(ctx, rn, filePath, resolvedURL, checksum, mc); err != nil {
		if errors.Is(err, integrity.ErrSignatureVerification) {
			return &exec.IntegrityError{Method: mc.Kind, Reason: "gpg signature verification failed", Err: err}
		}
		if !fromCache {
			return fmt.Errorf("http: checksum: %w", err)
		}
	} else {
		return nil
	}

	log.Default.Warn("cached copy failed checksum, re-downloading", "tool", tool.Name)
	if rmErr := downloadcache.Remove(resolvedURL); rmErr != nil {
		log.Default.Warn("failed to evict bad cache entry", "tool", tool.Name, "error", rmErr)
	}
	if err := downloadResolvedArtifact(ctx, rn, resolvedURL, filePath, bearerCredential, hasBearerCredential); err != nil {
		return fmt.Errorf("http: download %s (re-download): %w", tool.Name, err)
	}
	if err := a.verifyChecksum(ctx, rn, filePath, resolvedURL, checksum, mc); err != nil {
		if errors.Is(err, integrity.ErrSignatureVerification) {
			return &exec.IntegrityError{Method: mc.Kind, Reason: "gpg signature verification failed", Err: err}
		}
		return fmt.Errorf("http: checksum: %w", err)
	}
	return nil
}

func (a *HTTPAdapter) materializeDownloadedArtifact(ctx context.Context, rn run.Runner, tool *config.Tool, mc *config.MethodCandidate, filePath, ext, binary string) error {
	// Elevation is path-derived; explicit sudo_required remains authoritative.
	sudoRequired := a.RequiresElevation(tool, mc)
	if isArchive(ext) {
		if err := installArchive(ctx, filePath, ext, tool, mc, rn); err != nil {
			return fmt.Errorf("http: extract: %w", err)
		}
		return nil
	}

	placement, err := ArtifactPlacement(tool, mc, "/usr/local/bin", "")
	if err != nil {
		return err
	}
	if ext == ".deb" && a.allowDebArtifacts {
		return copyBinary(ctx, filePath, placement.InstallRoot, binary, rn, sudoRequired, tool.Name)
	}
	if err := extract(ctx, filePath, placement.InstallRoot, ext, binary, rn, sudoRequired, tool.Name); err != nil {
		return fmt.Errorf("http: extract: %w", err)
	}
	if !scopeConfigured(mc) || placement.LinkDir == "" {
		return nil
	}
	name := binary
	if name == "" && tool != nil {
		name = tool.Name
	}
	if name == "" {
		return nil
	}
	linkElevated := defaultSudoRequired(placement.LinkDir) && os.Geteuid() != 0
	if _, err := createLaunchers(ctx, rn, placement.InstallRoot, placement.LinkDir, map[string]string{name: name}, linkElevated); err != nil {
		return fmt.Errorf("http: link: %w", err)
	}
	return nil
}

// resolvedFileName derives the downloaded file's name from an already-
// {latest}-resolved URL, falling back to "download"+ext when the URL has no
// usable path segment (e.g. a bare host, or a query-only URL). URL paths
// always use "/" separators, so the "path" package (not "path/filepath")
// is required for correct behavior on Windows.
func resolvedFileName(resolvedURL, ext string) string {
	fileName := "download" + ext
	if parsedURL, err := url.Parse(resolvedURL); err == nil && parsedURL.Path != "" {
		if base := path.Base(parsedURL.Path); base != "" && base != "." && base != "/" {
			if path.Ext(base) == "" {
				base += ext
			}
			fileName = base
		}
	}
	return fileName
}

// checksumConfig holds parsed checksum-related configuration.
type checksumConfig struct {
	algorithm string // "sha256", "md5", "sha1", "sha512"
	url       string // explicit checksum URL from checksum_url config
	format    string // "sha256sum", "bsd", "raw", or "json" from checksum_file_format config
}

// extractChecksumConfig extracts checksum-related config from a checksum string
// and method config.
func extractChecksumConfig(checksum string, config map[string]any) *checksumConfig {
	_, algorithm, err := parseChecksumPrefix(checksum)
	if err != nil {
		return nil
	}

	cc := &checksumConfig{algorithm: algorithm}
	if v, ok := config["checksum_url"].(string); ok {
		cc.url = v
	}
	if v, ok := config["checksum_file_format"].(string); ok {
		cc.format = v
	}
	return cc
}

// detectAlgorithmFromURL detects the checksum algorithm from a checksum URL
// filename. Returns empty string if no algorithm can be determined.
func detectAlgorithmFromURL(checksumURL string) string {
	base := strings.ToUpper(path.Base(checksumURL))
	switch {
	case strings.Contains(base, "SHA256"):
		return "sha256"
	case strings.Contains(base, "SHA512"):
		return "sha512"
	case strings.Contains(base, "SHA1"):
		return "sha1"
	case strings.Contains(base, "MD5"):
		return "md5"
	}
	return ""
}

// verifyChecksum resolves checksum verification. When the checksum string
// ends with ":auto", it tries to resolve the hash from a companion checksum
// file using config-driven URL and format options.
func (a *HTTPAdapter) verifyChecksum(ctx context.Context, rn run.Runner, filePath, downloadURL, checksum string, mc *config.MethodCandidate) error {
	config := mc.Config
	// Handle :auto suffix — resolve checksum from a companion file.
	if strings.HasSuffix(checksum, ":auto") {
		cc := extractChecksumConfig(checksum, config)
		if cc == nil {
			return fmt.Errorf("http: checksum: invalid checksum format: %q", checksum)
		}
		return a.resolveAutoChecksum(ctx, rn, filePath, downloadURL, cc, mc)
	}

	// Plain checksum — verify directly.
	return VerifyChecksum(filePath, checksum)
}

// resolveAutoChecksum handles :auto checksum resolution by trying to fetch
// a companion checksum file and extracting the expected hash.
func (a *HTTPAdapter) resolveAutoChecksum(ctx context.Context, rn run.Runner, filePath, downloadURL string, cc *checksumConfig, mc *config.MethodCandidate) error {
	log.Default.Warn("checksum fetched from server (TOFU)", "algorithm", cc.algorithm, "hint", "use checksum_url for a separate source, set a literal checksum in schema.toml, or pin the hash in depengine.lock")

	hash, err := resolvePublishedChecksum(ctx, rn, downloadURL, cc, mc.Config)
	if err != nil {
		return err
	}
	if mc.ResolvedChecksum == "" {
		mc.ResolvedChecksum = cc.algorithm + ":" + hash
	}
	return VerifyChecksum(filePath, cc.algorithm+":"+hash)
}

// resolvePublishedChecksum fetches the digest published for downloadURL from a
// configured or inferred checksum sidecar. It downloads metadata only: the
// artifact payload is never fetched here, so resolution stays separate from
// installation.
func resolvePublishedChecksum(ctx context.Context, rn run.Runner, downloadURL string, cc *checksumConfig, config map[string]any) (string, error) {
	parsedURL, err := url.Parse(downloadURL)
	if err != nil {
		return "", fmt.Errorf("%s:auto: invalid download URL %q: %w", cc.algorithm, downloadURL, err)
	}
	wantName := path.Base(parsedURL.Path)
	if wantName == "" || wantName == "." || wantName == "/" {
		return "", fmt.Errorf("%s:auto: cannot determine filename from URL %q", cc.algorithm, downloadURL)
	}

	var checksumURLs []string
	if cc.url != "" {
		checksumURLs = []string{cc.url}
	} else {
		// Try companion URL patterns.
		dir := ""
		if idx := strings.LastIndex(parsedURL.Path, "/"); idx >= 0 {
			dir = parsedURL.Path[:idx]
		}
		baseURL := parsedURL.Scheme + "://" + parsedURL.Host
		algoUpper := strings.ToUpper(cc.algorithm)
		checksumURLs = []string{
			downloadURL + "." + cc.algorithm,
			baseURL + dir + "/" + algoUpper + "SUMS",
			baseURL + dir + "/checksums.txt",
		}
	}

	var lastErr error
	for _, checksumURL := range checksumURLs {
		resolvedHash, err := fetchChecksumFromURL(ctx, rn, checksumURL, wantName, cc, config)
		if err != nil {
			lastErr = err
			continue
		}
		return resolvedHash, nil
	}
	return "", fmt.Errorf("%s:auto: could not resolve checksum: %w", cc.algorithm, lastErr)
}

// fetchChecksumFromURL downloads a checksum file from the given URL and
// extracts the hash for the wanted filename.
func fetchChecksumFromURL(ctx context.Context, rn run.Runner, checksumURL, wantName string, cc *checksumConfig, config map[string]any) (string, error) {
	tmpDir, err := os.MkdirTemp("", "depengine-checksum-*")
	if err != nil {
		return "", fmt.Errorf("temp dir: %w", err)
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	checksumFile := tmpDir + "/checksum"
	var checksumBearer string
	// A checksum credential is scoped to the explicitly configured URL. Never
	// send it to companion URLs inferred from the artifact URL.
	if cc.url != "" && checksumURL == cc.url {
		checksumBearer, _ = exec.HTTPBearer(ctx, exec.HTTPBearerChecksum)
	}
	if err := downloadSidecar(ctx, rn, checksumURL, checksumFile, checksumBearer); err != nil {
		return "", fmt.Errorf("downloading %s: %w", checksumURL, err)
	}

	// --- GPG signature verification of checksum file ---
	if sigURL, ok := config["signature_url"].(string); ok && sigURL != "" {
		signingKey, _ := config["signing_key"].(string)
		sigFile := tmpDir + "/checksum.sig"
		signatureBearer, _ := exec.HTTPBearer(ctx, exec.HTTPBearerSignature)
		if err := downloadSidecar(ctx, rn, sigURL, sigFile, signatureBearer); err != nil {
			return "", fmt.Errorf("downloading signature %s: %w", sigURL, err)
		}
		if err := GPGVerify(ctx, rn, checksumFile, sigFile, signingKey); err != nil {
			return "", fmt.Errorf("gpg: %w", err)
		}
	}

	// If format is "raw", the entire file content is the hash.
	if cc.format == "raw" {
		data, err := os.ReadFile(checksumFile) // #nosec G304 -- checksumFile is created inside this function's private temporary directory.
		if err != nil {
			return "", fmt.Errorf("reading %s: %w", checksumURL, err)
		}
		return strings.TrimSpace(string(data)), nil
	}

	f, err := os.Open(checksumFile) // #nosec G304 -- checksumFile is created inside this function's private temporary directory.
	if err != nil {
		return "", fmt.Errorf("open: %w", err)
	}
	defer func() { _ = f.Close() }()

	var checksums map[string]string
	switch cc.format {
	case "json":
		return ParseChecksumJSON(f, wantName, cc.algorithm)
	case "bsd":
		checksums, err = ParseChecksumFileBSDExtended(f)
	case "sha256sum":
		checksums, err = ParseChecksumFile(f)
	default:
		checksums, err = ParseChecksumFileAuto(f)
	}
	if err != nil {
		return "", fmt.Errorf("parsing %s: %w", checksumURL, err)
	}

	hash, ok := checksums[wantName]
	if !ok {
		return "", fmt.Errorf("no checksum for %q in %s", wantName, checksumURL)
	}
	return hash, nil
}

// downloadSidecar uses a credential only when the executor explicitly
// attached one for this sidecar purpose. It deliberately does not inspect or
// reuse the primary artifact credential.
func downloadSidecar(ctx context.Context, rn run.Runner, rawURL, dest, bearerCredential string) error {
	dl := NewGoDownloader(rn)
	if bearerCredential == "" {
		return dl.Download(ctx, rawURL, dest)
	}
	return dl.DownloadWithBearer(ctx, rawURL, dest, bearerCredential)
}

// Ensure HTTPAdapter implements exec.AdapterV2.
// CheckAvailable assumes availability: download URLs have no cheap local
// index to probe, so an unreachable artifact surfaces at download time.
func (a *HTTPAdapter) CheckAvailable(context.Context, run.Runner, *config.Tool, *config.MethodCandidate) bool {
	return true
}

var _ exec.AdapterV2 = (*HTTPAdapter)(nil)

// isSharedDir checks if a directory path is a common shared system directory.
// We avoid deleting these directories completely during uninstallation.
// Separators are folded to "/" after Clean so Unix-style manifests and
// Windows-style paths evaluate identically on every platform (ToSlash
// alone is a no-op for literal backslashes on Unix).
func isSharedDir(path string) bool {
	p := strings.ReplaceAll(filepath.Clean(path), "\\", "/")
	if p == "/" || p == "." {
		return true
	}
	shared := []string{
		"/bin", "/sbin", "/usr/bin", "/usr/sbin", "/usr/local/bin", "/usr/local/sbin",
		"/opt", "/usr", "/usr/local", "/lib", "/usr/lib", "/usr/local/lib",
		"C:/Windows", "C:/Program Files", "C:/Program Files (x86)",
	}
	for _, s := range shared {
		if p == s {
			return true
		}
	}
	if strings.HasSuffix(p, "/bin") || strings.HasSuffix(p, "/sbin") {
		return true
	}
	return false
}

// Remove uninstalls an HTTP-installed tool. Raw downloads remove only the
// validated binary target. Archive payload roots are removed recursively only
// when their ownership was recorded after installation; extract_to paths alone
// never establish ownership, and unrecorded legacy archives fail closed.
func (a *HTTPAdapter) Remove(ctx context.Context, rn run.Runner, tool *config.Tool, mc *config.MethodCandidate) error {
	if err := a.rejectUntrackedDebLifecycle(mc, nil, ""); err != nil {
		return err
	}
	binary, _ := mc.Config["binary"].(string)
	target := binary
	if target == "" && tool != nil {
		target = tool.Name
	}
	if err := validateBinaryName(target); err != nil {
		return fmt.Errorf("http: binary: %w", err)
	}
	artifactName, _ := mc.Config["url"].(string)
	if artifactName == "" {
		artifactName, _ = mc.Config["asset"].(string)
	}
	// Persisted install state is authoritative for the payload shape. A
	// regex selector's text carries no format signal, so a regex-installed
	// archive without entrypoints still takes the archive path via
	// OwnsArchivePayload; the filesystem ownership marker below verifies
	// it, and unrecorded legacy payloads keep failing closed.
	if isArchive(fileExtension(artifactName)) || len(entrypoints(mc)) > 0 || ownsArchivePayload(mc) {
		if !ownsArchivePayload(mc) {
			return fmt.Errorf("http: refusing to remove archive payload: installation ownership state is missing; manual cleanup or a fresh install into an empty destination is required")
		}
		payload := archiveTarget(tool, mc)
		owner, err := expectedArchiveOwnership(tool, mc)
		if err != nil {
			return err
		}
		if err := verifyArchiveOwnership(payload, owner); err != nil {
			return fmt.Errorf("http: refusing to remove archive payload without matching filesystem ownership: %w", err)
		}
		payloadElevated := defaultSudoRequired(payload) && os.Geteuid() != 0
		linkDir := linkTargetDir(mc, payload, tool)
		linkElevated := defaultSudoRequired(linkDir) && os.Geteuid() != 0
		for name, relative := range entrypoints(mc) {
			launcher := filepath.Join(linkDir, name)
			if runtime.GOOS == "windows" {
				launcher += ".cmd"
			}
			if _, err := os.Lstat(launcher); err == nil && !launcherValid(payload, linkDir, name, relative) {
				return fmt.Errorf("http: refusing to remove launcher %s because it no longer targets the owned payload", launcher)
			}
			if err := removeHTTPPath(ctx, rn, launcher, false, linkElevated); err != nil {
				return fmt.Errorf("http: remove launcher: %w", err)
			}
		}
		if err := removeHTTPPath(ctx, rn, payload, true, payloadElevated); err != nil {
			return fmt.Errorf("http: remove owned payload %s: %w", payload, err)
		}
		return nil
	}
	extractTo, _ := mc.Config["extract_to"].(string)
	if extractTo == "" && scopeConfigured(mc) {
		extractTo = PlacementOrDefault(tool, mc, "/usr/local/bin", "").InstallRoot
	}
	extractTo = config.ExpandHomeDir(extractTo)
	if extractTo == "" {
		extractTo = "/usr/local/bin" // Install default
	}
	if scopeConfigured(mc) {
		placement := PlacementOrDefault(tool, mc, "/usr/local/bin", "")
		if placement.LinkDir != "" {
			launcher := filepath.Join(placement.LinkDir, target)
			if runtime.GOOS == "windows" {
				launcher += ".cmd"
			}
			if _, err := os.Lstat(launcher); err == nil && !launcherValid(extractTo, placement.LinkDir, target, target) {
				return fmt.Errorf("http: refusing to remove launcher %s because it no longer targets the owned payload", launcher)
			}
			linkElevated := defaultSudoRequired(placement.LinkDir) && os.Geteuid() != 0
			if err := removeHTTPPath(ctx, rn, launcher, false, linkElevated); err != nil {
				return fmt.Errorf("http: remove link: %w", err)
			}
		}
	}
	payloadElevated := defaultSudoRequired(extractTo) && os.Geteuid() != 0
	path := filepath.Join(extractTo, target)
	if err := removeHTTPPath(ctx, rn, path, false, payloadElevated); err != nil {
		return fmt.Errorf("http: remove %s: %w", path, err)
	}
	return nil
}

func removeHTTPPath(ctx context.Context, rn run.Runner, path string, recursive, elevated bool) error {
	var err error
	if recursive {
		err = os.RemoveAll(path)
	} else {
		err = os.Remove(path)
		if os.IsNotExist(err) {
			return nil
		}
	}
	if err == nil {
		return nil
	}
	if !elevated {
		return err
	}
	args := []string{"-f", "--", path}
	if recursive {
		args = []string{"-rf", "--", path}
	}
	return run.CheckResult(run.RunElevated(ctx, rn, "rm", args...), "remove owned path")
}

// CanRemove returns true — the adapter can remove installations done via
// HTTP download when extract_to and/or binary is configured.
func (a *HTTPAdapter) CanRemove() bool { return true }

// copyLocalFile copies a file from src to dst, preserving permissions.
// Used by the download cache to materialize cached files into temp locations.
func copyLocalFile(src, dst string) error {
	return downloadcache.CopyFile(src, dst)
}
