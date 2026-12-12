package validate

import (
	"fmt"
	"strings"
	"testing"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/methodkind"
)

// Dangling references

func TestValidateDanglingReferences_Valid(t *testing.T) {
	s := &config.Schema{
		Tools: map[string]*config.Tool{
			"a": tool("a", nil, nil),
			"b": tool("b", nil, []string{"a"}),
		},
	}
	r := validateDanglingReferences(s)
	if r.HasErrors() {
		t.Errorf("expected no errors, got: %v", r.Errors)
	}
}

func TestValidateDanglingReferences_MissingDep(t *testing.T) {
	s := &config.Schema{
		Tools: map[string]*config.Tool{
			"a": tool("a", nil, []string{"nonexistent"}),
		},
	}
	r := validateDanglingReferences(s)
	if !r.HasErrors() {
		t.Fatal("expected error for dangling reference")
	}
	if len(r.Errors) != 1 {
		t.Fatalf("expected 1 error, got %d: %v", len(r.Errors), r.Errors)
	}
	if r.Errors[0].Code != ErrDanglingRef {
		t.Errorf("expected ErrDanglingRef, got %s", r.Errors[0].Code)
	}
}

func TestValidateDanglingReferences_MultipleDeps(t *testing.T) {
	s := &config.Schema{
		Tools: map[string]*config.Tool{
			"a": tool("a", nil, []string{"b", "c"}), // both missing
			"b": tool("b", nil, nil),                // defined
		},
	}
	r := validateDanglingReferences(s)
	if len(r.Errors) != 1 {
		t.Fatalf("expected 1 error (only c missing), got %d: %v", len(r.Errors), r.Errors)
	}
}

// Dependency cycles

func TestValidateCycles_NoCycle(t *testing.T) {
	s := &config.Schema{
		Tools: map[string]*config.Tool{
			"a": tool("a", nil, []string{"b"}),
			"b": tool("b", nil, []string{"c"}),
			"c": tool("c", nil, nil),
		},
	}
	r := validateCycles(s)
	if r.HasErrors() {
		t.Errorf("expected no cycle errors, got: %v", r.Errors)
	}
}

func TestValidateCycles_DanglingDependencyIsNotCycle(t *testing.T) {
	s := &config.Schema{
		Tools: map[string]*config.Tool{
			"a": tool("a", nil, []string{"missing"}),
		},
	}
	cycles := validateCycles(s)
	if cycles.HasErrors() {
		t.Fatalf("dangling dependency reported as cycle: %v", cycles.Errors)
	}
	dangling := validateDanglingReferences(s)
	if len(dangling.Errors) != 1 || dangling.Errors[0].Code != ErrDanglingRef {
		t.Fatalf("dangling diagnostics = %v, want one %s", dangling.Errors, ErrDanglingRef)
	}
}

func TestValidateCycles_DirectCycle(t *testing.T) {
	s := &config.Schema{
		Tools: map[string]*config.Tool{
			"a": tool("a", nil, []string{"b"}),
			"b": tool("b", nil, []string{"a"}),
		},
	}
	r := validateCycles(s)
	if !r.HasErrors() {
		t.Fatal("expected cycle error")
	}
	if r.Errors[0].Code != ErrCycle {
		t.Errorf("expected ErrCycle, got %s", r.Errors[0].Code)
	}
}

func TestValidateCycles_SelfCycle(t *testing.T) {
	s := &config.Schema{
		Tools: map[string]*config.Tool{
			"a": tool("a", nil, []string{"a"}),
		},
	}
	r := validateCycles(s)
	if !r.HasErrors() {
		t.Fatal("expected cycle error for self-dependency")
	}
}

func TestValidateCycles_IndirectCycle(t *testing.T) {
	s := &config.Schema{
		Tools: map[string]*config.Tool{
			"a": tool("a", nil, []string{"b"}),
			"b": tool("b", nil, []string{"c"}),
			"c": tool("c", nil, []string{"a"}),
		},
	}
	r := validateCycles(s)
	if !r.HasErrors() {
		t.Fatal("expected cycle error for indirect cycle")
	}
}

func TestValidateCycles_NoDeps(t *testing.T) {
	s := &config.Schema{
		Tools: map[string]*config.Tool{
			"a": tool("a", nil, nil),
			"b": tool("b", nil, nil),
		},
	}
	r := validateCycles(s)
	if r.HasErrors() {
		t.Errorf("expected no errors for tools without deps, got: %v", r.Errors)
	}
}

