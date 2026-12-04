package ghrelease

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/Khorea1/depengine/internal/run"
)

// redirectTripper is an http.RoundTripper that rewrites requests to a test
// server while preserving the original URL path and headers. Used to mock
// the GitHub API in tests without changing the production code path.
type redirectTripper struct {
	testURL string
}

type errorRoundTripper struct {
	token string
}

func (r errorRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	return nil, fmt.Errorf("transport failed with Bearer %s", r.token)
}

func (r *redirectTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	u, err := url.Parse(r.testURL)
	if err != nil {
		return nil, err
	}
	req.URL.Scheme = u.Scheme
	req.URL.Host = u.Host
	return http.DefaultTransport.RoundTrip(req)
}

func TestResolveLatestNoPlaceholder(t *testing.T) {
	url := "https://github.com/user/repo/releases/download/v1.0/file.tar.gz"
	got, err := ResolveLatest(context.Background(), url, run.OSExecRunner{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != url {
		t.Fatalf("ResolveLatest(%q) = %q, want %q", url, got, url)
	}
}

func TestResolveLatestNonGitHub(t *testing.T) {
	url := "https://gitlab.com/user/repo/-/releases/{latest}/file.tar.gz"
	got, err := ResolveLatest(context.Background(), url, run.OSExecRunner{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	expected := "https://gitlab.com/user/repo/-/releases/latest/file.tar.gz"
	if got != expected {
		t.Fatalf("ResolveLatest = %q, want %q (fallback 'latest')", got, expected)
	}
}

func TestResolveLatestEmptyURL(t *testing.T) {
	got, err := ResolveLatest(context.Background(), "", run.OSExecRunner{})
	if err != nil {
		t.Fatalf("unexpected error on empty URL: %v", err)
	}
	if got != "" {
		t.Fatalf("expected empty string, got %q", got)
	}
}

func TestIsGitHubURL(t *testing.T) {
	if !IsGitHubURL("https://github.com/user/repo") {
		t.Fatal("should be GitHub URL")
	}
	if !IsGitHubURL("https://github.com/user/repo/releases/latest") {
		t.Fatal("should be GitHub URL")
	}
	if IsGitHubURL("https://gitlab.com/user/repo") {
		t.Fatal("should not be GitHub URL")
	}
}

func TestResolveLatestWithHTTPMock(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("expected GET, got %s", r.Method)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"tag_name": "v1.2.3"}`))
	}))
	t.Cleanup(ts.Close)

	r := newTestResolver(ts.URL)

	url := "https://github.com/mock-owner/mock-repo/releases/download/{latest}/file.tar.gz"
	got, err := r.ResolveLatest(context.Background(), url, run.OSExecRunner{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	expected := "https://github.com/mock-owner/mock-repo/releases/download/v1.2.3/file.tar.gz"
	if got != expected {
		t.Fatalf("ResolveLatest = %q, want %q", got, expected)
	}
}

func TestLookupReleaseHTTPError(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	t.Cleanup(ts.Close)

	r := newTestResolver(ts.URL)

	url := "https://github.com/error-owner/error-repo/releases/download/{latest}/file.tar.gz"
	_, err := r.ResolveLatest(context.Background(), url, run.OSExecRunner{})
	if err == nil {
		t.Fatal("expected error from 500 response, got nil")
	}
}

func TestResolveLatestTagNonGitHub(t *testing.T) {
	url := "https://gitlab.com/user/repo/-/releases/{latest}/file.tar.gz"
	got, err := ResolveLatestTag(context.Background(), url, run.OSExecRunner{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != "latest" {
		t.Fatalf("ResolveLatestTag = %q, want %q (fallback matches ResolveLatest's)", got, "latest")
	}
}

func TestResolveLatestTagWithHTTPMock(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"tag_name": "v9.9.9"}`))
	}))
	t.Cleanup(ts.Close)

	r := newTestResolver(ts.URL)

	// Distinct owner/repo from other tests so the shared cache can't mask a
	// broken implementation with a stale hit.
	url := "https://github.com/tag-owner/tag-repo/releases/download/{latest}/file.tar.gz"
	got, err := r.ResolveLatestTag(context.Background(), url, run.OSExecRunner{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != "v9.9.9" {
		t.Fatalf("ResolveLatestTag = %q, want bare tag %q (not a resolved URL)", got, "v9.9.9")
	}

	// The same tag, applied by the caller, must reproduce what ResolveLatest
	// would have returned directly — this is the invariant internal/lock relies on.
	viaResolveLatest, err := r.ResolveLatest(context.Background(), url, run.OSExecRunner{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	viaTagSubstitution := strings.ReplaceAll(url, "{latest}", got)
	if viaTagSubstitution != viaResolveLatest {
		t.Fatalf("manual substitution with ResolveLatestTag's result = %q, want %q (should match ResolveLatest)", viaTagSubstitution, viaResolveLatest)
	}
}

func TestResolveAssetURLLatest(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/repos/asset-owner/asset-repo/releases/latest" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"tag_name": "v1.0.0", "assets": [{"name": "tool-linux-x86_64", "browser_download_url": "https://example.com/tool-linux-x86_64"}]}`))
	}))
	t.Cleanup(ts.Close)
	r := newTestResolver(ts.URL)

	url, tag, err := r.ResolveAssetURL(context.Background(), "asset-owner/asset-repo", "tool-linux-{arch_any}", "x86_64", "linux", "", run.OSExecRunner{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if tag != "v1.0.0" {
		t.Errorf("tag = %q, want v1.0.0", tag)
	}
	if url != "https://example.com/tool-linux-x86_64" {
		t.Errorf("url = %q, want the matched asset URL", url)
	}
}

func TestResolveAssetURLMatchesOSSynonyms(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"tag_name":"v1.0.0","assets":[{"name":"tool-macos-amd64","browser_download_url":"https://example.com/tool"}]}`))
	}))
	t.Cleanup(ts.Close)
	r := newTestResolver(ts.URL)

	url, _, err := r.ResolveAssetURL(context.Background(), "synonym-owner/synonym-repo", "tool-{os_any}-{arch_any}", "x86_64", "darwin", "", run.OSExecRunner{})
	if err != nil {
		t.Fatalf("ResolveAssetURL: %v", err)
	}
	if url != "https://example.com/tool" {
		t.Fatalf("url = %q", url)
	}
}

func TestResolveAssetURLNoMatchListsAvailableAssets(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"tag_name":"v1.0.0","assets":[{"name":"checksums.txt"},{"name":"tool-linux-arm64"}]}`))
	}))
	t.Cleanup(ts.Close)
	r := newTestResolver(ts.URL)

	_, _, err := r.ResolveAssetURL(context.Background(), "zero-owner/zero-repo", "tool-{os_any}-{arch_any}", "x86_64", "linux", "", run.OSExecRunner{})
	if err == nil || !strings.Contains(err.Error(), "available assets: checksums.txt, tool-linux-arm64") {
		t.Fatalf("error = %v", err)
	}
}

