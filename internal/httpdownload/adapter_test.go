package httpdownload

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/plan"
	"github.com/Khorea1/depengine/internal/run"
)

func TestHTTPAdapterInstallDirectDownloadUsesBinaryName(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("binary-content"))
	}))
	t.Cleanup(ts.Close)

	dest := t.TempDir()
	mc := &config.MethodCandidate{Config: map[string]any{
		"url":           ts.URL + "/release-name-amd64",
		"extract_to":    dest,
		"binary":        "tool",
		"sudo_required": false,
	}}
	if err := NewHTTPAdapter().Install(context.Background(), &run.FakeRunner{ExitCode: 1}, &config.Tool{Name: "tool"}, mc); err != nil {
		t.Fatalf("Install: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dest, "tool")); err != nil {
		t.Fatalf("binary not installed under configured name: %v", err)
	}
}

func TestHTTPAdapterKind(t *testing.T) {
	if NewHTTPAdapter().Kind() != "http" {
		t.Fatalf("Kind() = %q, want 'http'", NewHTTPAdapter().Kind())
	}
}

func TestHTTPAdapterAvailable(t *testing.T) {
	fr := &run.FakeRunner{ExitCode: 0}
	adapter := NewHTTPAdapter()

	if !adapter.Available(context.Background(), fr) {
		t.Fatal("Available should always return true (Go net/http fallback)")
	}
}

func TestAdaptersRequireElevationForSystemDestinations(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	tool := &config.Tool{Name: "tool"}

	tests := []struct {
		name    string
		adapter interface {
			RequiresElevation(*config.Tool, *config.MethodCandidate) bool
		}
		config map[string]any
		want   bool
	}{
		{name: "http default", adapter: NewHTTPAdapter(), config: map[string]any{}, want: true},
		{name: "http user path", adapter: NewHTTPAdapter(), config: map[string]any{"extract_to": filepath.Join(home, ".local", "bin")}, want: false},
		{name: "http explicit false", adapter: NewHTTPAdapter(), config: map[string]any{"sudo_required": false}, want: false},
		{name: "appimage default", adapter: NewAppImageAdapter(), config: map[string]any{}, want: false},
		{name: "appimage system path", adapter: NewAppImageAdapter(), config: map[string]any{"install_dir": "/opt/tool"}, want: true},
		{name: "github default", adapter: NewGitHubAdapter(), config: map[string]any{}, want: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mc := &config.MethodCandidate{Config: tt.config}
			if got := tt.adapter.RequiresElevation(tool, mc); got != tt.want {
				t.Fatalf("RequiresElevation() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestHTTPAdapterCheckViaExtractTo(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "mytool"), nil, 0o700); err != nil { // #nosec G306 -- executable test fixture requires owner execute permission.
		t.Fatal(err)
	}
	fr := &run.FakeRunner{}
	adapter := NewHTTPAdapter()
	tool := &config.Tool{Name: "mytool"}
	mc := &config.MethodCandidate{Config: map[string]any{"extract_to": dir}}

	if !adapter.Check(context.Background(), fr, tool, mc) {
		t.Fatal("Check should be true when extract_to/<tool> file exists")
	}
	if len(fr.Calls) != 0 {
		t.Fatalf("filesystem check executed commands: %+v", fr.Calls)
	}
}

func TestHTTPAdapterCheckViaExtractToBinary(t *testing.T) {
	// When the install record names a binary, the target file is
	// extract_to/<binary>.
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "yq"), nil, 0o700); err != nil { // #nosec G306 -- executable test fixture requires owner execute permission.
		t.Fatal(err)
	}
	fr := &run.FakeRunner{}
	adapter := NewHTTPAdapter()
	tool := &config.Tool{Name: "httptool"}
	mc := &config.MethodCandidate{Config: map[string]any{"extract_to": dir, "binary": "yq"}}

	if !adapter.Check(context.Background(), fr, tool, mc) {
		t.Fatal("Check should be true when extract_to/<binary> file exists")
	}
	if len(fr.Calls) != 0 {
		t.Fatalf("filesystem check executed commands: %+v", fr.Calls)
	}
}

func TestHTTPAdapterCheckDirectoryOnlyIsNotInstalled(t *testing.T) {
	// Regression: a directory created by an unrelated operation (e.g.
	// another tool's clone) must NOT count as installed — the target FILE
	// must exist even though the parent directory does.
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "yq"), 0o700); err != nil {
		t.Fatal(err)
	}
	fr := &run.FakeRunner{}
	adapter := NewHTTPAdapter()
	tool := &config.Tool{Name: "httptool"}
	mc := &config.MethodCandidate{Config: map[string]any{"extract_to": dir, "binary": "yq"}}

	if adapter.Check(context.Background(), fr, tool, mc) {
		t.Fatal("Check must be false when only the directory exists (target file missing)")
	}
	if len(fr.Calls) != 0 {
		t.Fatalf("filesystem check executed commands: %+v", fr.Calls)
	}
}

