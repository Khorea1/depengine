package validate

import (
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/Khorea1/depengine/internal/artifact"
	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/containerref"
	"github.com/Khorea1/depengine/internal/graph"
	"github.com/Khorea1/depengine/internal/methodkind"
	"github.com/Khorea1/depengine/internal/platform"
)

// validateCycles detects dependency cycles using graph.Sort.
func validateCycles(s *config.Schema) *Result {
	r := &Result{}

	_, err := graph.Sort(toolsWithConditionalDependencies(s.Tools))
	if err != nil {
		var cycleErr *graph.CycleError
		if errors.As(err, &cycleErr) {
			r.Add(ValidationError{
				Code:    ErrCycle,
				Field:   "tools",
				Message: fmt.Sprintf("dependency cycle detected: %s", strings.Join(cycleErr.Cycle, " → ")),
			})
		}
	}

	return r
}

// validateDanglingReferences checks that tools listed in requires actually
// exist in the schema.
func validateDanglingReferences(s *config.Schema) *Result {
	r := &Result{}

	for toolName, tool := range s.Tools {
		deps := append([]string(nil), tool.GraphDependencies()...)
		for _, method := range tool.Methods {
			deps = append(deps, method.Requires...)
		}
		for _, dep := range deps {
			if _, ok := s.Tools[dep]; !ok {
				r.Add(ValidationError{
					Code:    ErrDanglingRef,
					Field:   fieldPath(toolName, -1, "requires"),
					Message: fmt.Sprintf("tool %q requires %q, but %q is not defined in [tools]", toolName, dep, dep),
				})
			}
		}
	}

	return r
}

func toolsWithConditionalDependencies(tools map[string]*config.Tool) map[string]*config.Tool {
	out := make(map[string]*config.Tool, len(tools))
	for name, tool := range tools {
		clone := tool.WithGraphDependencies(tool.GraphDependencies())
		seen := make(map[string]bool, len(clone.Requires))
		for _, dep := range clone.Requires {
			seen[dep] = true
		}
		for _, method := range tool.Methods {
			for _, dep := range method.Requires {
				if !seen[dep] {
					clone.Requires = append(clone.Requires, dep)
					seen[dep] = true
				}
			}
		}
		out[name] = clone
	}
	return out
}

// validateMalformedURLs applies the artifact contract for every download-backed
// method, then validates non-artifact URL fields classified as source identity.
// Keeping these decisions on methodkind.Contract prevents validate and runtime
// adapters from drifting on supported schemes and installer formats.
func validateMalformedURLs(s *config.Schema) *Result {
	r := &Result{}

	for toolName, tool := range s.Tools {
		for i, mc := range tool.Methods {
			validateSourceLikeURLs(toolName, i, mc, r)
			contract, ok := methodkind.Lookup(mc.Kind)
			if !ok {
				continue
			}
			if contract.Artifact != nil {
				validateArtifactContract(toolName, i, mc, contract.Artifact, r)
				continue
			}
			urlField, ok := contract.Fields["url"]
			if !ok || urlField.Semantic != methodkind.SemanticSourceIdentity {
				continue
			}
			urlStr, _ := mc.Config["url"].(string)
			if urlStr == "" {
				continue
			}
			checkURL := config.PlaceholderRe.ReplaceAllString(urlStr, "_")
			if err := artifact.ValidateURL(checkURL, []string{"http", "https", "ssh", "git"}); err != nil {
				r.Add(ValidationError{Code: ErrMalformedURL, Field: fieldPath(toolName, i, "url"), Message: fmt.Sprintf("%s: %v", mc.Kind, err)})
			}
		}
	}

	return r
}

func validateSourceLikeURLs(toolName string, methodIdx int, mc *config.MethodCandidate, r *Result) {
	for _, field := range []string{"source", "registry", "remote", "index", "index_url"} {
		raw, _ := mc.Config[field].(string)
		if raw == "" || !strings.Contains(raw, "://") {
			continue
		}
		checkURL := config.PlaceholderRe.ReplaceAllString(raw, "_")
		if err := artifact.ValidateURL(checkURL, []string{"http", "https"}); err != nil {
			r.Add(ValidationError{Code: ErrMalformedURL, Field: fieldPath(toolName, methodIdx, field), Message: fmt.Sprintf("%s: %v", mc.Kind, err)})
		}
	}
}

