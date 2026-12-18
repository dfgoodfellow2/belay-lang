package check

import (
	"sort"
	"strconv"
	"strings"

	belayerr "github.com/belay-lang/belay/errors"
	"github.com/belay-lang/belay/syntax"
)

// ContractClaimStatus is the z3-free prover's verdict for one contract claim.
// These are advisory records, not diagnostics: `belay check` surfaces them so
// the agent sees what the default gate could decide, while `belay proof` remains
// the enforcing gate (M22 decision: check teaches, proof enforces).
type ContractClaimStatus string

const (
	// ClaimProven means the conservative interval prover decided the claim
	// holds for every input the requires admit.
	ClaimProven ContractClaimStatus = "proven"
	// ClaimViolated means the prover decided the claim is false for some
	// admitted input. This is the DeepSeek finding's fix: a provably false
	// contract is no longer silently green.
	ClaimViolated ContractClaimStatus = "violated"
	// ClaimUnproven means the claim is outside the z3-free fragment (opaque
	// terms, an unbounded/overflow-possible arithmetic term, or a shape the
	// interval prover does not handle). Honest, not an error.
	ClaimUnproven ContractClaimStatus = "unproven"
	// ClaimDeprecated is the advisory marking status (D-V2). It is not a proof
	// verdict: the declaration is still green, and the message carries the
	// migration path. The row is emitted once per deprecated declaration.
	ClaimDeprecated ContractClaimStatus = "deprecated"
	// ClaimAuditVerified is a foreign seam claim's honest status (TF-1). The
	// implementation is Go and cannot be proven; the claim is backed by the
	// hash-pinned .belay-audit grant plus conformance fixtures. Never
	// ClaimProven, never an error.
	ClaimAuditVerified ContractClaimStatus = "audit-verified"
	// ClaimAdvisory is a vocabulary advisory (law-conformance arc L2). It is
	// not a proof verdict and carries no obligation: the row explains what a
	// declaration does NOT do, so a reader never mistakes a binding for a
	// conformance claim. Like ClaimDeprecated it is always green, never
	// counted in a verdict tally, and never changes an exit code. In
	// obligations.json it is the only row carrying a status value; absence of
	// the field means the row is work (unproven), presence means it is not.
	ClaimAdvisory ContractClaimStatus = "advisory"
)

// ContractClaim is one advisory record from the z3-free contract prover. It is
// attached to a checker Result and rendered by `belay check`.
type ContractClaim struct {
	Function string              `json:"function"`
	Claim    string              `json:"claim"`
	Line     int                 `json:"line"`
	Col      int                 `json:"col"`
	Status   ContractClaimStatus `json:"status"`
	Reason   string              `json:"reason,omitempty"`
}

// auditContracts runs the conservative z3-free prover over one declaration's
// contract claims. Requires supply the interval bounds; each ensures is decided
// as a linear comparison over parameters and integer literals. Everything the
// fragment cannot decide is recorded as an unproven obligation, never guessed.
//
// M30 refined the M22 boundary: an UNPROVEN claim teaches (advisory, non-fatal),
// but a DECIDED `violated` claim is a refutation and adds an E_COUNTEREXAMPLE
// error. The same `violated` record is still surfaced in Claims, so the teaching
// surface and the exit code agree.
func (c *checker) auditContracts(name string, params []syntax.Param, contracts []syntax.Contract, site syntax.DeclSite) {
	c.auditContractsBody(name, params, contracts, nil, site)
}

