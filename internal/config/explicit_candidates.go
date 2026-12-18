package config

import (
	"fmt"
	"strings"

	"github.com/Khorea1/depengine/internal/methodkind"
)

type candidateIdentity struct{ kind, label string }

func explicitIdentity(raw any, path string, errs *[]string, configAllowed bool) (candidateIdentity, map[string]any, bool) {
	m, ok := raw.(map[string]any)
	if !ok {
		*errs = append(*errs, path+": expected table")
		return candidateIdentity{}, nil, false
	}
	kind, _ := m["kind"].(string)
	label, _ := m["label"].(string)
	if kind == "" || strings.TrimSpace(kind) != kind || strings.ContainsAny(kind, "{}\x00") || !methodkind.IsKnownKind(kind) {
		*errs = append(*errs, path+".kind: expected literal registered kind")
		return candidateIdentity{}, nil, false
	}
	if _, exists := m["label"]; exists && (label == "" || strings.TrimSpace(label) != label || strings.ContainsAny(label, "{}\x00")) {
		*errs = append(*errs, path+".label: expected nonempty literal label")
		return candidateIdentity{}, nil, false
	}
	for key := range m {
		if key != "kind" && key != "label" && (!configAllowed || key != "config") {
			*errs = append(*errs, path+": unsupported field "+key)
		}
	}
	var cfg map[string]any
	if configAllowed {
		cfg, ok = m["config"].(map[string]any)
		if !ok {
			*errs = append(*errs, path+".config: expected table")
			return candidateIdentity{}, nil, false
		}
		validateMethodValue(cfg, path+".config", kind, errs)
		if _, exists := cfg["kind"]; exists {
			*errs = append(*errs, path+".config.kind: use candidate kind")
		}
	}
	return candidateIdentity{kind, label}, cfg, true
}

func validateExplicitCandidates(raw any, path string, errs *[]string, configs bool) {
	list, ok := raw.([]any)
	if !ok {
		*errs = append(*errs, path+": expected array")
		return
	}
	seen := map[candidateIdentity]bool{}
	for i, entry := range list {
		id, _, valid := explicitIdentity(entry, fmt.Sprintf("%s[%d]", path, i), errs, configs)
		if valid {
			if seen[id] {
				*errs = append(*errs, path+": duplicate candidate identity")
			}
			seen[id] = true
		}
	}
}

func parseExplicitCandidates(raw any) []*MethodCandidate {
	list, _ := raw.([]any)
	result := make([]*MethodCandidate, 0, len(list))
	for _, entry := range list {
		var errs []string
		id, cfg, ok := explicitIdentity(entry, "candidate", &errs, true)
		if !ok || len(errs) != 0 {
			continue
		}
		candidate, err := parseMethod(id.kind, cloneAnyMap(cfg))
		if err != nil {
			candidate = &MethodCandidate{Kind: id.kind, Err: err}
		}
		candidate.Label = id.label
		if candidate.Kind == "native" && candidate.Err == nil {
			candidate.presence["Inferred"] = true
		}
		candidate.replaceCandidate = true
		result = append(result, candidate)
	}
	return result
}

func parseClosedCandidates(raw any) []candidateIdentity {
	list, _ := raw.([]any)
	result := make([]candidateIdentity, 0, len(list))
	for _, entry := range list {
		var errs []string
		id, _, ok := explicitIdentity(entry, "candidate", &errs, false)
		if ok {
			result = append(result, id)
		}
	}
	return result
}

func validateCandidateIdentityLiterals(raw any, path string, errs *[]string) {
	list, _ := raw.([]any)
	for i, item := range list {
		entry, _ := item.(map[string]any)
		for _, key := range []string{"kind", "label"} {
			if value, ok := entry[key].(string); ok && strings.ContainsAny(value, "{}") {
				*errs = append(*errs, fmt.Sprintf("%s[%d].%s: placeholders are not allowed", path, i, key))
			}
		}
	}
}

// EmptyCandidateOrder distinguishes an explicit refusal of all strategies
// from a virtual dependency group, including after a layered merge.
func (t *Tool) EmptyCandidateOrder() bool {
	return t != nil && t.hasClosedCandidates && len(t.closedCandidates) == 0
}

// SelectionError is checked before execution, explanation and lock coverage.
// An empty list is valid data but cannot fulfill an installation request.
func (t *Tool) SelectionError() error {
	if t.EmptyCandidateOrder() {
		return fmt.Errorf("tool %q: no strategy allowed by explicit candidate_order (CandidateOrder)", t.Name)
	}
	return t.CandidateOrderError()
}

// CandidateOrderError reports an unresolved closed-order identity.
func (t *Tool) CandidateOrderError() error {
	if t == nil || !t.hasClosedCandidates {
		return nil
	}
	for _, identity := range t.closedCandidates {
		found := false
		for _, candidate := range t.Methods {
			if candidate != nil && candidate.Kind == identity.kind && candidate.Label == identity.label {
				found = true
				break
			}
		}
		if !found {
			return fmt.Errorf("tool %q: candidate_order references an absent candidate", t.Name)
		}
	}
	return nil
}
