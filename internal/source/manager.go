// Package source manages package repositories declared on method candidates.
package source

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/gitobject"
	"github.com/Khorea1/depengine/internal/run"
	"github.com/Khorea1/depengine/internal/scoopruntime"
)

// Manager checks and adds candidate-scoped package sources.
type Manager struct {
	rn        run.Runner
	mutator   run.Runner
	scoop     scoopruntime.Runtime
	dryRun    bool
	mu        sync.Mutex
	aptDirty  bool
	revisions map[string]SourceRevision
}

func NewManager(rn run.Runner, dryRun bool) *Manager {
	return NewManagerWithScoopRuntime(rn, dryRun, scoopruntime.NewOfficial())
}

// NewManagerWithScoopRuntime composes source management with the selected Scoop runtime.
func NewManagerWithScoopRuntime(rn run.Runner, dryRun bool, scoop scoopruntime.Runtime) *Manager {
	mutator := rn
	if dryRun {
		mutator = run.BlockedRunner{Reason: "dry-run: source mutation is disabled"}
	}
	return &Manager{rn: rn, mutator: mutator, scoop: scoop, dryRun: dryRun, revisions: make(map[string]SourceRevision)}
}

// SourceRevision is the credential-free identity captured from a configured local Git source.
type SourceRevision struct {
	Kind     string
	Name     string
	Revision string
}

// SourceRevisions returns a deterministic snapshot of Git-backed source revisions observed during preparation.
func (m *Manager) SourceRevisions() []SourceRevision {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]SourceRevision, 0, len(m.revisions))
	for _, revision := range m.revisions {
		out = append(out, revision)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Kind != out[j].Kind {
			return out[i].Kind < out[j].Kind
		}
		return out[i].Name < out[j].Name
	})
	return out
}

func (m *Manager) captureSourceRevision(ctx context.Context, source config.Source) error {
	if source.Revision != "" || source.URL == "" || (source.Kind != "brew-tap" && source.Kind != "scoop-bucket") {
		return nil
	}
	revision, err := m.resolveSourceRevision(ctx, source)
	if err != nil {
		return err
	}
	key := strings.ToLower(strings.TrimSpace(source.Kind)) + "\x00" + strings.ToLower(strings.TrimSpace(source.Name))
	m.revisions[key] = SourceRevision{Kind: strings.ToLower(strings.TrimSpace(source.Kind)), Name: strings.TrimSpace(source.Name), Revision: revision}
	return nil
}

func (m *Manager) resolveSourceRevision(ctx context.Context, source config.Source) (string, error) {
	var path string
	switch source.Kind {
	case "brew-tap":
		repo := m.rn.Run(ctx, "brew", "--repo", source.Name)
		if err := run.CheckResultCompleteOutput(repo, "source repository path"); err != nil {
			return "", fmt.Errorf("source: verify brew-tap %s revision: locate repository: %w", source.Name, err)
		}
		path = strings.TrimSpace(string(repo.Stdout))
		if path == "" || strings.ContainsAny(path, "\r\n") {
			return "", fmt.Errorf("source: verify brew-tap %s revision: brew returned a malformed repository path", source.Name)
		}
	case "scoop-bucket":
		var err error
		path, err = m.scoopBucketRepository(ctx, source.Name)
		if err != nil {
			return "", err
		}
	default:
		return "", fmt.Errorf("source: revision is unsupported for %s %s", source.Kind, source.Name)
	}

	resolved := m.rn.Run(ctx, "git", "-C", path, "rev-parse", "--verify", "HEAD^{commit}")
	if err := run.CheckResultCompleteOutput(resolved, "source revision check"); err != nil {
		return "", fmt.Errorf("source: verify %s %s revision: read HEAD: %w", source.Kind, source.Name, err)
	}
	actual := strings.TrimSpace(string(resolved.Stdout))
	if !gitobject.ValidID(actual) {
		return "", fmt.Errorf("source: verify %s %s revision: Git returned a malformed commit ID", source.Kind, source.Name)
	}
	return actual, nil
}