func TestResolveAssetURLRejectsMultipleMatches(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"tag_name":"v1.0.0","assets":[{"name":"tool-linux-x86_64"},{"name":"tool-linux-amd64"},{"name":"tool-linux-arm64"}]}`))
	}))
	t.Cleanup(ts.Close)
	r := newTestResolver(ts.URL)

	_, _, err := r.ResolveAssetURL(context.Background(), "multi-owner/multi-repo", "tool-{os_any}-{arch_any}", "x86_64", "linux", "", run.OSExecRunner{})
	if err == nil {
		t.Fatal("expected multiple matches to fail")
	}
	for _, name := range []string{"tool-linux-x86_64", "tool-linux-amd64"} {
		if !strings.Contains(err.Error(), name) {
			t.Errorf("error does not list match %q: %v", name, err)
		}
	}
	if strings.Contains(err.Error(), "tool-linux-arm64") {
		t.Errorf("error lists non-matching asset: %v", err)
	}
}

func TestResolveRegexAssetURLMatchesSingleAsset(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/repos/regex-owner/regex-repo/releases/latest" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"tag_name": "v1.2.3", "assets": [{"name": "atlas-1.2.3-gnu-linux-x86_64.tar.gz", "browser_download_url": "https://example.com/atlas.tar.gz"}, {"name": "atlas-1.2.3-darwin-arm64.tar.gz", "browser_download_url": "https://example.com/mac.tar.gz"}]}`))
	}))
	t.Cleanup(ts.Close)
	r := newTestResolver(ts.URL)

	url, tag, err := r.ResolveRegexAssetURL(context.Background(), "regex-owner/regex-repo", `atlas-{version}-(?:linux|gnu-linux)-{arch_any}\.tar\.gz`, "x86_64", "linux", "", run.OSExecRunner{})
	if err != nil {
		t.Fatalf("ResolveRegexAssetURL: %v", err)
	}
	if tag != "v1.2.3" || url != "https://example.com/atlas.tar.gz" {
		t.Fatalf("got (%q, %q)", url, tag)
	}
}

