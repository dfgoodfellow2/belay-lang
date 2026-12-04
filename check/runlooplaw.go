package check

import (
	"strings"

	belayerr "github.com/belay-lang/belay/errors"
	"github.com/belay-lang/belay/syntax"
)

// checkRunloopLaws decomposes the runloop's induction into one preservation
// obligation per arm (IT-5 invariant row). The init row already records that
// init establishes the invariant; what was missing is the step: every handled
// event's `Result.ok(new_state)` must preserve it. The objection "the prover
// cannot see inside the loop" is only half the induction — the prover does not
// need to, because the handler is an ordinary fn whose body it can read.
//
// The adapter is deliberately narrow and honest. It locates the handler body's
// final `Result.ok(payload)`, substitutes the invariant fn's parameter with
// that payload, folds record-construction field selections and `let` inlines,
// and decides the resulting Bool body with the same z3-free machinery
// (claimant.decideBody over linBody/conditionRelations) that decides contracts
// and field claims. A reconstruction the prover can refute is E_COUNTEREXAMPLE
// naming the failing arm; anything opaque stays `unproven` and names the arm
// and handler, never guessed green.
//
// The claim text is the obligation's identity: `ensures <inv>(new_state)
// [runloop <loop> arm <Variant> -> <handler>]`. The Function field names the
// loop, so the obligation groups with the other contract claims for the loop
// rather than pretending to be an ordinary fn's `ensures`.
func (c *checker) checkRunloopLaws(x *syntax.RunloopDecl) {
	if x == nil || x.Invariant == "" {
		return
	}
	invBody := c.bodies[x.Invariant]
	invParams := c.fnParams[x.Invariant]
	if invBody == nil || len(invParams) != 1 {
		// The invariant signature row already diagnosed the shape; a body we
		// could not parse is likewise outside this adapter, not silently proven.
		return
	}
	param := invParams[0].Name
	for _, arm := range x.Arms {
		variant := armVariant(arm.Variant)
		claim := "ensures " + x.Invariant + "(new_state) [runloop " + x.Name +
			" arm " + variant + " -> " + arm.Handler + "]"
		handlerBody := c.bodies[arm.Handler]
		payload, ok := handlerOkPayload(handlerBody)
		if !ok {
			c.recordRunloopLaw(x, claim, claimUnknown,
				"the handler has no direct `Result.ok(payload)` to substitute; the reconstructed state is opaque")
			continue
		}
		tri, reason := c.decideRunloopPreservation(invBody, param, payload)
		c.recordRunloopLaw(x, claim, tri, reason)
	}
}

// recordRunloopLaw appends the advisory claim and, when the reconstruction is
// refuted, the enforcing counterexample. A violated record is both surfaced in
// Claims and raised as E_COUNTEREXAMPLE, exactly the contract-audit boundary:
// the teaching surface and the exit code agree.
func (c *checker) recordRunloopLaw(x *syntax.RunloopDecl, claim string, tri claimTri, reason string) {
	status := ClaimUnproven
	switch tri {
	case claimTrue:
		status = ClaimProven
		reason = ""
	case claimFalse:
		status = ClaimViolated
		if reason == "" {
			reason = "the z3-free prover refuted the reconstructed state"
		}
	}
	c.contractClaims = append(c.contractClaims, ContractClaim{
		Function: x.Name,
		Claim:    claim,
		Line:     x.Line,
		Col:      x.Col,
		Status:   status,
		Reason:   reason,
	})
	if tri == claimFalse {
		e := belayerr.Counterexample(x.Line, x.Col, claim, nil)
		e.Hints = append([]string{
			"the handler reconstructs a state that violates the runloop invariant",
			"change the reconstruction, or strengthen the arm's guard so the state cannot be built",
		}, e.Hints...)
		c.add(e)
	}
}

// handlerOkPayload locates a handler body's `Result.ok(payload)` and returns
// the payload expression. A final value that is a `let` alias is followed (a
// handler commonly builds `let next = ...` and returns `Result.ok(next)`). A
// final `dispatch`/branch value is not one fixed reconstruction, so it is
// reported opaque rather than guessed.
func handlerOkPayload(body *syntax.Body) (syntax.BodyExpr, bool) {
	if body == nil || !body.HasResult || body.Result == nil {
		return nil, false
	}
	lets := make(map[string]syntax.BodyExpr)
	for _, st := range body.Stmts {
		if st.Kind == syntax.StmtLet && st.Name != "" {
			lets[st.Name] = st.Value
		}
	}
	e := body.Result
	for i := 0; i < 32; i++ {
		sym, ok := e.(*syntax.SymExpr)
		if !ok {
			break
		}
		v, ok := lets[sym.Name]
		if !ok {
			break
		}
		e = v
	}
	call, ok := e.(*syntax.CallBodyExpr)
	if !ok || len(call.Args) != 1 {
		return nil, false
	}
	if !isResultOkCallee(call.Callee) {
		return nil, false
	}
	return call.Args[0], true
}

