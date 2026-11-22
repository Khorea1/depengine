package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseCandidateScopedCapabilities(t *testing.T) {
	path := filepath.Join(t.TempDir(), "schema.toml")
	data := `schema_version = 1
[tools]
helper = { dependency_only = true, apt = "software-properties-common" }
[tools.nvim.ppa]
kind = "native"
pkg = "neovim"
requires = ["helper"]
sources = [{ kind = "apt-ppa", name = "ppa:neovim-ppa/stable" }]
`
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	schema, err := ParseProjectSchema(path, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !schema.Tools["helper"].DependencyOnly {
		t.Fatal("dependency_only was not parsed")
	}
	method := schema.Tools["nvim"].Methods[0]
	if len(method.Requires) != 1 || method.Requires[0] != "helper" {
		t.Fatalf("requires = %v", method.Requires)
	}
	if len(method.Sources) != 1 || method.Sources[0].Kind != "apt-ppa" {
		t.Fatalf("sources = %+v", method.Sources)
	}
}

func TestSourceURLOnlyAcceptedWhenAddUsesIt(t *testing.T) {
	for _, tt := range []struct {
		kind    string
		allowed bool
	}{
		{"apt-ppa", false},
		{"dnf-copr", false},
		{"scoop-bucket", true},
		{"brew-tap", true},
	} {
		t.Run(tt.kind, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "schema.toml")
			data := "schema_version = 1\n[tools.demo.native]\npkg = \"demo\"\nsources = [{ kind = \"" + tt.kind + "\", name = \"vendor/tools\", url = \"https://example.test/tools\" }]\n"
			if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
				t.Fatal(err)
			}
			_, err := ParseProjectSchema(path, nil)
			if tt.allowed && err != nil {
				t.Fatalf("ParseProjectSchema() = %v, want accepted URL", err)
			}
			if !tt.allowed && (err == nil || !strings.Contains(err.Error(), "sources[0].url: unsupported")) {
				t.Fatalf("ParseProjectSchema() = %v, want source URL rejection", err)
			}
		})
	}
}

func TestSourceURLRejectsCredentialBearingOrMutableSuffixes(t *testing.T) {
	for _, rawURL := range []string{
		"https://user@example.test/tools.git",
		"https://example.test/tools.git?token=secret",
		"https://example.test/tools.git#branch",
		" https://example.test/tools.git",
	} {
		t.Run(rawURL, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "schema.toml")
			data := "schema_version = 1\n[tools.demo.native]\npkg = \"demo\"\nsources = [{ kind = \"brew-tap\", name = \"vendor/tools\", url = \"" + rawURL + "\" }]\n"
			if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
				t.Fatal(err)
			}
			_, err := ParseProjectSchema(path, nil)
			if err == nil || !strings.Contains(err.Error(), "must be credential-free") {
				t.Fatalf("ParseProjectSchema() error = %v, want persistent source URL rejection", err)
			}
		})
	}
}

func TestParseSourceSecretReferenceRequiresAuthenticatedGitSource(t *testing.T) {
	for _, method := range []string{"native", "custom"} {
		t.Run(method, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "schema.toml")
			kind := ""
			if method == "custom" {
				kind = "kind = \"native\"\n"
			}
			data := "schema_version = 1\n[tools.demo." + method + "]\n" + kind + "pkg = \"demo\"\nsources = [{ kind = \"brew-tap\", name = \"vendor/tools\", url = \"https://example.test/tools\", secret_ref = { provider = \"env\", name = \"CORP_TOKEN\" } }]\n"
			if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
				t.Fatal(err)
			}
			schema, err := ParseProjectSchema(path, nil)
			if err != nil {
				t.Fatal(err)
			}
			ref := schema.Tools["demo"].Methods[0].Sources[0].SecretRef
			if ref == nil || ref.Provider != "env" || ref.Name != "CORP_TOKEN" {
				t.Fatalf("secret reference = %+v", ref)
			}
		})
	}
}