func TestResolveRegexAssetURLRejectsAmbiguity(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"tag_name":"v1.0.0","assets":[{"name":"tool-linux-x86_64","browser_download_url":"https://example.com/a"},{"name":"tool-linux-amd64","browser_download_url":"https://example.com/b"}]}`))
	}))
	t.Cleanup(ts.Close)
	r := newTestResolver(ts.URL)

	_, _, err := r.ResolveRegexAssetURL(context.Background(), "amb-owner/amb-repo", `tool-{os_any}-{arch_any}`, "x86_64", "linux", "", run.OSExecRunner{})
	if err == nil || !strings.Contains(err.Error(), "multiple assets") {
		t.Fatalf("err=%v, want ambiguity without heuristics", err)
	}
}

func TestResolveRegexAssetURLNoMatchListsAvailable(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"tag_name":"v1.0.0","assets":[{"name":"checksums.txt"},{"name":"tool-darwin-arm64"}]}`))
	}))
	t.Cleanup(ts.Close)
	r := newTestResolver(ts.URL)

	_, _, err := r.ResolveRegexAssetURL(context.Background(), "zero-owner/zero-repo", `tool-{os_any}-{arch_any}`, "x86_64", "linux", "", run.OSExecRunner{})
	if err == nil || !strings.Contains(err.Error(), "available assets: checksums.txt, tool-darwin-arm64") {
		t.Fatalf("err=%v", err)
	}
}

func TestResolveRegexAssetURLRejectsInvalidRegex(t *testing.T) {
	r := newTestResolver("http://127.0.0.1:9")
	_, _, err := r.ResolveRegexAssetURL(context.Background(), "bad-owner/bad-repo", `tool-([`, "x86_64", "linux", "", run.OSExecRunner{})
	if err == nil || !strings.Contains(err.Error(), "invalid asset regex") {
		t.Fatalf("err=%v, want compile failure before any fetch", err)
	}
}

