package httpdownload

import (
	"context"
	"fmt"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/ghrelease"
	"github.com/Khorea1/depengine/internal/run"
)

// ArtifactRef identifies exactly one downloadable artifact.
type ArtifactRef struct {
	URL, Repo, Asset, AssetRegex, Release, Branch, Arch, OS string
}

func artifactRef(mc *config.MethodCandidate) ArtifactRef {
	ref := ArtifactRef{
		URL: stringConfig(mc, "url"), Repo: stringConfig(mc, "repo"), Asset: stringConfig(mc, "asset"),
		Release: stringConfig(mc, "release"), Branch: stringConfig(mc, "branch"),
		Arch: mc.TargetArch, OS: mc.TargetOS,
	}
	// Specialized regex assets materialize as { regex = "..." } maps, which
	// string readers safely skip until this branch.
	if form, ok := mc.Config["asset"].(map[string]any); ok {
		ref.AssetRegex, _ = form["regex"].(string)
	}
	return ref
}

func stringConfig(mc *config.MethodCandidate, key string) string {
	value, _ := mc.Config[key].(string)
	return value
}

// ResolveArtifact resolves URL templates or an exact GitHub release asset.
func ResolveArtifact(ctx context.Context, mc *config.MethodCandidate, rn run.Runner) (string, error) {
	url, _, err := ResolveArtifactDetails(ctx, mc, rn)
	return url, err
}

// ResolveArtifactDetails resolves the concrete artifact URL and, when the
// resolution source exposes one, the release/version tag used to select it.
func ResolveArtifactDetails(ctx context.Context, mc *config.MethodCandidate, rn run.Runner) (string, string, error) {
	if mc != nil && stringConfig(mc, "version_source") == "go-json" {
		resolved, version, _, err := resolveGoVersionedArtifact(ctx, rn, mc)
		return resolved, version, err
	}
	ref := artifactRef(mc)
	if ref.URL != "" {
		if ref.Repo != "" || ref.Asset != "" || ref.AssetRegex != "" {
			return "", "", fmt.Errorf("artifact: url and repo+asset are mutually exclusive")
		}
		resolved, err := ResolveLatest(ctx, ref.URL, rn)
		return resolved, "", err
	}
	if ref.Repo == "" || (ref.Asset == "" && ref.AssetRegex == "") {
		return "", "", fmt.Errorf("artifact: no url or complete repo+asset configured")
	}
	release := ref.Release
	if ref.Branch != "" {
		release = ref.Branch
	}
	if release == "latest" {
		release = ""
	}
	if ref.AssetRegex != "" {
		url, tag, err := ghrelease.ResolveRegexAssetURL(ctx, ref.Repo, ref.AssetRegex, ref.Arch, ref.OS, release, rn)
		if err != nil {
			return "", "", fmt.Errorf("artifact: %w", err)
		}
		return url, tag, nil
	}
	url, tag, err := ghrelease.ResolveAssetURL(ctx, ref.Repo, ref.Asset, ref.Arch, ref.OS, release, rn)
	if err != nil {
		return "", "", fmt.Errorf("artifact: %w", err)
	}
	return url, tag, nil
}

// ResolveLatest replaces `{latest}` in a URL with the resolved version from
// GitHub's releases API. Delegates to depengine/internal/ghrelease.
func ResolveLatest(ctx context.Context, urlStr string, rn run.Runner) (string, error) {
	return ghrelease.ResolveLatest(ctx, urlStr, rn)
}

// IsGitHubURL checks whether a URL points to a GitHub repository.
func IsGitHubURL(rawURL string) bool {
	return ghrelease.IsGitHubURL(rawURL)
}