// auditContractsBody is auditContracts with an optional declaring body. When the
// body is available (an impl method), `result` binds to the body's value, so an
// ensures over a cheaply-decidable return (a literal or a simple arithmetic
// expression) is decided against what the method actually returns. Without a
// body the audit stays signature-only and records unproven.
func (c *checker) auditContractsBody(name string, params []syntax.Param, contracts []syntax.Contract, body *syntax.Body, site syntax.DeclSite) {
	scope := NewScope(nil)
	for _, p := range params {
		scope.Define(Symbol{Name: p.Name, Type: FromSyntax(p.Type), Kind: SymParam})
	}
	if body != nil && body.HasResult && body.Result != nil {
		// Bind `result` to the body's value. The claimant inlines symbolic
		// values, so a literal return decides the claim and an opaque return
		// stays unproven (never guessed).
		scope.Define(Symbol{Name: "result", Type: IntType(), Kind: SymLocal, Value: body.Result})
	}
	p := newClaimant(c, scope)
	for _, ct := range contracts {
		if ct.Kind == syntax.ContractDeprecated {
			// D-V2: one advisory row PER DECLARATION (not per call site), with
			// the migration path as the reason. It is not a proof obligation.
			c.contractClaims = append(c.contractClaims, ContractClaim{
				Function: name,
				Claim:    "deprecated " + ct.Canonical(),
				Line:     site.Line,
				Col:      site.Col,
				Status:   ClaimDeprecated,
				Reason:   ct.Deprecated,
			})
		}
	}
	for _, ct := range contracts {
		if ct.Kind == syntax.ContractRequires {
			p.addContractAssume(ct)
		}
	}
	for _, ct := range contracts {
		if ct.Kind != syntax.ContractEnsures {
			continue
		}
		tri, reason := p.decideContract(ct)
		status := ClaimUnproven
		switch tri {
		case claimTrue:
			status = ClaimProven
			reason = ""
		case claimFalse:
			status = ClaimViolated
		}
		c.contractClaims = append(c.contractClaims, ContractClaim{
			Function: name,
			Claim:    "ensures " + ct.Canonical(),
			Line:     site.Line,
			Col:      site.Col,
			Status:   status,
			Reason:   reason,
		})
		if tri == claimFalse {
			c.add(refutedClaimError(site, "ensures "+ct.Canonical()))
		}
	}
}

// auditForeignContracts records the honest seam claim (TF-1). A foreign's
// ensures is NEVER proven: the implementation is Go, across the seam, and the
// checker has no body to walk. A trusted foreign with a .belay-audit grant gets
// ONE audit-verified row per ensures line, naming the grant and the
// conformance-fixture discipline as the evidence. An untrusted foreign (or a
// trusted one without a grant, which check already refuses) gets no row: its
// story is the untrusted-taint path, not an audited promise.
func (c *checker) auditForeignContracts(x *syntax.ForeignDecl, site syntax.DeclSite) {
	if x == nil || !x.Trusted || c.auditedForeigns[x.Name] == "" {
		return
	}
	for _, ct := range x.Contracts {
		if ct.Kind != syntax.ContractEnsures {
			continue
		}
		c.contractClaims = append(c.contractClaims, ContractClaim{
			Function: x.Name,
			Claim:    "ensures " + ct.Canonical(),
			Line:     site.Line,
			Col:      site.Col,
			Status:   ClaimAuditVerified,
			Reason: "audit-verified by the hash-pinned `.belay-audit` grant for `" + x.Name +
				"`; behavior is CI-pinned by conformance fixtures; the implementation is not proven",
		})
	}
}

// refutedClaimError renders a decided violation as an enforcing diagnostic. The
// z3-free prover has no model, so the hint names the refutation source rather
// than fabricating a counterexample value.
func refutedClaimError(site syntax.DeclSite, claim string) *belayerr.Err {
	e := belayerr.Counterexample(site.Line, site.Col, claim, nil)
	e.Hints = append([]string{"the z3-free prover refuted this claim over every admitted input"}, e.Hints...)
	return e
}

// contractOperandNames returns the identifiers a contract citation operand may
// bind to: the declaration's parameters, its body's `let` locals (a contract may
// name a computed local, e.g. `ensures smt.le(prod, 100)`), and the contract
// keyword `result` (M30). Sorted for stable did-you-mean candidates.
func contractOperandNames(params []syntax.Param, body *syntax.Body) []string {
	names := make([]string, 0, len(params)+1)
	for _, p := range params {
		names = append(names, p.Name)
	}
	if body != nil {
		for _, st := range body.Stmts {
			if st.Kind == syntax.StmtLet && st.Name != "" {
				names = append(names, st.Name)
			}
		}
	}
	names = append(names, "result")
	sort.Strings(names)
	return names
}

// checkContractOperands resolves every symbol operand of a contract citation
// against the enclosing declaration's declared parameters (M30). The cited WORD
// was already exact-match checked (M23); its OPERANDS were not, so an unbound
// identifier such as `zzz` or the stale head of `r.balance` was silently
// admitted. A miss is the same E_UNMATCHED_WORD family as a word miss, naming
// the operand and offering did-you-mean candidates. Compound claims bind their
// own variables, so only plain citations are walked.
func (c *checker) checkContractOperands(contracts []syntax.Contract, params []syntax.Param, site syntax.DeclSite) {
	c.checkContractOperandsBody(contracts, params, nil, site)
}

// checkContractOperandsBody is checkContractOperands with the declaring body, so
// a contract may legitimately name a body `let` local.
func (c *checker) checkContractOperandsBody(contracts []syntax.Contract, params []syntax.Param, body *syntax.Body, site syntax.DeclSite) {
	names := contractOperandNames(params, body)
	known := make(map[string]bool, len(names))
	for _, n := range names {
		known[n] = true
	}
	for _, ct := range contracts {
		if ct.Claim != nil {
			continue
		}
		c.checkVerbOperands(ct.Verb, known, names, site)
	}
}