// EnsureResult distinguishes sources that were merely observed as missing from
// sources whose add operation completed. Callers use Added for compensating
// rollback; a failed add is deliberately not reported as confirmed host state.
type EnsureResult struct {
	Missing     []config.Source
	Added       []config.Source
	Unconfirmed *config.Source
}

// Missing probes candidate sources without mutating host state and returns the
// subset that is currently absent, preserving input order.
func (m *Manager) Missing(ctx context.Context, sources []config.Source) ([]config.Source, error) {
	ctx = omitSourceSecretEnvironment(ctx, sources)
	m.mu.Lock()
	defer m.mu.Unlock()
	missing := make([]config.Source, 0, len(sources))
	for _, source := range sources {
		present, err := m.present(ctx, source)
		if err != nil {
			return missing, err
		}
		if !present {
			missing = append(missing, source)
		}
	}
	return missing, nil
}

// Present probes one source without mutating host state. It is exported for
// recovery code that must resolve an in-flight add/remove WAL record from
// read-only evidence.
func (m *Manager) Present(ctx context.Context, source config.Source) (bool, error) {
	ctx = omitSourceSecretEnvironment(ctx, []config.Source{source})
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.present(ctx, source)
}

// Add applies one source mutation. Callers that need crash safety must persist
// their write-ahead boundary before invoking Add. The source is assumed to have
// been observed missing; Add intentionally does not perform a second probe that
// could change the ownership classification after a transaction is persisted.
func (m *Manager) Add(ctx context.Context, source config.Source) error {
	return m.AddAuthenticated(ctx, source, "")
}

// AddAuthenticated uses a bearer token only for the source add subprocess.
// The token never enters the source descriptor or its durable resource key.
func (m *Manager) AddAuthenticated(ctx context.Context, source config.Source, token string) error {
	ctx = omitSourceSecretEnvironment(ctx, []config.Source{source})
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.addAuthenticated(ctx, source, token); err != nil {
		return err
	}
	if err := m.captureSourceRevision(ctx, source); err != nil {
		rollbackSource := source
		rollbackSource.Revision = ""
		if rollbackErr := m.remove(ctx, rollbackSource); rollbackErr != nil {
			return errors.Join(err, fmt.Errorf("remove source after revision capture failed: %w", rollbackErr))
		}
		return err
	}
	if source.Kind == "apt-ppa" {
		m.aptDirty = true
	}
	return m.refreshAPT(ctx)
}

// Ensure makes sources available idempotently. It returns missing sources in
// dry-run mode without mutating the machine. Callers that need ownership or
// rollback information should use EnsureTracked.
func (m *Manager) Ensure(ctx context.Context, sources []config.Source) ([]config.Source, error) {
	result, err := m.EnsureTracked(ctx, sources)
	return result.Missing, err
}

// EnsureTracked makes sources available idempotently and reports every source
// whose add operation completed during this call. Added is safe to use as the
// rollback set because pre-existing sources are never included.
func (m *Manager) EnsureTracked(ctx context.Context, sources []config.Source) (EnsureResult, error) {
	ctx = omitSourceSecretEnvironment(ctx, sources)
	m.mu.Lock()
	defer m.mu.Unlock()
	result := EnsureResult{
		Missing: make([]config.Source, 0, len(sources)),
		Added:   make([]config.Source, 0, len(sources)),
	}
	for _, source := range sources {
		present, err := m.present(ctx, source)
		if err != nil {
			return result, err
		}
		if present {
			continue
		}
		result.Missing = append(result.Missing, source)
		if m.dryRun {
			continue
		}
		if err := m.add(ctx, source); err != nil {
			unconfirmed := source
			result.Unconfirmed = &unconfirmed
			return result, err
		}
		result.Added = append(result.Added, source)
		if source.Kind == "apt-ppa" {
			m.aptDirty = true
		}
	}
	if err := m.refreshAPT(ctx); err != nil {
		return result, err
	}
	return result, nil
}

