package config

import (
	"slices"
	"testing"

	"github.com/Khorea1/depengine/internal/platform"
)

// This is the current Go baseline for the lf → nsxiv rule in the Lua design
// examples, not an equivalence test for the proposed three-valued evaluator.
func TestEffectiveRequiresNsxivBaseline(t *testing.T) {
	isAndroid := false
	lf := &Tool{
		Name:     "lf",
		Requires: []string{"nsxiv"},
		RequiresWhen: map[string]*Condition{
			"nsxiv": {
				TargetFamily:    []string{"unix"},
				IsAndroid:       &isAndroid,
				DistroFamilyNot: []string{"openwrt"},
			},
		},
	}
	for _, tt := range []struct {
		name  string
		facts *platform.Facts
		want  []string
	}{
		{"Debian without Android evidence", &platform.Facts{OS: "linux", TargetFamily: "unix", DistroID: "debian", DistroVersion: "13"}, nil},
		{"Debian", &platform.Facts{IsAndroid: new(false), OS: "linux", TargetFamily: "unix", DistroID: "debian", DistroVersion: "13"}, []string{"nsxiv"}},
		{"Termux", &platform.Facts{OS: "linux", TargetFamily: "unix", IsAndroid: new(true), DistroID: "termux"}, nil},
		{"Windows", &platform.Facts{OS: "windows", TargetFamily: "windows", DistroID: "windows"}, nil},
		{"OpenWrt 24.10", &platform.Facts{OS: "linux", TargetFamily: "unix", DistroID: "openwrt", DistroVersion: "24.10"}, nil},
		{"OpenWrt 25.12", &platform.Facts{OS: "linux", TargetFamily: "unix", DistroID: "openwrt", DistroVersion: "25.12"}, nil},
		{"Unix with unknown clan", &platform.Facts{OS: "linux", TargetFamily: "unix"}, nil},
		{"No facts snapshot: declared edge, no filtering", nil, []string{"nsxiv"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := lf.EffectiveRequires(tt.facts); !slices.Equal(got, tt.want) {
				t.Errorf("EffectiveRequires() = %v, want %v", got, tt.want)
			}
		})
	}
}
