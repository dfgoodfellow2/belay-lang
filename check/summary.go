package check

// Effect is one capability method invocation recorded while checking a body.
// Method calls on capability parameters are the only M2 effects; they are
// always allowed when the capability is in scope, because in scope means the
// caller was handed the capability.
type Effect struct {
	Function   string
	Capability string // the capability symbol's name
	Method     string // the method name after the capability receiver
	Line       int
	Col        int
}

// Call is a callee that the body referenced but M2 does not resolve. It is
// recorded rather than rejected: cross-file resolution and requirement
// checking are M3, and this list is the seam they consume.
type Call struct {
	Function string
	Callee   string // dotted callee as written, e.g. `Report.render`
	// Target is the bare shared-dictionary name a module-qualified callee
	// resolves to (M19), e.g. `balance_of` for `users.balance_of`. It is ""
	// for an unqualified callee, where Callee is already the dictionary key.
	Target string
	// MethodHead and Method (M34) identify a dotted capability/interface
	// method call: MethodHead is the authority head whose closure declares the
	// method, and Method is its declared name. They are "" for every other
	// call shape. The pair lets call-obligation generation resolve the
	// method's declared `requires` without re-deriving the receiver type, so
	// an interface call carries the same obligations as a bare call.
	MethodHead string
	Method     string
	// ArgOffset is the index of the first call argument that binds the
	// callee's declared parameters. It is 0 for an ordinary call and 1 for a
	// structural `spawn(name, args...)`, whose first argument is the task-name
	// literal (M30).
	ArgOffset int
	Line      int
	Col       int
}

// ParamSummary is one parameter as the checker saw it.
type ParamSummary struct {
	Name       string
	Type       Type
	Capability bool
}

// CapabilityRequirement records one callee capability parameter together with
// the caller's argument as M4 resolved it. Satisfied requirements are recorded
// on the caller's summary; an unsatisfied one also produces E_NO_CAP.
type CapabilityRequirement struct {
	Callee    string
	Param     string
	Required  Type
	Provided  Type // Unknown when the argument is absent or has no known type
	Satisfied bool
	Line      int
	Col       int
}

// FieldCheck is one field-claim obligation the checker could not prove at a
// construction site (M14a). It is a REQUIRED RUNTIME CHECK: M14b's interpreter
// and C backend insert an `E_RUNTIME "field claim violated: ..."` guard at the
// recorded position. `belay check` reports it as an INFO item, never an error;
// the runtime check enforces it.
type FieldCheck struct {
	Function     string `json:"function"`
	Construction string `json:"construction"`
	Field        string `json:"field"`
	Claim        string `json:"claim"`
	Line         int    `json:"line"`
	Col          int    `json:"col"`
	// Hint teaches the proving context at the moment of need (M31): the
	// claim is still enforced by a runtime guard, and it becomes static proof
	// inside a `when` branch that establishes it (or from the caller's
	// `requires`).
	Hint string `json:"hint,omitempty"`
}

// FunctionSummary is the per-function record produced by body checking and
// consumed by the project pass.
//
// Capabilities lists the effects the function was *granted* by its signature.
// Effects lists the effects it *used*. Calls lists callees it made but that
// were not local symbols. M4 resolves each Call against the project table:
// another fn yields its FunctionSummary (capabilities + requires contracts), a
// foreign name yields its bounds and accepted risks, and anything else stays
// external and is recorded, not rejected. Requirements records the capability
// arguments checked at each resolved call site.
type FunctionSummary struct {
	Name         string
	Kind         string // "fn" or "route"
	Params       []ParamSummary
	Return       Type
	Capabilities []string // capability parameter names: the function's grants
	Effects      []Effect // capability method calls made in the body
	Calls        []Call   // unresolved callees, for cross-file checking
	Requirements []CapabilityRequirement
	FieldChecks  []FieldCheck // required runtime field-claim checks (M14a)
	// RequiresDischarge is true when at least one field claim in this body was
	// proven ONLY because the enclosing declaration's `requires` were assumed
	// (M33/M34). Such a function has dropped a runtime guard on the strength of
	// a caller-guaranteed fact, so every call site must PROVE that fact; the
	// gate treats an undecided call obligation to this callee as an error.
	RequiresDischarge bool
	// ScopeProven lists `scoped_to` contract lines discharged by a scoped read
	// in the body (M36b provenance elaboration). They do not become unproven
	// obligations; the provider's predicate is still the audited boundary.
	ScopeProven []string
	// LiveObligations records the runtime `live(p)` checks this declaration
	// requires. Time is not statically decidable, so each entry is an honest
	// runtime obligation (kind: runtime, reason: time-dependent), never a
	// silent skip.
	LiveObligations []LiveObligation
	// LoopBounds records the derived bound claim of every counted loop in this
	// body (IT-2). The loop header's `at_most(N)` is one word with two
	// positions: it is a structural bound AND a contract claim `n <= N` on the
	// summary, so the bound is visible in the signature's claims without a
	// second authored line (Q11). Status is the check-time verdict (PROVEN when
	// the z3-free prover decides it, UNKNOWN otherwise); the runtime guard is
	// what enforces it.
	LoopBounds []LoopBound
	Line       int
	Col        int
}

// LoopBound is one counted loop's derived bound claim (IT-2). Claim is the
// rendered `ensures at_most(N, trips)` clause; Status/Reason are the check-time
// prover's verdict, carried to the proof door so check and proof never disagree.
type LoopBound struct {
	Var    string
	Claim  string
	Status ContractClaimStatus
	Reason string
	Line   int
	Col    int
}

// LiveObligation is one runtime session-liveness check. The harness re-checks
// expiry at the declaration's identity boundary; failure is a Result value
// (AuthError.expired) or a fail-closed abort of a Unit effect.
type LiveObligation struct {
	Principal string
	Role      string
	Line      int
	Col       int
}

// Summary is the per-file result of body checking.
type Summary struct {
	Functions []FunctionSummary
	// RouteLaw is the derived central law (M36b): the route enumeration is the
	// proof that every route is identity-accounted.
	RouteLaw string
}

// Function returns the summary for name, if present.
func (s *Summary) Function(name string) (FunctionSummary, bool) {
	if s == nil {
		return FunctionSummary{}, false
	}
	for _, fn := range s.Functions {
		if fn.Name == name {
			return fn, true
		}
	}
	return FunctionSummary{}, false
}