// Remove removes only the explicitly supplied sources, in reverse order. It is
// idempotent: sources already absent are skipped. Callers must pass only
// sources they own; this method intentionally does not infer ownership.
func (m *Manager) Remove(ctx context.Context, sources []config.Source) error {
	ctx = omitSourceSecretEnvironment(ctx, sources)
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := len(sources) - 1; i >= 0; i-- {
		source := sources[i]
		probeSource := source
		probeSource.Revision = ""
		present, err := m.present(ctx, probeSource)
		if err != nil {
			return err
		}
		if !present {
			continue
		}
		if err := m.remove(ctx, source); err != nil {
			return err
		}
		if source.Kind == "apt-ppa" {
			m.aptDirty = true
		}
	}
	return m.refreshAPT(ctx)
}

func omitSourceSecretEnvironment(ctx context.Context, sources []config.Source) context.Context {
	var names []string
	for _, source := range sources {
		if source.SecretRef != nil && source.SecretRef.Provider == "env" && source.SecretRef.Name != "" {
			names = append(names, source.SecretRef.Name)
		}
	}
	return run.WithOmittedEnv(ctx, names...)
}

func (m *Manager) refreshAPT(ctx context.Context) error {
	if m.dryRun || !m.aptDirty {
		return nil
	}
	res := run.RunElevated(ctx, m.mutator, "apt-get", "update")
	if err := run.CheckResult(res, "apt source update"); err != nil {
		return err
	}
	m.aptDirty = false
	return nil
}

func (m *Manager) present(ctx context.Context, source config.Source) (bool, error) {
	if err := validateSourceURLSupport(source); err != nil {
		return false, err
	}
	if source.Kind == "brew-tap" && source.URL != "" {
		return m.brewTapPresent(ctx, source)
	}
	if source.Kind == "scoop-bucket" && source.URL != "" {
		return m.scoopBucketPresent(ctx, source)
	}
	var cmd []string
	switch source.Kind {
	case "apt-ppa":
		cmd = []string{"add-apt-repository", "--list"}
	case "dnf-copr":
		cmd = []string{"dnf", "copr", "list"}
	case "scoop-bucket":
		buckets, err := m.scoop.BucketList(ctx, m.rn)
		if err != nil {
			return false, err
		}
		for _, bucket := range buckets {
			if strings.EqualFold(bucket.Name, strings.TrimSpace(source.Name)) {
				return true, nil
			}
		}
		return false, nil
	case "brew-tap":
		cmd = []string{"brew", "tap"}
	default:
		return false, fmt.Errorf("source: unsupported kind %q", source.Kind)
	}
	res := m.rn.Run(ctx, cmd[0], cmd[1:]...)
	if err := run.CheckResultCompleteOutput(res, "source check"); err != nil {
		return false, err
	}
	want := source.Name
	if source.Kind == "apt-ppa" {
		want = normalizePPA(want)
	}
	switch source.Kind {
	case "brew-tap":
		return outputHasSourceName(string(res.Stdout), want), nil
	case "dnf-copr":
		return outputHasEnabledCopr(string(res.Stdout), want), nil
	}
	return strings.Contains(strings.ToLower(string(res.Stdout)), strings.ToLower(want)), nil
}

// outputHasEnabledCopr reports whether one listed copr repository matches the
// declared name and is enabled. dnf4's plugin accepted `copr list --enabled`,
// but dnf5 rejects that flag; both plugins print every installed copr
// repository, suffix disabled ones with "(disabled)" and old-format dnf4
// entries with "*".
func outputHasEnabledCopr(output, name string) bool {
	want := strings.ToLower(strings.TrimSpace(name))
	for _, raw := range strings.Split(output, "\n") {
		line := strings.ToLower(strings.TrimSpace(raw))
		line = strings.TrimSpace(strings.TrimSuffix(line, "*"))
		if line == "" || strings.HasSuffix(line, "(disabled)") {
			continue
		}
		if line == want || strings.HasSuffix(line, "/"+want) {
			return true
		}
	}
	return false
}

