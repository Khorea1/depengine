package contracttest

func init() {
	RegisterCoverage(PhaseExecute, map[string]Coverage{
		"rustup.pkg":     {Consumer: "internal/ecosystem/TestRustupAdapterInstallUsesResolvedToolchain", Rationale: "The resolved toolchain selector determines the rustup toolchain install argument."},
		"rustup.profile": {Consumer: "internal/ecosystem/TestRustupAdapterInstallProfileChangesArguments", Rationale: "A declared profile adds --profile to the rustup toolchain install invocation and is absent otherwise."},
	})
	RegisterCoverage(PhaseVerify, map[string]Coverage{
		"rustup.pkg": {Consumer: "internal/ecosystem/TestRustupAdapterObserveMatchesOnlyTheDeclaredToolchain", Rationale: "Observation matches only the declared toolchain selector, so a different installed toolchain cannot satisfy it."},
	})
}