func TestResolveAssetURLWithSlashInRefEscapesTagPath(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		wantEscaped := "/repos/slash-owner/slash-repo/releases/tags/release%2Fv1"
		if got := r.URL.EscapedPath(); got != wantEscaped {
			t.Errorf("escaped path = %q, want %q", got, wantEscaped)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"tag_name":"release/v1","assets":[{"name":"tool-linux-x86_64","browser_download_url":"https://example.com/tool"}]}`))
	}))
	t.Cleanup(ts.Close)
	r := newTestResolver(ts.URL)

	gotURL, tag, err := r.ResolveAssetURL(context.Background(), "slash-owner/slash-repo", "tool-linux-{arch_any}", "x86_64", "linux", "release/v1", run.OSExecRunner{})
	if err != nil {
		t.Fatalf("ResolveAssetURL: %v", err)
	}
	if tag != "release/v1" || gotURL != "https://example.com/tool" {
		t.Fatalf("ResolveAssetURL = (%q, %q), want asset URL and slash tag", gotURL, tag)
	}
}

func TestResolveAssetURLWithRef(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		want := "/repos/ref-owner/ref-repo/releases/tags/nightly"
		if r.URL.Path != want {
			t.Errorf("unexpected path: %s, want %s", r.URL.Path, want)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"tag_name": "nightly", "assets": [{"name": "tool-linux-aarch64", "browser_download_url": "https://example.com/tool-linux-aarch64"}]}`))
	}))
	t.Cleanup(ts.Close)
	r := newTestResolver(ts.URL)

	url, tag, err := r.ResolveAssetURL(context.Background(), "ref-owner/ref-repo", "tool-linux-{arch_any}", "aarch64", "linux", "nightly", run.OSExecRunner{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if tag != "nightly" {
		t.Errorf("tag = %q, want nightly", tag)
	}
	if url != "https://example.com/tool-linux-aarch64" {
		t.Errorf("url = %q, want the matched asset URL", url)
	}
}

func TestResolveAssetURLRefNotFound(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	t.Cleanup(ts.Close)
	r := newTestResolver(ts.URL)

	_, _, err := r.ResolveAssetURL(context.Background(), "missing-owner/missing-repo", "tool-linux-{arch_any}", "x86_64", "linux", "does-not-exist", run.OSExecRunner{})
	if err == nil {
		t.Fatal("expected error for a ref/tag that doesn't exist as a release")
	}
}

func TestLatestTagAndAssetResolutionShareCache(t *testing.T) {
	var hits int
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/repos/cache-owner/cache-repo/releases/latest" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		hits++
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"tag_name": "v3.0.0", "assets": [{"name": "tool-linux-amd64", "browser_download_url": "https://example.com/tool-linux-amd64"}]}`))
	}))
	t.Cleanup(ts.Close)
	r := newTestResolver(ts.URL)

	tag, err := r.ResolveLatestTag(context.Background(), "https://github.com/cache-owner/cache-repo/releases/download/{latest}/tool-linux-amd64", run.OSExecRunner{})
	if err != nil {
		t.Fatalf("ResolveLatestTag: %v", err)
	}
	if tag != "v3.0.0" {
		t.Fatalf("tag = %q, want v3.0.0", tag)
	}
	assetURL, resolvedTag, err := r.ResolveAssetURL(context.Background(), "cache-owner/cache-repo", "tool-linux-{arch_any}", "amd64", "linux", "", run.OSExecRunner{})
	if err != nil {
		t.Fatalf("ResolveAssetURL: %v", err)
	}
	if assetURL != "https://example.com/tool-linux-amd64" || resolvedTag != "v3.0.0" {
		t.Fatalf("ResolveAssetURL = (%q, %q), want asset URL and v3.0.0", assetURL, resolvedTag)
	}
	if hits != 1 {
		t.Fatalf("latest endpoint hit %d times, want 1 shared cache lookup", hits)
	}
}

func TestReleaseCacheSeparatesCredentials(t *testing.T) {
	t.Setenv("GITHUB_TOKEN", "")
	t.Setenv("GH_TOKEN", "")
	hits := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		hits++
		switch req.Header.Get("Authorization") {
		case "Bearer token-a":
			_, _ = w.Write([]byte(`{"tag_name":"a"}`))
		case "Bearer token-b":
			_, _ = w.Write([]byte(`{"tag_name":"b"}`))
		default:
			_, _ = w.Write([]byte(`{"tag_name":"anonymous"}`))
		}
	}))
	defer server.Close()
	resolver := newTestResolver(server.URL)
	for _, tc := range []struct{ token, want string }{
		{"token-a", "a"}, {"token-b", "b"}, {"", "anonymous"}, {"token-a", "a"},
	} {
		ctx := context.Background()
		if tc.token != "" {
			ctx = WithGithubToken(ctx, tc.token)
		}
		got, err := resolver.ResolveLatestReleaseTag(ctx, "owner/repo", nil)
		if err != nil || got != tc.want {
			t.Fatalf("token %q: tag = %q, error = %v; want %q", tc.token, got, err, tc.want)
		}
	}
	if hits != 3 {
		t.Fatalf("requests = %d, want 3", hits)
	}
}

func TestFetchReleaseByTagCachesSeparatelyFromLatest(t *testing.T) {
	var latestHits, tagHits int
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/repos/cache-owner/cache-repo/releases/latest":
			latestHits++
			_, _ = w.Write([]byte(`{"tag_name": "v2.0.0", "assets": []}`))
		case "/repos/cache-owner/cache-repo/releases/tags/v1.0.0":
			tagHits++
			_, _ = w.Write([]byte(`{"tag_name": "v1.0.0", "assets": []}`))
		default:
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
	}))
	t.Cleanup(ts.Close)
	r := newTestResolver(ts.URL)

	if _, err := r.fetchLatestRelease(context.Background(), "cache-owner", "cache-repo", run.OSExecRunner{}); err != nil {
		t.Fatalf("fetchLatestRelease: %v", err)
	}
	if _, err := r.fetchReleaseByTag(context.Background(), "cache-owner", "cache-repo", "v1.0.0", run.OSExecRunner{}); err != nil {
		t.Fatalf("fetchReleaseByTag: %v", err)
	}
	// Second calls should hit the cache, not the server again.
	if _, err := r.fetchLatestRelease(context.Background(), "cache-owner", "cache-repo", run.OSExecRunner{}); err != nil {
		t.Fatalf("fetchLatestRelease (cached): %v", err)
	}
	if _, err := r.fetchReleaseByTag(context.Background(), "cache-owner", "cache-repo", "v1.0.0", run.OSExecRunner{}); err != nil {
		t.Fatalf("fetchReleaseByTag (cached): %v", err)
	}

	if latestHits != 1 {
		t.Errorf("latest endpoint hit %d times, want 1 (second call should be cached)", latestHits)
	}
	if tagHits != 1 {
		t.Errorf("tag endpoint hit %d times, want 1 (second call should be cached)", tagHits)
	}
}

// newTestResolver returns an isolated Resolver whose HTTP client talks to
// the test server at testURL. Each test gets its own caches, so cross-test
// cache collisions are impossible by construction — no distinct owner/repo
// naming or global restore dance required.
func newTestResolver(testURL string) *Resolver {
	r := NewResolver()
	r.SetHTTPClient(&http.Client{Transport: &redirectTripper{testURL: testURL}})
	return r
}

func TestResolversDoNotShareCaches(t *testing.T) {
	var hits int
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits++
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"tag_name": "v3.0.0"}`))
	}))
	t.Cleanup(ts.Close)

	url := "https://github.com/isolated-owner/isolated-repo/releases/download/{latest}/file.tar.gz"
	if _, err := newTestResolver(ts.URL).ResolveLatest(context.Background(), url, run.OSExecRunner{}); err != nil {
		t.Fatalf("first resolver: %v", err)
	}
	if _, err := newTestResolver(ts.URL).ResolveLatest(context.Background(), url, run.OSExecRunner{}); err != nil {
		t.Fatalf("second resolver: %v", err)
	}
	if hits != 2 {
		t.Fatalf("server hit %d times, want 2 (a fresh Resolver must not see another instance's cache)", hits)
	}
}

