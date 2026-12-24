package app

import (
	"context"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/exec"
	"github.com/Khorea1/depengine/internal/log"
	"github.com/Khorea1/depengine/internal/run"
	depstate "github.com/Khorea1/depengine/internal/state"
	"github.com/spf13/cobra"
)

// newWhyCmd builds `depengine why`.
func newWhyCmd() *cobra.Command {
	whySchema := new(string)
	whyManifest := new(string)
	whyNoManifest := new(bool)
	whyJSON := new(bool)
	whyFormat := new(string)
	whyFields := new(bool)
	whyAll := new(bool)
	whyCatalog := new([]string)
	whyNoCatalog := new(bool)

	cmd := &cobra.Command{
		Use:   "why [tool]",
		Short: ifPT("Explicar como uma ferramenta seria instalada", "Explain how a tool would be installed"),
		Example: `  depengine why nvim --fields   # method, provenance and catalog impact
  depengine why nvim --json
  depengine why --all           # one line per tool in the schema`,
		GroupID: groupInspect,
		Args: func(cmd *cobra.Command, args []string) error {
			if *whyAll {
				return cobra.NoArgs(cmd, args)
			}
			return cobra.ExactArgs(1)(cmd, args)
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := normalizeOutputFormat(whyFormat, whyJSON); err != nil {
				fmt.Fprintf(os.Stderr, "error: %v\n", err)
				return exitWithCode(2)
			}
			*whyJSON = *whyFormat == "json"
			catalog, err := catalogFromCommand(cmd)
			if err != nil {
				fmt.Fprintf(os.Stderr, "error: %v\n", err)
				return exitWithCode(2)
			}
			if *whyAll {
				return runWhyAll(cmd.Context(), whyOptions{schema: whySchema, manifest: whyManifest, noManifest: whyNoManifest, json: whyJSON, fields: whyFields, catalog: catalog})
			}
			return runWhy(cmd.Context(), args[0], whyOptions{schema: whySchema, manifest: whyManifest, noManifest: whyNoManifest, json: whyJSON, fields: whyFields, catalog: catalog})
		},
	}
	f := cmd.Flags()
	f.StringVar(whySchema, "schema", defaultSchemaPath(), "path to schema.toml")
	f.StringVar(whyManifest, "manifest", "", "path to personal manifest (default: $XDG_CONFIG_HOME/depengine/manifest.toml)")
	f.BoolVar(whyNoManifest, "no-manifest", false, "disable personal manifest (default: auto-detect)")
	addCatalogFlags(cmd, whyCatalog, whyNoCatalog)
	addOptionalFlags(cmd)
	f.BoolVar(whyJSON, "json", false, "shorthand for --format=json")
	f.StringVar(whyFormat, "format", "text", "output format: text or json")
	f.BoolVar(whyFields, "fields", false, "show the full audit: recipe identity, field provenance, selected candidate and catalog-update impact")
	f.BoolVar(whyAll, "all", false, "explain every tool in the schema, one line each")
	return cmd
}

// disambiguatedWhyNames renders one human-facing name per candidate that stays
// unique even when several candidates share the same kind or label. Colliding
// display names gain a `#<ordinal>` suffix (for example `http #0`, `http #1`)
// so `why` text output never collapses two distinct candidates into one row.
// Labeled candidates keep their `label (kind)` form; synthesized candidates
// without a declared ordinal keep the plain display name.
func disambiguatedWhyNames(attempts []exec.MethodAttempt) []string {
	base := make([]string, len(attempts))
	counts := make(map[string]int)
	for i, a := range attempts {
		name := a.DisplayName()
		if a.Label != "" {
			name += " (" + a.Kind + ")"
		}
		base[i] = name
		counts[name]++
	}
	names := make([]string, len(attempts))
	for i, a := range attempts {
		names[i] = base[i]
		if counts[base[i]] > 1 && a.CandidateKnown {
			names[i] = fmt.Sprintf("%s #%d", base[i], a.Candidate)
		}
	}
	return names
}