func TestHTTPAdapterCheckFollowsSymlinkToRegularFile(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target")
	if err := os.WriteFile(target, nil, 0o700); err != nil { // #nosec G306 -- executable test fixture requires owner execute permission.
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(dir, "tool")); err != nil {
		t.Fatal(err)
	}
	mc := &config.MethodCandidate{Config: map[string]any{"extract_to": dir}}
	if !NewHTTPAdapter().Check(context.Background(), &run.FakeRunner{}, &config.Tool{Name: "tool"}, mc) {
		t.Fatal("Check should match test -f semantics for a symlink to a regular file")
	}
}

func TestHTTPAdapterCheckViaBinary(t *testing.T) {
	fr := &run.FakeRunner{ExitCode: 0}
	adapter := NewHTTPAdapter()
	mc := &config.MethodCandidate{Config: map[string]any{"binary": "somebin"}}

	if !adapter.Check(context.Background(), fr, nil, mc) {
		t.Fatal("Check should be true when binary is in PATH")
	}
	if len(fr.Calls) != 1 || fr.Calls[0].Name != "which" {
		t.Fatalf("expected LookPath for binary, got %+v", fr.Calls)
	}
}

func TestHTTPAdapterCheckNotFound(t *testing.T) {
	fr := &run.FakeRunner{ExitCode: 1}
	adapter := NewHTTPAdapter()
	mc := &config.MethodCandidate{Config: map[string]any{}}

	if adapter.Check(context.Background(), fr, nil, mc) {
		t.Fatal("Check should be false when nothing found")
	}
}

func TestHTTPAdapterRejectsEmbeddedCredentialsWithoutLeakingThem(t *testing.T) {
	adapter := NewHTTPAdapter()
	tool := &config.Tool{Name: "mytool"}
	mc := &config.MethodCandidate{Config: map[string]any{
		"url": "https://secret-token@example.com/tool.tar.gz",
	}}

	err := adapter.Install(context.Background(), &run.FakeRunner{ExitCode: 0}, tool, mc)
	if err == nil {
		t.Fatal("expected embedded credentials to be rejected")
	}
	if strings.Contains(err.Error(), "secret-token") {
		t.Fatalf("error leaked credential: %v", err)
	}
}

func TestHTTPAdapterInstallNoURL(t *testing.T) {
	adapter := NewHTTPAdapter()
	tool := &config.Tool{Name: "mytool"}
	mc := &config.MethodCandidate{Config: map[string]any{}}

	err := adapter.Install(context.Background(), nil, tool, mc)
	if err == nil {
		t.Fatal("expected error when no url, got nil")
	}
	if !strings.Contains(err.Error(), "no url") {
		t.Fatalf("error should mention 'no url', got: %v", err)
	}
}

func TestFileExtension(t *testing.T) {
	cases := []struct {
		url  string
		want string
	}{
		{"https://example.com/file.tar.gz", ".tar.gz"},
		{"https://example.com/file.tgz", ".tgz"},
		{"https://example.com/file.tar.bz2", ".tar.bz2"},
		{"https://example.com/file.bz2", ".bz2"},
		{"https://example.com/file.tar.xz", ".tar.xz"},
		{"https://example.com/file.zip", ".zip"},
		{"https://example.com/file.deb", ".deb"},
		{"https://example.com/file.TAR.GZ?version=1#part", ".tar.gz"},
		{"https://example.com/file.TAR.ZST", ".tar.zst"},
		{"https://example.com/file.TAR", ".tar"},
		{"https://example.com/file.ZIP", ".zip"},
		{"https://example.com/file.DEB", ".deb"},
		{"https://example.com/file", ""},
		{"https://example.com/file?version=1", ""},
	}
	for _, tc := range cases {
		t.Run(tc.url, func(t *testing.T) {
			if got := fileExtension(tc.url); got != tc.want {
				t.Fatalf("fileExtension(%q) = %q, want %q", tc.url, got, tc.want)
			}
		})
	}
}

func TestSHA256File(t *testing.T) {
	content := []byte("hello world")
	tmpFile := filepath.Join(t.TempDir(), "test.txt")
	if err := os.WriteFile(tmpFile, content, 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}

	hash, err := SHA256File(tmpFile)
	if err != nil {
		t.Fatalf("SHA256File: %v", err)
	}
	// echo -n "hello world" | sha256sum
	expected := "b94d27b9934d3e08a52e52d7da7dabfac484efe37a5380ee9088f7ace2efcde9"
	if hash != expected {
		t.Fatalf("hash = %q, want %q", hash, expected)
	}
}

func TestVerifyChecksumMatch(t *testing.T) {
	content := []byte("hello world")
	tmpFile := filepath.Join(t.TempDir(), "test.txt")
	if err := os.WriteFile(tmpFile, content, 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}

	err := VerifyChecksum(tmpFile, "sha256:b94d27b9934d3e08a52e52d7da7dabfac484efe37a5380ee9088f7ace2efcde9")
	if err != nil {
		t.Fatalf("VerifyChecksum should pass: %v", err)
	}
}