// Malformed URLs

func TestValidateMalformedURLs_ValidHTTP(t *testing.T) {
	s := &config.Schema{
		Tools: map[string]*config.Tool{
			"app": tool("app", []*config.MethodCandidate{
				mc("http", nil, map[string]any{"url": "https://example.com/file.deb"}),
			}, nil),
		},
	}
	r := validateMalformedURLs(s)
	if r.HasErrors() {
		t.Errorf("expected no errors, got: %v", r.Errors)
	}
}

func TestValidateMalformedURLs_ValidGit(t *testing.T) {
	s := &config.Schema{
		Tools: map[string]*config.Tool{
			"app": tool("app", []*config.MethodCandidate{
				mc("git", nil, map[string]any{"url": "https://github.com/user/repo.git"}),
			}, nil),
		},
	}
	r := validateMalformedURLs(s)
	if r.HasErrors() {
		t.Errorf("expected no errors, got: %v", r.Errors)
	}
}

func TestValidateMalformedURLs_Invalid(t *testing.T) {
	s := &config.Schema{
		Tools: map[string]*config.Tool{
			"app": tool("app", []*config.MethodCandidate{
				mc("http", nil, map[string]any{"url": "not-a-valid-url"}),
			}, nil),
		},
	}
	r := validateMalformedURLs(s)
	if !r.HasErrors() {
		t.Fatal("expected error for malformed URL")
	}
}

func TestValidateMalformedURLs_WithPlaceholder(t *testing.T) {
	// URL with {latest} placeholder should be valid after replacement.
	s := &config.Schema{
		Tools: map[string]*config.Tool{
			"app": tool("app", []*config.MethodCandidate{
				mc("http", nil, map[string]any{
					"url": "https://github.com/user/repo/releases/download/{latest}/file.deb",
				}),
			}, nil),
		},
	}
	r := validateMalformedURLs(s)
	if r.HasErrors() {
		t.Errorf("expected no errors (placeholder replaced), got: %v", r.Errors)
	}
}

func TestValidateSignatureURLRequiresSignerIdentity(t *testing.T) {
	for _, kind := range []string{"http", "github", "appimage"} {
		t.Run(kind, func(t *testing.T) {
			cfg := map[string]any{"signature_url": "https://example.test/tool.sig", "checksum": "sha256:auto"}
			switch kind {
			case "github":
				cfg["repo"] = "example/tool"
				cfg["asset"] = "tool.tar.gz"
			case "appimage":
				cfg["url"] = "https://example.test/tool.AppImage"
			default:
				cfg["url"] = "https://example.test/tool.tar.gz"
			}
			method := mc(kind, nil, cfg)
			schema := &config.Schema{Tools: map[string]*config.Tool{
				"demo": tool("demo", []*config.MethodCandidate{method}, nil),
			}}
			result := ValidateSchema(schema, nil)
			if !result.HasErrors() {
				t.Fatal("signature_url without signing_key was accepted")
			}
			found := false
			for _, validationErr := range result.Errors {
				if validationErr.Field == "tools.demo.methods[0].signing_key" &&
					validationErr.Code == ErrInvalidValue && strings.Contains(validationErr.Message, "signature_url requires signing_key") {
					found = true
				}
			}
			if !found {
				t.Fatalf("validation errors = %+v, want missing signer identity", result.Errors)
			}
			method.Config["signing_key"] = "file:///keys/release.pub"
			if valid := ValidateSchema(schema, nil); valid.HasErrors() {
				t.Fatalf("signature with configured signer rejected: %+v", valid.Errors)
			}
		})
	}
}

