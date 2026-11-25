package check

import (
	"strings"

	belayerr "github.com/belay-lang/belay/errors"
	"github.com/belay-lang/belay/syntax"
)

// Result is the outcome of checking one file. Errors are ordered by source
// position: declaration order, then statement order inside each body.
type Result struct {
	Errors  belayerr.List
	Summary *Summary
}

// Check checks every function and route body in f. src must be the source that
// produced f: the checker re-lexes each captured block at its real position so
// body diagnostics carry absolute line/column, while the AST keeps its
// position-free parsed bodies for formatting and equality.
func Check(src []byte, f *syntax.File) *Result {
	return CheckWithExternals(src, f, nil)
}

// CheckWithExternals checks a body with a set of known external names. M4 uses
// it so a call to a project-declared foreign (`net.to(...)`) resolves as a
// foreign call rather than an unknown-symbol error. A dotted callee whose full
// spelling is in foreigns is recorded in the summary and left opaque.
func CheckWithExternals(src []byte, f *syntax.File, foreigns map[string]bool) *Result {
	c := &checker{summary: &Summary{}, foreigns: foreigns}
	blocks := syntax.BlockSites(src)
	decls := syntax.DeclSites(src)
	bi, di := 0, 0
	for _, d := range f.Decls {
		var site syntax.DeclSite
		if di < len(decls) {
			site = decls[di]
		}
		di++
		switch x := d.(type) {
		case *syntax.FnDecl:
			bs, ok := takeBlock(blocks, &bi)
			c.checkFunction(x.Name, "fn", x.Params, x.Return, site, bs, ok)
		case *syntax.RouteDecl:
			bs, ok := takeBlock(blocks, &bi)
			c.checkFunction(syntax.EffectiveRouteName(x), "route", x.Params, x.Return, site, bs, ok)
		}
	}
	return &Result{Errors: c.errs, Summary: c.summary}
}

// checker accumulates diagnostics and the per-file summary.
type checker struct {
	errs     belayerr.List
	summary  *Summary
	foreigns map[string]bool
}

func (c *checker) add(e *belayerr.Err) {
	if e != nil {
		c.errs = append(c.errs, e)
	}
}

func takeBlock(blocks []syntax.BlockSite, i *int) (syntax.BlockSite, bool) {
	if *i >= len(blocks) {
		return syntax.BlockSite{}, false
	}
	bs := blocks[*i]
	(*i)++
	return bs, true
}

// checkFunction checks one signature and its body, recording a summary whether
// or not the body is complete.
func (c *checker) checkFunction(name, kind string, params []syntax.Param, ret *syntax.Type, site syntax.DeclSite, bs syntax.BlockSite, haveBody bool) {
	fs := FunctionSummary{
		Name:   name,
		Kind:   kind,
		Return: FromSyntax(ret),
		Line:   site.Line,
		Col:    site.Col,
	}
	scope := NewScope(nil)
	for _, p := range params {
		typ := FromSyntax(p.Type)
		sym := Symbol{Name: p.Name, Type: typ, Kind: SymParam}
		if typ.IsCapability() {
			sym.Kind = SymCapability
			fs.Capabilities = append(fs.Capabilities, p.Name)
		}
		scope.Define(sym)
		fs.Params = append(fs.Params, ParamSummary{
			Name:       p.Name,
			Type:       typ,
			Capability: sym.Kind == SymCapability,
		})
	}

	if haveBody {
		body, err := syntax.ParseBody(bs.Text, bs.Line, bs.Col)
		if err != nil {
			c.add(err)
		} else if body != nil {
			c.checkBody(&fs, scope, body, fs.Return, site)
		}
	}
	c.summary.Functions = append(c.summary.Functions, fs)
}

// checkBody walks a body in three parts: `let` bindings, discarded expression
// and `if` statements, and the implicit-return expression. Types flow through
// operators structurally (see checkBin), and every branch gets a child scope so
// a branch-local binding never leaks into its sibling.
func (c *checker) checkBody(fs *FunctionSummary, scope *Scope, body *syntax.Body, ret Type, site syntax.DeclSite) {
	c.checkBodyStmts(fs, scope, body.Stmts)

	if body.HasResult {
		got := c.checkExpr(fs, scope, body.Result, ret, "return position of `"+fs.Name+"`")
		if !Unify(got, ret) {
			line, col := exprPos(body.Result)
			c.add(belayerr.TypeMismatch(line, col, got.String(), ret.String(), site.Line, site.Col))
		}
	}
}