func TestSourceSecretReferenceValidation(t *testing.T) {
	for _, tt := range []struct {
		name string
		kind string
		url  string
		want string
	}{
		{name: "PPA unsupported", kind: "apt-ppa", want: "sources[0].secret_ref: unsupported for source kind apt-ppa"},
		{name: "COPR unsupported", kind: "dnf-copr", want: "sources[0].secret_ref: unsupported for source kind dnf-copr"},
		{name: "Scoop URL required", kind: "scoop-bucket", want: "sources[0].url: required when tools.demo.native.sources[0].secret_ref is set"},
		{name: "Brew URL required", kind: "brew-tap", want: "sources[0].url: required when tools.demo.native.sources[0].secret_ref is set"},
		{name: "userinfo rejected", kind: "brew-tap", url: "https://user@example.test/tools", want: "sources[0].url: secret_ref requires a credential-free HTTPS URL"},
		{name: "query rejected", kind: "scoop-bucket", url: "https://example.test/tools?token=x", want: "sources[0].url: secret_ref requires a credential-free HTTPS URL"},
		{name: "fragment rejected", kind: "brew-tap", url: "https://example.test/tools#section", want: "sources[0].url: secret_ref requires a credential-free HTTPS URL"},
		{name: "HTTP rejected", kind: "scoop-bucket", url: "http://example.test/tools", want: "sources[0].url: secret_ref requires a credential-free HTTPS URL"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "schema.toml")
			urlField := ""
			if tt.url != "" {
				urlField = ", url = \"" + tt.url + "\""
			}
			data := "schema_version = 1\n[tools.demo.native]\npkg = \"demo\"\nsources = [{ kind = \"" + tt.kind + "\", name = \"vendor/tools\"" + urlField + ", secret_ref = { provider = \"env\", name = \"CORP_TOKEN\" } }]\n"
			if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := ParseProjectSchema(path, nil); err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("ParseProjectSchema() error = %v, want containing %q", err, tt.want)
			}
		})
	}

	for _, kind := range []string{"scoop-bucket", "brew-tap"} {
		t.Run(kind+" valid URL", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "schema.toml")
			data := "schema_version = 1\n[tools.demo.native]\npkg = \"demo\"\nsources = [{ kind = \"" + kind + "\", name = \"vendor/tools\", url = \"https://example.test/tools\", secret_ref = { provider = \"env\", name = \"CORP_TOKEN\" } }]\n"
			if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := ParseProjectSchema(path, nil); err != nil {
				t.Fatalf("ParseProjectSchema() = %v, want valid authenticated source", err)
			}
		})
	}
}

func TestSourceSecretReferenceRejectsInvalidFields(t *testing.T) {
	for _, tt := range []struct {
		name string
		ref  string
		want string
	}{
		{"missing provider", `{ name = "TOKEN" }`, "secret_ref.provider"},
		{"empty name", `{ provider = "env", name = "" }`, "secret_ref.name"},
		{"whitespace", `{ provider = " env", name = "TOKEN" }`, "secret_ref.provider"},
		{"unknown field", `{ provider = "env", name = "TOKEN", value = "literal" }`, "secret_ref.value"},
		{"wrong type", `"TOKEN"`, "secret_ref: expected table"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "schema.toml")
			data := "schema_version = 1\n[tools.demo.native]\npkg = \"demo\"\nsources = [{ kind = \"apt-ppa\", name = \"ppa:vendor/stable\", secret_ref = " + tt.ref + " }]\n"
			if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := ParseProjectSchema(path, nil); err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("error = %v, want %q", err, tt.want)
			}
		})
	}
}

func TestParseHTTPSecretReference(t *testing.T) {
	path := filepath.Join(t.TempDir(), "schema.toml")
	data := `schema_version = 1
[tools.demo.http]
url = "https://example.test/demo.tar.gz"
secret_ref = { provider = "env", name = "ARTIFACT_TOKEN" }
checksum = "sha256:auto"
checksum_url = "https://example.test/demo.tar.gz.sha256"
checksum_secret_ref = { provider = "env", name = "CHECKSUM_TOKEN" }
signature_url = "https://example.test/demo.tar.gz.sha256.sig"
signature_secret_ref = { provider = "env", name = "SIGNATURE_TOKEN" }
signing_key = "release-key"
`
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	schema, err := ParseProjectSchema(path, nil)
	if err != nil {
		t.Fatal(err)
	}
	method := schema.Tools["demo"].Methods[0]
	refs := map[string]struct {
		got  *SecretReference
		want SecretReference
	}{
		"artifact":  {method.SecretRef, SecretReference{Provider: "env", Name: "ARTIFACT_TOKEN"}},
		"checksum":  {method.ChecksumSecretRef, SecretReference{Provider: "env", Name: "CHECKSUM_TOKEN"}},
		"signature": {method.SignatureSecretRef, SecretReference{Provider: "env", Name: "SIGNATURE_TOKEN"}},
	}
	for purpose, ref := range refs {
		if ref.got == nil || *ref.got != ref.want {
			t.Fatalf("HTTP %s secret reference = %+v, want %+v", purpose, ref.got, ref.want)
		}
	}
}

