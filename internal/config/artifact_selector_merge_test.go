package config

import "testing"

func httpMethodConfig(config map[string]any) *MethodCandidate {
	return &MethodCandidate{Kind: "http", Label: "linux-x64", Config: config}
}

// A higher layer that repoints a method at a different artifact cannot inherit
// the previous artifact's version selector or integrity metadata: the result is
// valid in neither layer (a concrete URL with a templated version source, or a
// template with a concrete checksum).
func TestMergeMethodConfigsDropsSelectorsTiedToReplacedURL(t *testing.T) {
	lower := httpMethodConfig(map[string]any{
		"url":                  "https://example.invalid/go{version}.linux-amd64.tar.gz",
		"version":              "latest",
		"version_source":       "go-json",
		"checksum":             "sha256:auto",
		"checksum_url":         "https://example.invalid/SHA256SUMS",
		"checksum_file_format": "json",
		"signature_url":        "https://example.invalid/app.sig",
		"signing_key":          "deadbeef",
		"scope":                "user",
	})
	upper := httpMethodConfig(map[string]any{
		"url": "https://example.invalid/go1.27.4.linux-amd64.tar.gz",
	})

	merged := mergeMethodConfigs(lower, upper, nil)

	if got := merged.Config["url"]; got != "https://example.invalid/go1.27.4.linux-amd64.tar.gz" {
		t.Fatalf("url = %v, want the higher layer's concrete URL", got)
	}
	for _, key := range artifactSelectorKeys {
		if _, ok := merged.Config[key]; ok {
			t.Errorf("%q survived a URL replacement and now describes a different artifact", key)
		}
	}
	if got := merged.Config["scope"]; got != "user" {
		t.Errorf("scope = %v, want the inherited non-selector value", got)
	}
}

func TestMergeMethodConfigsKeepsSelectorsTheHigherLayerRedeclares(t *testing.T) {
	lower := httpMethodConfig(map[string]any{
		"url":            "https://example.invalid/go{version}.tar.gz",
		"version_source": "go-json",
		"checksum":       "sha256:auto",
	})
	upper := httpMethodConfig(map[string]any{
		"url":      "https://example.invalid/pinned.tar.gz",
		"checksum": "sha256:0123456789abcdef",
	})

	merged := mergeMethodConfigs(lower, upper, nil)

	if got := merged.Config["checksum"]; got != "sha256:0123456789abcdef" {
		t.Errorf("checksum = %v, want the redeclared value", got)
	}
	if _, ok := merged.Config["version_source"]; ok {
		t.Error("version_source was not redeclared and must not be inherited")
	}
}

// An unchanged URL still describes the same artifact, so inherited selectors
// remain valid and must survive a partial override such as scope.
func TestMergeMethodConfigsKeepsSelectorsWhenURLIsUnchanged(t *testing.T) {
	lower := httpMethodConfig(map[string]any{
		"url":            "https://example.invalid/app.tar.gz",
		"version_source": "go-json",
		"checksum":       "sha256:auto",
	})
	upper := httpMethodConfig(map[string]any{
		"url":   "https://example.invalid/app.tar.gz",
		"scope": "system",
	})

	merged := mergeMethodConfigs(lower, upper, nil)

	if got := merged.Config["checksum"]; got != "sha256:auto" {
		t.Errorf("checksum = %v, want the inherited value", got)
	}
	if got := merged.Config["version_source"]; got != "go-json" {
		t.Errorf("version_source = %v, want the inherited value", got)
	}
	if got := merged.Config["scope"]; got != "system" {
		t.Errorf("scope = %v, want the higher layer's value", got)
	}
}