// ambiguousWhyWarning reports same-kind candidates that durable state, lock,
// upgrade, and remove resolution cannot tell apart: kind-only state with more
// than one matching candidate fails closed. Labeled duplicates are exact but
// still worth naming; unlabeled duplicates need distinct labels.
func ambiguousWhyWarning(toolName string, attempts []exec.MethodAttempt) string {
	byKind := make(map[string][]exec.MethodAttempt)
	for _, a := range attempts {
		if a.Kind == "" {
			continue
		}
		byKind[a.Kind] = append(byKind[a.Kind], a)
	}
	var warnings []string
	for kind, group := range byKind {
		if len(group) < 2 {
			continue
		}
		labels := make([]string, 0, len(group))
		labelCounts := make(map[string]int)
		unlabeled := 0
		for _, a := range group {
			if a.Label != "" {
				labelCounts[a.Label]++
				if a.CandidateKnown {
					labels = append(labels, fmt.Sprintf("#%d %q", a.Candidate, a.Label))
				} else {
					labels = append(labels, fmt.Sprintf("%q", a.Label))
				}
				continue
			}
			unlabeled++
			if a.CandidateKnown {
				labels = append(labels, fmt.Sprintf("#%d %q", a.Candidate, a.Kind))
			} else {
				labels = append(labels, fmt.Sprintf("%q", a.Kind))
			}
		}
		var duplicates []string
		for label, count := range labelCounts {
			if count > 1 {
				duplicates = append(duplicates, fmt.Sprintf("%q", label))
			}
		}
		if unlabeled == 0 && len(duplicates) == 0 {
			continue
		}
		sort.Strings(labels)
		sort.Strings(duplicates)
		switch {
		case unlabeled > 0 && len(duplicates) > 0:
			warnings = append(warnings, fmt.Sprintf("tool %q has ambiguous %q candidate identity (%s); label the unlabeled candidate(s) and make duplicate label(s) %s unique", toolName, kind, strings.Join(labels, ", "), strings.Join(duplicates, ", ")))
		case unlabeled > 0:
			warnings = append(warnings, fmt.Sprintf("tool %q has ambiguous %q candidate identity (%s); label the unlabeled candidate(s) so upgrade/remove/lock can persist an exact candidate", toolName, kind, strings.Join(labels, ", ")))
		default:
			warnings = append(warnings, fmt.Sprintf("tool %q has ambiguous %q candidate identity (%s); duplicate label(s) %s must be unique", toolName, kind, strings.Join(labels, ", "), strings.Join(duplicates, ", ")))
		}
	}
	sort.Strings(warnings)
	return strings.Join(warnings, "; ")
}
func formatWhyIntent(intent map[string]string) string {
	if len(intent) == 0 {
		return ""
	}
	keys := make([]string, 0, len(intent))
	for key := range intent {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, key := range keys {
		parts = append(parts, key+"="+intent[key])
	}
	return strings.Join(parts, ", ")
}

func formatWhyAttemptIntent(attempt exec.MethodAttempt) string {
	intent := formatWhyIntent(attempt.Intent)
	if attempt.Kind != "native" || attempt.PlanIntent == nil {
		return intent
	}
	declaredPackage := attempt.Intent["pkg"]
	effectivePackage := attempt.PlanIntent.Identity.Package
	if effectivePackage == "" || effectivePackage == declaredPackage {
		return intent
	}
	effectivePackage = run.RedactSensitiveText(effectivePackage)
	if intent == "" {
		return "effective package=" + effectivePackage
	}
	return intent + ", effective package=" + effectivePackage
}

// runWhy shows why a tool would be installed via each candidate method,
// without actually installing anything. Useful for debugging complex
// schemas. Body unchanged from the pre-Cobra version — Cobra's
// cobra.ExactArgs(1) now enforces the argument count that the old manual
// length check did, and toolName arrives as a plain argument instead of
// remain[0].
// whyOptions is the resolved flag surface for `depengine why`.
type whyOptions struct {
	schema     *string
	manifest   *string
	noManifest *bool
	json       *bool
	fields     *bool
	catalog    *config.Catalog
}

func runWhy(ctx context.Context, toolName string, opts whyOptions) error {
	noManifest := *opts.noManifest
	manifestPath := *opts.manifest
	manifestAuto := false
	if !noManifest && manifestPath == "" {
		manifestPath = config.DefaultManifestPath()
		if manifestPath != "" {
			manifestAuto = true
		}
	}
	project, err := loadProject(*opts.schema, projectLoadOptions{OptionalSelection: optionalSelectionFromContext(ctx), ManifestPath: manifestPath, ManifestAuto: manifestAuto, Provenance: *opts.fields || *opts.json, WarningTool: toolName, Catalog: opts.catalog})
	if err != nil {
		return presentSchemaLoadErrorFor("why", err, *opts.json)
	}
	project.presentWarnings(toolName)
	*opts.schema = project.SchemaPath
	s, facts, clan := project.Schema, project.Facts, project.Clan
	if project.ManifestCount > 0 && project.ManifestAuto {
		fmt.Fprintf(os.Stderr, "  manifest: %s (%d tools merged)\n", project.ManifestPath, project.ManifestCount)
	}

	tool, ok := s.Tools[toolName]
	if !ok {
		log.Default.Error("tool not found in schema", "tool", toolName)
		return exitWithCode(1)
	}

	current, err := depstate.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: read tracked state for why: %v\n", err)
		return exitWithCode(3)
	}
	ex := newProjectExecutor(s, clan, facts, run.OSExecRunner{})
	recovery := exec.PendingRecoveries(current)
	attempts := ex.ExplainToolWithRecovery(ctx, tool, clan, current.Tools, recovery)
	report := buildWhyReport(toolName, tool, s.Provenance[toolName], attempts)
	report.Recovery = recovery
	if *opts.json {
		if err := writeMachineOutput(os.Stdout, "why", report); err != nil {
			log.Default.Error("JSON encode", "error", err)
			return exitWithCode(3)
		}
		return nil
	}

	c := newCLIStyle(os.Stdout)
	detail := plural(len(attempts), "candidate method") + ", evaluated in order; fallback depends on a safe outcome"
	if tool.DeclaresNoStrategy() {
		detail = "no strategy declared (empty candidate_order)"
	} else if len(tool.Methods) == 0 {
		detail = "no installation methods declared"
	} else if len(report.Recovery) != 0 {
		detail = plural(len(attempts), "candidate method") + ", selection deferred until recovery"
	}
	_, _ = fmt.Fprintf(c.w, "%s  %s\n\n", c.bold(fmt.Sprintf("Why %s?", toolName)), c.dim(detail))
	if report.Description != "" {
		_, _ = fmt.Fprintln(c.w, report.Description)
	}
	selected, reason := whyAllSummary(report)
	_, _ = fmt.Fprintf(c.w, "Selected: %s (%s)\n", selected, reason)
	renderWhyDependencies(c.w, report.Dependencies)
	if !*opts.fields {
		_, _ = fmt.Fprintln(c.w, "Field origins: use --fields")
	}
	_, _ = fmt.Fprintln(c.w)
	kindW := 0
	renderWhyRecovery(c.w, report.Recovery)
	names := disambiguatedWhyNames(attempts)
	for _, name := range names {
		if len(name) > kindW {
			kindW = len(name)
		}
	}
	for i, a := range attempts {
		reason := a.Error
		if reason == "" {
			reason = "ready to install"
		}
		if intent := formatWhyAttemptIntent(a); intent != "" {
			reason += " [" + intent + "]"
		}
		kind := padRight(names[i], kindW)
		code := ""
		if a.ReasonCode != "" {
			code = " [" + a.ReasonCode + "]"
		}
		switch a.Status {
		case "would_install":
			_, _ = fmt.Fprintf(c.w, "  %s %s  %s\n", c.green("✓"), kind, c.dim("→ "+reason))
		case "already_installed":
			_, _ = fmt.Fprintf(c.w, "  %s %s  %s\n", c.green("✓"), kind, c.dim("already installed: "+reason))
		case "skip_when":
			_, _ = fmt.Fprintf(c.w, "  %s %s  %s\n", c.yellow("–"), c.dim(kind), c.dim("skipped"+code+": "+reason))
		case "skip_no_distribution":
			_, _ = fmt.Fprintf(c.w, "  %s %s  %s\n", c.yellow("–"), c.dim(kind), c.dim("skipped"+code+": no distribution matches this host"))
		case "skip_unavailable":
			_, _ = fmt.Fprintf(c.w, "  %s %s  %s\n", c.red("✗"), c.dim(kind), c.dim("unavailable"+code+": "+reason))
		case "skip_policy":
			_, _ = fmt.Fprintf(c.w, "  %s %s  %s\n", c.yellow("–"), c.dim(kind), c.dim("disallowed"+code+": "+reason))
		case "skip_capability":
			_, _ = fmt.Fprintf(c.w, "  %s %s  %s\n", c.yellow("–"), c.dim(kind), c.dim("capability mismatch"+code+": "+reason))
		default:
			_, _ = fmt.Fprintf(c.w, "  %s %s  %s\n", c.dim("?"), kind, c.dim(reason+code))
		}
	}
	_, _ = fmt.Fprintln(c.w)
	if warning := ambiguousWhyWarning(toolName, attempts); warning != "" {
		_, _ = fmt.Fprintf(c.w, "  %s\n\n", c.yellow("warning: "+warning))
	}

	if *opts.fields {
		renderWhyAudit(c.w, report)
	}
	return nil
}