func (m *Manager) brewTapPresent(ctx context.Context, source config.Source) (bool, error) {
	res := m.rn.Run(ctx, "brew", "tap")
	if err := run.CheckResultCompleteOutput(res, "source check"); err != nil {
		return false, err
	}
	if !outputHasSourceName(string(res.Stdout), source.Name) {
		return false, nil
	}

	info := m.rn.Run(ctx, "brew", "tap-info", "--json=v1", source.Name)
	if err := run.CheckResultCompleteOutput(info, "source origin check"); err != nil {
		return false, err
	}
	var taps []struct {
		Name   string `json:"name"`
		Remote string `json:"remote"`
	}
	if err := json.Unmarshal(info.Stdout, &taps); err != nil {
		return false, fmt.Errorf("source: verify brew-tap %s origin: decode tap metadata: %w", source.Name, err)
	}
	for _, tap := range taps {
		if !strings.EqualFold(tap.Name, source.Name) {
			continue
		}
		if tap.Remote == "" {
			return false, fmt.Errorf("source: verify brew-tap %s origin: tap metadata has no remote", source.Name)
		}
		if !sameSourceURL(tap.Remote, source.URL) {
			return false, fmt.Errorf("source: brew-tap %s exists with a different origin than configured", source.Name)
		}
		if source.Revision != "" {
			if err := m.verifySourceRevision(ctx, source); err != nil {
				return false, err
			}
		} else if err := m.captureSourceRevision(ctx, source); err != nil {
			return false, err
		}
		return true, nil
	}
	return false, fmt.Errorf("source: verify brew-tap %s origin: tap metadata omitted the configured tap", source.Name)
}

func (m *Manager) verifySourceRevision(ctx context.Context, source config.Source) error {
	actual, err := m.resolveSourceRevision(ctx, source)
	if err != nil {
		return err
	}
	if actual != source.Revision {
		return fmt.Errorf("source: %s %s revision mismatch: configured %s, observed %s", source.Kind, source.Name, source.Revision, actual)
	}
	return nil
}

func (m *Manager) scoopBucketRepository(ctx context.Context, name string) (string, error) {
	if !m.scoop.Capabilities().BucketRevisionLocation {
		return "", fmt.Errorf("source: selected Scoop runtime cannot verify bucket revisions or locations")
	}
	path, err := m.scoop.BucketRepository(ctx, m.rn, name)
	if err != nil {
		return "", fmt.Errorf("source: verify scoop-bucket %s revision: %w", name, err)
	}
	return path, nil
}

func (m *Manager) scoopBucketPresent(ctx context.Context, source config.Source) (bool, error) {
	buckets, err := m.scoop.BucketList(ctx, m.rn)
	if err != nil {
		return false, err
	}
	want := strings.TrimSpace(source.Name)
	for _, bucket := range buckets {
		if !strings.EqualFold(bucket.Name, want) || bucket.Location == "" {
			continue
		}
		if sameSourceURL(bucket.Location, source.URL) {
			if source.Revision != "" {
				if err := m.verifySourceRevision(ctx, source); err != nil {
					return false, err
				}
			} else if err := m.captureSourceRevision(ctx, source); err != nil {
				return false, err
			}
			return true, nil
		}
		return false, fmt.Errorf("source: scoop-bucket %s exists with a different origin than configured", source.Name)
	}
	return false, nil
}

func outputHasSourceName(output, name string) bool {
	_, ok := outputSourceLine(output, name)
	return ok
}

func outputSourceLine(output, name string) (string, bool) {
	want := strings.ToLower(strings.TrimSpace(name))
	for _, line := range strings.Split(output, "\n") {
		trimmed := strings.TrimSpace(line)
		lower := strings.ToLower(trimmed)
		if !strings.HasPrefix(lower, want) {
			continue
		}
		if len(lower) == len(want) || (len(lower) > len(want) && (lower[len(want)] == ' ' || lower[len(want)] == '\t')) {
			return trimmed, true
		}
	}
	return "", false
}