func TestValidateAuthenticatedArtifactURLsRequireProtectedTransport(t *testing.T) {
	for _, tc := range []struct {
		name, kind, field, raw string
		ref                    func(*config.MethodCandidate)
	}{
		{
			name: "http artifact", kind: "http", field: "url", raw: "http://example.com/tool.tar.gz",
			ref: func(method *config.MethodCandidate) {
				method.SecretRef = &config.SecretReference{Provider: "env", Name: "TOKEN"}
			},
		},
		{
			name: "appimage artifact", kind: "appimage", field: "url", raw: "http://example.com/tool.AppImage",
			ref: func(method *config.MethodCandidate) {
				method.SecretRef = &config.SecretReference{Provider: "env", Name: "TOKEN"}
			},
		},
		{
			name: "android artifact", kind: "android", field: "url", raw: "http://example.com/tool.apk",
			ref: func(method *config.MethodCandidate) {
				method.SecretRef = &config.SecretReference{Provider: "env", Name: "TOKEN"}
			},
		},
		{
			name: "msi artifact", kind: "msi", field: "url", raw: "http://example.com/tool.msi",
			ref: func(method *config.MethodCandidate) {
				method.SecretRef = &config.SecretReference{Provider: "env", Name: "TOKEN"}
			},
		},
		{
			name: "checksum sidecar", kind: "http", field: "checksum_url", raw: "http://example.com/tool.sha256",
			ref: func(method *config.MethodCandidate) {
				method.ChecksumSecretRef = &config.SecretReference{Provider: "env", Name: "TOKEN"}
			},
		},
		{
			name: "signature sidecar", kind: "http", field: "signature_url", raw: "http://example.com/tool.sig",
			ref: func(method *config.MethodCandidate) {
				method.SignatureSecretRef = &config.SecretReference{Provider: "env", Name: "TOKEN"}
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := map[string]any{"url": "https://example.com/tool.tar.gz", tc.field: tc.raw}
			if tc.field == "url" {
				cfg["url"] = tc.raw
			}
			if tc.kind == "msi" {
				cfg["product_name"] = "Tool"
			}
			method := mc(tc.kind, nil, cfg)
			tc.ref(method)
			schema := &config.Schema{Tools: map[string]*config.Tool{
				"app": tool("app", []*config.MethodCandidate{method}, nil),
			}}
			r := validateMalformedURLs(schema)
			if !r.HasErrors() {
				t.Fatal("expected authenticated plaintext URL to be rejected")
			}
			found := false
			for _, validationErr := range r.Errors {
				if strings.HasSuffix(validationErr.Field, "."+tc.field) && validationErr.Code == ErrInvalidValue &&
					strings.Contains(validationErr.Message, "must use HTTPS") {
					found = true
				}
			}
			if !found {
				t.Fatalf("validation errors = %+v, want HTTPS error for %s", r.Errors, tc.field)
			}
		})
	}
}

func TestValidateAuthenticatedArtifactURLsAllowLoopbackHTTP(t *testing.T) {
	method := mc("http", nil, map[string]any{"url": "http://127.0.0.1:8080/tool.tar.gz"})
	method.SecretRef = &config.SecretReference{Provider: "env", Name: "TOKEN"}
	schema := &config.Schema{Tools: map[string]*config.Tool{
		"app": tool("app", []*config.MethodCandidate{method}, nil),
	}}
	if r := validateMalformedURLs(schema); r.HasErrors() {
		t.Fatalf("loopback authenticated URL rejected: %+v", r.Errors)
	}
}

func TestValidateMalformedURLs_NonHTTPGitKind(t *testing.T) {
	// native and cargo don't need url validation.
	s := &config.Schema{
		Tools: map[string]*config.Tool{
			"app": tool("app", []*config.MethodCandidate{
				mc("native", nil, map[string]any{"pkg": "app"}),
				mc("cargo", nil, map[string]any{}),
			}, nil),
		},
	}
	r := validateMalformedURLs(s)
	if r.HasErrors() {
		t.Errorf("expected no errors for non-url methods, got: %v", r.Errors)
	}
}

// Unknown distro families

func TestValidateUnknownDistroFamily_Valid(t *testing.T) {
	s := &config.Schema{
		Tools: map[string]*config.Tool{
			"app": tool("app", []*config.MethodCandidate{
				mc("native", cond("debian", "arch"), map[string]any{}),
			}, nil),
		},
	}
	r := validateUnknownDistroFamily(s)
	if len(r.Warnings) > 0 {
		t.Errorf("expected no warnings, got: %v", r.Warnings)
	}
}

func TestValidateUnknownDistroFamily_RuntimeVocabularyAndCase(t *testing.T) {
	s := &config.Schema{
		Tools: map[string]*config.Tool{
			"app": tool("app", []*config.MethodCandidate{
				mc("native", cond("Android", "DEBIAN", "aRcH"), map[string]any{}),
			}, nil),
		},
	}
	r := validateUnknownDistroFamily(s)
	if len(r.Warnings) != 0 {
		t.Fatalf("runtime-accepted families should validate: %v", r.Warnings)
	}
}

