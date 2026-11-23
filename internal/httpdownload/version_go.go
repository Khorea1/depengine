package httpdownload

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path"
	"regexp"
	"strconv"
	"strings"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/run"
)

// Go release metadata is fetched only when a recipe explicitly selects this
// provider. The metadata endpoint is declared by the recipe (checksum_url),
// not guessed from an artifact's origin. Resolution pins both the concrete
// URL and its publisher-supplied digest before install or lock projection.
type goReleaseIndexEntry struct {
	Version string `json:"version"`
	Stable  bool   `json:"stable"`
	Files   []struct {
		Filename string `json:"filename"`
		SHA256   string `json:"sha256"`
	} `json:"files"`
}

var goVersionPattern = regexp.MustCompile(`^go([0-9]+)\.([0-9]+)(?:\.([0-9]+))?$`)

func goVersionNumbers(value string) ([3]int, bool) {
	var out [3]int
	match := goVersionPattern.FindStringSubmatch("go" + strings.TrimPrefix(value, "go"))
	if match == nil {
		return out, false
	}
	for i := 1; i <= 3; i++ {
		if match[i] == "" {
			continue
		}
		n, err := strconv.Atoi(match[i])
		if err != nil {
			return out, false
		}
		out[i-1] = n
	}
	return out, true
}

func compareGoVersions(a, b [3]int) int {
	for i := range a {
		if a[i] > b[i] {
			return 1
		}
		if a[i] < b[i] {
			return -1
		}
	}
	return 0
}

// selectGoRelease matches a stable release against latest, a moving major.minor
// line, or an exact version. It never falls back to a different version.
func selectGoRelease(index []goReleaseIndexEntry, requested string) (goReleaseIndexEntry, error) {
	if requested == "" {
		return goReleaseIndexEntry{}, errors.New("go version selector is empty")
	}
	// Recipe selectors are numeric; the "go" prefix is reserved for
	// publisher labels so it cannot leak into requested lock identities.
	numeric, valid := goVersionNumbers(requested)
	valid = valid && !strings.HasPrefix(requested, "go")
	latest := requested == "latest"
	minor := !latest && valid && strings.Count(requested, ".") == 1
	if !latest && !valid {
		return goReleaseIndexEntry{}, fmt.Errorf("invalid Go version selector %q (want latest, major.minor, or exact major.minor.patch)", requested)
	}
	var found *goReleaseIndexEntry
	var chosen [3]int
	for i := range index {
		entry := index[i]
		if !entry.Stable {
			continue
		}
		version, ok := goVersionNumbers(entry.Version)
		if !ok {
			continue
		}
		if minor && (version[0] != numeric[0] || version[1] != numeric[1]) {
			continue
		}
		if !latest && !minor && compareGoVersions(version, numeric) != 0 {
			continue
		}
		if found == nil || compareGoVersions(version, chosen) > 0 {
			copy := entry
			found = &copy
			chosen = version
		} else if compareGoVersions(version, chosen) == 0 {
			return goReleaseIndexEntry{}, fmt.Errorf("ambiguous Go version %q in metadata", entry.Version)
		}
	}
	if found == nil {
		return goReleaseIndexEntry{}, fmt.Errorf("go version %q unavailable in stable release metadata", requested)
	}
	return *found, nil
}

func resolveGoVersionedArtifact(ctx context.Context, rn run.Runner, mc *config.MethodCandidate) (artifactURL, version, checksum string, err error) {
	template := stringConfig(mc, "url")
	requested := stringConfig(mc, "version")
	indexURL := stringConfig(mc, "checksum_url")
	if !strings.Contains(template, "{version}") || requested == "" || indexURL == "" || stringConfig(mc, "checksum_file_format") != "json" || stringConfig(mc, "checksum") != "sha256:auto" {
		return "", "", "", errors.New("go-json: url requires {version}, a version selector, checksum_url, checksum_file_format=json and checksum=sha256:auto")
	}
	if err := validateGoIndexURL(indexURL); err != nil {
		return "", "", "", err
	}
	tmp, err := os.CreateTemp("", "depengine-go-release-index-*.json")
	if err != nil {
		return "", "", "", err
	}
	tmpPath := tmp.Name()
	_ = tmp.Close()
	defer func() { _ = os.Remove(tmpPath) }()
	if err := downloadSidecar(ctx, rn, indexURL, tmpPath, ""); err != nil {
		return "", "", "", fmt.Errorf("go-json: fetch release index: %w", err)
	}
	//nolint:gosec // G304: tmpPath is created by this process via os.CreateTemp for a bounded sidecar read.
	file, err := os.Open(tmpPath)
	if err != nil {
		return "", "", "", err
	}
	defer func() { _ = file.Close() }()
	const maxBytes = 16 << 20
	var entries []goReleaseIndexEntry
	data, err := io.ReadAll(io.LimitReader(file, maxBytes+1))
	if err != nil {
		return "", "", "", fmt.Errorf("go-json: read release index: %w", err)
	}
	if len(data) > maxBytes {
		return "", "", "", errors.New("go-json: release index exceeds 16 MiB")
	}
	decoder := json.NewDecoder(strings.NewReader(string(data)))
	if err := decoder.Decode(&entries); err != nil {
		return "", "", "", fmt.Errorf("go-json: parse release index: %w", err)
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return "", "", "", errors.New("go-json: release index has trailing or excessive data")
	}
	chosen, err := selectGoRelease(entries, requested)
	if err != nil {
		return "", "", "", err
	}
	version = strings.TrimPrefix(chosen.Version, "go")
	artifactURL = strings.ReplaceAll(template, "{version}", version)
	parsed, err := url.Parse(artifactURL)
	if err != nil {
		return "", "", "", fmt.Errorf("go-json: invalid artifact URL: %w", err)
	}
	name := path.Base(parsed.Path)
	if name == "" || name == "." || name == "/" {
		return "", "", "", errors.New("go-json: artifact URL has no filename")
	}
	matches := 0
	for _, candidate := range chosen.Files {
		if candidate.Filename != name {
			continue
		}
		raw, decErr := hex.DecodeString(candidate.SHA256)
		if decErr != nil || len(raw) != 32 {
			return "", "", "", fmt.Errorf("go-json: invalid sha256 for %q", name)
		}
		checksum = "sha256:" + strings.ToLower(candidate.SHA256)
		matches++
	}
	if matches != 1 {
		return "", "", "", fmt.Errorf("go-json: wanted exactly one artifact %q in %s (found %d)", name, chosen.Version, matches)
	}
	return artifactURL, version, checksum, nil
}

func validateGoIndexURL(raw string) error {
	parsed, err := url.Parse(raw)
	if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.Host == "" || parsed.User != nil || parsed.Fragment != "" {
		return fmt.Errorf("go-json: invalid checksum_url %q", raw)
	}
	return nil
}
