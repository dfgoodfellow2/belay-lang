package backend

import (
	"github.com/belay-lang/belay/interp"
	"github.com/belay-lang/belay/syntax"
)

// This file is C2-1's reference-count analyzer. It is deliberately narrow: it
// proves linearity for one body at a time over aggregates THIS body constructs,
// and it classifies everything it cannot prove as COUNT (leave the count word
// untouched, never drop). The emitted primitives are in runtime.c; the
// soundness argument is docs/RC-SOUNDNESS.md.
//
// THE FOUR OBLIGATIONS (design §4.3):
//
//   1. NO USE AFTER FREE. A drop is emitted only after the last use in the
//      body, and only when every use was a CONSUMING use (a use that reads the
//      value without storing it). An escaping use — call argument/receiver,
//      constructor operand, list/map element, alias, loop source, branch body,
//      returned result — makes the binding COUNT: no drop is emitted.
//   2. NO DOUBLE FREE. A binding is dropped at most once: the summary maps a
//      top-level statement index to at most one drop per binding, and the
//      binding's own definition is the earliest such index. Branch, loop, and
//      result positions are escaped before they can produce a second site.
//   3. NO LEAK OF A PROVEN BLOCK. A tracked binding with zero uses is dropped
//      immediately after its defining statement; a linear binding is dropped
//      after the statement of its last use. (C2-1's drop is shallow, so child
//      payloads remain; that is a deliberate, documented boundary.)
//   4. NO COUNT WITHOUT OWNERSHIP. Only five aggregate constructors mint a
//      counted block: bel_record, bel_record_with, bel_enum, bel_list, bel_map.
//      The analyzer tracks exactly the let bindings whose initializer is one of
//      those constructions (or a branch/comprehension that returns one), in
//      the same body, with no region arena. Scalars, strings, capabilities,
//      region values, parameters, and call results are not tracked.
//
// The whole-program summary is the boundary the per-body proof leans on:
// parameters are BORROWED (a callee never drops them), and a function result
// is FRESH-OR-BORROWED (a caller may not drop it). Both are printed as
// summary facts even though C2-1 only consumes the per-body part; C2-2's
// parallel interprocedural step will consume them.

// RCClass says how a use consumes its binding.
type RCClass int

const (
	// RCConsuming reads the value without storing it: binary/unary operand,
	// interpolation hole, field read, or a dead expression statement.
	RCConsuming RCClass = iota
	// RCEscape stores the value somewhere with a lifetime the body cannot
	// prove: call argument/receiver, constructor operand, aggregate element,
	// alias, loop source, branch body, or returned result.
	RCEscape
)

func (c RCClass) String() string {
	if c == RCEscape {
		return "escape"
	}
	return "consuming"
}

// RCSite records one classified use. It is the analyzer's audit surface and
// what the unit tests assert on.
type RCSite struct {
	Binding string
	Stmt    int
	Line    int
	Col     int
	Class   RCClass
	Reason  string
}

// RCBody is the per-function, per-body verdict.
type RCBody struct {
	// Drops maps a top-level statement index to the binding names to drop
	// immediately after that statement. A dead binding drops at its own
	// defining index.
	Drops map[int][]string
	// Dups is the set of SymExpr nodes at which emission must duplicate
	// before the consuming use (all but the last use of a linear binding).
	Dups map[*syntax.SymExpr]bool
	// Sites is every classified use, in source order.
	Sites []RCSite
	// Unproven names the bindings the body saw but could not prove linear.
	Unproven []string
}

// RCBinding is the analyzer's view of one tracked let binding.
type RCBinding struct {
	Name   string
	Stmt   int
	Line   int
	Col    int
	Uses   []rcUse
	Escape bool
	Reason string
}

type rcUse struct {
	node   *syntax.SymExpr
	stmt   int
	class  RCClass
	reason string
}

// RCSummary is one function's body verdict plus the whole-program facts the
// caller may rely on.
type RCSummary struct {
	Func string
	Body RCBody
	// ParamsBorrowed is always true in C2-1: a parameter is owned by the
	// caller, so the body never drops it.
	ParamsBorrowed bool
	// ResultFresh reports whether the body's result is a fresh aggregate
	// construction whose ownership is unconditionally transferred. A false
	// value means fresh-or-borrowed: the caller must not drop the result.
	ResultFresh bool
}

