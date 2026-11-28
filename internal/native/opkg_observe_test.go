package native

import (
	"errors"
	"strings"
	"testing"

	"github.com/Khorea1/depengine/internal/run"
)

const opkgInstalledTree = "Package: tree\nVersion: 2.2.1-r1\nDepends: libc, libgcc1\nStatus: install user installed\nArchitecture: x86_64\nInstalled-Time: 1795827515\n\n"

func TestObserveOpkgInstalled(t *testing.T) {
	state, detail := ObserveOpkgResult("tree", run.Result{Stdout: []byte(opkgInstalledTree)})
	if state != OpkgPresent {
		t.Fatalf("state = %v, detail = %q; want present", state, detail)
	}
}

func TestObserveOpkgAbsentIsOnlyEmptyCleanOutput(t *testing.T) {
	state, detail := ObserveOpkgResult("tree", run.Result{})
	if state != OpkgAbsent {
		t.Fatalf("state = %v, detail = %q; want absent", state, detail)
	}
	for name, res := range map[string]run.Result{
		"failure exit":  {ExitCode: 1},
		"diagnostics":   {Stderr: []byte("opkg: lock failed")},
		"wait error":    {WaitErr: errors.New("incomplete output")},
		"malformed row": {Stdout: []byte("not a status stanza\n")},
		"other package": {Stdout: []byte("Package: other\nStatus: install user installed\n\n")},
		"not installed": {Stdout: []byte("Package: tree\nStatus: deinstall user not-installed\n\n")},
		"ambiguous":     {Stdout: []byte(opkgInstalledTree + opkgInstalledTree)},
	} {
		t.Run(name, func(t *testing.T) {
			if got, _ := ObserveOpkgResult("tree", res); got != OpkgUnknown {
				t.Fatalf("state = %v, want unknown", got)
			}
		})
	}
}

func TestObserveOpkgAcceptsContinuationLines(t *testing.T) {
	output := strings.Replace(opkgInstalledTree, "\n\n", "\nDescription: a tree viewer\n second line\n\n", 1)
	state, detail := ObserveOpkgResult("tree", run.Result{Stdout: []byte(output)})
	if state != OpkgPresent {
		t.Fatalf("state = %v, detail = %q; want present", state, detail)
	}
}

func TestBuildOpkgObserveCmdRejectsUnsafeNames(t *testing.T) {
	for _, name := range []string{"", "-x", "../tree", "tree:amd64", "tree name", "Tree"} {
		if got := BuildOpkgObserveCmd(name); got != nil {
			t.Fatalf("BuildOpkgObserveCmd(%q) = %v, want nil", name, got)
		}
	}
	got := BuildOpkgObserveCmd("tree")
	if len(got) != 4 || got[0] != "opkg" || got[1] != "status" || got[2] != "--" || got[3] != "tree" {
		t.Fatalf("command = %v", got)
	}
}
