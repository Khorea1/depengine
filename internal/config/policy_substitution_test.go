package config_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/methodkind"
	"github.com/Khorea1/depengine/internal/validate"
)

// B0 policy substitution edges (dep-1a5): a closed order substitutes
// legacy policy below it; a same-layer
// combination stays a validation error; touching a tool without
// declaring policy inherits the lower policy untouched.

func policyLayer(t *testing.T, body string) *config.Schema {
	t.Helper()
	schema, err := config.ParseProjectSchemaBytes("layer.toml", []byte(body), nil)
	if err != nil {
		t.Fatal(err)
	}
	return schema
}

func lastProvenance(t *testing.T, schema *config.Schema, tool, field string) config.FieldSource {
	t.Helper()
	var found *config.FieldSource
	for i := range schema.Provenance[tool] {
		if schema.Provenance[tool][i].Field == field {
			found = &schema.Provenance[tool][i]
		}
	}
	if found == nil {
		t.Fatalf("no %s provenance for %s: %+v", field, tool, schema.Provenance[tool])
	}
	return *found
}

func TestPolicySubstitutionMethodPrefer(t *testing.T) {
	lower := policyLayer(t, "schema_version=1\n[tools.probe]\nmethod_prefer=[\"cargo\"]\nnative={pkg=\"probe\"}\ncargo={pkg=\"probe\"}\n")
	upper := policyLayer(t, "schema_version=1\n[tools.probe]\ncandidate_order=[{kind=\"native\"}]\n")
	merged := config.MergeLayersWithProvenance(lower, upper)
	tool := merged.Tools["probe"]
	if len(tool.MethodPrefer) != 0 || !tool.HasClosedCandidateOrder() {
		t.Fatalf("merged = prefer %v closed %v, want prefer substituted", tool.MethodPrefer, tool.HasClosedCandidateOrder())
	}
	entry := lastProvenance(t, merged, "probe", "MethodPrefer")
	if entry.Source != config.LayerSchema || !slices.Contains(entry.Overridden, config.LayerManifest) {
		t.Fatalf("MethodPrefer provenance = %+v, want schema overriding manifest", entry)
	}
	if result := validate.ValidateSchema(merged, methodkind.KnownKinds()); result.HasErrors() {
		t.Fatalf("validation errors: %v", result.Errors)
	}
}

func TestPolicySubstitutionSameLayerConflictStaysInvalid(t *testing.T) {
	// Parse itself may refuse the combination; either way it must not
	// become valid through substitution.
	schema, err := config.ParseProjectSchemaBytes("layer.toml", []byte(
		"schema_version=1\n[tools.probe]\nmethod_only=[\"native\"]\nnative={pkg=\"probe\"}\ncandidate_order=[{kind=\"native\"}]\n"), nil)
	if err != nil {
		if !strings.Contains(err.Error(), "candidate_order") {
			t.Fatalf("parse err = %v, want candidate_order conflict", err)
		}
		return
	}
	result := validate.ValidateSchema(schema, methodkind.KnownKinds())
	if !result.HasErrors() {
		t.Fatal("same-layer candidate_order + method_only validated clean")
	}
}

func TestPolicyInheritanceWithoutDeclaration(t *testing.T) {
	lower := policyLayer(t, "schema_version=1\n[tools.probe]\ncandidates=[{kind=\"native\",config={pkg=\"probe\"}}]\ncandidate_order=[{kind=\"native\"}]\n")
	upper := policyLayer(t, "schema_version=1\n[tools.probe]\ntags=[\"dev\"]\n")
	tool := config.MergeLayers(lower, upper).Tools["probe"]
	if !tool.HasClosedCandidateOrder() {
		t.Fatal("touching the tool without policy dropped the inherited closed order")
	}
	lowerLegacy := policyLayer(t, "schema_version=1\n[tools.probe]\nmethod_only=[\"native\"]\nnative={pkg=\"probe\"}\n")
	tool = config.MergeLayers(lowerLegacy, upper).Tools["probe"]
	if !slices.Equal(tool.MethodOnly, []string{"native"}) {
		t.Fatalf("method_only = %v, want inherited", tool.MethodOnly)
	}
}

func TestPolicySubstitutionThreeLayers(t *testing.T) {
	catalog := policyLayer(t, "schema_version=1\n[tools.probe]\nmethod_only=[\"native\",\"cargo\"]\nnative={pkg=\"probe\"}\ncargo={pkg=\"probe\"}\n")
	manifest := policyLayer(t, "schema_version=1\n[tools.probe]\nmethod_only=[\"cargo\"]\n")
	schema := policyLayer(t, "schema_version=1\n[tools.probe]\ncandidate_order=[{kind=\"native\"}]\n")
	merged := config.MergeLayersWithProvenance(catalog, manifest, schema)
	tool := merged.Tools["probe"]
	if len(tool.MethodOnly) != 0 || !tool.HasClosedCandidateOrder() {
		t.Fatalf("merged = only %v closed %v", tool.MethodOnly, tool.HasClosedCandidateOrder())
	}
	entry := lastProvenance(t, merged, "probe", "MethodOnly")
	if entry.Source != config.LayerSchema ||
		!slices.Contains(entry.Overridden, config.LayerCatalog) ||
		!slices.Contains(entry.Overridden, config.LayerManifest) {
		t.Fatalf("MethodOnly provenance = %+v, want schema overriding catalog+manifest", entry)
	}
}

// The reverse direction is deliberately not substituted: legacy policy
// above a closed order keeps the combination validation rejects.
// Dropping the order there would break migrate-preview identity, which
// promises a migrated manifest merged under a project method_only is
// provenance-identical to the unmigrated merge
// (TestMigratePreviewManifestLayerComparison).
func TestPolicyLegacyOverClosedStaysConflict(t *testing.T) {
	lower := policyLayer(t, "schema_version=1\n[tools.probe]\ncandidates=[{kind=\"native\",config={pkg=\"probe\"}},{kind=\"cargo\",config={pkg=\"probe\"}}]\ncandidate_order=[{kind=\"cargo\"}]\n")
	upper := policyLayer(t, "schema_version=1\n[tools.probe]\nmethod_only=[\"native\"]\n")
	merged := config.MergeLayers(lower, upper)
	tool := merged.Tools["probe"]
	if !tool.HasClosedCandidateOrder() || !slices.Equal(tool.MethodOnly, []string{"native"}) {
		t.Fatalf("merged = closed %v only %v, want both kept for validation", tool.HasClosedCandidateOrder(), tool.MethodOnly)
	}
	if result := validate.ValidateSchema(merged, methodkind.KnownKinds()); !result.HasErrors() {
		t.Fatal("legacy policy over closed order validated clean")
	}
}
