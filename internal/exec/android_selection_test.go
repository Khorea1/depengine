package exec

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/platform"
)

func TestAndroidExclusiveSelection(t *testing.T) {
	for _, raw := range []string{`{}`, `{"is_android":null}`, `{"is_android":true}`, `{"is_android":false}`} {
		t.Run(raw, func(t *testing.T) {
			var f platform.Facts
			if err := json.Unmarshal([]byte(raw), &f); err != nil {
				t.Fatal(err)
			}
			ex := New()
			WithFacts(&f)(ex)
			for _, want := range []bool{false, true} {
				guard := &config.Condition{IsAndroid: &want}
				m := &config.MethodCandidate{Kind: "native", When: guard, Config: map[string]any{"pkg": "demo"}}
				tool := &config.Tool{Name: "demo", Methods: []*config.MethodCandidate{m}}
				applies, err := ex.LockToolApplies(tool, "debian")
				if raw == "{}" || strings.Contains(raw, "null") {
					if applies || err == nil || !strings.Contains(err.Error(), "is_android") {
						t.Fatalf("guard %v: applies=%v, err=%v", want, applies, err)
					}
					attempts := ex.ExplainTool(t.Context(), tool, "debian")
					if len(attempts) != 1 || attempts[0].Status != "failed" || !strings.Contains(attempts[0].Error, "is_android") {
						t.Fatalf("why: %+v", attempts)
					}
					if check, err := ex.CheckDesiredState(t.Context(), tool, "debian", false); err != nil || !strings.Contains(check.Verification.Detail, "is_android") {
						t.Fatalf("check: %+v, %v", check, err)
					}
					tool.Methods = append(tool.Methods, &config.MethodCandidate{Kind: "go", Config: map[string]any{"pkg": "example.org/demo"}})
					if decision := ex.TargetDecision(tool, "debian"); decision.Err == nil || decision.Applies {
						t.Fatalf("fallback hid unknown: %+v", decision)
					}
				} else if err != nil || applies != (want == strings.Contains(raw, "true")) {
					t.Fatalf("guard %v: applies=%v, err=%v", want, applies, err)
				}
			}
		})
	}
}