func TestIsGitHubURLCaseInsensitive(t *testing.T) {
	for _, raw := range []string{
		"HTTPS://GITHUB.COM/owner/repo/releases/download/v1/tool",
		"https://GitHub.Com/owner/repo",
	} {
		if !IsGitHubURL(raw) {
			t.Errorf("IsGitHubURL(%q) = false, want true", raw)
		}
	}
}

func TestSplitRepoAcceptsCanonicalGitForms(t *testing.T) {
	for _, input := range []string{
		"owner/repo",
		"github.com/owner/repo",
		"HTTPS://GITHUB.COM/owner/repo",
		"https://github.com/owner/repo.git",
	} {
		owner, repo, ok := splitRepo(input)
		if !ok || owner != "owner" || repo != "repo" {
			t.Errorf("splitRepo(%q) = (%q, %q, %v), want owner/repo", input, owner, repo, ok)
		}
	}
}

func TestSplitRepoRejectsURLSignificantAndTraversalSegments(t *testing.T) {
	for _, input := range []string{
		"owner/repo?ref=main",
		"owner/repo#fragment",
		"owner/repo%2Fother",
		"owner/%2e%2e",
		"owner/..",
		"./repo",
		`owner/repo\other`,
		"owner/repo.git.git",
		"owner/repo\x00bad",
		"git@github.com:owner/repo.git",
		"https://user@github.com/owner/repo",
		"https://github.com/owner/repo?ref=main",
		"https://github.com/owner/repo#fragment",
		"https://github.com/owner/re%2Fother",
		"https://github.com/owner/%2e%2e",
	} {
		if owner, repo, ok := splitRepo(input); ok {
			t.Errorf("splitRepo(%q) = (%q, %q, true), want rejection", input, owner, repo)
		}
	}
}