// AnalyzeRC builds the whole-program summaries for prog as a monotone
// fixpoint. A function's ResultFresh starts false (the sound default: a caller
// may not drop a fresh-or-borrowed result) and is upgraded to true only when
// EVERY return path is proved to mint or transfer a fresh aggregate. Because
// the proof for one function can consult another's summary (a direct call
// returning a fresh aggregate), a single declaration-order pass is not enough:
// a callee summarized later may upgrade a caller that was already walked. The
// iteration relaxes to the least fixed point and terminates because freshness
// only ever moves false -> true, and there are finitely many functions.
func AnalyzeRC(prog *interp.Program) []RCSummary {
	if prog == nil {
		return nil
	}
	// index holds the current (monotone) summaries by function name. A call
	// names its callee through this map; an absent entry is a foreign/unknown
	// call and is treated as not fresh.
	index := make(map[string]*RCSummary, len(prog.Order))
	for _, fn := range prog.Order {
		index[fn.Name] = &RCSummary{
			Func:           fn.Name,
			ParamsBorrowed: true,
			Body: RCBody{
				Drops: make(map[int][]string),
				Dups:  make(map[*syntax.SymExpr]bool),
			},
		}
	}
	for {
		changed := false
		for _, fn := range prog.Order {
			prev := index[fn.Name]
			next := analyzeRCFn(prog, fn, index)
			// Monotone join: freshness is never withdrawn. A true verdict was
			// derived under summaries that are themselves true only when
			// proved, so keeping it is sound, and this is what makes the loop
			// converge instead of oscillating.
			if prev.ResultFresh {
				next.ResultFresh = true
			}
			if next.ResultFresh != prev.ResultFresh {
				changed = true
			}
			*prev = next
		}
		if !changed {
			break
		}
	}
	out := make([]RCSummary, 0, len(prog.Order))
	for _, fn := range prog.Order {
		out = append(out, *index[fn.Name])
	}
	return out
}

// summarizeRC indexes AnalyzeRC's declaration-order slice by function name. The
// emitter consumes this map so it walks each body with the exact summaries the
// fixpoint settled on, rather than analyzing in isolation.
func summarizeRC(prog *interp.Program) map[string]*RCSummary {
	sums := AnalyzeRC(prog)
	out := make(map[string]*RCSummary, len(sums))
	for i := range sums {
		out[sums[i].Func] = &sums[i]
	}
	return out
}

