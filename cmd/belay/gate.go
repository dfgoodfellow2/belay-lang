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
// always behaved for call requirements.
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
		if c.Verdict.Kind != check.VerdictViolated || !clean[c.File] {
			continue
		}
		if pf, ok := project.File(c.File); ok {
			pf.Errors = append(pf.Errors, c.Err())
		}
	}
	return project
}