// checkVerbOperandList resolves the operands of a composite verb's ensures
// citations (a VerbDecl has no Contract wrapper) against its parameters.
func (c *checker) checkVerbOperandList(verbs []syntax.VerbInstance, params []syntax.Param, site syntax.DeclSite) {
	names := contractOperandNames(params, nil)
	known := make(map[string]bool, len(names))
	for _, n := range names {
		known[n] = true
	}
	for _, v := range verbs {
		c.checkVerbOperands(v, known, names, site)
	}
}

// checkVerbOperands walks one citation's arguments. Only symbol operands are
// resolved; literals and atoms are self-contained. For a dotted operand the
// HEAD is the binding (`r.balance` binds through `r`), so that is what the miss
// names.
func (c *checker) checkVerbOperands(v syntax.VerbInstance, known map[string]bool, names []string, site syntax.DeclSite) {
	for _, a := range v.Args {
		if a.Kind != syntax.ArgSym {
			continue
		}
		head := a.Value
		if i := strings.IndexByte(head, '.'); i >= 0 {
			head = head[:i]
		}
		if head == "" || known[head] {
			continue
		}
		c.add(belayerr.UnmatchedWord(site.Line, site.Col, head, names))
	}
}

// auditLaw runs the conservative z3-free prover over one program-scoped `law`
// declaration (M26). A law is a claim universally quantified over its `for`
// bindings; the bindings are the claimant's parameters. The interval prover
// decides what it can and records everything else as an unproven obligation:
// the requirement is that no law is ever silently green on the default command,
// not that every law is decided without a solver.
//
// `law nonnegative: for n: Int; 0 <= n` is the motivating case: it is false
// (n = -1), and with n unbounded the interval prover cannot refute it, so the
// claim is reported `unproven` rather than omitted. `belay proof` still refutes
// it with z3.
func (c *checker) auditLaw(law *syntax.LawDecl, site syntax.DeclSite) {
	if law == nil {
		return
	}
	scope := NewScope(nil)
	for _, q := range law.For {
		scope.Define(Symbol{Name: q.Name, Type: FromSyntax(q.Type), Kind: SymParam})
	}
	p := newClaimant(c, scope)
	for _, claim := range law.Claims {
		tri := p.decide(claim, nil)
		status := ClaimUnproven
		reason := "outside the z3-free Boolean/linear fragment (opaque term, unbounded relation, or overflow-possible arithmetic)"
		switch tri {
		case claimTrue:
			status = ClaimProven
			reason = ""
		case claimFalse:
			status = ClaimViolated
			reason = "the z3-free prover refuted the law"
		}
		c.contractClaims = append(c.contractClaims, ContractClaim{
			Function: "law " + law.Name,
			Claim:    "law " + law.Name + ": " + syntax.RenderClaim(claim),
			Line:     site.Line,
			Col:      site.Col,
			Status:   status,
			Reason:   reason,
		})
		if tri == claimFalse {
			// PK-6 / D-P-6: a pack-admitted law is refuted by the CONSUMER's
			// checker, so the diagnostic names the pack ref that carried the
			// claim. Installation proves nothing beyond the hash; the
			// counterexample belongs to the consumer's context.
			if c.pack != "" {
				c.add(belayerr.PackLawCounterexample(
					site.Line, site.Col, law.Name, syntax.RenderClaim(claim), c.pack))
			} else {
				c.add(refutedClaimError(site, "law "+law.Name+": "+syntax.RenderClaim(claim)))
			}
		}
	}
}