// analyzeRCFn is the per-function body walk mirroring emitFn: it walks the
// same top-level statement list and result, in the same order. `sums` is the
// current whole-program summary map; it is consulted only to decide whether a
// called function transfers a fresh aggregate.
func analyzeRCFn(prog *interp.Program, fn *interp.Func, sums map[string]*RCSummary) RCSummary {
	sum := RCSummary{Func: fn.Name, ParamsBorrowed: true, Body: RCBody{
		Drops: make(map[int][]string),
		Dups:  make(map[*syntax.SymExpr]bool),
	}}
	if fn == nil || fn.Body == nil {
		return sum
	}

	// Pass 1: the bindings this body PROVES it owns. A binding is tracked when
	// its initializer is a fresh aggregate in the RC tier: a literal
	// construction, a branch whose every arm constructs, or a call whose callee
	// summary says the result is fresh. Aliases are excluded: their ownership
	// is shared, not transferred.
	bindings := make(map[string]*RCBinding)
	tracked := make(map[string]bool, len(fn.Body.Stmts))
	var trackedList []*RCBinding
	for i := range fn.Body.Stmts {
		st := &fn.Body.Stmts[i]
		if st.Kind != syntax.StmtLet || st.Value == nil {
			continue
		}
		if !isFreshValue(prog, sums, nil, st.Value) {
			continue
		}
		if _, exists := bindings[st.Name]; exists {
			// Shadowing in one body is not proved; leave both COUNT.
			continue
		}
		b := &RCBinding{Name: st.Name, Stmt: i, Line: st.Line, Col: st.Col}
		bindings[st.Name] = b
		tracked[st.Name] = true
		trackedList = append(trackedList, b)
	}

	// Pass 2: classify every use. Top-level positions are precise; branch and
	// loop positions are conservatively escape (they run conditionally or many
	// times, so a single drop site cannot be proven).
	w := &rcWalker{prog: prog, bindings: bindings}
	for i := range fn.Body.Stmts {
		st := &fn.Body.Stmts[i]
		w.stmt = i
		switch st.Kind {
		case syntax.StmtLet:
			// `let y = a` is an alias: ownership is shared with the new name,
			// so the original binding escapes.
			if sym, ok := st.Value.(*syntax.SymExpr); ok {
				if head, _, tail := splitSymbol(sym.Name); !tail {
					if b := bindings[head]; b != nil && i >= b.Stmt && head != st.Name {
						b.Escape = true
						if b.Reason == "" {
							b.Reason = "alias"
						}
						b.Uses = append(b.Uses, rcUse{node: sym, stmt: i, class: RCEscape, reason: "alias"})
						continue
					}
				}
			}
			w.expr(st.Value, false, "binding initializer")
		case syntax.StmtExpr:
			w.expr(st.Value, false, "dead expression")
		case syntax.StmtIf:
			w.expr(st.If, true, "branch body")
		case syntax.StmtWhen:
			w.expr(st.When, true, "branch body")
		case syntax.StmtDispatch:
			w.expr(st.Dispatch, true, "branch body")
		case syntax.StmtFor:
			w.forStmt(st.For)
		}
	}
	// The returned result is always an escape: ownership leaves the body. Its
	// freshness is proved separately over every return path.
	if fn.Body.HasResult {
		w.stmt = len(fn.Body.Stmts)
		w.expr(fn.Body.Result, true, "returned result")
		sum.ResultFresh = isFreshValue(prog, sums, tracked, fn.Body.Result)
	}

	// Finalize: only an escaped-free binding is dropped. Dups land on every
	// consuming use except the last (the shared prefix); the last use consumes
	// the original reference and the drop follows its statement.
	for _, b := range trackedList {
		b.Uses = dedupeUses(b.Uses)
		if len(b.Uses) == 0 {
			// Dead binding: reclaim immediately after its definition.
			sum.Body.Drops[b.Stmt] = append(sum.Body.Drops[b.Stmt], b.Name)
			continue
		}
		if b.Escape {
			sum.Body.Unproven = append(sum.Body.Unproven, b.Name)
			continue
		}
		last := b.Uses[len(b.Uses)-1].stmt
		for _, u := range b.Uses[:len(b.Uses)-1] {
			if u.node != nil {
				sum.Body.Dups[u.node] = true
			}
			sum.Body.Sites = append(sum.Body.Sites, RCSite{
				Binding: b.Name, Stmt: u.stmt, Line: u.node.Line, Col: u.node.Col,
				Class: u.class, Reason: u.reason,
			})
		}
		lu := b.Uses[len(b.Uses)-1]
		sum.Body.Sites = append(sum.Body.Sites, RCSite{
			Binding: b.Name, Stmt: lu.stmt, Line: lu.node.Line, Col: lu.node.Col,
			Class: lu.class, Reason: lu.reason,
		})
		sum.Body.Drops[last] = append(sum.Body.Drops[last], b.Name)
	}
	return sum
}

// dedupeUses collapses repeated visits to the same AST occurrence (a dotted
// symbol visited through a wrapper) while preserving source order.
func dedupeUses(uses []rcUse) []rcUse {
	seen := make(map[*syntax.SymExpr]bool, len(uses))
	out := uses[:0]
	for _, u := range uses {
		if u.node != nil && seen[u.node] {
			continue
		}
		if u.node != nil {
			seen[u.node] = true
		}
		out = append(out, u)
	}
	return out
}

// rcWalker classifies uses in one body.
type rcWalker struct {
	prog     *interp.Program
	bindings map[string]*RCBinding
	stmt     int
}

func (w *rcWalker) use(e *syntax.SymExpr, class RCClass, reason string) {
	if e == nil {
		return
	}
	head, _, _ := splitSymbol(e.Name)
	b := w.bindings[head]
	if b == nil || w.stmt < b.Stmt {
		return
	}
	if class == RCEscape {
		b.Escape = true
		if b.Reason == "" {
			b.Reason = reason
		}
	}
	b.Uses = append(b.Uses, rcUse{node: e, stmt: w.stmt, class: class, reason: reason})
}

