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

// checkBody walks `let` bindings and the implicit-return expression. Operator
// and `if` statements are parsed but not type-checked until M7.2; they are
// skipped here so an M7.1 body cannot mask a binding check.
func (c *checker) checkBody(fs *FunctionSummary, scope *Scope, body *syntax.Body, ret Type, site syntax.DeclSite) {
	for _, st := range body.Stmts {
		if st.Kind != syntax.StmtLet {
			continue
		}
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
	}

	if body.HasResult {
		got := c.checkExpr(fs, scope, body.Result, ret, "return position of `"+fs.Name+"`")
		if !Unify(got, ret) {
			line, col := exprPos(body.Result)
			c.add(belayerr.TypeMismatch(line, col, got.String(), ret.String(), site.Line, site.Col))
		}
	}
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