// runWhyAll explains every tool in the effective schema with one compact line
// per tool. It reuses the single-tool report so the batch and per-tool
// contracts cannot drift.
func runWhyAll(ctx context.Context, opts whyOptions) error {
	noManifest := *opts.noManifest
	manifestPath := *opts.manifest
	manifestAuto := false
	if !noManifest && manifestPath == "" {
		manifestPath = config.DefaultManifestPath()
		if manifestPath != "" {
			manifestAuto = true
		}
	}
	project, err := loadProject(*opts.schema, projectLoadOptions{OptionalSelection: optionalSelectionFromContext(ctx), ManifestPath: manifestPath, ManifestAuto: manifestAuto, Provenance: *opts.fields || *opts.json, Catalog: opts.catalog})
	if err != nil {
		return presentSchemaLoadErrorFor("why", err, *opts.json)
	}
	project.presentWarnings("")
	*opts.schema = project.SchemaPath
	s, facts, clan := project.Schema, project.Facts, project.Clan
	if project.ManifestCount > 0 && project.ManifestAuto {
		fmt.Fprintf(os.Stderr, "  manifest: %s (%d tools merged)\n", project.ManifestPath, project.ManifestCount)
	}

	current, err := depstate.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: read tracked state for why --all: %v\n", err)
		return exitWithCode(3)
	}
	names := sortedToolNames(s.Tools)
	ex := newProjectExecutor(s, clan, facts, run.OSExecRunner{})
	reports := make([]*whyReport, 0, len(names))
	recovery := exec.PendingRecoveries(current)
	for _, name := range names {
		tool := s.Tools[name]
		attempts := ex.ExplainToolWithRecovery(ctx, tool, clan, current.Tools, recovery)
		report := buildWhyReport(name, tool, s.Provenance[name], attempts)
		report.Recovery = recovery
		reports = append(reports, report)
	}

	if *opts.json {
		if err := writeMachineOutput(os.Stdout, "why", reports); err != nil {
			log.Default.Error("JSON encode", "error", err)
			return exitWithCode(3)
		}
		return nil
	}

	renderWhyAll(os.Stdout, reports)
	if *opts.fields {
		c := newCLIStyle(os.Stdout)
		for _, report := range reports {
			_, _ = fmt.Fprintf(c.w, "\n%s\n", c.bold(report.Tool))
			if report.Description != "" {
				_, _ = fmt.Fprintln(c.w, report.Description)
			}
			renderWhyAudit(c.w, report)
		}
	}
	return nil
}