func sameSourceURL(actual, expected string) bool {
	return canonicalSourceURL(actual) == canonicalSourceURL(expected)
}

// canonicalSourceURL compares package-source remotes; it is not a general GitHub repo-reference parser.
func canonicalSourceURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if !strings.Contains(raw, "://") {
		return strings.TrimSuffix(raw, "/")
	}
	u, err := url.Parse(raw)
	if err != nil {
		return strings.TrimSuffix(raw, "/")
	}
	u.Scheme = strings.ToLower(u.Scheme)
	u.Host = strings.ToLower(u.Host)
	u.Path = strings.TrimSuffix(u.Path, "/")
	switch u.Hostname() {
	case "github.com", "gitlab.com", "codeberg.org":
		u.Path = strings.TrimSuffix(u.Path, ".git")
	}
	return u.String()
}

func (m *Manager) add(ctx context.Context, source config.Source) error {
	return m.addAuthenticated(ctx, source, "")
}

func (m *Manager) addAuthenticated(ctx context.Context, source config.Source, token string) error {
	if err := validateSourceURLSupport(source); err != nil {
		return err
	}
	if source.SecretRef != nil && token == "" {
		return fmt.Errorf("source: credential is required for %s %s", source.Kind, source.Name)
	}
	if source.SecretRef == nil && token != "" {
		return fmt.Errorf("source: unexpected credential for %s %s", source.Kind, source.Name)
	}
	var cmd []string
	switch source.Kind {
	case "apt-ppa":
		cmd = []string{"add-apt-repository", "--yes", "--no-update", source.Name}
	case "dnf-copr":
		cmd = []string{"dnf", "copr", "enable", "-y", source.Name}
	case "scoop-bucket":
		if err := scoopruntime.CheckBucketAddCapabilities(m.scoop.Capabilities(), source.URL, source.Revision != ""); err != nil {
			return fmt.Errorf("source: %w", err)
		}
		var env map[string]string
		var sensitive []string
		if token != "" {
			var err error
			env, err = gitBearerEnv(source.URL, token)
			if err != nil {
				return err
			}
			sensitive = []string{token}
		}
		if err := m.scoop.BucketAdd(ctx, m.mutator, source.Name, source.URL, env, sensitive); err != nil {
			return err
		}
	case "brew-tap":
		cmd = []string{"brew", "tap", source.Name}
		if source.URL != "" {
			cmd = append(cmd, source.URL)
		}
	}
	if source.Kind != "scoop-bucket" {
		var result run.Result
		if source.Kind == "apt-ppa" || source.Kind == "dnf-copr" {
			result = run.RunElevated(ctx, m.mutator, cmd[0], cmd[1:]...)
		} else if token != "" {
			env, err := gitBearerEnv(source.URL, token)
			if err != nil {
				return err
			}
			result = run.RunWithEnv(ctx, m.mutator, env, []string{token}, cmd[0], cmd[1:]...)
		} else {
			result = m.mutator.Run(ctx, cmd[0], cmd[1:]...)
		}
		if err := run.CheckResult(result, "source add"); err != nil {
			return err
		}
	}
	if source.Revision != "" {
		if err := m.verifySourceRevision(ctx, source); err != nil {
			rollbackSource := source
			rollbackSource.Revision = ""
			if rollbackErr := m.remove(ctx, rollbackSource); rollbackErr != nil {
				return errors.Join(err, fmt.Errorf("remove newly added mismatched source: %w", rollbackErr))
			}
			return err
		}
	}
	return nil
}