func (w *rcWalker) expr(e syntax.BodyExpr, escape bool, reason string) {
	switch x := e.(type) {
	case nil:
		return
	case *syntax.SymExpr:
		class := RCConsuming
		if escape {
			class = RCEscape
		}
		w.use(x, class, reason)
	case *syntax.ParenBodyExpr:
		w.expr(x.Inner, escape, reason)
	case *syntax.FieldBodyExpr:
		// A field read consumes the receiver value; if the read itself is in
		// an escaping position, the receiver escapes with it.
		w.expr(x.Recv, escape, reason)
	case *syntax.BinExpr:
		w.expr(x.Left, false, "binary operand")
		w.expr(x.Right, false, "binary operand")
	case *syntax.UnaryExpr:
		w.expr(x.Operand, false, "unary operand")
	case *syntax.InterpStringExpr:
		for _, seg := range x.Segs {
			if seg.Expr != nil {
				w.expr(seg.Expr, false, "interpolation")
			}
		}
	case *syntax.CallBodyExpr:
		// A call argument or receiver is a stored reference: escape.
		w.expr(x.Callee, true, "call receiver")
		for _, a := range x.Args {
			w.expr(a, true, "call argument")
		}
	case *syntax.NamedArgExpr:
		w.expr(x.Value, true, "constructor operand")
	case *syntax.ListExpr:
		for _, el := range x.Elems {
			w.expr(el, true, "list element")
		}
	case *syntax.MapExpr:
		for _, en := range x.Entries {
			w.expr(en.Key, true, "map key")
			w.expr(en.Value, true, "map value")
		}
	case *syntax.ComprehensionExpr:
		w.expr(x.Source, true, "loop source")
		w.nestedExpr(x.Where)
		w.nestedExpr(x.Body)
	case *syntax.UpdateExpr:
		w.expr(x.Recv, true, "constructor operand")
		for _, f := range x.Fields {
			w.expr(f.Value, true, "constructor operand")
		}
	case *syntax.IfExpr:
		w.nestedExpr(x.Cond)
		w.nestedBody(x.Then)
		w.nestedBody(x.Else)
	case *syntax.WhenExpr:
		w.verb(x.Cond)
		w.nestedBody(x.Then)
		w.nestedBody(x.Else)
	case *syntax.DispatchStmt:
		w.dispatch(x)
	default:
		// Literals, atoms, holes: no binding use.
	}
}

// nestedExpr classifies every use inside a branch/loop expression as escape.
// It runs with the same stmt so drops can never be placed inside the nested
// construct.
func (w *rcWalker) nestedExpr(e syntax.BodyExpr) {
	if e == nil {
		return
	}
	w.expr(e, true, "branch body")
}

func (w *rcWalker) nestedBody(b *syntax.Body) {
	if b == nil {
		return
	}
	for i := range b.Stmts {
		st := &b.Stmts[i]
		switch st.Kind {
		case syntax.StmtLet, syntax.StmtExpr:
			w.expr(st.Value, true, "branch body")
		case syntax.StmtIf:
			w.expr(st.If, true, "branch body")
		case syntax.StmtWhen:
			w.expr(st.When, true, "branch body")
		case syntax.StmtDispatch:
			w.expr(st.Dispatch, true, "branch body")
		case syntax.StmtFor:
			w.forStmt(st.For)
		}
	}
	if b.HasResult {
		w.expr(b.Result, true, "branch body")
	}
}

func (w *rcWalker) forStmt(x *syntax.ForStmt) {
	if x == nil {
		return
	}
	// The loop source is evaluated once but its ownership outlives the body
	// iterations; bounds are read-only but conservative escape is free.
	w.expr(x.Source, true, "loop source")
	w.expr(x.Lo, true, "loop bound")
	w.expr(x.Hi, true, "loop bound")
	w.expr(x.Bound, true, "loop bound")
	w.nestedBody(x.Body)
}

func (w *rcWalker) dispatch(d *syntax.DispatchStmt) {
	if d == nil {
		return
	}
	// The subject is a symbol name, not a BodyExpr. It escapes into the dispatch.
	if d.Subject != "" {
		w.use(&syntax.SymExpr{Name: d.Subject, Line: d.Line, Col: d.Col}, RCEscape, "dispatch subject")
	}
	for _, c := range d.Cases {
		w.verb(c.Cond)
		w.nestedBody(c.Body)
	}
}

// verb marks any tracked binding named by a condition verb's arguments as
// escaped. Condition arguments are symbol paths (strings), not expression
// nodes, so name matching is the only sound join here.
func (w *rcWalker) verb(v syntax.VerbInstance) {
	w.name(v.Name)
	for _, a := range v.Args {
		w.name(a.Value)
	}
}

func (w *rcWalker) name(raw string) {
	if raw == "" {
		return
	}
	head, _, _ := splitSymbol(raw)
	if b := w.bindings[head]; b != nil && w.stmt >= b.Stmt {
		b.Escape = true
		if b.Reason == "" {
			b.Reason = "condition"
		}
	}
}