func TestValidateUnknownDistroFamily_Unknown(t *testing.T) {
	s := &config.Schema{
		Tools: map[string]*config.Tool{
			"app": tool("app", []*config.MethodCandidate{
				mc("native", cond("nonexistent_os"), map[string]any{}),
			}, nil),
		},
	}
	r := validateUnknownDistroFamily(s)
	if len(r.Warnings) != 1 {
		t.Fatalf("expected 1 warning, got %d: %v", len(r.Warnings), r.Warnings)
	}
	if r.Warnings[0].Code != WarnUnknownDistroFamily {
		t.Errorf("expected WarnUnknownDistroFamily, got %s", r.Warnings[0].Code)
	}
}

func TestValidateUnknownDistroFamily_Excluded(t *testing.T) {
	s := &config.Schema{
		Tools: map[string]*config.Tool{
			"app": tool("app", []*config.MethodCandidate{
				mc("native", &config.Condition{DistroFamilyNot: []string{"DEBIAN", "madeup"}}, map[string]any{}),
			}, nil),
		},
	}
	r := validateUnknownDistroFamily(s)
	if len(r.Warnings) != 1 {
		t.Fatalf("expected 1 warning, got %d: %v", len(r.Warnings), r.Warnings)
	}
	warning := r.Warnings[0]
	if warning.Code != WarnUnknownDistroFamily || warning.Field != "tools.app.methods[0].when.distro_family_not" {
		t.Errorf("unexpected warning: %+v", warning)
	}
}

func TestValidateUnknownDistroFamily_NilWhen(t *testing.T) {
	s := &config.Schema{
		Tools: map[string]*config.Tool{
			"app": tool("app", []*config.MethodCandidate{
				mc("native", nil, map[string]any{}),
			}, nil),
		},
	}
	r := validateUnknownDistroFamily(s)
	if len(r.Warnings) > 0 {
		t.Errorf("expected no warnings for nil when, got: %v", r.Warnings)
	}
}

func TestValidateUnknownDistroFamily_Multiple(t *testing.T) {
	s := &config.Schema{
		Tools: map[string]*config.Tool{
			"app": tool("app", []*config.MethodCandidate{
				mc("native", cond("debian", "madeup", "arch", "fake"), map[string]any{}),
			}, nil),
		},
	}
	r := validateUnknownDistroFamily(s)
	if len(r.Warnings) != 2 {
		t.Fatalf("expected 2 warnings, got %d: %v", len(r.Warnings), r.Warnings)
	}
}

// TOML fixtures

func TestValidateSchemaFromFile_InvalidDanglingRef(t *testing.T) {
	s := parseTestdata(t, "invalid_dangling_ref.toml")
	r := validateDanglingReferences(s)
	if !r.HasErrors() {
		t.Fatal("expected dangling reference error")
	}
}

func TestValidateSchemaFromFile_InvalidCycle(t *testing.T) {
	s := parseTestdata(t, "invalid_cycle.toml")
	r := validateCycles(s)
	if !r.HasErrors() {
		t.Fatal("expected cycle error")
	}
}

func TestValidateSchemaFromFile_InvalidURL(t *testing.T) {
	s := parseTestdata(t, "invalid_malformed_url.toml")
	r := validateMalformedURLs(s)
	if !r.HasErrors() {
		t.Fatal("expected malformed URL error")
	}
}

func TestValidateSchemaFromFile_InvalidPlaceholder(t *testing.T) {
	s := parseTestdata(t, "invalid_unknown_placeholder.toml")
	r := validatePlaceholders(s)
	if len(r.Warnings) == 0 {
		t.Fatal("expected placeholder warning")
	}
}

func TestValidateArtifactContractsRejectUnsupportedSchemes(t *testing.T) {
	for _, kind := range []string{"http", "appimage", "android", "msi"} {
		t.Run(kind, func(t *testing.T) {
			configMap := map[string]any{"url": "ftp://example.com/tool.bin"}
			if kind == "msi" {
				configMap["url"] = "ftp://example.com/tool.msi"
				configMap["product_name"] = "Tool"
			}
			s := &config.Schema{Tools: map[string]*config.Tool{
				"app": tool("app", []*config.MethodCandidate{mc(kind, nil, configMap)}, nil),
			}}
			r := validateMalformedURLs(s)
			if !r.HasErrors() {
				t.Fatalf("expected %s to reject ftp artifact URL", kind)
			}
			if r.Errors[0].Code != ErrMalformedURL {
				t.Fatalf("code = %s, want %s", r.Errors[0].Code, ErrMalformedURL)
			}
		})
	}
}

