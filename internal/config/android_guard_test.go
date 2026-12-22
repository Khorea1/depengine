package config

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/Khorea1/depengine/internal/platform"
)

func TestAndroidGuardMatrix(t *testing.T) {
	guard := &Condition{TargetFamily: []string{"unix"}, DistroFamilyNot: []string{"openwrt"}, IsAndroid: new(false)}
	for _, host := range []struct{ id, version, family, clan string }{
		{"debian", "13", "unix", "debian"},
		{"openwrt", "24.10", "unix", "opkg"},
		{"openwrt", "25.12", "unix", "openwrt"},
		{"", "", "unix", "unknown"},
		{"windows", "", "windows", "windows"},
	} {
		for _, input := range []struct{ raw, value string }{
			{`{}`, "unknown"},
			{`{"is_android":null}`, "unknown"},
			{`{"is_android":false}`, "false"},
			{`{"is_android":true}`, "true"},
		} {
			t.Run(host.clan+"/"+input.raw, func(t *testing.T) {
				f := &platform.Facts{DistroID: host.id, DistroVersion: host.version, TargetFamily: host.family}
				if err := json.Unmarshal([]byte(input.raw), f); err != nil {
					t.Fatal(err)
				}
				clan := host.clan
				if clan == "unknown" && input.value == "true" {
					clan = "android"
				}
				if got := platform.ResolveFamily(f); got != clan {
					t.Fatalf("family %q, want %q", got, clan)
				}
				if got := BuildMap(f, clan)["is_android"]; got != input.value {
					t.Fatalf("placeholder %q", got)
				}
				if guard.Match(f) != (clan == "debian" && input.value == "false") {
					t.Fatal("unexpected edge")
				}
				missing := clan == "debian" && input.value == "unknown"
				if guard.NeedsAndroid(f) != missing || strings.Contains(guard.Mismatch(f), "missing host fact is_android") != missing {
					t.Fatalf("diagnostic %q", guard.Mismatch(f))
				}
			})
		}
	}
}

func TestAndroidDistributionUnknown(t *testing.T) {
	method := &MethodCandidate{Kind: "github", Distributions: []Distribution{
		{When: &Condition{IsAndroid: new(false)}},
		{When: &Condition{IsAndroid: new(true)}},
	}}
	if got, err := SpecializeDistribution(method, &platform.Facts{}); got != nil || err == nil || !strings.Contains(err.Error(), "is_android") {
		t.Fatalf("got %v, %v", got, err)
	}
	method.When = &Condition{OS: []string{"linux"}}
	if got, err := SpecializeDistribution(method, &platform.Facts{OS: "windows"}); got != nil || err != nil {
		t.Fatalf("excluded method: %v, %v", got, err)
	}
}

// Issue #207, distribution guard sharing the same decision point: a
// distribution guarded by distro_family=[android] + is_android=true is
// undecidable without distro identity, definite on a known clan.
func TestAndroidClanDistributionGuard(t *testing.T) {
	method := &MethodCandidate{Kind: "github", Distributions: []Distribution{
		{When: &Condition{DistroFamily: []string{"android"}, IsAndroid: new(true)}},
		{When: &Condition{OS: []string{"linux"}, DistroFamilyNot: []string{"android"}}},
	}}
	unknown := &platform.Facts{OS: "linux", TargetFamily: "unix"}
	if got, err := SpecializeDistribution(method, unknown); got != nil || err == nil || !strings.Contains(err.Error(), "is_android") {
		t.Fatalf("unknown clan: got %v, err %v, want is_android diagnostic", got, err)
	}
	known := &platform.Facts{OS: "linux", DistroID: "debian", TargetFamily: "unix"}
	if got, err := SpecializeDistribution(method, known); got == nil || err != nil {
		t.Fatalf("known clan: got %v, err %v, want second distribution", got, err)
	}
	yes := true
	android := &platform.Facts{OS: "linux", TargetFamily: "unix", IsAndroid: &yes}
	if got, err := SpecializeDistribution(method, android); got == nil || err != nil {
		t.Fatalf("android: got %v, err %v, want a distribution", got, err)
	}
}