func validateSourceURLSupport(source config.Source) error {
	if source.Revision != "" && ((source.Kind != "brew-tap" && source.Kind != "scoop-bucket") || source.URL == "") {
		return fmt.Errorf("source: revision is supported only for brew-tap or scoop-bucket with an explicit URL")
	}
	if source.Revision != "" && !gitobject.ValidID(source.Revision) {
		return fmt.Errorf("source: revision must be a full lowercase 40- or 64-character hexadecimal commit ID")
	}
	if source.URL != "" && (source.Kind == "apt-ppa" || source.Kind == "dnf-copr") {
		return fmt.Errorf("source: URL is unsupported for kind %q", source.Kind)
	}
	if source.URL != "" {
		if strings.TrimSpace(source.URL) != source.URL || strings.ContainsRune(source.URL, '\x00') {
			return fmt.Errorf("source: URL must not contain surrounding whitespace or NUL for kind %q", source.Kind)
		}
		if strings.Contains(source.URL, "://") {
			u, err := url.Parse(source.URL)
			if err != nil || u.Scheme == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
				return fmt.Errorf("source: URL must be credential-free and must not contain query or fragment for kind %q", source.Kind)
			}
		} else if strings.ContainsAny(source.URL, "?#") {
			return fmt.Errorf("source: URL must not contain query or fragment for kind %q", source.Kind)
		}
	}
	if source.SecretRef != nil {
		if source.Kind != "scoop-bucket" && source.Kind != "brew-tap" {
			return fmt.Errorf("source: secret_ref is unsupported for kind %q", source.Kind)
		}
		u, err := url.Parse(source.URL)
		if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
			return fmt.Errorf("source: secret_ref requires a credential-free HTTPS URL for kind %q", source.Kind)
		}
	}
	return nil
}

func gitBearerEnv(rawURL, token string) (map[string]string, error) {
	if strings.ContainsAny(token, " \t\r\n\x00") {
		return nil, fmt.Errorf("source: credential is invalid for Git HTTP bearer authentication")
	}
	count := 0
	if current := os.Getenv("GIT_CONFIG_COUNT"); current != "" {
		var err error
		count, err = strconv.Atoi(current)
		if err != nil || count < 0 || count > 1024 {
			return nil, fmt.Errorf("source: inherited Git configuration count is invalid")
		}
	}
	index := strconv.Itoa(count)
	return map[string]string{
		"GIT_CONFIG_COUNT":          strconv.Itoa(count + 1),
		"GIT_CONFIG_KEY_" + index:   "http." + rawURL + ".extraheader",
		"GIT_CONFIG_VALUE_" + index: "Authorization: Bearer " + token,
		"GIT_TERMINAL_PROMPT":       "0",
	}, nil
}

func (m *Manager) remove(ctx context.Context, source config.Source) error {
	var cmd []string
	switch source.Kind {
	case "apt-ppa":
		cmd = []string{"add-apt-repository", "--yes", "--remove", "--no-update", source.Name}
	case "dnf-copr":
		cmd = []string{"dnf", "copr", "remove", "-y", source.Name}
	case "scoop-bucket":
		if err := scoopruntime.CheckBucketRemoveCapabilities(m.scoop.Capabilities()); err != nil {
			return fmt.Errorf("source: %w", err)
		}
		return m.scoop.BucketRemove(ctx, m.mutator, source.Name)
	case "brew-tap":
		cmd = []string{"brew", "untap", source.Name}
	default:
		return fmt.Errorf("source: unsupported kind %q", source.Kind)
	}
	var result run.Result
	if source.Kind == "apt-ppa" || source.Kind == "dnf-copr" {
		result = run.RunElevated(ctx, m.mutator, cmd[0], cmd[1:]...)
	} else {
		result = m.mutator.Run(ctx, cmd[0], cmd[1:]...)
	}
	return run.CheckResult(result, "source remove")
}

func normalizePPA(name string) string {
	if !strings.HasPrefix(name, "ppa:") {
		return name
	}
	return "https://ppa.launchpadcontent.net/" + strings.TrimPrefix(name, "ppa:") + "/ubuntu"
}