func TestValidateRejectsEmbeddedHTTPCredentials(t *testing.T) {
	for _, kind := range []string{"http", "git"} {
		t.Run(kind, func(t *testing.T) {
			s := &config.Schema{Tools: map[string]*config.Tool{
				"app": tool("app", []*config.MethodCandidate{mc(kind, nil, map[string]any{
					"url": "https://secret-token@example.com/tool.git",
				})}, nil),
			}}
			r := validateMalformedURLs(s)
			if !r.HasErrors() {
				t.Fatalf("expected %s URL credentials to be rejected", kind)
			}
			if strings.Contains(r.Errors[0].Message, "secret-token") {
				t.Fatalf("validation error leaked credential: %q", r.Errors[0].Message)
			}
		})
	}
}

func TestValidateRejectsEmbeddedCredentialsInSigningKeyURL(t *testing.T) {
	s := &config.Schema{Tools: map[string]*config.Tool{
		"app": tool("app", []*config.MethodCandidate{mc("http", nil, map[string]any{
			"url":         "https://example.com/tool.tar.gz",
			"signing_key": "https://secret-token@example.com/key.asc",
		})}, nil),
	}}
	r := validateMalformedURLs(s)
	if !r.HasErrors() {
		t.Fatal("expected signing_key URL credentials to be rejected")
	}
	if r.Errors[0].Field != "tools.app.methods[0].signing_key" {
		t.Fatalf("field = %q, want signing_key", r.Errors[0].Field)
	}
	if strings.Contains(r.Errors[0].Message, "secret-token") {
		t.Fatalf("validation error leaked credential: %q", r.Errors[0].Message)
	}
}

func TestValidateArtifactContractsRejectHTTPPlatformInstallers(t *testing.T) {
	for _, ext := range []string{".msi", ".exe", ".pkg", ".dmg", ".msix", ".appx"} {
		t.Run(ext, func(t *testing.T) {
			s := &config.Schema{Tools: map[string]*config.Tool{
				"app": tool("app", []*config.MethodCandidate{mc("http", nil, map[string]any{"url": "https://example.com/tool" + ext})}, nil),
			}}
			r := validateMalformedURLs(s)
			if !r.HasErrors() {
				t.Fatalf("expected http %s artifact to be rejected", ext)
			}
			if r.Errors[0].Code != ErrInvalidValue {
				t.Fatalf("code = %s, want %s", r.Errors[0].Code, ErrInvalidValue)
			}
			message := r.Errors[0].Message
			if ext == ".msi" {
				if !strings.Contains(message, "use the msi method") {
					t.Fatalf("MSI diagnostic should name the existing msi method: %q", message)
				}
			} else if !strings.Contains(message, "no dedicated installer method is available") {
				t.Fatalf("%s diagnostic must not recommend a nonexistent method: %q", ext, message)
			}
		})
	}
}

func TestValidateArtifactContractsRejectInstallerScripts(t *testing.T) {
	tests := []struct {
		name   string
		method *config.MethodCandidate
	}{
		{name: "http", method: mc("http", nil, map[string]any{"url": "https://example.com/install.sh"})},
		{name: "github", method: mc("github", nil, map[string]any{
			"repo": "owner/repo", "asset": "install-{os}.ps1",
		})},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := &config.Schema{Tools: map[string]*config.Tool{
				"app": tool("app", []*config.MethodCandidate{tt.method}, nil),
			}}
			r := validateMalformedURLs(s)
			if !r.HasErrors() {
				t.Fatalf("expected %s installer script to be rejected", tt.name)
			}
			if !strings.Contains(r.Errors[0].Message, "never executes installer scripts") {
				t.Fatalf("%s diagnostic = %q, want installer-script boundary", tt.name, r.Errors[0].Message)
			}
		})
	}
}

func TestValidateArtifactContractsRejectGitHubInstallerAsset(t *testing.T) {
	s := &config.Schema{Tools: map[string]*config.Tool{
		"app": tool("app", []*config.MethodCandidate{mc("github", nil, map[string]any{
			"repo": "owner/repo", "asset": "tool-{version}.dmg",
		})}, nil),
	}}
	r := validateMalformedURLs(s)
	if !r.HasErrors() {
		t.Fatal("expected github .dmg asset to be rejected")
	}
}