func TestGitHubURLClassificationRejectsAmbiguousIdentitySegments(t *testing.T) {
	for _, input := range []string{
		"https://user@github.com/owner/repo",
		"https://github.com/owner/re%2Fother/releases/latest",
		"https://github.com/owner/%2e%2e/releases/latest",
		"https://github.com/owner/repo.git.git/releases/latest",
		`https://github.com/owner/repo%5Cother/releases/latest`,
	} {
		if owner, repo, ok := githubRepoFromURL(input); ok {
			t.Errorf("githubRepoFromURL(%q) = (%q, %q, true), want rejection", input, owner, repo)
		}
	}
}

func TestResolveLatestReleaseTagUsesCanonicalRepositoryPath(t *testing.T) {
	var gotPath string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.EscapedPath()
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"tag_name":"v1.2.3"}`)
	}))
	t.Cleanup(ts.Close)
	r := newTestResolver(ts.URL)

	if _, err := r.ResolveLatestReleaseTag(context.Background(), "owner/repo.name", &run.FakeRunner{ExitCode: 1}); err != nil {
		t.Fatalf("ResolveLatestReleaseTag: %v", err)
	}
	if gotPath != "/repos/owner/repo.name/releases/latest" {
		t.Fatalf("API path = %q", gotPath)
	}
}

func TestGithubTokenNilRunnerWithoutEnvIsSafe(t *testing.T) {
	t.Setenv("GITHUB_TOKEN", "")
	t.Setenv("GH_TOKEN", "")
	// Fresh Resolver: no cache reset needed, isolation by construction.
	if got := NewResolver().GithubToken(context.Background(), nil); got != "" {
		t.Fatalf("GithubToken(nil) = %q, want empty", got)
	}
}

func TestGithubTokenContextOverridePrecedesEnvironmentAndCLI(t *testing.T) {
	t.Setenv("GITHUB_TOKEN", "environment-github-token")
	t.Setenv("GH_TOKEN", "environment-gh-token")
	runner := &run.FakeRunner{Stdout: "cli-token"}
	token := "context-injected-token"
	ctx := WithGithubToken(context.Background(), token)

	if got := NewResolver().GithubToken(ctx, runner); got != token {
		t.Fatalf("GithubToken(context override) = %q, want context token", got)
	}
	if len(runner.Calls) != 0 {
		t.Fatalf("context override invoked fallback command(s): %#v", runner.Calls)
	}
}

func TestGithubTokenWithoutContextPreservesEnvironmentAndCLIPrecedence(t *testing.T) {
	t.Run("GITHUB_TOKEN before GH_TOKEN", func(t *testing.T) {
		t.Setenv("GITHUB_TOKEN", "github-token")
		t.Setenv("GH_TOKEN", "gh-token")
		runner := &run.FakeRunner{Stdout: "cli-token"}

		if got := NewResolver().GithubToken(context.Background(), runner); got != "github-token" {
			t.Fatalf("GithubToken() = %q, want GITHUB_TOKEN", got)
		}
		if len(runner.Calls) != 0 {
			t.Fatalf("environment token invoked fallback command(s): %#v", runner.Calls)
		}
	})

	t.Run("GH_TOKEN before gh auth", func(t *testing.T) {
		t.Setenv("GITHUB_TOKEN", "")
		t.Setenv("GH_TOKEN", "gh-token")
		runner := &run.FakeRunner{Stdout: "cli-token"}

		if got := NewResolver().GithubToken(context.Background(), runner); got != "gh-token" {
			t.Fatalf("GithubToken() = %q, want GH_TOKEN", got)
		}
		if len(runner.Calls) != 0 {
			t.Fatalf("GH_TOKEN invoked fallback command(s): %#v", runner.Calls)
		}
	})

	t.Run("gh auth fallback", func(t *testing.T) {
		t.Setenv("GITHUB_TOKEN", "")
		t.Setenv("GH_TOKEN", "")
		runner := &run.FakeRunner{Stdout: " cli-token\n"}

		if got := NewResolver().GithubToken(context.Background(), runner); got != "cli-token" {
			t.Fatalf("GithubToken() = %q, want trimmed gh auth token", got)
		}
		if len(runner.Calls) != 1 || runner.Calls[0].Name != "gh" || strings.Join(runner.Calls[0].Args, " ") != "auth token" {
			t.Fatalf("fallback calls = %#v, want gh auth token", runner.Calls)
		}
	})
}

func TestContextTokenIsRedactedFromTransportErrors(t *testing.T) {
	t.Setenv("GITHUB_TOKEN", "")
	t.Setenv("GH_TOKEN", "")
	token := "context-injected-token"
	r := NewResolver()
	r.SetHTTPClient(&http.Client{Transport: errorRoundTripper{token: token}})

	_, err := r.ResolveLatestTag(WithGithubToken(context.Background(), token), "https://github.com/owner/repo", nil)
	if err == nil {
		t.Fatal("ResolveLatestTag() error = nil, want transport error")
	}
	if strings.Contains(err.Error(), token) {
		t.Fatalf("transport error exposed injected token: %v", err)
	}
}

func TestIsGitHubURLHandlesDefaultPortWithoutTrustingOtherPorts(t *testing.T) {
	for _, raw := range []string{
		"https://github.com/owner/repo/releases/download/v1/tool",
		"HTTPS://GITHUB.COM:443/owner/repo/releases/download/v1/tool",
		"http://github.com:80/owner/repo",
	} {
		if !IsGitHubURL(raw) {
			t.Errorf("IsGitHubURL(%q) = false, want true", raw)
		}
	}
	for _, raw := range []string{
		"https://github.com:444/owner/repo",
		"https://github.com.evil.example/owner/repo",
		"https://example.com/github.com/owner/repo",
	} {
		if IsGitHubURL(raw) {
			t.Errorf("IsGitHubURL(%q) = true, want false", raw)
		}
	}
}

func TestResolveLatestTagHandlesExplicitDefaultGitHubPort(t *testing.T) {
	var gotPath string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"tag_name":"v9.8.7"}`)
	}))
	defer server.Close()
	r := newTestResolver(server.URL)

	tag, err := r.ResolveLatestTag(context.Background(), "https://github.com:443/owner/repo/releases/download/{latest}/tool", &run.FakeRunner{ExitCode: 1})
	if err != nil {
		t.Fatalf("ResolveLatestTag: %v", err)
	}
	if tag != "v9.8.7" {
		t.Fatalf("tag = %q, want v9.8.7", tag)
	}
	if gotPath != "/repos/owner/repo/releases/latest" {
		t.Fatalf("API path = %q", gotPath)
	}
}