// isFreshAggregate reports whether e mints an aggregate block in the RC tier
// with no region arena: one of the five constructors, a record update, or a
// comprehension. It deliberately does NOT look at call summaries or tracked
// locals; isFreshValue layers those on. A let-bound call result is not fresh
// here: the callee's summary decides that.
func isFreshAggregate(prog *interp.Program, e syntax.BodyExpr) bool {
	switch x := e.(type) {
	case *syntax.ListExpr:
		return true
	case *syntax.MapExpr:
		return true
	case *syntax.ComprehensionExpr:
		return true
	case *syntax.UpdateExpr:
		return true
	case *syntax.CallBodyExpr:
		callee, ok := x.Callee.(*syntax.SymExpr)
		if !ok || prog == nil {
			return false
		}
		if !stringsContainsDot(callee.Name) {
			// Record construction: a declared non-enum type.
			if t := prog.Types[callee.Name]; t != nil && !t.Enum {
				return true
			}
			return false
		}
		head, rest, tail := splitSymbol(callee.Name)
		if !tail || stringsContainsDot(rest) {
			return false
		}
		// Enum construction: Type.case(...).
		if t := prog.Types[head]; t != nil && t.Enum {
			return t.Case(rest) != nil
		}
		return false
	case *syntax.SymExpr:
		// A dotted nullary enum case is constructed by sym().
		head, rest, tail := splitSymbol(x.Name)
		if prog == nil || !tail || stringsContainsDot(rest) {
			return false
		}
		t := prog.Types[head]
		if t == nil || !t.Enum {
			return false
		}
		cs := t.Case(rest)
		return cs != nil && !cs.HasPayload
	}
	return false
}

// isFreshValue is the C2-2 freshness proof used for both a let initializer
// (`tracked == nil`) and a returned result (`tracked` = this body's proved
// bindings). True means the value is a fresh aggregate whose ownership is
// transferred:
//
//   - a literal construction (isFreshAggregate);
//   - a call to a function whose summary says its result is fresh — bare or
//     self-qualified (`fn(...)` / `Module.fn(...)`);
//   - a returned tracked local (a last-use move: the return is its last use);
//   - a branch whose EVERY arm (if/when/dispatch) returns a fresh value.
//
// Anything else — a parameter, an alias, a foreign call, a scalar — is
// borrowed, and the caller must not drop it.
func isFreshValue(prog *interp.Program, sums map[string]*RCSummary, tracked map[string]bool, e syntax.BodyExpr) bool {
	switch x := e.(type) {
	case nil:
		return false
	case *syntax.SymExpr:
		head, _, tail := splitSymbol(x.Name)
		if tracked != nil && !tail && tracked[head] {
			return true
		}
		return isFreshAggregate(prog, e)
	case *syntax.ParenBodyExpr:
		return isFreshValue(prog, sums, tracked, x.Inner)
	case *syntax.CallBodyExpr:
		if isFreshAggregate(prog, e) {
			return true
		}
		name, ok := calleeFuncName(x)
		if !ok {
			return false
		}
		s := sums[name]
		return s != nil && s.ResultFresh
	case *syntax.IfExpr:
		return bodyReturnsFresh(prog, sums, tracked, x.Then) &&
			bodyReturnsFresh(prog, sums, tracked, x.Else)
	case *syntax.WhenExpr:
		return bodyReturnsFresh(prog, sums, tracked, x.Then) &&
			bodyReturnsFresh(prog, sums, tracked, x.Else)
	case *syntax.DispatchStmt:
		if len(x.Cases) == 0 {
			return false
		}
		for _, c := range x.Cases {
			if !bodyReturnsFresh(prog, sums, tracked, c.Body) {
				return false
			}
		}
		return true
	}
	return isFreshAggregate(prog, e)
}

// bodyReturnsFresh says a branch body's trailing value is fresh. A body with no
// result, or no body at all (a one-armed `when`), has a return path that is not
// a fresh aggregate, so the branch as a whole is not fresh.
func bodyReturnsFresh(prog *interp.Program, sums map[string]*RCSummary, tracked map[string]bool, b *syntax.Body) bool {
	if b == nil || !b.HasResult {
		return false
	}
	return isFreshValue(prog, sums, tracked, b.Result)
}

// calleeFuncName resolves a call's callee to a declared function name. It
// accepts a bare name and a self-qualified `Module.fn`, matching the two
// spellings the emitter resolves to the same C function.
func calleeFuncName(x *syntax.CallBodyExpr) (string, bool) {
	if x == nil {
		return "", false
	}
	callee, ok := x.Callee.(*syntax.SymExpr)
	if !ok {
		return "", false
	}
	if !stringsContainsDot(callee.Name) {
		return callee.Name, true
	}
	_, rest, tail := splitSymbol(callee.Name)
	if !tail || stringsContainsDot(rest) {
		return "", false
	}
	return rest, true
}

func stringsContainsDot(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] == '.' {
			return true
		}
	}
	return false
}
