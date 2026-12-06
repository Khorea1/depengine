package exec

import (
	"testing"

	"github.com/Khorea1/depengine/internal/plan"
	"github.com/Khorea1/depengine/internal/platform"
)

func TestAnyHookWillRunHonorsKernelBounds(t *testing.T) {
	ex := New()
	ex.facts = &platform.Facts{OS: "linux", TargetFamily: "unix", Kernel: "5.15.0"}

	belowMinimum := plan.LifecycleHook{When: &plan.HookCondition{KernelMin: "6.8"}}
	if ex.anyHookWillRun([]plan.LifecycleHook{belowMinimum}) {
		t.Fatal("hook above the host kernel minimum reported as runnable")
	}
	aboveMaximum := plan.LifecycleHook{When: &plan.HookCondition{KernelMax: "5.10"}}
	if ex.anyHookWillRun([]plan.LifecycleHook{aboveMaximum}) {
		t.Fatal("hook below the host kernel maximum reported as runnable")
	}
	inRange := plan.LifecycleHook{When: &plan.HookCondition{KernelMin: "5.0", KernelMax: "6.0"}}
	if !ex.anyHookWillRun([]plan.LifecycleHook{inRange}) {
		t.Fatal("hook within the host kernel range reported as skipped")
	}
}
