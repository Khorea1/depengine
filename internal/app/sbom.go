package app

import (
	"context"
	"fmt"
	"os"

	"github.com/Khorea1/depengine/internal/lock"
	"github.com/Khorea1/depengine/internal/log"
	"github.com/Khorea1/depengine/internal/plan"
	"github.com/Khorea1/depengine/internal/sbom"
	"github.com/Khorea1/depengine/internal/state"
	"github.com/spf13/cobra"
)

// newSBOMCmd builds `depengine sbom`.
func newSBOMCmd() *cobra.Command {
	sbomFormat := new(string)
	sbomLockPath := new(string)

	cmd := &cobra.Command{
		Use:   "sbom",
		Short: ifPT("Obsoleto: exportar um SBOM do estado instalado", "Deprecated: export a software bill of materials of installed state"),
		Long:  ifPT("Obsoleto: exporta CycloneDX ou SPDX a partir do estado e do lock. Permanece disponível durante a janela de compatibilidade, sem data de remoção. Alternativas: consulte o inventário do gerenciador responsável ou gere o SBOM com uma ferramenta externa como syft.", "Deprecated: export CycloneDX or SPDX from state and lock. Remains available during the compatibility window; no removal date is set. Alternatives: query the responsible manager's inventory or generate the SBOM with an external tool such as syft."),
		Example: `  depengine sbom                  # CycloneDX
  depengine sbom --format spdx`,
		GroupID: groupExport,
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			_, _ = fmt.Fprintln(os.Stderr, "warning: depengine sbom is deprecated; use the responsible manager's inventory or an external SBOM tool")
			return runSBOMContext(cmd.Context(), sbomFormat, *sbomLockPath)
		},
	}
	cmd.Flags().StringVar(sbomFormat, "format", "cyclonedx", "output format: cyclonedx or spdx")
	cmd.Flags().StringVar(sbomLockPath, "lock", "", "lockfile to read for missing versions (default: derived from recorded schema)")
	return cmd
}

func runSBOM(sbomFormat *string) error { return runSBOMContext(context.Background(), sbomFormat) }

func runSBOMContext(ctx context.Context, sbomFormat *string, lockOverride ...string) error {
	ls, err := state.LoadSharedContext(ctx)
	if err != nil {
		log.Default.Error("load state", "error", err)
		return exitWithCode(3)
	}
	defer func() { _ = ls.Close() }()

	st := ls.State()

	// Fill missing state versions from the authoritative lock format. V2
	// projection data is decoded once and never falls back to its legacy payload.
	if st.SchemaPath != "" || (len(lockOverride) > 0 && lockOverride[0] != "") {
		lk, lerr := lock.Load(lock.Path(st.SchemaPath, lockOverride...))
		if lerr != nil {
			log.Default.Error("load lock for SBOM", "error", lerr)
			return exitWithCode(3)
		}
		if lk != nil {
			var projection plan.LockDocument
			hasProjection := false
			if lk.Version == lock.CurrentVersion {
				if document, err := lk.ProjectionDocument(); err == nil {
					projection = document
					hasProjection = true
				}
			}
			for name, ts := range st.Tools {
				if ts.Version != "" {
					continue
				}
				if lk.Version == lock.CurrentVersion {
					if hasProjection {
						if entry, ok := projection.EntryForTool(name); ok && entry.Stability == plan.LockImmutable && entry.Identity.Version != "" && ts.MethodKind != "" && entry.Candidate.Method == ts.MethodKind {
							ts.Version = entry.Identity.Version
							st.Tools[name] = ts
						}
					}
					continue
				}
				if pin, ok := legacyV1PinFor(lk, name, ts.MethodKind); ok && pin.Latest != "" {
					ts.Version = pin.Latest
					st.Tools[name] = ts
				}
			}
		}
	}

	var data []byte
	switch *sbomFormat {
	case "cyclonedx", "cyclonedx-json":
		data, err = sbom.ExportCycloneDX(st)
	case "spdx", "spdx-json":
		data, err = sbom.ExportSPDX(st)
	default:
		log.Default.Error("unsupported format", "format", *sbomFormat)
		fmt.Fprintf(os.Stderr, "Formatos suportados: cyclonedx, spdx\n")
		return exitWithCode(2)
	}

	if err != nil {
		log.Default.Error("generate sbom", "error", err)
		return exitWithCode(3)
	}

	fmt.Println(string(data))
	return nil
}
