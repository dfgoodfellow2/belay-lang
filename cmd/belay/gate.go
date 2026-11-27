package main

import (
	"time"

	"github.com/belay-lang/belay/check"
)

// gateProject loads sources as one project and folds every enforcing obligation
// into the project's per-file diagnostics. It is the single obligation surface
// consumed by `belay check`, `belay run`, and `belay test`: a program it rejects
// is rejected identically at every door (M30, "one gate, three doors").
//
// The project loader already runs the project-wide passes that a bare body
// check skips — checkNames (E_COLLISION), GET-safety, duplicate impls,
// world-collision/reserved-name checks, and resolveCalls (E_NO_CAP). The
// z3-free contract audit attaches decided `violated` claims as errors (M30's
// refinement of M22: undecided teaches, refuted rejects). Finally, the
// solver-backed call obligations — direct calls AND spawn edges — are evaluated
// and only definite violations become errors, exactly as `belay check` has
// always behaved for call requirements. M34 adds one enforcement: when the
// callee dropped a field-claim runtime guard by assuming its `requires`, an
// undecided obligation is an error too (the discharge's precondition must be
// established at every call site).
func gateProject(sources []check.Source, world string, opts check.ProjectOptions) *check.Project {
	project := check.LoadProjectInWorldWithOptions(sources, world, opts)

	// A file that already failed is not proved further; its first diagnostic is
	// the actionable one. This mirrors runCheck's long-standing rule.
	clean := make(map[string]bool, len(project.Files))
	for _, pf := range project.Files {
		if len(pf.Errors) == 0 {
			clean[pf.Name] = true
		}
	}
	for _, c := range project.CallObligations(check.NewZ3(2 * time.Second)) {
		if !clean[c.File] {
			continue
		}
		switch c.Verdict.Kind {
		case check.VerdictViolated:
			// A definite violation is always an error, as before.
		case check.VerdictUnknown:
			// M34: an undecided call requirement is normally advisory. It is
			// NOT advisory when the callee dropped a field-claim runtime guard
			// by assuming this requirement: trusting an unproven promise is
			// exactly the wave-5 critical. Every call site must establish it.
			if !project.RequiresDischargeFor(c.Callee) {
				continue
			}
		default:
			continue
		}
		e := c.Err()
		if e == nil {
			continue
		}
		if c.Verdict.Kind == check.VerdictUnknown {
			e.Hints = append(e.Hints,
				"the callee's field claim was discharged by assuming this call's `requires`, so a runtime guard was omitted",
				"establish it at this call site: guard the argument (`when smt.ge(x, 0)`), pass a value that satisfies it, or add a matching `requires` to the caller",
				"an undecided precondition is not trusted when a declared invariant depends on it (M34)")
		}
		if pf, ok := project.File(c.File); ok {
			pf.Errors = append(pf.Errors, e)
		}
	}
	return project
}
