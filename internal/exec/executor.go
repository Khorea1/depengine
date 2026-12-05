package exec

import (
	"context"
	"io"
	"log/slog"
	"os"
	"sync"
	"time"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/native"
	"github.com/Khorea1/depengine/internal/plan"
	"github.com/Khorea1/depengine/internal/platform"
	"github.com/Khorea1/depengine/internal/run"
	"github.com/Khorea1/depengine/internal/scoopruntime"
	"github.com/Khorea1/depengine/internal/secret"
)

// Executor orchestrates the installation of all tools in a schema.
// Use New() to create, then configure with Option funcs.
type Executor struct {
	rn                 run.Runner
	scoopRuntime       scoopruntime.Runtime
	toolTimeout        time.Duration
	methodTimeout      time.Duration
	dryRun             bool
	quiet              bool // suppress per-tool status line output (--quiet)
	diagnose           bool // show internal decision-making detail (graph levels, etc.) (--diagnose)
	sortBy             SortField
	adapters           map[string]AdapterV2 // per-instance adapter registry
	logger             *slog.Logger         // structured logger; nil = no structured output
	outWriter          io.Writer            // user-facing formatted output; defaults to os.Stderr
	outputMu           sync.Mutex
	maxJobs            int  // max concurrent tools; 0 or 1 = sequential (default)
	allowArbitraryCode bool // if false, warn about dangerous methods (build scripts, etc.)

	configuredMethodOrder []string // from config.Defaults.MethodOrder; default = config.DefaultMethodOrder

	// system facts for when-condition evaluation
	facts                 *platform.Facts
	lockDocument          *plan.LockDocument
	noImplicitReplacement bool
	pinCandidate          func(context.Context, *config.Tool, *config.MethodCandidate, *config.MethodCandidate) (*config.MethodCandidate, error)

	// schema info for state tracking
	schemaPath    string
	schemaModTime time.Time

	color bool // whether to emit ANSI color codes in status output

	secretResolver secret.SecretResolver
	// beforeReplacementSave is an instance-local fault-injection seam for
	// deterministic replacement-boundary persistence tests.
	beforeReplacementSave  func(string)
	afterReplacementCommit func(error) error

	// managerLocks serializes installs that contend on the same package
	// manager. Keyed by manager identity (see exclusiveManagerKey).
	managerLocks sync.Map
}

type dependencyRun struct {
	done   chan struct{}
	result ToolResult
}

// Option configures the executor.
type Option func(*Executor)

func WithRunner(rn run.Runner) Option {
	return func(e *Executor) {
		if rn != nil {
			e.rn = rn
		}
	}
}

// WithScoopRuntime injects one runtime into the built-in Scoop adapter and executor-owned source managers.
func WithScoopRuntime(runtime scoopruntime.Runtime) Option {
	return func(e *Executor) {
		if runtime == nil {
			return
		}
		e.scoopRuntime = runtime
		e.adapters["scoop"] = &winAdapter{kind: "scoop", runtime: runtime}
	}
}

// WithSecretResolver overrides runtime lookup of typed secret references.
func WithSecretResolver(resolver secret.SecretResolver) Option {
	return func(e *Executor) {
		if resolver != nil {
			e.secretResolver = resolver
		}
	}
}

func WithToolTimeout(d time.Duration) Option {
	return func(e *Executor) {
		if d > 0 {
			e.toolTimeout = d
		}
	}
}

func WithMethodTimeout(d time.Duration) Option {
	return func(e *Executor) {
		if d > 0 {
			e.methodTimeout = d
		}
	}
}

func WithDryRun() Option {
	return func(e *Executor) {
		e.dryRun = true
	}
}

// WithSortBy sets the sort criterion for the output report.
// The empty string (default) means no sorting — tools keep dependency order.
func WithSortBy(field SortField) Option {
	return func(e *Executor) {
		e.sortBy = field
	}
}

// WithMaxJobs sets the maximum number of concurrent tool installations
// within a topological level. Values of 0 or 1 mean sequential (default).
func WithMaxJobs(n int) Option {
	return func(e *Executor) {
		if n > 1 {
			e.maxJobs = n
		}
	}
}

// WithAllowArbitraryCode permits execution of dangerous method fields and hooks
// (build scripts, arbitrary shell execution, etc.).
func WithAllowArbitraryCode() Option {
	return func(e *Executor) {
		e.allowArbitraryCode = true
	}
}

// WithQuiet suppresses per-tool status line output, showing only the
// final summary. Restores the old summary-only behavior.
func WithQuiet() Option {
	return func(e *Executor) {
		e.quiet = true
	}
}

// WithDiagnose enables internal decision-making detail in the output (e.g.
// the dependency-graph level listing during --dry-run). This is extra detail
// aimed at debugging depengine itself, not the "what will happen to my
// system" question a normal run answers — so it's opt-in via --diagnose
// rather than shown by default.
func WithDiagnose() Option {
	return func(e *Executor) {
		e.diagnose = true
	}
}

// WithLogger sets the structured logger for the executor. When set, the
// executor emits structured DEBUG/INFO logs at each decision point in
// addition to the user-facing output via outWriter (default os.Stderr).
func WithLogger(l *slog.Logger) Option {
	return func(e *Executor) {
		e.logger = l
	}
}