// auditLawBindingAdvisory records the L2 vocabulary advisory for a central
// law that `lawTargets` binds to at least one function whose contracts carry
// no `ensures`. The M3 heuristic guesses a binding from parameter types; a
// binding alone conforms nobody — the bound function's `ensures` lines are
// the conformance vocabulary. Without this row, a law sitting next to a
// requires-only function reads as if the pair declared a conformance that
// nothing in the program states. The advisory is a ContractClaim with
// ClaimAdvisory status: green, never counted, exit-neutral, and carried into
// obligations.json so a machine can tell vocabulary from obligation.
//
// A quantifier-less law binds nothing, so it gets no row: there is no
// type-guessed binding to disclaim.
func (c *checker) auditLawBindingAdvisory(law *syntax.LawDecl, site syntax.DeclSite, fns []*FnLike) {
	if law == nil || len(law.For) == 0 {
		return
	}
	targets, _ := lawTargets(fns, law)
	bound := 0
	for _, t := range targets {
		if t.fn == nil {
			continue
		}
		bound++
		for _, ct := range t.fn.Contracts {
			if ct.Kind == syntax.ContractEnsures {
				// The binding carries a conformance vocabulary; nothing to
				// disclaim.
				return
			}
		}
	}
	if bound == 0 {
		return
	}
	c.contractClaims = append(c.contractClaims, ContractClaim{
		Function: "law " + law.Name,
		Claim:    "law " + law.Name + " binds " + strconv.Itoa(bound) + " functions; vocabulary-only — no conformance obligation",
		Line:     site.Line,
		Col:      site.Col,
		Status:   ClaimAdvisory,
		Reason:   "no bound function declares an `ensures`; the type-matched binding names no conformance",
	})
}

// requiresOnly filters a declaration's contracts down to its `requires`
// clauses. M33 keeps them in scope while the body is checked: a precondition is
// a caller-guaranteed fact, so constructions inside the body may assume it.
func requiresOnly(contracts []syntax.Contract) []syntax.Contract {
	var out []syntax.Contract
	for _, ct := range contracts {
		if ct.Kind == syntax.ContractRequires {
			out = append(out, ct)
		}
	}
	return out
}

// addContractAssume records a requires clause as interval bounds. Base condition
// verbs and the `smt.` comparison pack both linearize; anything else is dropped
// conservatively (dropping a fact can only make a later proof weaker).
func (p *claimant) addContractAssume(ct syntax.Contract) {
	if ct.Claim != nil {
		p.addClaimAssume(ct.Claim, nil, false)
		return
	}
	rels, ok := contractRelations(ct.Verb)
	if !ok {
		return
	}
	for _, rel := range rels {
		p.env.addCompare(rel.op, p.linBody(rel.left), p.linBody(rel.right))
	}
}

// decideContract decides one ensures claim. A compound claim goes through the
// three-valued Boolean prover; a citation must reduce to a single linear
// comparison. Anything else is unproven with a reason.
func (p *claimant) decideContract(ct syntax.Contract) (claimTri, string) {
	if ct.Claim != nil {
		tri := p.decide(ct.Claim, nil)
		if tri == claimUnknown {
			return claimUnknown, "outside the z3-free Boolean/linear fragment (opaque term or overflow-possible arithmetic)"
		}
		return tri, ""
	}
	rels, ok := contractRelations(ct.Verb)
	if !ok || len(rels) != 1 {
		return claimUnknown, "outside the z3-free linear comparison fragment"
	}
	rel := rels[0]
	tri := p.env.evalCompare(rel.op, p.linBody(rel.left), p.linBody(rel.right))
	if tri == claimUnknown {
		return claimUnknown, "not decided by the interval prover (unbounded or overflow-possible term)"
	}
	return tri, ""
}

// contractRelations maps a contract citation to integer relations. The `smt.`
// pack is the claim-level comparison set; Base condition verbs (is_positive,
// is_at_least, ...) map through conditionRelations. ok is false when the verb is
// outside the fragment.
func contractRelations(v syntax.VerbInstance) ([]relation, bool) {
	if v.HasArgs {
		two := func(op string) ([]relation, bool) {
			l, r := verbArgBody(v, 0), verbArgBody(v, 1)
			if l == nil || r == nil {
				return nil, false
			}
			return []relation{{op: op, left: l, right: r}}, true
		}
		switch v.Name {
		case "smt.eq":
			return two("==")
		case "smt.ne":
			return two("!=")
		case "smt.lt":
			return two("<")
		case "smt.le":
			return two("<=")
		case "smt.gt":
			return two(">")
		case "smt.ge":
			return two(">=")
		}
		if rels := conditionRelations(v); len(rels) > 0 {
			return rels, true
		}
	}
	return nil, false
}

// verbArgBody converts one citation argument into the body expression the
// linearizer understands.
func verbArgBody(v syntax.VerbInstance, i int) syntax.BodyExpr {
	if i >= len(v.Args) {
		return nil
	}
	a := v.Args[i]
	switch a.Kind {
	case syntax.ArgSym:
		return &syntax.SymExpr{Name: a.Value}
	case syntax.ArgLiteral:
		switch a.Lit {
		case syntax.LitInt:
			return &syntax.LitBodyExpr{Kind: syntax.LitInt, Text: a.Value}
		case syntax.LitString:
			return &syntax.LitBodyExpr{Kind: syntax.LitString, Text: a.Value}
		}
	}
	return nil
}
