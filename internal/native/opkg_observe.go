package native

import (
	"strings"

	"github.com/Khorea1/depengine/internal/run"
)

// OpkgPresence is the authoritative installed-state answer for an opkg-backed
// package. `opkg status <pkg>` exits zero even when the package is absent, so
// the exit code alone cannot prove either presence or absence.
type OpkgPresence uint8

const (
	OpkgUnknown OpkgPresence = iota
	OpkgAbsent
	OpkgPresent
)

// IsOpkgClan reports whether this clan observes installed state through the
// opkg status database rather than an exit-code check.
func IsOpkgClan(clan string) bool { return clan == "opkg" }

// BuildOpkgObserveCmd queries one exact installed package. Package syntax is
// restricted so opkg cannot interpret an option, and `--` terminates options
// for the remaining argument.
func BuildOpkgObserveCmd(pkg string) []string {
	if !validOpkgName(pkg) {
		return nil
	}
	return []string{"opkg", "status", "--", pkg}
}

// ObserveOpkgResult treats only an empty, clean status query as absence.
// Non-empty output must contain exactly one stanza whose Package is the
// requested identity and whose Status ends in "installed". Anything else is
// unknown, so a changed opkg output format cannot authorize a mutation.
func ObserveOpkgResult(pkg string, res run.Result) (OpkgPresence, string) {
	if !validOpkgName(pkg) {
		return OpkgUnknown, "invalid opkg package identity"
	}
	if res.Err != nil || res.WaitErr != nil {
		return OpkgUnknown, "opkg status execution did not complete cleanly"
	}
	if res.ExitCode != 0 {
		return OpkgUnknown, "opkg status reported an operational failure"
	}
	if len(res.Stderr) != 0 {
		return OpkgUnknown, "opkg status returned diagnostics"
	}
	if len(res.Stdout) == 0 {
		return OpkgAbsent, "package is absent from the opkg status database"
	}
	stanza, ok := parseOpkgStatus(string(res.Stdout))
	if !ok {
		return OpkgUnknown, "opkg status returned malformed or ambiguous package data"
	}
	if stanza.pkg != pkg {
		return OpkgUnknown, "opkg status returned a different package identity"
	}
	fields := strings.Fields(stanza.status)
	if len(fields) != 3 || (fields[0] != "install" && fields[0] != "hold" && fields[0] != "deinstall") || fields[2] != "installed" {
		return OpkgUnknown, "opkg package status is not installed"
	}
	return OpkgPresent, "package is installed in the opkg status database"
}

type opkgStanza struct {
	pkg     string
	version string
	status  string
}

// parseOpkgStatus accepts one stanza, ignores indented continuation lines
// (description/conffiles), and rejects malformed lines. Multiple stanzas are
// ambiguous because the requested identity was not exact.
func parseOpkgStatus(output string) (opkgStanza, bool) {
	if output == "" || !strings.HasSuffix(output, "\n") {
		return opkgStanza{}, false
	}
	body := strings.TrimSuffix(output, "\n")
	var stanzas []opkgStanza
	var current opkgStanza
	fields := 0
	flush := func() {
		if fields > 0 {
			stanzas = append(stanzas, current)
			current = opkgStanza{}
			fields = 0
		}
	}
	for _, line := range strings.Split(body, "\n") {
		if strings.TrimSpace(line) == "" {
			flush()
			continue
		}
		if line[0] == ' ' || line[0] == '\t' {
			fields++
			continue
		}
		key, value, ok := strings.Cut(line, ":")
		if !ok || key == "" {
			return opkgStanza{}, false
		}
		value = strings.TrimPrefix(value, " ")
		switch key {
		case "Package":
			current.pkg = value
		case "Version":
			current.version = value
		case "Status":
			current.status = value
		}
		fields++
	}
	flush()
	if len(stanzas) != 1 {
		return opkgStanza{}, false
	}
	stanza := stanzas[0]
	return stanza, stanza.pkg != "" && stanza.status != ""
}

// validOpkgName restricts package names to opkg's literal charset. Colons,
// whitespace, and leading punctuation are rejected so the identity cannot be
// reparsed as an option or a qualified name.
func validOpkgName(value string) bool {
	if len(value) == 0 || len(value) > 128 || !opkgAlphaNumeric(value[0]) {
		return false
	}
	for i := 1; i < len(value); i++ {
		c := value[i]
		if !opkgAlphaNumeric(c) && c != '+' && c != '-' && c != '.' && c != '_' {
			return false
		}
	}
	return true
}

func opkgAlphaNumeric(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= '0' && c <= '9'
}