// WithOutput sets the writer for user-facing formatted output (the
// ✓/✗/–/→ status lines, sync messages, dependency-level listing,
// postinstall progress). Defaults to os.Stderr.
func WithOutput(w io.Writer) Option {
	return func(e *Executor) {
		if w != nil {
			e.outWriter = w
		}
	}
}

// WithAdapters registers adapters into the executor's per-instance
// registry. Each adapter is stored by its Kind(). Duplicate kinds
// are silently overwritten — the last one wins (explicit construction
// overrides global registrations from the composition root).
func WithAdapters(adapters ...AdapterV2) Option {
	return func(e *Executor) {
		if e.adapters == nil {
			e.adapters = make(map[string]AdapterV2, len(adapters))
		}
		for _, a := range adapters {
			if a != nil {
				e.adapters[a.Kind()] = a
			}
		}
	}
}

// WithSchemaInfo sets the schema file path and modification time for state
// tracking. When set, the executor will write a state file after successful
// installation.
func WithSchemaInfo(path string, modTime time.Time) Option {
	return func(e *Executor) {
		e.schemaPath = path
		e.schemaModTime = modTime
	}
}

func WithDefaultMethodOrder(order []string) Option {
	configuredOrder := append([]string(nil), order...)
	return func(ex *Executor) {
		if len(configuredOrder) > 0 {
			ex.configuredMethodOrder = append([]string(nil), configuredOrder...)
		}
	}
}
func WithFacts(f *platform.Facts) Option {
	return func(ex *Executor) { ex.facts = f }
}

// WithLockDocument makes candidate resolution consume and verify the immutable
// identities persisted in the universal lock projection.
func WithLockDocument(document plan.LockDocument) Option {
	copy := document
	return func(ex *Executor) { ex.lockDocument = &copy }
}

// WithNoImplicitReplacement requires an explicit lock update and upgrade
// instead of automatically replacing a drifted target during policy install.
func WithNoImplicitReplacement() Option {
	return func(ex *Executor) { ex.noImplicitReplacement = true }
}

// WithCandidatePinning applies existing legacy pins to the effective candidate.
// The callback receives the selected declaration and its effective candidate.
func WithCandidatePinning(pin func(context.Context, *config.Tool, *config.MethodCandidate, *config.MethodCandidate) (*config.MethodCandidate, error)) Option {
	return func(ex *Executor) { ex.pinCandidate = pin }
}

func New() *Executor {
	ex := &Executor{
		rn:                    run.OSExecRunner{},
		scoopRuntime:          scoopruntime.NewOfficial(),
		secretResolver:        secret.EnvResolver{},
		toolTimeout:           5 * time.Minute,
		methodTimeout:         2 * time.Minute,
		maxJobs:               1,
		adapters:              make(map[string]AdapterV2),
		outWriter:             os.Stderr,
		configuredMethodOrder: append([]string(nil), config.DefaultMethodOrder...),
		color:                 shouldUseColor(),
	}
	// Pre-populate from the default adapter registry.
	// Adapters registered at the composition root are available to every
	// executor. WithAdapters can override them.
	for k, a := range defaultRegistry.snapshot() {
		ex.adapters[k] = a
	}
	if adapter, ok := ex.adapters["scoop"].(*winAdapter); ok {
		selected := *adapter
		selected.runtime = ex.scoopRuntime
		ex.adapters["scoop"] = &selected
	}
	return ex
}

// LookupAdapter returns the adapter for the given kind from the executor's
// per-instance registry. Returns nil if no adapter is registered for that kind.
func (ex *Executor) LookupAdapter(kind string) AdapterV2 {
	return ex.adapters[kind]
}

// SelectedMethods returns candidates selected for clan without changing the executor.
func (ex *Executor) SelectedMethods(tool *config.Tool, clan string) []*config.MethodCandidate {
	managerName := ""
	if manager, ok := native.Lookup(clan); ok {
		managerName = manager.Name
	}
	return config.SelectMethods(tool, ex.configuredMethodOrder, managerName)
}

// probeRunner returns ex.rn tagged as a probe for the given tool/method, so
// that Available()/Observe() calls — which routinely "fail" (exit non-zero)
// simply to report "not installed yet" / "not on PATH" — log at DEBUG
// instead of WARN. Real install attempts go through ex.rn untagged (or
// tagged Probe: false) and keep full WARN visibility on failure. Falls back
// to ex.rn unchanged if it isn't a *run.LoggingRunner (e.g. tests using
// run.FakeRunner directly).
func (ex *Executor) probeRunner(tool, method string) run.Runner {
	if lr, ok := ex.rn.(*run.LoggingRunner); ok {
		return lr.WithContext(run.Context{Tool: tool, Method: method, Probe: true})
	}
	return ex.rn
}

// mutationRunner is the only runner an executor mutation path should receive.
// In dry-run mode it refuses every subprocess execution, so a future adapter
// cannot turn a planning path into a host mutation merely by forgetting a
// local dry-run check. Availability and state probes intentionally use
// probeRunner instead.
func (ex *Executor) mutationRunner(tool, method string) run.Runner {
	if ex.dryRun {
		return run.BlockedRunner{Reason: "dry-run: mutating command execution is disabled"}
	}
	if lr, ok := ex.rn.(*run.LoggingRunner); ok {
		return lr.WithContext(run.Context{Tool: tool, Method: method})
	}
	return ex.rn
}