func TestVerifyChecksumMismatch(t *testing.T) {
	content := []byte("hello world")
	tmpFile := filepath.Join(t.TempDir(), "test.txt")
	if err := os.WriteFile(tmpFile, content, 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}

	err := VerifyChecksum(tmpFile, "sha256:0000000000000000000000000000000000000000000000000000000000000000")
	if err == nil {
		t.Fatal("expected checksum mismatch error, got nil")
	}
}

func TestVerifyChecksumEmpty(t *testing.T) {
	if err := VerifyChecksum("", ""); err != nil {
		t.Fatalf("empty checksum should pass: %v", err)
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

func TestParseChecksumFile(t *testing.T) {
	input := strings.NewReader(`# comment
abc123  file1.txt
def456 *file2.bin
`)
	result, err := ParseChecksumFile(input)
	if err != nil {
		t.Fatalf("ParseChecksumFile: %v", err)
	}
	if result["file1.txt"] != "abc123" {
		t.Fatalf("file1.txt hash = %q, want 'abc123'", result["file1.txt"])
	}
	if result["file2.bin"] != "def456" {
		t.Fatalf("file2.bin hash = %q, want 'def456'", result["file2.bin"])
	}
}
func TestDownloadFileNameFromURL(t *testing.T) {
	tests := []struct {
		url      string
		ext      string
		wantName string // expected filePath suffix
	}{
		{
			url:      "https://github.com/org/repo/releases/download/v1.0/fastfetch-linux-amd64.deb",
			ext:      ".deb",
			wantName: "fastfetch-linux-amd64.deb",
		},
		{
			url:      "https://example.com/download.tar.gz",
			ext:      ".tar.gz",
			wantName: "download.tar.gz",
		},
		{
			url:      "https://example.com/tool?version=1.0",
			ext:      ".deb",
			wantName: "tool.deb", // path component "tool" used as filename
		},
		{
			url:      "https://example.com/",
			ext:      ".tar.gz",
			wantName: "download.tar.gz", // no filename in path, fallback to generic name
		},
	}

	for _, tt := range tests {
		t.Run(tt.url, func(t *testing.T) {
			if fileName := resolvedFileName(tt.url, tt.ext); fileName != tt.wantName {
				t.Fatalf("got %q, want %q", fileName, tt.wantName)
			}
		})
	}
}

func TestMD5File(t *testing.T) {
	content := []byte("hello")
	tmpFile := filepath.Join(t.TempDir(), "test.txt")
	if err := os.WriteFile(tmpFile, content, 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}

	hash, err := MD5File(tmpFile)
	if err != nil {
		t.Fatalf("MD5File: %v", err)
	}
	// echo -n "hello" | md5sum
	expected := "5d41402abc4b2a76b9719d911017c592"
	if hash != expected {
		t.Fatalf("hash = %q, want %q", hash, expected)
	}
}

func TestSHA1File(t *testing.T) {
	content := []byte("hello")
	tmpFile := filepath.Join(t.TempDir(), "test.txt")
	if err := os.WriteFile(tmpFile, content, 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}

	hash, err := SHA1File(tmpFile)
	if err != nil {
		t.Fatalf("SHA1File: %v", err)
	}
	// echo -n "hello" | sha1sum
	expected := "aaf4c61ddcc5e8a2dabede0f3b482cd9aea9434d"
	if hash != expected {
		t.Fatalf("hash = %q, want %q", hash, expected)
	}
}

func TestSHA512File(t *testing.T) {
	content := []byte("hello")
	tmpFile := filepath.Join(t.TempDir(), "test.txt")
	if err := os.WriteFile(tmpFile, content, 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}

	hash, err := SHA512File(tmpFile)
	if err != nil {
		t.Fatalf("SHA512File: %v", err)
	}
	// echo -n "hello" | sha512sum
	expected := "9b71d224bd62f3785d96d46ad3ea3d73319bfbc2890caadae2dff72519673ca72323c3d99ba5c11d7c7acc6e14b8c5da0c4663475c2e5c3adef46f73bcdec043"
	if hash != expected {
		t.Fatalf("hash = %q, want %q", hash, expected)
	}
}

func TestVerifyChecksumMD5(t *testing.T) {
	content := []byte("hello")
	tmpFile := filepath.Join(t.TempDir(), "test.txt")
	if err := os.WriteFile(tmpFile, content, 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}

	// Match
	err := VerifyChecksum(tmpFile, "md5:5d41402abc4b2a76b9719d911017c592")
	if err != nil {
		t.Fatalf("VerifyChecksum should pass: %v", err)
	}

	// Mismatch
	err = VerifyChecksum(tmpFile, "md5:00000000000000000000000000000000")
	if err == nil {
		t.Fatal("expected checksum mismatch error, got nil")
	}
}

func TestVerifyChecksumSHA1(t *testing.T) {
	content := []byte("hello")
	tmpFile := filepath.Join(t.TempDir(), "test.txt")
	if err := os.WriteFile(tmpFile, content, 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}

	// Match
	err := VerifyChecksum(tmpFile, "sha1:aaf4c61ddcc5e8a2dabede0f3b482cd9aea9434d")
	if err != nil {
		t.Fatalf("VerifyChecksum should pass: %v", err)
	}

	// Mismatch
	err = VerifyChecksum(tmpFile, "sha1:0000000000000000000000000000000000000000")
	if err == nil {
		t.Fatal("expected checksum mismatch error, got nil")
	}
}

func TestVerifyChecksumSHA512(t *testing.T) {
	content := []byte("hello")
	tmpFile := filepath.Join(t.TempDir(), "test.txt")
	if err := os.WriteFile(tmpFile, content, 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}

	// Match
	err := VerifyChecksum(tmpFile, "sha512:9b71d224bd62f3785d96d46ad3ea3d73319bfbc2890caadae2dff72519673ca72323c3d99ba5c11d7c7acc6e14b8c5da0c4663475c2e5c3adef46f73bcdec043")
	if err != nil {
		t.Fatalf("VerifyChecksum should pass: %v", err)
	}

	// Mismatch
	err = VerifyChecksum(tmpFile, "sha512:00000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000")
	if err == nil {
		t.Fatal("expected checksum mismatch error, got nil")
	}
}

func TestVerifyChecksumAutoError(t *testing.T) {
	// auto with any prefix should return an error
	err := VerifyChecksum("/dev/null", "sha256:auto")
	if err == nil {
		t.Fatal("expected error for sha256:auto, got nil")
	}
	err = VerifyChecksum("/dev/null", "md5:auto")
	if err == nil {
		t.Fatal("expected error for md5:auto, got nil")
	}
	err = VerifyChecksum("/dev/null", "sha1:auto")
	if err == nil {
		t.Fatal("expected error for sha1:auto, got nil")
	}
	err = VerifyChecksum("/dev/null", "sha512:auto")
	if err == nil {
		t.Fatal("expected error for sha512:auto, got nil")
	}
}

func TestVerifyChecksumUnsupportedPrefix(t *testing.T) {
	err := VerifyChecksum("/dev/null", "crc32:abc123")
	if err == nil {
		t.Fatal("expected error for unsupported prefix, got nil")
	}
}

func TestParseChecksumFileBSDExtended(t *testing.T) {
	input := strings.NewReader(`# comment line
SHA256 (file1.txt) = 2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824
MD5 (file2.bin) = 5d41402abc4b2a76b9719d911017c592
`)
	result, err := ParseChecksumFileBSDExtended(input)
	if err != nil {
		t.Fatalf("ParseChecksumFileBSDExtended: %v", err)
	}
	if result["file1.txt"] != "2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824" {
		t.Fatalf("file1.txt hash = %q, want expected sha256", result["file1.txt"])
	}
	if result["file2.bin"] != "5d41402abc4b2a76b9719d911017c592" {
		t.Fatalf("file2.bin hash = %q, want expected md5", result["file2.bin"])
	}
}

func TestParseChecksumFileAuto_sha256sum(t *testing.T) {
	input := strings.NewReader(`abc123  file1.txt
def456 *file2.bin
`)
	result, err := ParseChecksumFileAuto(input)
	if err != nil {
		t.Fatalf("ParseChecksumFileAuto: %v", err)
	}
	if result["file1.txt"] != "abc123" {
		t.Fatalf("file1.txt hash = %q, want 'abc123'", result["file1.txt"])
	}
	if result["file2.bin"] != "def456" {
		t.Fatalf("file2.bin hash = %q, want 'def456'", result["file2.bin"])
	}
}

func TestParseChecksumFileAuto_BSD(t *testing.T) {
	input := strings.NewReader(`SHA256 (archive.tar.gz) = 2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824
`)
	result, err := ParseChecksumFileAuto(input)
	if err != nil {
		t.Fatalf("ParseChecksumFileAuto: %v", err)
	}
	if result["archive.tar.gz"] != "2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824" {
		t.Fatalf("archive.tar.gz hash = %q, want expected sha256", result["archive.tar.gz"])
	}
}
func TestExtractChecksumConfig(t *testing.T) {
	tests := []struct {
		name     string
		checksum string
		config   map[string]any
		wantAlgo string
		wantURL  string
		wantFmt  string
		wantNil  bool
	}{
		{
			name:     "sha256_with_url_and_format",
			checksum: "sha256:abc123",
			config:   map[string]any{"checksum_url": "https://example.com/sha256sums.txt", "checksum_file_format": "bsd"},
			wantAlgo: "sha256",
			wantURL:  "https://example.com/sha256sums.txt",
			wantFmt:  "bsd",
		},
		{
			name:     "md5_no_config",
			checksum: "md5:def456",
			config:   map[string]any{},
			wantAlgo: "md5",
			wantURL:  "",
			wantFmt:  "",
		},
		{
			name:     "sha1_with_format_only",
			checksum: "sha1:abc",
			config:   map[string]any{"checksum_file_format": "sha256sum"},
			wantAlgo: "sha1",
			wantURL:  "",
			wantFmt:  "sha256sum",
		},
		{
			name:     "sha512_with_url_only",
			checksum: "sha512:xyz",
			config:   map[string]any{"checksum_url": "https://example.com/checksum.txt"},
			wantAlgo: "sha512",
			wantURL:  "https://example.com/checksum.txt",
			wantFmt:  "",
		},
		{
			name:     "unsupported_prefix",
			checksum: "crc32:abc",
			config:   map[string]any{},
			wantNil:  true,
		},
		{
			name:     "raw_format",
			checksum: "sha256:auto",
			config:   map[string]any{"checksum_file_format": "raw"},
			wantAlgo: "sha256",
			wantURL:  "",
			wantFmt:  "raw",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cc := extractChecksumConfig(tt.checksum, tt.config)
			if tt.wantNil {
				if cc != nil {
					t.Fatalf("expected nil, got %+v", cc)
				}
				return
			}
			if cc == nil {
				t.Fatal("expected non-nil checksumConfig")
			}
			if cc.algorithm != tt.wantAlgo {
				t.Fatalf("algorithm = %q, want %q", cc.algorithm, tt.wantAlgo)
			}
			if cc.url != tt.wantURL {
				t.Fatalf("url = %q, want %q", cc.url, tt.wantURL)
			}
			if cc.format != tt.wantFmt {
				t.Fatalf("format = %q, want %q", cc.format, tt.wantFmt)
			}
		})
	}
}

func TestDetectAlgorithmFromURL(t *testing.T) {
	tests := []struct {
		url  string
		want string
	}{
		{"https://example.com/SHA256SUMS", "sha256"},
		{"https://example.com/sha256sums.txt", "sha256"},
		{"https://example.com/SHA512SUMS", "sha512"},
		{"https://example.com/SHA1SUMS", "sha1"},
		{"https://example.com/MD5SUMS", "md5"},
		{"https://example.com/checksums.txt", ""},
		{"https://example.com/file.sha256", "sha256"},
		{"https://example.com/dir/SHA256SUMS", "sha256"},
		{"https://example.com/file", ""},
		{"https://example.com/sha256", "sha256"},
	}

	for _, tt := range tests {
		t.Run(tt.url, func(t *testing.T) {
			if got := detectAlgorithmFromURL(tt.url); got != tt.want {
				t.Fatalf("detectAlgorithmFromURL(%q) = %q, want %q", tt.url, got, tt.want)
			}
		})
	}
}

func TestVerifyChecksumDirectHashStillWorks(t *testing.T) {
	// Verify that verifyChecksum with a concrete checksum (non-auto)
	// still works via the adapter method.
	content := []byte("hello world")
	tmpFile := filepath.Join(t.TempDir(), "test.txt")
	if err := os.WriteFile(tmpFile, content, 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}

	a := &HTTPAdapter{}
	err := a.verifyChecksum(context.Background(), nil, tmpFile, "https://example.com/file.txt", "sha256:b94d27b9934d3e08a52e52d7da7dabfac484efe37a5380ee9088f7ace2efcde9", &config.MethodCandidate{Config: map[string]any{}})
	if err != nil {
		t.Fatalf("verifyChecksum should pass for valid hash: %v", err)
	}

	// Mismatch
	err = a.verifyChecksum(context.Background(), nil, tmpFile, "https://example.com/file.txt", "sha256:0000000000000000000000000000000000000000000000000000000000000000", &config.MethodCandidate{Config: map[string]any{}})
	if err == nil {
		t.Fatal("verifyChecksum should fail for invalid hash")
	}
	err = a.verifyChecksum(context.Background(), nil, tmpFile, "https://example.com/file.txt", "md5:5eb63bbbe01eeed093cb22bb8f5acdc3", &config.MethodCandidate{Config: map[string]any{}})
	if err != nil {
		t.Fatalf("verifyChecksum should pass for valid md5 hash: %v", err)
	}

	// Empty checksum (no config key present — code path doesn't reach verifyChecksum)
	// We can't test empty via verifyChecksum because it always expects a value.
}

func TestVerifyChecksumAutoWithConfig(t *testing.T) {
	// Test that :auto resolution fails with a network-dependent error
	// when no checksum_url is set and the companion file doesn't exist.
	// This proves the code path is reached and URL generation works.
	content := []byte("test data")
	tmpFile := filepath.Join(t.TempDir(), "test.txt")
	if err := os.WriteFile(tmpFile, content, 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}

	a := &HTTPAdapter{}

	// md5:auto — should try companion URL patterns and fail with network error.
	err := a.verifyChecksum(context.Background(), &run.FakeRunner{ExitCode: 1}, tmpFile, "https://example.com/releases/tool-v1.0.tar.gz", "md5:auto", &config.MethodCandidate{Config: map[string]any{}})
	if err == nil {
		t.Fatal("expected error for md5:auto (no network)")
	}
	errStr := err.Error()
	if !strings.Contains(errStr, "md5:auto:") {
		t.Fatalf("error should mention algorithm, got: %v", err)
	}
}

func TestVerifyChecksumAutoEmptyFilename(t *testing.T) {
	// Test with a URL that yields no filename.
	a := &HTTPAdapter{}
	err := a.verifyChecksum(context.Background(), nil, "/tmp/test", "https://example.com/", "sha256:auto", &config.MethodCandidate{Config: map[string]any{}})
	if err == nil {
		t.Fatal("expected error for empty filename URL")
	}
	if !strings.Contains(err.Error(), "cannot determine filename") {
		t.Fatalf("expected 'cannot determine filename' error, got: %v", err)
	}
}

func TestVerifyChecksumAutoWithURLChecksumURL(t *testing.T) {
	// Test with explicit checksum_url set but unreachable.
	content := []byte("test data")
	tmpFile := filepath.Join(t.TempDir(), "test.txt")
	if err := os.WriteFile(tmpFile, content, 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}

	a := &HTTPAdapter{}
	method := &config.MethodCandidate{Config: map[string]any{
		"checksum_url": "https://example.com/custom-checksum.sha256",
	}}
	err := a.verifyChecksum(context.Background(), &run.FakeRunner{ExitCode: 1}, tmpFile, "https://example.com/releases/tool-v1.0.tar.gz", "sha256:auto", method)
	if err == nil {
		t.Fatal("expected error for unreachable checksum_url")
	}
	// Should mention the custom URL, not a generated pattern.
	// The error should mention "custom-checksum"
	errStr := err.Error()
	if !strings.Contains(errStr, "custom-checksum") {
		t.Fatalf("error should mention custom checksum URL, got: %v", err)
	}
}

func TestVerifyChecksumConfigResolved(t *testing.T) {
	// Failed auto resolution must not publish transient checksum metadata.
	content := []byte("test data")
	tmpFile := filepath.Join(t.TempDir(), "test.txt")
	if err := os.WriteFile(tmpFile, content, 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}

	method := &config.MethodCandidate{Config: map[string]any{}}
	a := &HTTPAdapter{}
	_ = a.verifyChecksum(context.Background(), &run.FakeRunner{ExitCode: 1}, tmpFile, "https://example.com/releases/tool-v1.0.tar.gz", "sha256:auto", method)
	if method.ResolvedChecksum != "" {
		t.Fatalf("ResolvedChecksum = %q, want empty after failed resolution", method.ResolvedChecksum)
	}
}

func TestVerifyChecksumFileFormatRaw(t *testing.T) {
	// Test that checksum_file_format:raw is passed through to URL attempts.
	content := []byte("test data")
	tmpFile := filepath.Join(t.TempDir(), "test.txt")
	if err := os.WriteFile(tmpFile, content, 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}

	a := &HTTPAdapter{}
	method := &config.MethodCandidate{Config: map[string]any{
		"checksum_url":         "https://example.com/checksum.txt",
		"checksum_file_format": "raw",
	}}
	err := a.verifyChecksum(context.Background(), &run.FakeRunner{ExitCode: 1}, tmpFile, "https://example.com/releases/tool-v1.0.tar.gz", "sha256:auto", method)
	if err == nil {
		t.Fatal("expected error for unreachable checksum_url with raw format")
	}
	errStr := err.Error()
	// Should mention downloading the custom URL.
	if !strings.Contains(errStr, "example.com/checksum.txt") {
		t.Fatalf("error should mention the checksum URL, got: %v", err)
	}
}

// --- Remove tests ---

func TestHTTPAdapterCanRemove(t *testing.T) {
	if !NewHTTPAdapter().CanRemove() {
		t.Fatal("CanRemove should return true")
	}
}

func TestHTTPAdapterRemoveBinaryPreservesDestinationDirectory(t *testing.T) {
	dir := t.TempDir()
	binPath := filepath.Join(dir, "mytool")
	if err := os.WriteFile(binPath, []byte("binary"), 0600); err != nil {
		t.Fatal(err)
	}
	unrelated := filepath.Join(dir, "other")
	if err := os.WriteFile(unrelated, []byte("unrelated"), 0600); err != nil {
		t.Fatal(err)
	}
	mc := &config.MethodCandidate{Config: map[string]any{"extract_to": dir, "binary": "mytool"}}
	if err := NewHTTPAdapter().Remove(context.Background(), &run.FakeRunner{}, &config.Tool{Name: "mytool"}, mc); err != nil {
		t.Fatalf("Remove failed: %v", err)
	}
	if _, err := os.Stat(binPath); !os.IsNotExist(err) {
		t.Fatalf("owned binary remains: %v", err)
	}
	if got, err := os.ReadFile(unrelated); err != nil || string(got) != "unrelated" { // #nosec G304 -- unrelated file is inside this test's t.TempDir().
		t.Fatalf("unrelated payload changed: %q, %v", got, err)
	}
	if _, err := os.Stat(dir); err != nil {
		t.Fatalf("destination directory should remain: %v", err)
	}
}

func TestHTTPAdapterRemoveSharedDirRemovesOnlyBinary(t *testing.T) {
	dir := t.TempDir()

	// Use a dir ending in /bin so isSharedDir returns true.
	sharedDir := filepath.Join(dir, "bin")
	if err := os.Mkdir(sharedDir, 0700); err != nil {
		t.Fatal(err)
	}
	binInShared := filepath.Join(sharedDir, "mytool")
	if err := os.WriteFile(binInShared, []byte("binary"), 0600); err != nil {
		t.Fatal(err)
	}
	decoyInShared := filepath.Join(sharedDir, "other")
	if err := os.WriteFile(decoyInShared, []byte("decoy"), 0600); err != nil {
		t.Fatal(err)
	}

	adapter := NewHTTPAdapter()
	tool := &config.Tool{Name: "mytool"}
	mc := &config.MethodCandidate{Config: map[string]any{
		"extract_to": sharedDir,
		"binary":     "mytool",
	}}

	if err := adapter.Remove(context.Background(), &run.FakeRunner{}, tool, mc); err != nil {
		t.Fatalf("Remove failed: %v", err)
	}
	if _, err := os.Stat(binInShared); !os.IsNotExist(err) {
		t.Fatalf("binary should be deleted from shared dir")
	}
	if _, err := os.Stat(decoyInShared); err != nil {
		t.Fatalf("decoy file should remain in shared dir: %v", err)
	}
}

func TestHTTPAdapterRemoveNoExtractToUsesToolName(t *testing.T) {
	// Default extract_to = /usr/local/bin — we can't write there in tests.
	// Instead, use a shared-dir-suffixed temp and verify tool name is the target.
	dir := t.TempDir()
	sharedDir := filepath.Join(dir, "bin")
	if err := os.Mkdir(sharedDir, 0700); err != nil {
		t.Fatal(err)
	}
	binPath := filepath.Join(sharedDir, "named-tool")
	if err := os.WriteFile(binPath, []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}

	adapter := NewHTTPAdapter()
	tool := &config.Tool{Name: "named-tool"}
	// No binary, no extract_to — should default to /usr/local/bin + tool.Name.
	// But we can't write to /usr/local/bin. Override extract_to to our /bin dir.
	mc := &config.MethodCandidate{Config: map[string]any{
		"extract_to": sharedDir,
	}}

	if err := adapter.Remove(context.Background(), &run.FakeRunner{}, tool, mc); err != nil {
		t.Fatalf("Remove failed: %v", err)
	}
	if _, err := os.Stat(binPath); !os.IsNotExist(err) {
		t.Fatalf("tool file should be deleted: %v", err)
	}
}

func TestHTTPAdapterRemoveNonexistentNoError(t *testing.T) {
	adapter := NewHTTPAdapter()
	tool := &config.Tool{Name: "ghost"}
	dir := t.TempDir()
	sharedDir := filepath.Join(dir, "bin")
	if err := os.Mkdir(sharedDir, 0700); err != nil {
		t.Fatal(err)
	}
	mc := &config.MethodCandidate{Config: map[string]any{
		"extract_to": sharedDir,
		"binary":     "ghost",
	}}

	// Removing nonexistent file should return nil (not an error).
	if err := adapter.Remove(context.Background(), &run.FakeRunner{}, tool, mc); err != nil {
		t.Fatalf("Remove should not error for nonexistent file: %v", err)
	}
}

func TestHTTPAdapterRemovePreservesUnrelatedFilesInCustomDestination(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "mytool")
	if err := os.WriteFile(target, []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	sentinel := filepath.Join(dir, "extra.txt")
	if err := os.WriteFile(sentinel, []byte("unrelated"), 0600); err != nil {
		t.Fatal(err)
	}
	mc := &config.MethodCandidate{Config: map[string]any{"extract_to": dir, "binary": "mytool"}}
	if err := NewHTTPAdapter().Remove(context.Background(), &run.FakeRunner{}, &config.Tool{Name: "mytool"}, mc); err != nil {
		t.Fatalf("Remove failed: %v", err)
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatalf("owned binary should be deleted: %v", err)
	}
	if _, err := os.Stat(sentinel); err != nil {
		t.Fatalf("unrelated file should remain: %v", err)
	}
	if _, err := os.Stat(dir); err != nil {
		t.Fatalf("destination parent should remain: %v", err)
	}
}

func TestIsSharedDir(t *testing.T) {
	tests := []struct {
		path string
		want bool
	}{
		{"/usr/local/bin", true},
		{"/bin", true},
		{"/usr/bin", true},
		{"/opt", true},
		{"/", true},
		{"/home/user/tools/bin", true},
		{"/opt/myapp", false},
		{"/home/user/.local/share", false},
		{"", true}, // "." — filepath.Clean("") == "."
	}
	for _, tt := range tests {
		if got := isSharedDir(tt.path); got != tt.want {
			t.Errorf("isSharedDir(%q) = %v, want %v", tt.path, got, tt.want)
		}
	}
}

func TestHTTPInstallRejectsUnsupportedArchiveBeforeDownload(t *testing.T) {
	fr := &run.FakeRunner{}
	mc := &config.MethodCandidate{Config: map[string]any{"url": "https://example.com/tool.7z"}}
	err := NewHTTPAdapter().Install(context.Background(), fr, &config.Tool{Name: "tool"}, mc)
	if err == nil || !strings.Contains(err.Error(), "archive extension .7z is not supported") {
		t.Fatalf("Install() error = %v, want unsupported archive error", err)
	}
	for _, call := range fr.Calls {
		if call.Name == "curl" || call.Name == "wget" {
			t.Fatalf("unsupported archive reached downloader: %#v", fr.Calls)
		}
	}
}

func TestResolvePlanProjectsConcreteURLAndPinnedVersion(t *testing.T) {
	intent := plan.New("demo", "http", true)
	intent.Artifacts = []plan.Artifact{{URL: "https://example.test/demo.tar.gz", Checksum: "sha256:abc"}}
	mc := &config.MethodCandidate{
		Kind:            "http",
		ResolvedVersion: "v1.2.3",
		Config:          map[string]any{"url": "https://example.test/demo.tar.gz"},
	}

	got, err := NewHTTPAdapter().ResolvePlan(context.Background(), nil, &config.Tool{Name: "demo"}, mc, &intent)
	if err != nil {
		t.Fatalf("ResolvePlan() error: %v", err)
	}
	if got.Identity.Version != "v1.2.3" {
		t.Fatalf("version = %q, want v1.2.3", got.Identity.Version)
	}
	if len(got.Artifacts) != 1 || got.Artifacts[0].URL != "https://example.test/demo.tar.gz" || got.Artifacts[0].Checksum != "sha256:abc" {
		t.Fatalf("artifacts = %+v", got.Artifacts)
	}
}

func TestResolvePlanPreservesAdditionalArtifactsAndDoesNotAliasIntent(t *testing.T) {
	intent := plan.New("demo", "http", true)
	intent.Artifacts = []plan.Artifact{
		{URL: "https://example.test/unresolved", Checksum: "sha256:abc"},
		{URL: "https://example.test/demo.sig", SigningKey: "keyring:demo"},
	}
	intent.Entrypoints = map[string]string{"demo": "/opt/demo"}
	mc := &config.MethodCandidate{Kind: "http", Config: map[string]any{"url": "https://example.test/demo.tar.gz"}}

	got, err := NewHTTPAdapter().ResolvePlan(context.Background(), nil, nil, mc, &intent)
	if err != nil {
		t.Fatalf("ResolvePlan() error: %v", err)
	}
	if len(got.Artifacts) != 2 || got.Artifacts[1] != intent.Artifacts[1] {
		t.Fatalf("artifacts = %+v, want both input artifacts preserved", got.Artifacts)
	}
	got.Artifacts[1].URL = "mutated"
	got.Entrypoints["demo"] = "mutated"
	if intent.Artifacts[1].URL == "mutated" || intent.Entrypoints["demo"] == "mutated" {
		t.Fatal("resolved plan aliases input intent")
	}
}
func TestHTTPAdapterOfflineBundleMissingPayloadDoesNotDownload(t *testing.T) {
	const url = "https://example.test/tool.tar.gz"
	runner := &run.FakeRunner{}
	tool := &config.Tool{Name: "tool"}
	method := &config.MethodCandidate{Kind: "http", Config: map[string]any{"url": url}}
	resolved := &plan.ResolvedInstallPlan{Artifacts: []plan.Artifact{{
		URL:      url,
		Checksum: "sha256:" + strings.Repeat("a", 64),
	}}}
	ctx := WithBundlePayloads(context.Background(), map[string]string{})
	err := NewHTTPAdapter().InstallResolved(ctx, runner, tool, method, resolved)
	if err == nil || !strings.Contains(err.Error(), "offline bundle has no payload") {
		t.Fatalf("expected missing offline payload error, got %v", err)
	}
	if len(runner.Calls) != 0 {
		t.Fatalf("offline bundle miss attempted a command: %#v", runner.Calls)
	}
}