func TestParseContainerRegistryCredentialContract(t *testing.T) {
	for _, tc := range []struct {
		name, fields, wantError string
	}{
		{name: "paired", fields: "auth_username = \"ci-user\"\nsecret_ref = { provider = \"env\", name = \"REGISTRY_TOKEN\" }\n"},
		{name: "missing username", fields: "secret_ref = { provider = \"env\", name = \"REGISTRY_TOKEN\" }\n", wantError: "requires auth_username"},
		{name: "missing reference", fields: "auth_username = \"ci-user\"\n", wantError: "requires secret_ref"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "schema.toml")
			data := "schema_version = 1\n[tools.demo.container]\nmanager = \"docker\"\nsource = \"registry.example.test/team/demo\"\n" + tc.fields
			if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
				t.Fatal(err)
			}
			schema, err := ParseProjectSchema(path, nil)
			if tc.wantError != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantError) {
					t.Fatalf("error = %v, want %q", err, tc.wantError)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			method := schema.Tools["demo"].Methods[0]
			if method.Config["auth_username"] != "ci-user" || method.SecretRef == nil || method.SecretRef.Name != "REGISTRY_TOKEN" {
				t.Fatalf("parsed credential fields = %+v, %+v", method.Config, method.SecretRef)
			}
		})
	}
}

func TestParseHTTPBearerReferencesOnDownloadWrappers(t *testing.T) {
	for _, kind := range []string{"appimage", "android", "msi"} {
		t.Run(kind, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "schema.toml")
			artifact := map[string]string{"appimage": "demo.AppImage", "android": "demo.apk", "msi": "demo.msi"}[kind]
			data := "schema_version = 1\n[tools.demo." + kind + "]\nurl = \"https://example.test/" + artifact + "\"\n"
			if kind == "msi" {
				data += "product_name = \"Demo\"\n"
			}
			data += "secret_ref = { provider = \"env\", name = \"ARTIFACT_TOKEN\" }\n" +
				"checksum = \"sha256:auto\"\nchecksum_url = \"https://example.test/" + artifact + ".sha256\"\n" +
				"checksum_secret_ref = { provider = \"env\", name = \"CHECKSUM_TOKEN\" }\n" +
				"signature_url = \"https://example.test/" + artifact + ".sig\"\nsignature_secret_ref = { provider = \"env\", name = \"SIGNATURE_TOKEN\" }\n" +
				"signing_key = \"release-key\"\n"
			if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
				t.Fatal(err)
			}
			schema, err := ParseProjectSchema(path, nil)
			if err != nil {
				t.Fatal(err)
			}
			method := schema.Tools["demo"].Methods[0]
			for field, ref := range map[string]*SecretReference{
				"secret_ref": method.SecretRef, "checksum_secret_ref": method.ChecksumSecretRef, "signature_secret_ref": method.SignatureSecretRef,
			} {
				if ref == nil || ref.Provider != "env" {
					t.Errorf("%s = %+v, want parsed env reference", field, ref)
				}
			}
		})
	}
}

func TestHTTPSidecarSecretReferencesRejectUnsupportedMethod(t *testing.T) {
	for _, field := range []string{"checksum_secret_ref", "signature_secret_ref"} {
		t.Run(field, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "schema.toml")
			data := "schema_version = 1\n[tools.demo.github]\nrepo = \"example/demo\"\nasset = \"demo.tar.gz\"\n" +
				field + " = { provider = \"env\", name = \"TOKEN\" }\n"
			if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := ParseProjectSchema(path, nil); err == nil || !strings.Contains(err.Error(), "field is not supported by method kind github") {
				t.Fatalf("ParseProjectSchema() error = %v, want unsupported %s", err, field)
			}
		})
	}
}

