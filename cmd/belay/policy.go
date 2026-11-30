package main

import (
	"fmt"
	"io"

	"github.com/belay-lang/belay/check"
	belayerr "github.com/belay-lang/belay/errors"
)

// enforcePolicy refuses a governed flag that the human-owned `.belay-policy`
// did not pre-authorize (M39, S2). flags are the governed flags the invocation
// actually set, in deterministic order. On a miss it writes one E_POLICY
// diagnostic per flag (the repair is the human's) and returns false.
//
// A flag is a SELECTION among grants, never the grant: passing `--fs-real`
// without `grant --fs-real` in the policy is exactly the self-service authority
// the file exists to deny.
func enforcePolicy(pol check.Policy, flags []string, stderr io.Writer) bool {
	var errs belayerr.List
	for _, flag := range flags {
		if pol.GrantsFlag(flag) {
			continue
		}
		errs = append(errs, belayerr.PolicyUnauthorized(1, 1, flag, pol.Root, pol.RefusedSibling, pol.NoRepo))
	}
	if len(errs) == 0 {
		return true
	}
	writeDiagnostics(stderr, errs)
	return false
}

// policyPreambleLines renders the loud record of each grant and the file that
// authorized it. The run preamble prints these before any body effect, so the
// executing artifact names every dangerous authority it holds and where the
// human granted it.
func policyPreambleLines(pol check.Policy, flags []string) []string {
	path := pol.PolicyPath()
	lines := make([]string, 0, len(flags)+1)
	for _, flag := range flags {
		if !pol.GrantsFlag(flag) {
			continue
		}
		lines = append(lines, fmt.Sprintf("policy: grant %s pre-authorized by %s", flag, path))
	}
	if pol.ArgonMaxMiB > 0 {
		lines = append(lines, fmt.Sprintf("policy: grant argon_max_mib %d pre-authorized by %s", pol.ArgonMaxMiB, path))
	}
	return lines
}

// stringListContains reports whether a repeatable string flag collected name.
func stringListContains(list stringList, name string) bool {
	for _, got := range list {
		if got == name {
			return true
		}
	}
	return false
}

// policyArgonInvalidLine explains a rejected `argon_max_mib` value. The default
// stays in force, but the fallback is never silent (S1/A1).
func policyArgonInvalidLine(pol check.Policy) string {
	if pol.InvalidArgon == "" {
		return ""
	}
	return fmt.Sprintf("belay: policy: argon_max_mib %q is invalid (want 19..1024 MiB); using the 128 MiB default", pol.InvalidArgon)
}

// policyArgonDuplicateLine explains that a second `argon_max_mib` line was
// ignored. A later line must never silently raise the reviewed budget.
func policyArgonDuplicateLine(pol check.Policy) string {
	if !pol.DuplicateArgon {
		return ""
	}
	return "belay: policy: duplicate argon_max_mib line ignored; the first reviewed value stays in force"
}