func TestValidateArtifactContractsMSIRequiresMSIArtifact(t *testing.T) {
	s := &config.Schema{Tools: map[string]*config.Tool{
		"app": tool("app", []*config.MethodCandidate{mc("msi", nil, map[string]any{
			"url": "https://example.com/tool.exe", "product_name": "Tool",
		})}, nil),
	}}
	r := validateMalformedURLs(s)
	if !r.HasErrors() {
		t.Fatal("expected msi method to reject non-msi artifact")
	}
}

func TestValidateArtifactContractsValidateAuxiliaryURLs(t *testing.T) {
	s := &config.Schema{Tools: map[string]*config.Tool{
		"app": tool("app", []*config.MethodCandidate{mc("http", nil, map[string]any{
			"url": "https://example.com/tool.tar.gz", "checksum_url": "file:///tmp/checksums.txt",
		})}, nil),
	}}
	r := validateMalformedURLs(s)
	if !r.HasErrors() {
		t.Fatal("expected non-http checksum_url to be rejected")
	}
	if got := r.Errors[0].Field; got != "tools.app.methods[0].checksum_url" {
		t.Fatalf("field = %q, want checksum_url", got)
	}
}

func TestValidateArtifactContractsRequireMethodSpecificArtifactTypes(t *testing.T) {
	tests := []struct {
		kind string
		cfg  map[string]any
		want string
	}{
		{kind: "appimage", cfg: map[string]any{"url": "https://example.com/tool.tar.gz"}, want: ".AppImage"},
		{kind: "android", cfg: map[string]any{"url": "https://example.com/tool.zip"}, want: ".apk"},
		{kind: "appimage", cfg: map[string]any{"repo": "owner/repo", "asset": "tool-{version}.tar.gz"}, want: ".AppImage"},
		{kind: "android", cfg: map[string]any{"repo": "owner/repo", "asset": "tool-{version}.zip"}, want: ".apk"},
	}
	for _, tt := range tests {
		t.Run(tt.kind+"/"+tt.want, func(t *testing.T) {
			s := &config.Schema{Tools: map[string]*config.Tool{
				"app": tool("app", []*config.MethodCandidate{mc(tt.kind, nil, tt.cfg)}, nil),
			}}
			r := validateMalformedURLs(s)
			if !r.HasErrors() {
				t.Fatalf("expected %s artifact type to be rejected", tt.kind)
			}
			if !strings.Contains(r.Errors[0].Message, tt.want) {
				t.Fatalf("diagnostic = %q, want required extension %q", r.Errors[0].Message, tt.want)
			}
		})
	}
}

func TestValidateContainerReferences(t *testing.T) {
	tests := []struct {
		name  string
		cfg   map[string]any
		field string
	}{
		{name: "tag embedded in source", cfg: map[string]any{"manager": "docker", "source": "redis:7"}, field: "source"},
		{name: "digest embedded in source", cfg: map[string]any{"manager": "podman", "source": "ghcr.io/owner/tool@sha256:deadbeef"}, field: "source"},
		{name: "source is URL", cfg: map[string]any{"manager": "docker", "source": "https://ghcr.io/owner/tool"}, field: "source"},
		{name: "invalid tag", cfg: map[string]any{"manager": "docker", "source": "redis", "tag": "team/release"}, field: "tag"},
		{name: "invalid platform", cfg: map[string]any{"manager": "docker", "source": "redis", "platform": "linux"}, field: "platform"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := &config.Schema{Tools: map[string]*config.Tool{
				"app": tool("app", []*config.MethodCandidate{mc("container", nil, tt.cfg)}, nil),
			}}
			r := validateContainerReferences(s)
			if !r.HasErrors() {
				t.Fatal("expected invalid container reference to be rejected")
			}
			if got := r.Errors[0].Field; !strings.HasSuffix(got, "."+tt.field) {
				t.Fatalf("field = %q, want suffix .%s", got, tt.field)
			}
		})
	}
}

