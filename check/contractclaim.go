package check

import "github.com/belay-lang/belay/syntax"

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
// The result never adds an error: the fast gate stays fast.
func (c *checker) auditContracts(name string, params []syntax.Param, contracts []syntax.Contract, site syntax.DeclSite) {
	scope := NewScope(nil)
	for _, p := range params {
		scope.Define(Symbol{Name: p.Name, Type: FromSyntax(p.Type), Kind: SymParam})
	}
	p := newClaimant(c, scope)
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
	}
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
