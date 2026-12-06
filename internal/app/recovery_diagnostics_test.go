package app

import (
	"context"
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/Khorea1/depengine/internal/exec"
	"github.com/Khorea1/depengine/internal/plan"
	"github.com/Khorea1/depengine/internal/state"
)

func TestRecoveryDiagnostics(t *testing.T) {
	for _, tc := range []struct {
		kind, code, reason, subject, phase string
		ordinary                           bool
	}{
		{"preparation", "E_PREPARATION_RECOVERY_PENDING", exec.ReasonPreparationRecoveryPending, "probe", "committing", false},
		{"replacement", "E_REPLACEMENT_RECOVERY_PENDING", exec.ReasonReplacementRecoveryPending, "probe", "removing", false},
		{"preparation", "E_PREPARATION_RECOVERY_PENDING", exec.ReasonPreparationRecoveryPending, "probe", "committing", true},
		{"replacement", "E_REPLACEMENT_RECOVERY_PENDING", exec.ReasonReplacementRecoveryPending, "probe", "removing", true},
	} {
		name := tc.kind
		if tc.ordinary {
			name += "/with-attempt"
		}
		t.Run(name, func(t *testing.T) {
			path, _ := auditFixture(t, strings.Repeat("a", 64))
			seedPendingTransaction(t, tc.kind, tc.ordinary)
			before, err := state.Load()
			if err != nil {
				t.Fatal(err)
			}
			want := exec.PendingRecoveries(before)
			first := tc.reason
			if tc.ordinary {
				first = exec.ReasonInstallAttemptUnresolved
			}
			count := 1
			if tc.ordinary {
				count++
			}
			if len(want) != count || want[0].ReasonCode != first {
				t.Fatalf("recovery: %+v", want)
			}
			wal := want[len(want)-1]
			if wal.ReasonCode != tc.reason || wal.Tool != tc.subject || !strings.Contains(wal.Message, tc.phase) {
				t.Fatalf("WAL: %+v", wal)
			}
			if tc.ordinary && !strings.Contains(want[0].Remediation, "acknowledges only this attempt") {
				t.Fatalf("attempt remediation: %+v", want[0])
			}

			audit, err := runAuditForTest(t, path, "json", false)
			if exitCodeOf(err) != 1 {
				t.Fatalf("audit exit: %v", err)
			}
			finding := findAuditFinding(audit, tc.code)
			if finding == nil || finding.Tool != tc.subject || finding.Severity != "error" || !strings.Contains(finding.Message, tc.phase) || !strings.Contains(finding.Remediation, "original schema and matching lockfile") || strings.Contains(finding.Remediation, "forget") {
				t.Fatalf("WAL finding: %+v", finding)
			}
			for _, code := range []string{"W_TOOL_MISSING", "W_LOCK_MISSING", "W_TOOL_ORPHANED"} {
				f := findAuditFinding(audit, code)
				if f == nil || !strings.Contains(f.Remediation, want[0].Message) || strings.Contains(f.Remediation, "install --only") || strings.Contains(f.Remediation, "depengine update") || strings.Contains(f.Remediation, "forget probe") {
					t.Errorf("%s remediation: %+v", code, f)
				}
			}
			// An invalid or absent schema must not hide durable recovery evidence.
			invalid, err := runAuditForTest(t, path+".missing", "json", false)
			if exitCodeOf(err) != 2 || findAuditFinding(invalid, tc.code) == nil {
				t.Fatalf("missing schema: %v %+v", err, invalid)
			}

			manifest, noManifest, jsonOut, fields := "", true, true, false
			assertReport := func(report whyReport) {
				t.Helper()
				if report.Selected != nil || !reflect.DeepEqual(report.Recovery, want) {
					t.Fatalf("why recovery: %+v", report)
				}
				if report.Tool == "demo" && len(report.Candidates) == 0 {
					t.Fatal("missing candidates")
				}
				for _, candidate := range report.Candidates {
					if candidate.Status != "failed" || candidate.ReasonCode != first {
						t.Errorf("runnable or misleading candidate: %+v", candidate)
					}
				}
				if selected, reason := whyAllSummary(&report); selected != "none" || !strings.Contains(reason, first) {
					t.Errorf("summary: %s %s", selected, reason)
				}
			}
			out := captureStdout(t, func() {
				if err := runWhy(context.Background(), "demo", whyOptions{schema: &path, manifest: &manifest, noManifest: &noManifest, json: &jsonOut, fields: &fields, catalog: nil}); err != nil {
					t.Fatal(err)
				}
			})
			var report whyReport
			if err := json.Unmarshal(decodeEnvelope(t, out).Data, &report); err != nil {
				t.Fatal(err)
			}
			assertReport(report)
			out = captureStdout(t, func() {
				if err := runWhyAll(context.Background(), whyOptions{schema: &path, manifest: &manifest, noManifest: &noManifest, json: &jsonOut, fields: &fields, catalog: nil}); err != nil {
					t.Fatal(err)
				}
			})
			var reports []whyReport
			if err := json.Unmarshal(decodeEnvelope(t, out).Data, &reports); err != nil || len(reports) != 1 {
				t.Fatalf("why --all: %v %s", err, out)
			}
			assertReport(reports[0])
			jsonOut = false
			for _, all := range []bool{false, true} {
				out := captureStdout(t, func() {
					var err error
					if all {
						err = runWhyAll(context.Background(), whyOptions{schema: &path, manifest: &manifest, noManifest: &noManifest, json: &jsonOut, fields: &fields, catalog: nil})
					} else {
						err = runWhy(context.Background(), "demo", whyOptions{schema: &path, manifest: &manifest, noManifest: &noManifest, json: &jsonOut, fields: &fields, catalog: nil})
					}
					if err != nil {
						t.Fatal(err)
					}
				})
				if !strings.Contains(out, tc.reason) || !strings.Contains(out, "original schema and matching lockfile") || strings.Contains(out, "ready to install") {
					t.Errorf("why text: %s", out)
				}
			}
			after, err := state.Load()
			if err != nil || !reflect.DeepEqual(before, after) {
				t.Fatalf("diagnostics changed recovery state: %v", err)
			}
		})
	}
}