// renderWhyAll prints one deterministic line per tool. The line names the
// selected candidate and how many earlier candidates were rejected, so a
// host that picked a fallback is visible without a second query.
func renderWhyAll(w *os.File, reports []*whyReport) {
	c := newCLIStyle(w)
	_, _ = fmt.Fprintf(c.w, "%s\n\n", c.bold(fmt.Sprintf("Why all %d tools?", len(reports))))
	if len(reports) > 0 {
		renderWhyRecovery(c.w, reports[0].Recovery)
	}
	nameW := 0
	for _, report := range reports {
		if len(report.Tool) > nameW {
			nameW = len(report.Tool)
		}
	}
	for _, report := range reports {
		selected, reason := whyAllSummary(report)
		_, _ = fmt.Fprintf(c.w, "  %s  →  %-20s  %s\n", padRight(report.Tool, nameW), selected, c.dim(reason))
		renderWhyDependencies(c.w, report.Dependencies)
	}
}

// whyAllSummary reduces one report to the selected candidate and a readable
// reason. It is pure so the batch view stays testable without a terminal.
func whyAllSummary(report *whyReport) (selected, reason string) {
	selected = "none"
	if len(report.Recovery) != 0 {
		return selected, "new work awaits recovery (" + report.Recovery[0].ReasonCode + ")"
	}
	reason = "no candidate can install on this host"
	if report.Selected != nil {
		selected = fmt.Sprintf("%s #%d", report.Selected.displayName(), report.Selected.Candidate)
		reason = report.Selected.Reason
		rejected := 0
		for _, candidate := range report.Candidates {
			if candidate.Kind == report.Selected.Kind && candidate.Candidate == report.Selected.Candidate {
				break
			}
			rejected++
		}
		if rejected > 0 {
			reason = fmt.Sprintf("%s; %d earlier candidate(s) rejected", reason, rejected)
		}
		return selected, reason
	}
	// Name the terminal cause when there is one (e.g. missing host fact
	// is_android), not an earlier recoverable failure install fell past.
	for _, terminalOnly := range []bool{true, false} {
		for _, candidate := range report.Candidates {
			if candidate.Status != "failed" || candidate.Detail == "" {
				continue
			}
			if terminalOnly && !exec.IsTerminalReasonCode(candidate.ReasonCode) {
				continue
			}
			reason = "no candidate can install (" + candidate.Detail + ")"
			if candidate.ReasonCode != "" {
				reason = "no candidate can install (" + candidate.ReasonCode + ": " + candidate.Detail + ")"
			}
			return selected, reason
		}
	}
	if len(report.Candidates) > 0 && report.Candidates[0].ReasonCode != "" {
		reason = "no candidate can install (" + report.Candidates[0].ReasonCode + ")"
	}
	return selected, reason
}

// Render all boundaries once, including those unrelated to the requested tool.
func renderWhyRecovery(w io.Writer, recovery []exec.RecoveryFinding) {
	if len(recovery) == 0 {
		return
	}
	_, _ = fmt.Fprintln(w, "  New installation work awaits state-root recovery:")
	for _, finding := range recovery {
		_, _ = fmt.Fprintf(w, "  [%s] %s\n    recovery: %s\n", finding.ReasonCode, finding.Message, finding.Remediation)
	}
	_, _ = fmt.Fprintln(w)
}