// isResultOkCallee reports whether a call's callee spells `Result.ok`, in either
// the merged-symbol spelling (`Result.ok`) or the dotted field spelling
// (`Result`, `.ok`) the body parser can produce.
func isResultOkCallee(callee syntax.BodyExpr) bool {
	switch x := callee.(type) {
	case *syntax.SymExpr:
		return x.Name == "Result.ok"
	case *syntax.FieldBodyExpr:
		recv, ok := x.Recv.(*syntax.SymExpr)
		return ok && recv.Name == "Result" && x.Name == "ok"
	}
	return false
}

// decideRunloopPreservation substitutes the invariant fn's parameter with the
// handler's reconstructed payload, then decides the invariant's Bool body. The
// substitution is structural and conservative: a Let local is inlined, a field
// selection on a record construction folds to the constructed argument, and
// every shape outside that fragment stays opaque.
func (c *checker) decideRunloopPreservation(invBody *syntax.Body, param string, payload syntax.BodyExpr) (claimTri, string) {
	locals := make(map[string]syntax.BodyExpr, len(invBody.Stmts))
	for _, st := range invBody.Stmts {
		if st.Kind != syntax.StmtLet || st.Name == "" {
			continue
		}
		locals[st.Name] = foldRunloopExpr(st.Value, param, payload, locals)
	}
	folded := foldRunloopExpr(invBody.Result, param, payload, locals)
	if folded == nil {
		return claimUnknown, "outside the z3-free reconstruction fragment (opaque state field or call)"
	}
	p := newClaimant(c, NewScope(nil))
	tri := p.decideBody(folded)
	if p.env.bad {
		// P9-RL-3: a contradictory assumption set has no integer solution, so
		// the interval prover's vacuous `true` is not a proof of the obligation.
		// Surface it honestly as unknown; the runtime belt remains the backstop.
		return claimUnknown, "the invariant's assumption set is contradictory; the obligation is not vacuously proven"
	}
	if tri == claimUnknown {
		return claimUnknown, "outside the z3-free Boolean/linear fragment (opaque state field, method call, or unbounded term)"
	}
	return tri, ""
}

// foldRunloopExpr substitutes the invariant parameter and inlines `let` locals
// in one body expression. It additionally folds `CONSTRUCTION.field` to the
// construction's named argument, which is what turns `OrderDesk(open: -1)` into
// the literal `-1` the interval prover can refute. Anything it cannot fold
// becomes nil (opaque); nil is never a proof.
func foldRunloopExpr(e syntax.BodyExpr, param string, payload syntax.BodyExpr, locals map[string]syntax.BodyExpr) syntax.BodyExpr {
	if e == nil {
		return nil
	}
	switch x := e.(type) {
	case *syntax.ParenBodyExpr:
		return foldRunloopExpr(x.Inner, param, payload, locals)
	case *syntax.SymExpr:
		if x.Name == param {
			return payload
		}
		if strings.HasPrefix(x.Name, param+".") {
			return foldFieldChain(payload, strings.TrimPrefix(x.Name, param+"."), locals)
		}
		if v, ok := locals[x.Name]; ok {
			return v
		}
		return x
	case *syntax.FieldBodyExpr:
		recv := foldRunloopExpr(x.Recv, param, payload, locals)
		if recv == nil {
			return nil
		}
		return foldFieldChain(recv, x.Name, locals)
	case *syntax.CallBodyExpr:
		callee := foldRunloopExpr(x.Callee, param, payload, locals)
		args := make([]syntax.BodyExpr, 0, len(x.Args))
		for _, a := range x.Args {
			folded := foldRunloopExpr(a, param, payload, locals)
			if folded == nil {
				return nil
			}
			args = append(args, folded)
		}
		if callee == nil {
			return nil
		}
		return &syntax.CallBodyExpr{Callee: callee, Args: args, Line: x.Line, Col: x.Col}
	case *syntax.BinExpr:
		l := foldRunloopExpr(x.Left, param, payload, locals)
		r := foldRunloopExpr(x.Right, param, payload, locals)
		if l == nil || r == nil {
			return nil
		}
		return &syntax.BinExpr{Op: x.Op, Left: l, Right: r, Line: x.Line, Col: x.Col}
	case *syntax.UnaryExpr:
		operand := foldRunloopExpr(x.Operand, param, payload, locals)
		if operand == nil {
			return nil
		}
		return &syntax.UnaryExpr{Op: x.Op, Operand: operand, Line: x.Line, Col: x.Col}
	}
	// A literal is already closed; every other shape is outside the fragment.
	switch x := e.(type) {
	case *syntax.LitBodyExpr:
		return x
	}
	return nil
}