func TestHTTPSecretReferenceRejectsInvalidOrUnsupportedForms(t *testing.T) {
	for _, tt := range []struct {
		name, method, ref, want string
	}{
		{"missing provider", "http", `{ name = "TOKEN" }`, "secret_ref.provider"},
		{"missing name", "http", `{ provider = "env" }`, "secret_ref.name"},
		{"empty provider", "http", `{ provider = "", name = "TOKEN" }`, "secret_ref.provider"},
		{"empty name", "http", `{ provider = "env", name = "" }`, "secret_ref.name"},
		{"surrounding whitespace", "http", `{ provider = "env", name = " TOKEN" }`, "surrounding whitespace"},
		{"NUL", "http", `{ provider = "env", name = "TOKEN\u0000BAD" }`, "NUL"},
		{"unknown field", "http", `{ provider = "env", name = "TOKEN", value = "literal" }`, "secret_ref.value"},
		{"wrong type", "http", `"TOKEN"`, "secret_ref: expected table"},
		{"unsupported method", "native", `{ provider = "env", name = "TOKEN" }`, "field is not supported by method kind native"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "schema.toml")
			data := "schema_version = 1\n[tools.demo." + tt.method + "]\n"
			if tt.method == "http" {
				data += "url = \"https://example.test/demo.tar.gz\"\n"
			} else {
				data += "repo = \"example/demo\"\nasset = \"demo.tar.gz\"\n"
			}
			data += "secret_ref = " + tt.ref + "\n"
			if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := ParseProjectSchema(path, nil); err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("ParseProjectSchema() error = %v, want %q", err, tt.want)
			}
		})
	}
}

func TestParseGitHubSecretReference(t *testing.T) {
	path := filepath.Join(t.TempDir(), "schema.toml")
	data := `schema_version = 1
[tools.demo.github]
repo = "example/private"
asset = "demo.tar.gz"
secret_ref = { provider = "env", name = "GITHUB_TOKEN" }
`
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	schema, err := ParseProjectSchema(path, nil)
	if err != nil {
		t.Fatal(err)
	}
	ref := schema.Tools["demo"].Methods[0].SecretRef
	if ref == nil || ref.Provider != "env" || ref.Name != "GITHUB_TOKEN" {
		t.Fatalf("GitHub secret ref = %+v, want env:GITHUB_TOKEN", ref)
	}
}

func TestParseGitSecretReference(t *testing.T) {
	path := filepath.Join(t.TempDir(), "schema.toml")
	data := `schema_version = 1
[tools.demo.git]
url = "https://example.test/private.git"
secret_ref = { provider = "env", name = "PRIVATE_GIT_TOKEN" }
`
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	schema, err := ParseProjectSchema(path, nil)
	if err != nil {
		t.Fatal(err)
	}
	ref := schema.Tools["demo"].Methods[0].SecretRef
	if ref == nil || ref.Provider != "env" || ref.Name != "PRIVATE_GIT_TOKEN" {
		t.Fatalf("Git secret ref = %+v, want env:PRIVATE_GIT_TOKEN", ref)
	}
}

func TestParseCargoGitSecretReference(t *testing.T) {
	path := filepath.Join(t.TempDir(), "schema.toml")
	data := `schema_version = 1
[tools.demo.cargo]
pkg = "demo"
git = "https://example.test/private.git"
secret_ref = { provider = "env", name = "CARGO_TOKEN" }
`
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	schema, err := ParseProjectSchema(path, nil)
	if err != nil {
		t.Fatal(err)
	}
	ref := schema.Tools["demo"].Methods[0].SecretRef
	if ref == nil || ref.Provider != "env" || ref.Name != "CARGO_TOKEN" {
		t.Fatalf("Cargo secret ref = %+v, want env:CARGO_TOKEN", ref)
	}
}

func TestParseArtifactAndTypedOptions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "schema.toml")
	data := `schema_version = 1
[tools]
nvim = { method_only = ["github"], github = { repo = "neovim/neovim", asset = "nvim-{os_any}-{arch_any}.tar.gz", strip_components = 1, extract_to = "~/.local/opt/nvim", entrypoints = { nvim = "bin/nvim" }, link_dir = "~/.local/bin" } }
snapvim = { snap = { pkg = "nvim", confinement = "classic", channel = "beta" } }
chocovim = { choco = { pkg = "neovim", prerelease = true } }
`
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ParseProjectSchema(path, nil); err != nil {
		t.Fatal(err)
	}
}