// checkBodyStmts checks one statement list into scope. A `let` defines a
// binding in the current scope; a bare call is checked for its effect with its
// value discarded; an `if` statement checks its condition and both branches,
// discarding any branch values.
func (c *checker) checkBodyStmts(fs *FunctionSummary, scope *Scope, stmts []syntax.Stmt) {
	for _, st := range stmts {
		switch st.Kind {
		case syntax.StmtLet:
			expected := UnknownType()
			where := "let binding `" + st.Name + "`"
			if st.Ann != nil {
				expected = FromSyntax(st.Ann)
				where = "let binding `" + st.Name + "`, annotated `" + expected.String() + "`"
			}
			got := c.checkExpr(fs, scope, st.Value, expected, where)

			typ := got
			if st.Ann != nil {
				// The annotation wins for the binding's type even when it is
				// wrong, so one mismatch does not cascade into later uses.
				typ = expected
				if !Unify(got, expected) {
					line, col := exprPos(st.Value)
					c.add(belayerr.TypeMismatch(line, col, got.String(), expected.String(), st.AnnLine, st.AnnCol))
				}
			}
			scope.Define(Symbol{Name: st.Name, Type: typ, Kind: SymLocal})
		case syntax.StmtExpr:
			// A bare call used for its effect: the value is discarded, so
			// any type is acceptable.
			c.checkExpr(fs, scope, st.Value, UnknownType(), "discarded expression")
		case syntax.StmtIf:
			if st.If != nil {
				c.checkIf(fs, scope, st.If)
			}
		}
	}
}

// checkBranch checks one branch body in a child scope and returns the branch
// value's type. A branch that ends without an expression has the Unit type, so
// `if c { 1 } else { }` is a real mismatch rather than a silent success.
func (c *checker) checkBranch(fs *FunctionSummary, scope *Scope, body *syntax.Body, where string) Type {
	child := NewScope(scope)
	c.checkBodyStmts(fs, child, body.Stmts)
	if body.HasResult {
		return c.checkExpr(fs, child, body.Result, UnknownType(), where)
	}
	return UnitType()
}

// checkIf checks an if condition and its branches. In value position (approved
// by the parser only when an `else` is present) the branch types must unify;
// a concrete mismatch is E_TYPE naming both branch types. A statement-position
// if checks the same way and discards its value.
func (c *checker) checkIf(fs *FunctionSummary, scope *Scope, x *syntax.IfExpr) Type {
	cond := c.checkExpr(fs, scope, x.Cond, BoolType(), "condition of `if`")
	if !Unify(cond, BoolType()) {
		line, col := exprPos(x.Cond)
		c.add(operatorTypeError(line, col, cond, "Bool", "`if` conditions are Bool comparisons"))
	}

	thenT := c.checkBranch(fs, scope, x.Then, "then branch of `if`")
	if x.Else == nil {
		// Statement position: no value is produced.
		return UnitType()
	}
	elseT := c.checkBranch(fs, scope, x.Else, "else branch of `if`")

	if !Unify(thenT, elseT) || !Unify(elseT, thenT) {
		elseLine, elseCol := branchPos(x.Else, x.Line, x.Col)
		thenLine, thenCol := branchPos(x.Then, x.Line, x.Col)
		e := belayerr.TypeMismatch(elseLine, elseCol, elseT.String(), thenT.String(), thenLine, thenCol)
		e.Hints = append(e.Hints, "an `if` expression's branches must produce the same type")
		c.add(e)
		return UnknownType()
	}
	if thenT.IsUnknown() {
		return elseT
	}
	return thenT
}

// branchPos returns the position of a branch's value expression, falling back
// to the `if` keyword when the branch has no expression.
func branchPos(b *syntax.Body, line, col int) (int, int) {
	if b != nil && b.HasResult {
		return exprPos(b.Result)
	}
	return line, col
}

// operatorTypeError builds an E_TYPE diagnostic for a mistyped operator
// operand or condition, naming the expected type and the operator's rule.
func operatorTypeError(line, col int, got Type, want, rule string) *belayerr.Err {
	e := belayerr.TypeMismatch(line, col, got.String(), want, line, col)
	e.Hints = append(e.Hints, rule)
	return e
}