// TestRepoReferenceAndGitHubURLClassification documents the distinct contracts:
// splitRepo accepts strict repository references, while githubRepoFromURL (and
// IsGitHubURL) classify HTTP(S) URLs under a GitHub repository, including paths
// below that repository.
func TestRepoReferenceAndGitHubURLClassification(t *testing.T) {
	tests := []struct {
		name       string
		input      string
		splitOwner string
		splitRepo  string
		splitOK    bool
		urlOwner   string
		urlRepo    string
		urlOK      bool
	}{
		{name: "owner/repo reference", input: "owner/repo", splitOwner: "owner", splitRepo: "repo", splitOK: true},
		{name: "github.com reference", input: "github.com/owner/repo", splitOwner: "owner", splitRepo: "repo", splitOK: true},
		{name: "HTTPS repository URL", input: "https://github.com/owner/repo", splitOwner: "owner", splitRepo: "repo", splitOK: true, urlOwner: "owner", urlRepo: "repo", urlOK: true},
		{name: "repository URL with git suffix", input: "https://github.com/owner/repo.git", splitOwner: "owner", splitRepo: "repo", splitOK: true, urlOwner: "owner", urlRepo: "repo", urlOK: true},
		{name: "URL trailing slash", input: "https://github.com/owner/repo/", splitOwner: "owner", splitRepo: "repo", splitOK: true, urlOwner: "owner", urlRepo: "repo", urlOK: true},
		{name: "bare reference trailing slash", input: "github.com/owner/repo/", splitOwner: "owner", splitRepo: "repo", splitOK: true},
		{name: "uppercase scheme and host", input: "HTTPS://GITHUB.COM/owner/repo", splitOwner: "owner", splitRepo: "repo", splitOK: true, urlOwner: "owner", urlRepo: "repo", urlOK: true},
		{name: "mixed-case host", input: "https://GitHub.Com/owner/repo", splitOwner: "owner", splitRepo: "repo", splitOK: true, urlOwner: "owner", urlRepo: "repo", urlOK: true},
		{name: "userinfo", input: "https://user@github.com/owner/repo"},
		{name: "default HTTPS port", input: "https://github.com:443/owner/repo", splitOwner: "owner", splitRepo: "repo", splitOK: true, urlOwner: "owner", urlRepo: "repo", urlOK: true},
		{name: "HTTP repository URL", input: "http://github.com/owner/repo", splitOwner: "owner", splitRepo: "repo", splitOK: true, urlOwner: "owner", urlRepo: "repo", urlOK: true},
		{name: "default HTTP port", input: "http://github.com:80/owner/repo", splitOwner: "owner", splitRepo: "repo", splitOK: true, urlOwner: "owner", urlRepo: "repo", urlOK: true},
		{name: "non-default port", input: "https://github.com:444/owner/repo"},
		{name: "query and fragment", input: "https://github.com/owner/repo?tab=readme#top", urlOwner: "owner", urlRepo: "repo", urlOK: true},
		{name: "repository subpath", input: "https://github.com/owner/repo/releases/download/v1/tool", urlOwner: "owner", urlRepo: "repo", urlOK: true},
		{name: "GitLab URL", input: "https://gitlab.com/owner/repo"},
		{name: "Codeberg URL", input: "https://codeberg.org/owner/repo"},
		{name: "SCP-like Git reference", input: "git@github.com:owner/repo.git"},
		{name: "owner only", input: "owner"},
		{name: "extra repository path segment", input: "owner/repo/extra"},
		{name: "URL with empty repository", input: "https://github.com/owner/"},
		{name: "malformed URL", input: "https://["},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			owner, repo, ok := splitRepo(tt.input)
			if owner != tt.splitOwner || repo != tt.splitRepo || ok != tt.splitOK {
				t.Errorf("splitRepo(%q) = (%q, %q, %v), want (%q, %q, %v)", tt.input, owner, repo, ok, tt.splitOwner, tt.splitRepo, tt.splitOK)
			}

			owner, repo, ok = githubRepoFromURL(tt.input)
			if owner != tt.urlOwner || repo != tt.urlRepo || ok != tt.urlOK {
				t.Errorf("githubRepoFromURL(%q) = (%q, %q, %v), want (%q, %q, %v)", tt.input, owner, repo, ok, tt.urlOwner, tt.urlRepo, tt.urlOK)
			}
			if got := IsGitHubURL(tt.input); got != tt.urlOK {
				t.Errorf("IsGitHubURL(%q) = %v, want %v", tt.input, got, tt.urlOK)
			}
		})
	}
}