func validateArtifactContract(toolName string, methodIdx int, mc *config.MethodCandidate, contract *artifact.Contract, r *Result) {
	allowedForbiddenExtensions := []string(nil)
	if portableExecutableEnabled(mc) {
		if !validPortableExecutableConfig(mc, contract.ArtifactFields) {
			r.Add(ValidationError{Code: ErrInvalidValue, Field: fieldPath(toolName, methodIdx, "portable_executable"), Message: "portable_executable requires a .exe artifact, binary ending in .exe, and when.os = [\"windows\"]"})
		} else {
			allowedForbiddenExtensions = []string{".exe"}
		}
	}
	validateAuthenticatedArtifactURLs(toolName, methodIdx, mc, r)
	for _, field := range contract.URLFields {
		raw, _ := mc.Config[field].(string)
		if raw == "" {
			continue
		}
		checkURL := config.PlaceholderRe.ReplaceAllString(raw, "_")
		if err := artifact.ValidateURL(checkURL, contract.AllowedSchemes); err != nil {
			r.Add(ValidationError{Code: ErrMalformedURL, Field: fieldPath(toolName, methodIdx, field), Message: fmt.Sprintf("%s: %v", mc.Kind, err)})
		}
	}

	// signing_key is either an opaque fingerprint or a URL. When it is a URL,
	// validate it with the same credential-safe URL contract while retaining
	// file:// support for local public-key files.
	if signingKey, _ := mc.Config["signing_key"].(string); strings.Contains(signingKey, "://") {
		checkURL := config.PlaceholderRe.ReplaceAllString(signingKey, "_")
		if err := artifact.ValidateURL(checkURL, []string{"http", "https", "file"}); err != nil {
			r.Add(ValidationError{Code: ErrMalformedURL, Field: fieldPath(toolName, methodIdx, "signing_key"), Message: fmt.Sprintf("%s: %v", mc.Kind, err)})
		}
	}

	for _, field := range contract.ArtifactFields {
		raw, _ := mc.Config[field].(string)
		if raw == "" {
			continue
		}
		if err := contract.ValidateArtifactAllowing(raw, allowedForbiddenExtensions); err != nil {
			message := fmt.Sprintf("%s: %v", mc.Kind, err)
			var forbidden *artifact.ForbiddenExtensionError
			if errors.As(err, &forbidden) {
				message = fmt.Sprintf("%s method does not support platform installer artifact %s", mc.Kind, forbidden.Extension)
				if forbidden.Extension == ".msi" {
					message += "; use the msi method"
				} else {
					message += "; no dedicated installer method is available for this format"
				}
			}
			r.Add(ValidationError{Code: ErrInvalidValue, Field: fieldPath(toolName, methodIdx, field), Message: message})
		}
	}
}
func portableExecutableEnabled(mc *config.MethodCandidate) bool {
	value, _ := mc.Config["portable_executable"].(bool)
	return value
}

func validPortableExecutableConfig(mc *config.MethodCandidate, artifactFields []string) bool {
	if mc == nil || mc.Config == nil {
		return false
	}
	binary, _ := mc.Config["binary"].(string)
	if len(mc.Distributions) == 0 {
		return conditionTargetsOnlyWindows(mc.When) && strings.HasSuffix(strings.ToLower(binary), ".exe") && configArtifactIsExe(mc.Config, artifactFields)
	}
	// A shared GitHub method can provide a Windows-only executable distribution
	// alongside archive distributions for other hosts. Validate the effective
	// Windows selector (including inherited base fields), not the common selector.
	windowsDistribution := false
	for i := range mc.Distributions {
		d := &mc.Distributions[i]
		if !conditionTargetsOnlyWindows(d.When) {
			continue
		}
		windowsDistribution = true
		effectiveBinary := binary
		if d.HasBinary {
			effectiveBinary = d.Binary
		}
		if !strings.HasSuffix(strings.ToLower(effectiveBinary), ".exe") {
			return false
		}
		effective := make(map[string]any, len(mc.Config))
		for key, value := range mc.Config {
			effective[key] = value
		}
		if d.HasAsset {
			if d.Asset.Regex != "" {
				effective["asset"] = map[string]any{"regex": d.Asset.Regex}
			} else {
				effective["asset"] = d.Asset.Template
			}
		}
		if !configArtifactIsExe(effective, artifactFields) {
			return false
		}
	}
	return windowsDistribution
}

func conditionTargetsOnlyWindows(when *config.Condition) bool {
	return when != nil && len(when.OS) == 1 && strings.EqualFold(when.OS[0], "windows")
}

func configArtifactIsExe(values map[string]any, artifactFields []string) bool {
	for _, field := range artifactFields {
		switch value := values[field].(type) {
		case string:
			if artifact.Extension(value, []string{".exe"}) == ".exe" {
				return true
			}
		case map[string]any:
			regex, _ := value["regex"].(string)
			if strings.HasSuffix(strings.ToLower(regex), `\.exe$`) {
				return true
			}
		}
	}
	return false
}