// checkBin types an infix operator application:
//
//   - - *               Int × Int -> Int
//     < <=                Int × Int -> Bool
//     == !=               a × a     -> Bool (operands must unify)
//     and or implies      Bool × Bool -> Bool
func (c *checker) checkBin(fs *FunctionSummary, scope *Scope, x *syntax.BinExpr) Type {
	lt := c.checkExpr(fs, scope, x.Left, UnknownType(), "left operand of `"+x.Op+"`")
	rt := c.checkExpr(fs, scope, x.Right, UnknownType(), "right operand of `"+x.Op+"`")

	switch x.Op {
	case "+", "-", "*":
		c.expectType(x.Op, x.Left, lt, IntType(), "arithmetic `"+x.Op+"` is defined over Int")
		c.expectType(x.Op, x.Right, rt, IntType(), "arithmetic `"+x.Op+"` is defined over Int")
		return IntType()
	case "<", "<=":
		c.expectType(x.Op, x.Left, lt, IntType(), "ordering `"+x.Op+"` is defined over Int")
		c.expectType(x.Op, x.Right, rt, IntType(), "ordering `"+x.Op+"` is defined over Int")
		return BoolType()
	case "==", "!=":
		if !Unify(lt, rt) || !Unify(rt, lt) {
			line, col := exprPos(x.Right)
			wantLine, wantCol := exprPos(x.Left)
			e := belayerr.TypeMismatch(line, col, rt.String(), lt.String(), wantLine, wantCol)
			e.Hints = append(e.Hints, "`"+x.Op+"` compares two values of the same type")
			c.add(e)
		}
		return BoolType()
	case "and", "or", "implies":
		c.expectType(x.Op, x.Left, lt, BoolType(), "`"+x.Op+"` combines Bool conditions")
		c.expectType(x.Op, x.Right, rt, BoolType(), "`"+x.Op+"` combines Bool conditions")
		return BoolType()
	}
	// The parser only produces pinned operators; an unknown op is not a
	// body expression the checker can assign a type to.
	return UnknownType()
}

// checkUnary types a prefix operator. v1 has exactly unary `-` over Int.
func (c *checker) checkUnary(fs *FunctionSummary, scope *Scope, x *syntax.UnaryExpr) Type {
	ot := c.checkExpr(fs, scope, x.Operand, IntType(), "operand of unary `"+x.Op+"`")
	c.expectType(x.Op, x.Operand, ot, IntType(), "unary `"+x.Op+"` is defined over Int")
	return IntType()
}

// expectType reports E_TYPE when got is concrete and does not satisfy want.
// Unknown unifies freely: a capability result stays acceptable until stdlib
// signatures exist.
func (c *checker) expectType(op string, e syntax.BodyExpr, got, want Type, rule string) {
	if got.IsUnknown() || got.Text == want.Text {
		return
	}
	line, col := exprPos(e)
	c.add(operatorTypeError(line, col, got, want.String(), rule))
}

// checkExpr checks e against expected and returns its inferred type. expected
// only shapes hole reports; compatibility is decided by the caller at the
// statement and return boundaries.
func (c *checker) checkExpr(fs *FunctionSummary, scope *Scope, e syntax.BodyExpr, expected Type, where string) Type {
	switch x := e.(type) {
	case *syntax.HoleExpr:
		c.reportHole(scope, x.Line, x.Col, expected, where)
		return UnknownType()
	case *syntax.LitBodyExpr:
		if x.Kind == syntax.LitString {
			return Type{Text: "String"}
		}
		return Type{Text: "Int"}
	case *syntax.AtomExpr:
		return Type{Text: "Atom"}
	case *syntax.ParenBodyExpr:
		return c.checkExpr(fs, scope, x.Inner, expected, where)
	case *syntax.SymExpr:
		return c.checkSym(scope, x)
	case *syntax.FieldBodyExpr:
		c.checkExpr(fs, scope, x.Recv, UnknownType(), "")
		// Field access is opaque: fields on capability results and
		// parameters have no declared shapes until the stdlib exists.
		return UnknownType()
	case *syntax.CallBodyExpr:
		return c.checkCall(fs, scope, x)
	case *syntax.BinExpr:
		return c.checkBin(fs, scope, x)
	case *syntax.UnaryExpr:
		return c.checkUnary(fs, scope, x)
	case *syntax.IfExpr:
		return c.checkIf(fs, scope, x)
	}
	return UnknownType()
}

// checkSym resolves a value symbol. The lexer merges dotted names, so a symbol
// may carry a field/method tail; the first segment is the environment lookup.
func (c *checker) checkSym(scope *Scope, x *syntax.SymExpr) Type {
	head, _, tail := splitHead(x.Name)
	sym, ok := scope.Lookup(head)
	if !ok {
		if looksLikeTypeName(head) {
			// A type or namespace used as a value, e.g. `Report`.
			// M2 has no type namespaces to resolve; stay opaque.
			return UnknownType()
		}
		c.add(belayerr.UnmatchedSymbol(x.Line, x.Col, head, scope.Names()))
		return UnknownType()
	}
	if tail {
		// `row.mastery`: field access on a resolved receiver is opaque.
		return UnknownType()
	}
	return sym.Type
}

