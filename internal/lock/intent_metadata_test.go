package lock

import (
	"reflect"
	"testing"

	"github.com/Khorea1/depengine/internal/config"
)

func TestSnapshotIntentMetadataStableLegacyHashes(t *testing.T) {
	schema := &config.Schema{Tools: map[string]*config.Tool{
		"demo": {
			Name: "demo",
			Methods: []*config.MethodCandidate{
				{
					Kind:  "http",
					Label: "mirror-a",
					Sources: []config.Source{{
						Kind: "brew", Name: "core", URL: "https://example.test/core.git", Revision: "abc123",
					}},
				},
				{
					Kind:  "http",
					Label: "mirror-b",
					Sources: []config.Source{{
						Kind: "brew", Name: "extra", URL: "https://example.test/extra.git",
					}},
				},
			},
		},
	}}

	methods, sources, err := SnapshotIntentMetadata(schema)
	if err != nil {
		t.Fatal(err)
	}
	// These are the on-disk hash encodings. The methods hash re-identified
	// every lock when declaration form (explicit vs shorthand-inferred)
	// entered it (dep-1a5 B0); source hashes are unchanged.
	wantMethods := map[string]string{"demo": "5ad644f325182d30ce938cc36bd5ff98e3bc278d4d64e8b7a1dbd58fac08a0a6"}
	wantSources := map[string]string{
		"demo/http/0": "70b5c34b6d7c8a92f5a6e317a47c009e891eda4d9c5f952d5d7ad768f0973f7f",
		"demo/http/1": "ab7a19e3b359ec2a81e3809a107745e8bf71c1b79845964c2677a61622bdbeee",
	}
	if !reflect.DeepEqual(methods, wantMethods) || !reflect.DeepEqual(sources, wantSources) {
		t.Fatalf("legacy metadata changed: methods %v, sources %v", methods, sources)
	}
	if len(sources) != 2 || sources["demo/http/0"] == sources["demo/http/1"] {
		t.Fatalf("same-kind source keys are not distinct: %#v", sources)
	}

	repeatedMethods, repeatedSources, err := SnapshotIntentMetadata(schema)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(methods, repeatedMethods) || !reflect.DeepEqual(sources, repeatedSources) {
		t.Fatalf("metadata changed between calls: methods %#v/%#v sources %#v/%#v", methods, repeatedMethods, sources, repeatedSources)
	}
}
