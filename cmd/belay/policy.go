package main

import (
	"fmt"
	"io"
	"os"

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
	// M42 b3: an expired or malformed per-run token is a policy refusal. Fail
	// closed at every door that resolves policy, before any grant is honoured.
	if len(pol.Diagnostics) > 0 {
		writeDiagnostics(stderr, pol.Diagnostics)
		return false
	}
	var errs belayerr.List
	for _, flag := range flags {
		if pol.GrantsFlag(flag) {
			continue
		}
		errs = append(errs, belayerr.PolicyUnauthorized(1, 1, flag, pol.Root, pol.RefusedSibling, pol.NoRepo, check.GovernedFlags))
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
func policyPreambleLines(pol check.Policy, flags []string, authCore bool) []string {
	path := pol.PolicyPath()
	lines := make([]string, 0, len(flags)+len(pol.Tokens)+4)
	// M42 batch 4: when the auth core is in play, record the sealed default
	// that supplies each unset value as loudly as a human grant. The default is
	// maintainer-sealed, not user config, and there is no runtime constructor
	// that can rewrite it. A policy value suppresses its default line (the
	// grant lines below name it instead).
	if authCore {
		if pol.ArgonMaxMiB == 0 {
			lines = append(lines, fmt.Sprintf("policy: sealed default argon_max_mib %d MiB (maintainer-sealed; no policy override)", check.DefaultArgonMaxMiB))
		}
		if pol.SessionTTLSeconds == 0 {
			lines = append(lines, fmt.Sprintf("policy: sealed default session_ttl_seconds %d s (maintainer-sealed; no policy override)", check.DefaultSessionTTLSeconds))
		}
	}
	for _, flag := range flags {
		if !pol.Grants[flag] {
			continue
		}
		lines = append(lines, fmt.Sprintf("policy: grant %s pre-authorized by %s", flag, path))
	}
	for _, t := range pol.TokensForFlags(flags) {
		source := t.Source
		if source == "" {
			source = "BELAY_GRANTS"
		}
		// TR-4: a signed grant records its traceable id and the provenance rung
		// that verified it (never key material). An unsigned token can only be
		// the local-tier wire, and the line says so.
		line := fmt.Sprintf("policy: grant %s scope %q from %s (per-run, expires %d", t.Capability, t.Scope, source, t.ExpiresAt)
		if t.GrantID != "" {
			line += ", grant_id " + t.GrantID
		}
		if t.Signed {
			keySource := t.KeySource
			if keySource == "" {
				keySource = "unknown"
			}
			line += ", signed by " + keySource
		} else {
			line += ", unsigned local"
		}
		line += ")"
		lines = append(lines, line)
	}
	if pol.ArgonMaxMiB > 0 {
		lines = append(lines, fmt.Sprintf("policy: grant argon_max_mib %d pre-authorized by %s", pol.ArgonMaxMiB, path))
	}
	if pol.SessionTTLSeconds > 0 {
		lines = append(lines, fmt.Sprintf("policy: grant session_ttl_seconds %d pre-authorized by %s", pol.SessionTTLSeconds, path))
	}
	return lines
}

// policySessionTTLLines reports invalid/duplicate session TTL values loudly.
// The auth core's default stays in force on an invalid value; a duplicate is
// ignored so a later line cannot silently extend authority.
func policySessionTTLLines(pol check.Policy) []string {
	var lines []string
	if pol.InvalidSessionTTL != "" {
		lines = append(lines, fmt.Sprintf("belay: policy: session_ttl_seconds %q is invalid (%s); the sealed default %d s stays in force", pol.InvalidSessionTTL, pol.InvalidSessionTTLReason, check.DefaultSessionTTLSeconds))
	}
	if pol.DuplicateSessionTTL {
		lines = append(lines, "belay: policy: duplicate session_ttl_seconds line ignored; the first reviewed value stays in force")
	}
	return lines
}

// deprecationLines records the T7 migration: the ambient TTL knob is inert;
// the policy-owned value is the authority.
func authTTLDeprecationLine() string {
	if _, ok := os.LookupEnv("BELAY_AUTH_TTL_SECONDS"); !ok {
		return ""
	}
	return "belay: deprecation: BELAY_AUTH_TTL_SECONDS is ambient and ignored; set `session_ttl_seconds N` in .belay-policy (or a grant source) instead"
}

// unusedGrantLines reports per-run tokens that cover no need in this
// invocation. Nothing unaccounted: the run says which env grants it ignored.
func unusedGrantLines(project *check.Project, pol check.Policy, flags []string) []string {
	var lines []string
	for _, t := range check.UnusedGrantTokens(project, pol, flags) {
		source := t.Source
		if source == "" {
			source = "BELAY_GRANTS"
		}
		lines = append(lines, fmt.Sprintf("belay: grant: unused BELAY_GRANTS entry %s scope %q from %s (no matching need)", t.Capability, t.Scope, source))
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
	return fmt.Sprintf("belay: policy: argon_max_mib %q is invalid (want %d..%d MiB); using the sealed %d MiB default", pol.InvalidArgon, check.ArgonMinMiB, check.ArgonMaxMiB, check.DefaultArgonMaxMiB)
}

// policyArgonDuplicateLine explains that a second `argon_max_mib` line was
// ignored. A later line must never silently raise the reviewed budget.
func policyArgonDuplicateLine(pol check.Policy) string {
	if !pol.DuplicateArgon {
		return ""
	}
	return "belay: policy: duplicate argon_max_mib line ignored; the first reviewed value stays in force"
}
