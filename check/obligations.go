package check

import (
	"fmt"
	"strings"
)

// Obligation is one unproven claim surfaced as a NAMED work item (M33). The
// obligations list is the agent's work list: `belay check --obligations`
// writes it to obligations.json, and the agent loop consumes it as the output
// contract between the fast gate and the next action. Nothing new is analysed
// here — the list is a stable projection of the z3-free contract claims and the
// construction-site FieldChecks the checker already records.
type Obligation struct {
	// Surface is `file:line` — where the claim lives, in the form an agent
	// can open directly.
	Surface string `json:"surface"`
	// Kind is one of "contract", "law", or "field-claim-guard". It is the
	// classification logs group by; the diagnostic ID is the other half
	// (M33 batch 3).
	Kind string `json:"kind"`
	// Claim is the claim text exactly as the checker rendered it (the same
	// text `belay proof` and the runtime guard use).
	Claim string `json:"claim"`
	// Reason is the checker's honest explanation of why it did not decide
	// the claim. Empty only for a FieldCheck, where the reason is implicit:
	// the local prover could not establish it.
	Reason string `json:"reason"`
	// Decide names what would decide it — the shortest honest next move.
	Decide string `json:"what_would_decide_it"`
}

// Obligation kinds. They are stable strings: the agent loop and any telemetry
// group by them, so they never change once shipped.
const (
	ObligationContract   = "contract"
	ObligationLaw        = "law"
	ObligationFieldGuard = "field-claim-guard"
	// ObligationRuntime is a check the runtime must perform because the
	// property is not statically decidable. M36b's `live(p)` (session expiry)
	// is the first entry: it is recorded so it is never silently skipped.
	ObligationRuntime = "runtime"
)

// ObligationsForFile projects one checked file's advisory records into the
// agent's work list. Only claims the checker did NOT decide are included:
// proven claims need no action, and a decided violation is a diagnostic (exit
// 2), not an obligation — the gate already failed. Every unproven contract or
// law claim, and every recorded runtime field guard, appears exactly once.
//
// The order is deterministic: contract/law claims in declaration order, then
// construction guards in body order, exactly as the checker walked them.
func ObligationsForFile(name string, res *Result) []Obligation {
	if res == nil {
		return nil
	}
	out := make([]Obligation, 0, len(res.Claims))
	// A `scoped_to` claim is discharged BY SCOPE when the body derived a scope
	// from the Principal (M36b provenance elaboration). Suppress exactly that
	// obligation; the provider's filter correctness remains the audit boundary.
	scopeProven := make(map[string]bool)
	if res.Summary != nil {
		for _, fn := range res.Summary.Functions {
			if len(fn.ScopeProven) > 0 {
				scopeProven[fn.Name] = true
			}
		}
	}
	for _, c := range res.Claims {
		if c.Status != ClaimUnproven {
			continue
		}
		if scopeProven[c.Function] && strings.Contains(c.Claim, "scoped_to") {
			continue
		}
		kind := ObligationContract
		if strings.HasPrefix(c.Function, "law ") {
			kind = ObligationLaw
		}
		out = append(out, Obligation{
			Surface: surface(name, c.Line, c.Col),
			Kind:    kind,
			Claim:   c.Claim,
			Reason:  c.Reason,
			Decide:  decideForUnproven(kind, c.Reason),
		})
	}
	if res.Summary == nil {
		return out
	}
	for _, fn := range res.Summary.Functions {
		for _, live := range fn.LiveObligations {
			out = append(out, Obligation{
				Surface: surface(name, live.Line, live.Col),
				Kind:    ObligationRuntime,
				Claim:   "live(" + live.Principal + ": Principal<" + live.Role + ">)",
				Reason:  "time-dependent: session expiry is not statically decidable",
				Decide:  "the harness re-checks expiry at every identity-bound call; failure is AuthError.expired or a fail-closed abort",
			})
		}
		for _, fc := range fn.FieldChecks {
			out = append(out, Obligation{
				Surface: surface(name, fc.Line, fc.Col),
				Kind:    ObligationFieldGuard,
				Claim:   fc.Claim,
				Reason:  "not decided locally at the construction site; a runtime guard enforces it",
				Decide:  decideForUnproven(ObligationFieldGuard, ""),
			})
		}
	}
	return out
}

// surface renders `file:line`. The column is deliberately omitted: obligations
// are work items, and a line is the unit an agent edits. The internal records
// keep the column for the runtime guard.
func surface(name string, line, _ int) string {
	if line <= 0 {
		return name
	}
	return fmt.Sprintf("%s:%d", name, line)
}

// decideForUnproven states the shortest honest next move for one obligation.
// It never suggests weakening the claim: the list says how to prove it, not how
// to talk the checker out of it.
func decideForUnproven(kind, reason string) string {
	switch kind {
	case ObligationLaw:
		return "run `belay proof`; a bound or a lemma may bring it into the fragment"
	case ObligationFieldGuard:
		return "establish it from the caller's `requires` or the `when` branch that proves it (the runtime guard is the fallback)"
	default:
		// A contract claim is decided by the solver gate. When the fast
		// prover's reason names an unbounded/overflow-possible term, the
		// checker can also decide it once the input is bounded, so name the
		// cheaper door first.
		if strings.Contains(reason, "unbounded") || strings.Contains(reason, "not decided") {
			return "bound the input via `requires`, or run `belay proof`"
		}
		return "run `belay proof`"
	}
}