func TestArtifactIntegrityOptionsRejectIgnoredFields(t *testing.T) {
	literal := "sha256:" + strings.Repeat("0", 64)
	tests := []struct {
		name   string
		fields string
		want   string
	}{
		{name: "empty checksum", fields: `checksum = ""`, want: "checksum: must not be empty"},
		{name: "checksum URL without auto checksum", fields: `checksum_url = "https://example.test/SHA256SUMS"`, want: `checksum_url: requires checksum = "<algorithm>:auto"`},
		{name: "checksum URL with literal checksum", fields: `checksum = "` + literal + `"
checksum_url = "https://example.test/SHA256SUMS"`, want: `checksum_url: requires checksum = "<algorithm>:auto"`},
		{name: "checksum format with literal checksum", fields: `checksum = "` + literal + `"
checksum_file_format = "raw"`, want: `checksum_file_format: requires checksum = "<algorithm>:auto"`},
		{name: "signature URL with literal checksum", fields: `checksum = "` + literal + `"
signature_url = "https://example.test/SHA256SUMS.sig"`, want: `signature_url: requires checksum = "<algorithm>:auto"`},
		{name: "signing key without signature", fields: `checksum = "sha256:auto"
signing_key = "ABCD1234"`, want: "signing_key: requires signature_url"},
		{name: "empty checksum URL", fields: `checksum = "sha256:auto"
checksum_url = ""`, want: "checksum_url: must not be empty"},
		{name: "empty signature URL", fields: `checksum = "sha256:auto"
signature_url = ""`, want: "signature_url: must not be empty"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "schema.toml")
			data := "schema_version = 1\n[tools.demo.http]\nurl = \"https://example.test/demo.tar.gz\"\n" + tt.fields + "\n"
			if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := ParseProjectSchema(path, nil); err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("ParseProjectSchema() = %v, want %q", err, tt.want)
			}
		})
	}
}

func TestArtifactIntegrityOptionsAcceptAutoChecksumSidecars(t *testing.T) {
	path := filepath.Join(t.TempDir(), "schema.toml")
	data := `schema_version = 1
[tools.demo.http]
url = "https://example.test/demo.tar.gz"
checksum = "sha256:auto"
checksum_url = "https://example.test/SHA256SUMS"
checksum_file_format = "sha256sum"
signature_url = "https://example.test/SHA256SUMS.sig"
signing_key = "ABCD1234"
`
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ParseProjectSchema(path, nil); err != nil {
		t.Fatalf("ParseProjectSchema() = %v, want accepted auto-checksum sidecars", err)
	}
}

func TestHTTPGoVersionSourceValidation(t *testing.T) {
	base := `schema_version = 1
[tools.golang.http]
url = "https://go.dev/dl/go{version}.linux-amd64.tar.gz"
version_source = "go-json"
version = "1.27"
checksum = "sha256:auto"
checksum_url = "https://go.dev/dl/?mode=json&include=all"
checksum_file_format = "json"
`
	for _, tc := range []struct {
		name string
		body string
		want string
	}{
		{"valid stable line", base, ""},
		{"valid latest", strings.Replace(base, `version = "1.27"`, `version = "latest"`, 1), ""},
		{"valid exact", strings.Replace(base, `version = "1.27"`, `version = "1.27.0"`, 1), ""},
		{"reject prerelease", strings.Replace(base, `version = "1.27"`, `version = "1.28rc1"`, 1), "requires latest"},
		{"reject prefixed version", strings.Replace(base, `version = "1.27"`, `version = "go1.27.4"`, 1), "requires latest"},
		{"reject wrong checksum format", strings.Replace(base, `checksum_file_format = "json"`, `checksum_file_format = "raw"`, 1), "requires checksum"},
		{"reject missing version placeholder", strings.Replace(base, "go{version}.linux", "go1.27.linux", 1), "requires {version}"},
		{"reject no version", strings.Replace(base, `version = "1.27"`+"\n", "", 1), "requires version"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "schema.toml")
			if err := os.WriteFile(path, []byte(tc.body), 0o600); err != nil {
				t.Fatal(err)
			}
			_, err := ParseProjectSchema(path, nil)
			if tc.want == "" && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)) {
				t.Fatalf("error %v, wanted %q", err, tc.want)
			}
		})
	}
}