// checkCall checks arguments, records effects and unresolved callees, and
// returns the call's type. M2 has no function signatures to check against, so
// every call result is Unknown; known symbols still type-check as arguments.
func (c *checker) checkCall(fs *FunctionSummary, scope *Scope, x *syntax.CallBodyExpr) Type {
	callee := syntax.RenderBodyExpr(x.Callee)
	for _, arg := range x.Args {
		c.checkExpr(fs, scope, arg, UnknownType(), "call argument to `"+callee+"`")
	}

	switch calleeExpr := x.Callee.(type) {
	case *syntax.SymExpr:
		head, method, hasTail := splitHead(calleeExpr.Name)
		if !hasTail {
			// A bare call. Local first-class functions do not exist in
			// M2 and cross-file functions are M3, so record and move on.
			fs.Calls = append(fs.Calls, Call{Function: fs.Name, Callee: calleeExpr.Name, Line: x.Line, Col: x.Col})
			return UnknownType()
		}
		sym, ok := scope.Lookup(head)
		if !ok {
			if c.foreigns[calleeExpr.Name] {
				// A project-declared foreign: recorded for M4's
				// bounds/accepted-risk summary, not an unknown symbol.
				fs.Calls = append(fs.Calls, Call{Function: fs.Name, Callee: calleeExpr.Name, Line: x.Line, Col: x.Col})
				return UnknownType()
			}
			if looksLikeTypeName(head) {
				// `Report.render(...)`: a type-namespace call.
				fs.Calls = append(fs.Calls, Call{Function: fs.Name, Callee: calleeExpr.Name, Line: x.Line, Col: x.Col})
				return UnknownType()
			}
			c.add(belayerr.UnmatchedSymbol(calleeExpr.Line, calleeExpr.Col, head, scope.Names()))
			return UnknownType()
		}
		if sym.Kind == SymCapability || sym.Type.IsCapability() {
			fs.Effects = append(fs.Effects, Effect{
				Function:   fs.Name,
				Capability: head,
				Method:     method,
				Line:       x.Line,
				Col:        x.Col,
			})
		}
		fs.Calls = append(fs.Calls, Call{Function: fs.Name, Callee: calleeExpr.Name, Line: x.Line, Col: x.Col})
		return UnknownType()
	case *syntax.FieldBodyExpr:
		// `f(x).g(...)`: check the receiver chain, then stay opaque.
		c.checkExpr(fs, scope, calleeExpr.Recv, UnknownType(), "")
		fs.Calls = append(fs.Calls, Call{Function: fs.Name, Callee: callee, Line: x.Line, Col: x.Col})
		return UnknownType()
	default:
		c.checkExpr(fs, scope, x.Callee, UnknownType(), "")
		fs.Calls = append(fs.Calls, Call{Function: fs.Name, Callee: callee, Line: x.Line, Col: x.Col})
		return UnknownType()
	}
}

// reportHole emits E_HOLE with the expected type and every in-scope symbol
// whose type fits (all of them when the expectation is open). Holes never
// become values: the expression's type is Unknown so one hole does not cascade
// into a type mismatch.
func (c *checker) reportHole(scope *Scope, line, col int, expected Type, where string) {
	var candidates []string
	if !expected.Unknown {
		for _, sym := range scope.Symbols() {
			if Unify(sym.Type, expected) {
				candidates = append(candidates, sym.Name+": "+sym.Type.String())
			}
			if len(candidates) >= 8 {
				break
			}
		}
	}
	c.add(belayerr.Hole(line, col, expected.String(), where, candidates))
}

// splitHead splits a dotted symbol at the first dot.
func splitHead(name string) (head, rest string, hasTail bool) {
	if i := strings.IndexByte(name, '.'); i >= 0 {
		return name[:i], name[i+1:], true
	}
	return name, "", false
}

// looksLikeTypeName reports whether name begins with an uppercase ASCII letter,
// the Belay convention for type and namespace names. A dotted call whose head
// is not in the environment but is capitalized is treated as a static/type
// call; a lowercase unresolved head is a typo and becomes E_UNMATCHED_WORD.
func looksLikeTypeName(name string) bool {
	if name == "" {
		return false
	}
	return name[0] >= 'A' && name[0] <= 'Z'
}

// exprPos returns the starting position of a body expression.
func exprPos(e syntax.BodyExpr) (int, int) {
	switch x := e.(type) {
	case *syntax.SymExpr:
		return x.Line, x.Col
	case *syntax.AtomExpr:
		return x.Line, x.Col
	case *syntax.LitBodyExpr:
		return x.Line, x.Col
	case *syntax.CallBodyExpr:
		return x.Line, x.Col
	case *syntax.FieldBodyExpr:
		return x.Line, x.Col
	case *syntax.HoleExpr:
		return x.Line, x.Col
	case *syntax.BinExpr:
		return x.Line, x.Col
	case *syntax.UnaryExpr:
		return x.Line, x.Col
	case *syntax.IfExpr:
		return x.Line, x.Col
	case *syntax.ParenBodyExpr:
		return exprPos(x.Inner)
	}
	return 1, 1
}