// foldFieldChain folds a (possibly dotted) field path on a receiver. When the
// receiver is a record construction, the first path segment selects the named
// argument; the rest, if any, continues on that argument. A path that cannot be
// folded (a method name, a field on an opaque value) is opaque.
func foldFieldChain(recv syntax.BodyExpr, path string, locals map[string]syntax.BodyExpr) syntax.BodyExpr {
	parts := strings.Split(path, ".")
	cur := recv
	for _, name := range parts {
		arg, ok := constructionArg(cur, name)
		if !ok {
			return nil
		}
		cur = arg
	}
	return cur
}

// constructionArg returns the named argument of a memberwise construction whose
// callee names a declared struct. Positional arguments are not record
// constructions in this fragment, so they are opaque.
func constructionArg(e syntax.BodyExpr, field string) (syntax.BodyExpr, bool) {
	call, ok := e.(*syntax.CallBodyExpr)
	if !ok {
		return nil, false
	}
	for _, a := range call.Args {
		if named, ok := a.(*syntax.NamedArgExpr); ok && named.Name == field {
			return named.Value, true
		}
	}
	return nil, false
}

// decideBody is the body-expression twin of claimant.decide: it decides a Bool
// body by linearizing comparisons and Base condition verbs (is_at_least,
// is_positive, ...) through the same interval prover. A user fn call, a method
// call, or any other shape is unknown — never a guess.
func (p *claimant) decideBody(e syntax.BodyExpr) claimTri {
	if p.env.bad {
		return claimTrue
	}
	switch x := e.(type) {
	case *syntax.ParenBodyExpr:
		return p.decideBody(x.Inner)
	case *syntax.BinExpr:
		if isCompareOp(x.Op) {
			return p.env.evalCompare(x.Op, p.linBody(x.Left), p.linBody(x.Right))
		}
		switch x.Op {
		case "and":
			return triAnd(p.decideBody(x.Left), p.decideBody(x.Right))
		case "or":
			return triOr(p.decideBody(x.Left), p.decideBody(x.Right))
		case "implies":
			return triOr(triNot(p.decideBody(x.Left)), p.decideBody(x.Right))
		}
	case *syntax.CallBodyExpr:
		name, ok := bodyCalleeName(x.Callee)
		if !ok {
			return claimUnknown
		}
		rels, ok := bodyArgRelations(name, x.Args)
		if !ok || len(rels) == 0 {
			return claimUnknown
		}
		tri := claimTrue
		for _, rel := range rels {
			tri = triAnd(tri, p.env.evalCompare(rel.op, p.linBody(rel.left), p.linBody(rel.right)))
		}
		return tri
	}
	return claimUnknown
}

// bodyCalleeName resolves a plain symbol callee (`is_at_least`, a Bool fn). A
// field callee is a method, which the interval prover cannot decide.
func bodyCalleeName(callee syntax.BodyExpr) (string, bool) {
	sym, ok := callee.(*syntax.SymExpr)
	if !ok {
		return "", false
	}
	return sym.Name, true
}

// bodyArgRelations translates a Base condition-verb call's already-folded body
// arguments into integer relations. Keeping the argument expressions (rather
// than re-encoding them as a VerbInstance) lets the linearizer see a negative
// literal or a small arithmetic term the reconstruction produced. An unknown
// verb or a wrong arity is opaque.
func bodyArgRelations(name string, args []syntax.BodyExpr) ([]relation, bool) {
	arg := func(i int) syntax.BodyExpr {
		if i < 0 || i >= len(args) {
			return nil
		}
		return args[i]
	}
	two := func(op string) ([]relation, bool) {
		l, r := arg(0), arg(1)
		if l == nil || r == nil {
			return nil, false
		}
		return []relation{{op: op, left: l, right: r}}, true
	}
	unary := func(op string) ([]relation, bool) {
		x := arg(0)
		if x == nil {
			return nil, false
		}
		return []relation{{op: op, left: x, right: &syntax.LitBodyExpr{Kind: syntax.LitInt, Text: "0"}}}, true
	}
	switch name {
	case "is_positive":
		return unary(">")
	case "is_zero":
		return unary("==")
	case "is_negative":
		return unary("<")
	case "is_less_than":
		return two("<")
	case "is_at_most":
		return two("<=")
	case "is_equal":
		return two("==")
	case "is_not_equal":
		return two("!=")
	case "is_greater_than":
		return two(">")
	case "is_at_least":
		return two(">=")
	case "expired":
		return two(">")
	case "in_range":
		value, lo, hi := arg(0), arg(1), arg(2)
		if value == nil || lo == nil || hi == nil {
			return nil, false
		}
		return []relation{
			{op: "<=", left: lo, right: value, noNegate: true},
			{op: "<", left: value, right: hi, noNegate: true},
		}, true
	}
	return nil, false
}