func TestWhyUnrelatedOrdinaryAttemptAndVirtualGroup(t *testing.T) {
	path, _ := auditFixture(t, strings.Repeat("a", 64))
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0) // #nosec G304 -- fixture-controlled schema path; no untrusted runtime input crosses this test boundary.
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString("\n[tools.group]\nrequires = [\"demo\"]\n"); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if err := state.SaveLocked(&state.State{Version: state.CurrentVersion, InstallAttempts: map[string]state.InstallAttempt{"other": {Method: "npm", MethodKind: "npm", StartedAt: "2026-11-29T00:00:00Z"}}}); err != nil {
		t.Fatal(err)
	}
	manifest, noManifest, jsonOut, fields := "", true, true, false
	out := captureStdout(t, func() {
		if err := runWhyAll(context.Background(), whyOptions{schema: &path, manifest: &manifest, noManifest: &noManifest, json: &jsonOut, fields: &fields, catalog: nil}); err != nil {
			t.Fatal(err)
		}
	})
	var reports []whyReport
	if err := json.Unmarshal(decodeEnvelope(t, out).Data, &reports); err != nil || len(reports) != 2 {
		t.Fatalf("why --all: %v %s", err, out)
	}
	for _, report := range reports {
		if report.Selected != nil || len(report.Recovery) != 1 || report.Recovery[0].Tool != "other" || !strings.Contains(report.Recovery[0].Remediation, "forget other") {
			t.Fatalf("why: %+v", report)
		}
		if report.Tool == "demo" && (len(report.Candidates) == 0 || report.Candidates[0].ReasonCode != exec.ReasonInstallAttemptUnresolved) {
			t.Fatalf("candidate: %+v", report.Candidates)
		}
	}
}

func TestPendingRecoveryOrderAndOpaquePreparationKey(t *testing.T) {
	seedPendingTransaction(t, "replacement", true)
	ls, err := state.LoadLocked()
	if err != nil {
		t.Fatal(err)
	}
	p := plan.PreparationPlan{Commit: []plan.Operation{{Kind: "install", Effect: plan.EffectMutation}}}
	if _, err := ls.BeginPreparation("legacy-key", p); err != nil {
		t.Fatal(err)
	}
	if err := ls.Close(); err != nil {
		t.Fatal(err)
	}
	st, err := state.Load()
	if err != nil {
		t.Fatal(err)
	}
	got := exec.PendingRecoveries(st)
	if len(got) != 3 || got[0].ReasonCode != exec.ReasonInstallAttemptUnresolved || got[1].ReasonCode != exec.ReasonReplacementRecoveryPending || got[2].ReasonCode != exec.ReasonPreparationRecoveryPending || got[2].Tool != "" || !strings.Contains(got[2].Message, "legacy-key") {
		t.Fatalf("recovery order/opaque key: %+v", got)
	}
}

func TestWhyFormatJSONReportsRecovery(t *testing.T) {
	path, _ := auditFixture(t, strings.Repeat("a", 64))
	seedPendingTransaction(t, "replacement", false)
	cmd := newWhyCmd()
	cmd.SetArgs([]string{"demo", "--format=json", "--schema", path, "--no-manifest"})
	out := captureStdout(t, func() {
		if err := cmd.ExecuteContext(context.Background()); err != nil {
			t.Fatal(err)
		}
	})
	var report whyReport
	if err := json.Unmarshal(decodeEnvelope(t, out).Data, &report); err != nil || len(report.Recovery) != 1 || report.Recovery[0].ReasonCode != exec.ReasonReplacementRecoveryPending {
		t.Fatalf("why --format=json: %v %s", err, out)
	}
}