func validateAuthenticatedArtifactURLs(toolName string, methodIdx int, mc *config.MethodCandidate, r *Result) {
	checks := []struct {
		ref   *config.SecretReference
		field string
	}{
		{ref: mc.SecretRef, field: "url"},
		{ref: mc.ChecksumSecretRef, field: "checksum_url"},
		{ref: mc.SignatureSecretRef, field: "signature_url"},
	}
	for _, check := range checks {
		if check.ref == nil {
			continue
		}
		raw, _ := mc.Config[check.field].(string)
		if raw == "" {
			// repo+asset primary URLs are resolved later and are rechecked by
			// the authenticated downloader at the runtime boundary.
			continue
		}
		checkURL := config.PlaceholderRe.ReplaceAllString(raw, "_")
		if err := artifact.ValidateAuthenticatedURL(checkURL); err != nil {
			r.Add(ValidationError{
				Code:    ErrInvalidValue,
				Field:   fieldPath(toolName, methodIdx, check.field),
				Message: fmt.Sprintf("%s: authenticated %s: %v", mc.Kind, check.field, err),
			})
		}
	}
}

func validateUnknownDistroFamily(s *config.Schema) *Result {
	r := &Result{}

	for toolName, tool := range s.Tools {
		for i, mc := range tool.Methods {
			if mc.When == nil {
				continue
			}
			for _, condition := range []struct {
				field    string
				families []string
			}{
				{"when.distro_family", mc.When.DistroFamily},
				{"when.distro_family_not", mc.When.DistroFamilyNot},
			} {
				for _, family := range condition.families {
					if !knownDistroFamilies[platform.NormalizeFamily(family)] {
						r.Add(ValidationError{
							Code:    WarnUnknownDistroFamily,
							Field:   fieldPath(toolName, i, condition.field),
							Message: fmt.Sprintf("unknown distro family %q (expected one of: %s)", family, knownDistroFamilyList()),
						})
					}
				}
			}
		}
	}

	return r
}

// knownDistroFamilyList returns a comma-separated sorted list of known families.
func knownDistroFamilyList() string {
	families := make([]string, 0, len(knownDistroFamilies))
	for f := range knownDistroFamilies {
		families = append(families, f)
	}
	sort.Strings(families)
	return strings.Join(families, ", ")
}

// validateSignatureSecurity rejects detached-signature configuration without
// an explicit signer identity. Signature verification must never fall back to
// an ambient GPG keyring.
func validateSignatureSecurity(s *config.Schema) *Result {
	r := &Result{}
	for toolName, tool := range s.Tools {
		for i, mc := range tool.Methods {
			sigURL, _ := mc.Config["signature_url"].(string)
			signingKey, _ := mc.Config["signing_key"].(string)
			if sigURL != "" && strings.TrimSpace(signingKey) == "" {
				r.Add(ValidationError{
					Code:    ErrInvalidValue,
					Field:   fieldPath(toolName, i, "signing_key"),
					Message: "signature_url requires signing_key to authenticate the signer",
				})
			}
		}
	}
	return r
}

// supportsContainerReferenceValidation recognizes contracts whose declared
// capabilities and fields use the canonical source + tag/digest container model.
func supportsContainerReferenceValidation(contract *methodkind.Contract) bool {
	if contract == nil || !contract.Supports(methodkind.CapabilityImmutableIdentity|methodkind.CapabilityMutableTag) {
		return false
	}
	for _, field := range []string{"source", "tag", "digest", "platform"} {
		if _, ok := contract.Fields[field]; !ok {
			return false
		}
	}
	return true
}

// validateContainerReferences rejects identities that cannot be represented by
// the capability-declared canonical container reference model.
func validateContainerReferences(s *config.Schema) *Result {
	r := &Result{}
	for toolName, tool := range s.Tools {
		for i, mc := range tool.Methods {
			contract, ok := methodkind.Lookup(mc.Kind)
			if !ok || !supportsContainerReferenceValidation(contract) {
				continue
			}
			if source, _ := mc.Config["source"].(string); source != "" {
				if err := containerref.ValidateRepository(source); err != nil {
					r.Add(ValidationError{Code: ErrInvalidValue, Field: fieldPath(toolName, i, "source"), Message: err.Error()})
				}
			}
			tag, _ := mc.Config["tag"].(string)
			digest, _ := mc.Config["digest"].(string)
			if tag != "" {
				if err := containerref.ValidateTag(tag); err != nil {
					r.Add(ValidationError{Code: ErrInvalidValue, Field: fieldPath(toolName, i, "tag"), Message: err.Error()})
				}
			}
			if digest != "" {
				if err := containerref.ValidateDigest(digest); err != nil {
					r.Add(ValidationError{Code: ErrInvalidValue, Field: fieldPath(toolName, i, "digest"), Message: err.Error()})
				}
			}
			if tag != "" && digest != "" {
				r.Add(ValidationError{Code: ErrInvalidValue, Field: fieldPath(toolName, i, "digest"), Message: "container tag and digest are mutually exclusive"})
			}
			if platform, _ := mc.Config["platform"].(string); platform != "" {
				if _, err := containerref.NormalizePlatform(platform); err != nil {
					r.Add(ValidationError{Code: ErrInvalidValue, Field: fieldPath(toolName, i, "platform"), Message: err.Error()})
				}
			}
		}
	}
	return r
}