func TestSupportsContainerReferenceValidation(t *testing.T) {
	container, ok := methodkind.Lookup("container")
	if !ok {
		t.Fatal("container contract missing")
	}
	if !supportsContainerReferenceValidation(container) {
		t.Fatal("container contract should opt into container reference validation")
	}

	for _, kind := range []string{"native", "choco"} {
		contract, ok := methodkind.Lookup(kind)
		if !ok {
			t.Fatalf("%s contract missing", kind)
		}
		if supportsContainerReferenceValidation(contract) {
			t.Fatalf("%s contract unexpectedly opted into container reference validation", kind)
		}
	}
}

func TestValidateContainerReferencesUsesCapabilityBoundary(t *testing.T) {
	s := &config.Schema{Tools: map[string]*config.Tool{
		"native": tool("native", []*config.MethodCandidate{mc("native", nil, map[string]any{
			"pkg": "demo",
		})}, nil),
		"choco": tool("choco", []*config.MethodCandidate{mc("choco", nil, map[string]any{
			"pkg":    "demo",
			"source": "redis:7",
		})}, nil),
	}}

	if r := validateContainerReferences(s); r.HasErrors() {
		t.Fatalf("non-container capability contracts were subjected to container reference validation: %+v", r.Errors)
	}
}

func TestValidateContainerReferencesAllowsRegistryPort(t *testing.T) {
	s := &config.Schema{Tools: map[string]*config.Tool{
		"app": tool("app", []*config.MethodCandidate{mc("container", nil, map[string]any{
			"manager": "docker", "source": "registry.example:5000/team/tool", "tag": "1.2.3",
		})}, nil),
	}}
	if r := validateContainerReferences(s); r.HasErrors() {
		t.Fatalf("valid registry port rejected: %+v", r.Errors)
	}
}

func TestValidateArtifactContractsRejectUnsupportedArchives(t *testing.T) {
	for _, ext := range []string{".7z", ".rar", ".tar.lz", ".gz", ".xz", ".zst"} {
		t.Run(ext, func(t *testing.T) {
			s := &config.Schema{Tools: map[string]*config.Tool{
				"app": tool("app", []*config.MethodCandidate{mc("http", nil, map[string]any{"url": "https://example.com/tool" + ext})}, nil),
			}}
			r := validateMalformedURLs(s)
			if !r.HasErrors() {
				t.Fatalf("expected unsupported archive %s to be rejected", ext)
			}
			if !strings.Contains(r.Errors[0].Message, "archive extension") {
				t.Fatalf("diagnostic = %q, want archive extension error", r.Errors[0].Message)
			}
		})
	}
}

func TestValidateContainerDigest(t *testing.T) {
	good := "sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	tests := []struct {
		name   string
		config map[string]any
		valid  bool
	}{
		{"valid digest", map[string]any{"manager": "docker", "source": "redis", "digest": good}, true},
		{"bad digest", map[string]any{"manager": "docker", "source": "redis", "digest": "sha256:abcd"}, false},
		{"tag and digest", map[string]any{"manager": "docker", "source": "redis", "tag": "7", "digest": good}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := &config.Schema{Tools: map[string]*config.Tool{"redis": {Name: "redis", Methods: []*config.MethodCandidate{{Kind: "container", Config: tt.config}}}}}
			r := validateContainerReferences(s)
			if tt.valid && len(r.Errors) != 0 {
				t.Fatalf("unexpected errors: %v", r.Errors)
			}
			if !tt.valid && len(r.Errors) == 0 {
				t.Fatal("expected validation error")
			}
		})
	}
}

func TestValidateSourceLikeURLsRejectEmbeddedCredentials(t *testing.T) {
	for _, tc := range []struct{ kind, field string }{
		{"pipx", "index_url"}, {"uv", "index"}, {"choco", "source"},
	} {
		t.Run(tc.kind+"/"+tc.field, func(t *testing.T) {
			s := &config.Schema{Tools: map[string]*config.Tool{"tool": {Name: "tool", Methods: []*config.MethodCandidate{{Kind: tc.kind, Config: map[string]any{"pkg": "tool", tc.field: "https://user:supersecret@example.invalid/simple"}}}}}} // #nosec G101 -- synthetic credential is required to exercise secret/credential handling.
			got := validateMalformedURLs(s)
			if !got.HasErrors() {
				t.Fatal("expected embedded credentials to be rejected")
			}
			if strings.Contains(fmt.Sprint(got.Errors), "supersecret") {
				t.Fatal("validation error leaked credential")
			}
		})
	}
}
