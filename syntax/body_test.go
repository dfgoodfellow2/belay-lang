package syntax_test

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	belayerr "github.com/belay-lang/belay/errors"
	"github.com/belay-lang/belay/syntax"
)

func mustParseBody(t *testing.T, text string, line, col int) *syntax.Body {
	t.Helper()
	b, err := syntax.ParseBody(text, line, col)
	if err != nil {
		t.Fatalf("ParseBody: %v", err)
	}
	return b
}

func TestParseBodyStatementsAndResult(t *testing.T) {
	src := `let x = 1
let row: Row = db.row(x)
Report.render(row.mastery, "ok", .tag)
`
	b := mustParseBody(t, src, 10, 3)
	if len(b.Stmts) != 2 {
		t.Fatalf("stmts = %d, want 2", len(b.Stmts))
	}
	if b.Stmts[0].Name != "x" || b.Stmts[0].Ann != nil {
		t.Errorf("stmt 0 = %#v", b.Stmts[0])
	}
	if b.Stmts[1].Name != "row" || b.Stmts[1].Ann == nil || b.Stmts[1].Ann.String() != "Row" {
		t.Errorf("stmt 1 = %#v", b.Stmts[1])
	}
	if !b.HasResult {
		t.Fatal("body should have a result")
	}
	call, ok := b.Result.(*syntax.CallBodyExpr)
	if !ok {
		t.Fatalf("result = %#v, want call", b.Result)
	}
	if got := syntax.RenderBodyExpr(call.Callee); got != "Report.render" {
		t.Errorf("callee = %q", got)
	}
	if len(call.Args) != 3 {
		t.Fatalf("args = %d, want 3", len(call.Args))
	}
	if _, ok := call.Args[2].(*syntax.AtomExpr); !ok {
		t.Errorf("third arg = %#v, want atom", call.Args[2])
	}
}

func TestParseBodyHolePositions(t *testing.T) {
	b := mustParseBody(t, "let x = ...\n...", 3, 5)
	if len(b.Stmts) != 1 {
		t.Fatalf("stmts = %d", len(b.Stmts))
	}
	argHole, ok := b.Stmts[0].Value.(*syntax.HoleExpr)
	if !ok {
		t.Fatalf("let value = %#v, want hole", b.Stmts[0].Value)
	}
	if argHole.Line != 3 || argHole.Col != 13 {
		t.Errorf("arg hole position = %d:%d, want 3:13", argHole.Line, argHole.Col)
	}
	resultHole, ok := b.Result.(*syntax.HoleExpr)
	if !ok {
		t.Fatalf("result = %#v, want hole", b.Result)
	}
	if resultHole.Line != 4 || resultHole.Col != 1 {
		t.Errorf("result hole position = %d:%d, want 4:1", resultHole.Line, resultHole.Col)
	}
}

func TestParseBodyPostfixFieldAndCall(t *testing.T) {
	b := mustParseBody(t, "f(x).g(y)", 1, 1)
	call, ok := b.Result.(*syntax.CallBodyExpr)
	if !ok {
		t.Fatalf("result = %#v", b.Result)
	}
	field, ok := call.Callee.(*syntax.FieldBodyExpr)
	if !ok || field.Name != "g" {
		t.Fatalf("callee = %#v, want field g", call.Callee)
	}
	if got := syntax.RenderBody(b); got != "f(x).g(y)" {
		t.Errorf("render = %q", got)
	}
}

func TestParseBodyEmpty(t *testing.T) {
	b := mustParseBody(t, "", 1, 1)
	if len(b.Stmts) != 0 || b.HasResult {
		t.Fatalf("empty body = %#v", b)
	}
	if got := syntax.RenderBody(b); got != "" {
		t.Errorf("render = %q, want empty", got)
	}
}

func TestParseBodyErrors(t *testing.T) {
	tests := []struct {
		name string
		src  string
	}{
		{"missing name", "let"},
		{"missing equals", "let x 1"},
		{"statements without result", "let x = 1"},
		{"two results", "1 2"},
		// M31: a trailing `when` without else is an effect statement (implicit
		// Unit body), so the value-position error is pinned with a `let`,
		// where a missing `else` still leaves no value.
		{"when without else in value position", "let ok = when x { 1 }"},
		{"non-final bare expression", "x + 1\n2"},
		{"call without close", "f(x"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := syntax.ParseBody(tt.src, 2, 4)
			if err == nil {
				t.Fatal("expected a body parse error")
			}
			if err.Code != belayerr.EParse {
				t.Errorf("code = %s, want %s", err.Code, belayerr.EParse)
			}
			if err.Line < 1 || err.Col < 1 {
				t.Errorf("position = %d:%d", err.Line, err.Col)
			}
		})
	}
}

func TestParsedBodyStoredPositionFree(t *testing.T) {
	f := parseFixture(t, "report.belay")
	var fn *syntax.FnDecl
	for _, d := range f.Decls {
		if x, ok := d.(*syntax.FnDecl); ok {
			fn = x
		}
	}
	if fn == nil {
		t.Fatal("report fixture should contain a fn")
	}
	if fn.BodyParsed == nil {
		t.Fatal("report body should parse into BodyParsed")
	}
	if len(fn.BodyParsed.Stmts) != 1 || !fn.BodyParsed.HasResult {
		t.Fatalf("parsed body = %#v", fn.BodyParsed)
	}
	if fn.BodyParsed.Stmts[0].Line != 0 || fn.BodyParsed.Stmts[0].Col != 0 {
		t.Errorf("stored body should have zeroed positions: %#v", fn.BodyParsed.Stmts[0])
	}
}

// Bodies outside the M7 grammar stay opaque so formatting still round-trips.
func TestOutOfGrammarBodyStaysOpaque(t *testing.T) {
	f, err := syntax.Parse("opaque.belay", []byte("fn f() -> T\n{\n  match x {\n    1\n  }\n}\n"))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	fn := f.Decls[0].(*syntax.FnDecl)
	if fn.BodyParsed != nil {
		t.Errorf("out-of-grammar body should not be parsed: %#v", fn.BodyParsed)
	}
	if !strings.Contains(fn.Body, "match x") {
		t.Errorf("canonical body text lost: %q", fn.Body)
	}
}

// An if without else is only a statement. As the body's final expression it
// has no value and is rejected, leaving the body opaque for formatting.
func TestIfWithoutElseInValuePosition(t *testing.T) {
	src := []byte("fn f(x: Bool) -> T\n{\n  if x {\n    1\n  }\n}\n")
	f, err := syntax.Parse("if.belay", src)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	fn := f.Decls[0].(*syntax.FnDecl)
	if fn.BodyParsed != nil {
		t.Errorf("if without else in value position should not parse: %#v", fn.BodyParsed)
	}
	body, perr := syntax.ParseBody("if x {\n  1\n}", 1, 1)
	if perr == nil || body != nil {
		t.Fatalf("ParseBody = %#v, %v; want E_PARSE", body, perr)
	}
	if perr.Code != belayerr.EParse {
		t.Errorf("code = %s, want %s", perr.Code, belayerr.EParse)
	}
}

func TestBlockAndDeclSites(t *testing.T) {
	src := readFixture(t, "report.belay")
	blocks := syntax.BlockSites(src)
	if len(blocks) != 1 {
		t.Fatalf("blocks = %d, want 1", len(blocks))
	}
	if !strings.Contains(blocks[0].Text, "Report.render") {
		t.Errorf("block text = %q", blocks[0].Text)
	}
	if blocks[0].Line < 1 || blocks[0].Col < 1 {
		t.Errorf("block origin = %d:%d", blocks[0].Line, blocks[0].Col)
	}

	sites := syntax.DeclSites(src)
	if len(sites) != 5 {
		t.Fatalf("decl sites = %d, want 5", len(sites))
	}
	if sites[0].Kind != syntax.TokIdent || sites[2].Kind != syntax.TokScope || sites[4].Kind != syntax.TokFn {
		t.Errorf("decl kinds = %v, %v, %v, %v, %v", sites[0].Kind, sites[1].Kind, sites[2].Kind, sites[3].Kind, sites[4].Kind)
	}
	if sites[4].Line != 10 || sites[4].Col != 1 {
		t.Errorf("fn site = %d:%d, want 10:1", sites[4].Line, sites[4].Col)
	}
}

func TestStripBodyRoundTripEquality(t *testing.T) {
	src := "fn f() -> T\n{\n  let x = 1\n  x\n}\n"
	a, err := syntax.Parse("a.belay", []byte(src))
	if err != nil {
		t.Fatal(err)
	}
	b, err := syntax.Parse("b.belay", []byte("fn f() -> T\n{\n  let x = 1\n  x\n}\n"))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(a, b) {
		t.Fatal("identical sources should produce equal ASTs")
	}
}

func parseBodyResult(t *testing.T, src string) syntax.BodyExpr {
	t.Helper()
	b := mustParseBody(t, src, 1, 1)
	if !b.HasResult {
		t.Fatalf("%q: no result", src)
	}
	return b.Result
}

func TestPrecedenceTreeShape(t *testing.T) {
	t.Run("add-mul", func(t *testing.T) {
		e := parseBodyResult(t, "a + b * c")
		bin, ok := e.(*syntax.BinExpr)
		if !ok || bin.Op != "+" {
			t.Fatalf("root = %#v, want +", e)
		}
		right, ok := bin.Right.(*syntax.BinExpr)
		if !ok || right.Op != "*" {
			t.Fatalf("right = %#v, want *", bin.Right)
		}
		if got := syntax.RenderBodyExpr(e); got != "a + b * c" {
			t.Errorf("render = %q", got)
		}
	})

	t.Run("mul-add", func(t *testing.T) {
		e := parseBodyResult(t, "a * b + c")
		bin, ok := e.(*syntax.BinExpr)
		if !ok || bin.Op != "+" {
			t.Fatalf("root = %#v, want +", e)
		}
		if left, ok := bin.Left.(*syntax.BinExpr); !ok || left.Op != "*" {
			t.Fatalf("left = %#v, want *", bin.Left)
		}
	})

	t.Run("implies-right-assoc", func(t *testing.T) {
		e := parseBodyResult(t, "a implies b implies c")
		bin, ok := e.(*syntax.BinExpr)
		if !ok || bin.Op != "implies" {
			t.Fatalf("root = %#v, want implies", e)
		}
		if _, ok := bin.Left.(*syntax.SymExpr); !ok {
			t.Fatalf("left = %#v, want symbol", bin.Left)
		}
		if right, ok := bin.Right.(*syntax.BinExpr); !ok || right.Op != "implies" {
			t.Fatalf("right = %#v, want implies", bin.Right)
		}
		if got := syntax.RenderBodyExpr(e); got != "a implies b implies c" {
			t.Errorf("render = %q", got)
		}
	})

	t.Run("implies-left-nested-parenthesized", func(t *testing.T) {
		e := parseBodyResult(t, "(a implies b) implies c")
		bin := e.(*syntax.BinExpr)
		if _, ok := bin.Left.(*syntax.BinExpr); !ok {
			t.Fatalf("left = %#v, want nested implies", bin.Left)
		}
		if got := syntax.RenderBodyExpr(e); got != "(a implies b) implies c" {
			t.Errorf("render = %q", got)
		}
	})

	t.Run("parens-preserved-by-shape", func(t *testing.T) {
		e := parseBodyResult(t, "(a + b) * c")
		bin, ok := e.(*syntax.BinExpr)
		if !ok || bin.Op != "*" {
			t.Fatalf("root = %#v, want *", e)
		}
		if left, ok := bin.Left.(*syntax.BinExpr); !ok || left.Op != "+" {
			t.Fatalf("left = %#v, want +", bin.Left)
		}
		if got := syntax.RenderBodyExpr(e); got != "(a + b) * c" {
			t.Errorf("render = %q", got)
		}
	})

	t.Run("redundant-parens-dropped", func(t *testing.T) {
		e := parseBodyResult(t, "(a)")
		if _, ok := e.(*syntax.SymExpr); !ok {
			t.Fatalf("result = %#v, want bare symbol", e)
		}
		if got := syntax.RenderBodyExpr(e); got != "a" {
			t.Errorf("render = %q", got)
		}
	})
}

func TestUnaryMinusPrecedence(t *testing.T) {
	e := parseBodyResult(t, "-x * y")
	bin, ok := e.(*syntax.BinExpr)
	if !ok || bin.Op != "*" {
		t.Fatalf("root = %#v, want *", e)
	}
	if _, ok := bin.Left.(*syntax.UnaryExpr); !ok {
		t.Fatalf("left = %#v, want unary -", bin.Left)
	}
	if got := syntax.RenderBodyExpr(e); got != "-x * y" {
		t.Errorf("render = %q", got)
	}

	nested := parseBodyResult(t, "--x")
	if got := syntax.RenderBodyExpr(nested); got != "--x" {
		t.Errorf("nested unary render = %q", got)
	}

	grouped := parseBodyResult(t, "-(x * y)")
	if got := syntax.RenderBodyExpr(grouped); got != "-(x * y)" {
		t.Errorf("grouped unary render = %q", got)
	}
}

func TestWhenStatementAndExpression(t *testing.T) {
	src := `when is_negative(n) {
  let z = n * 2
  z + 1
} else when is_zero(n) {
  0
} else {
  -n
}`
	b := mustParseBody(t, src, 1, 1)
	if !b.HasResult {
		t.Fatal("final when should be an expression")
	}
	we, ok := b.Result.(*syntax.WhenExpr)
	if !ok {
		t.Fatalf("result = %#v, want when", b.Result)
	}
	if we.Else == nil {
		t.Fatal("when should have an else")
	}
	if nested, ok := we.Else.Result.(*syntax.WhenExpr); !ok || nested.Else == nil {
		t.Fatalf("else-when chain not preserved: %#v", we.Else)
	}
	render := syntax.RenderBody(b)
	want := `when is_negative(n) {
  let z = n * 2
  z + 1
} else when is_zero(n) {
  0
} else {
  -n
}`
	if render != want {
		t.Fatalf("render:\n%s\nwant:\n%s", render, want)
	}
}

func TestWhenStatementDiscardsBranchValue(t *testing.T) {
	src := "when is_negative(n) {\n  f(n)\n} else {}\nn + 1"
	b := mustParseBody(t, src, 1, 1)
	if len(b.Stmts) != 1 || b.Stmts[0].Kind != syntax.StmtWhen {
		t.Fatalf("stmts = %#v, want one when statement", b.Stmts)
	}
	if b.Stmts[0].When.Else == nil {
		t.Error("statement when should carry its else")
	}
	if !b.HasResult {
		t.Fatal("body should end with n + 1")
	}
	if got, want := syntax.RenderBody(b), src; got != want {
		t.Fatalf("render = %q, want %q", got, want)
	}
}

func TestBareCallStatement(t *testing.T) {
	b := mustParseBody(t, "out.print(n)\nn + 1", 1, 1)
	if len(b.Stmts) != 1 || b.Stmts[0].Kind != syntax.StmtExpr {
		t.Fatalf("stmts = %#v, want one call statement", b.Stmts)
	}
	if got, want := syntax.RenderBody(b), "out.print(n)\nn + 1"; got != want {
		t.Fatalf("render = %q, want %q", got, want)
	}
}

func TestNonFinalBareExpressionRejected(t *testing.T) {
	_, err := syntax.ParseBody("n + 1\nn", 1, 1)
	if err == nil {
		t.Fatal("expected E_PARSE for a non-final bare expression")
	}
	if err.Code != belayerr.EParse {
		t.Errorf("code = %s, want %s", err.Code, belayerr.EParse)
	}
}

func TestHoleInExpression(t *testing.T) {
	b := mustParseBody(t, "... + 1", 4, 9)
	bin, ok := b.Result.(*syntax.BinExpr)
	if !ok {
		t.Fatalf("result = %#v, want +", b.Result)
	}
	hole, ok := bin.Left.(*syntax.HoleExpr)
	if !ok {
		t.Fatalf("left = %#v, want hole", bin.Left)
	}
	if hole.Line != 4 || hole.Col != 9 {
		t.Errorf("hole position = %d:%d, want 4:9", hole.Line, hole.Col)
	}
	if got := syntax.RenderBody(b); got != "... + 1" {
		t.Errorf("render = %q", got)
	}

	condHole := mustParseBody(t, "let c = ...\nwhen c {\n  1\n} else {\n  2\n}", 1, 1)
	we, ok := condHole.Result.(*syntax.WhenExpr)
	if !ok {
		t.Fatalf("when result = %#v", condHole.Result)
	}
	if we.Cond.Name != "c" || we.Cond.HasArgs {
		t.Errorf("when condition = %#v, want Bool symbol c", we.Cond)
	}
}

func TestContinuationLines(t *testing.T) {
	src := "let x = 1 +\n  2 * 3\nlet y = x\n  + 4\nx + y"
	b := mustParseBody(t, src, 1, 1)
	if len(b.Stmts) != 2 {
		t.Fatalf("stmts = %d, want 2", len(b.Stmts))
	}
	if got, want := syntax.RenderBody(b), "let x = 1 + 2 * 3\nlet y = x + 4\nx + y"; got != want {
		t.Fatalf("render = %q, want %q", got, want)
	}
}

// TestImpliesParenRoundTrip pins the right-assoc canonical-paren rule: a
// left-nested implies must keep its parentheses, and rendering must reparse to
// the same tree.
func TestImpliesParenRoundTrip(t *testing.T) {
	left := mustParseBody(t, "(a implies b) implies c", 1, 1)
	rendered := syntax.RenderBody(left)
	if rendered != "(a implies b) implies c" {
		t.Fatalf("left-nested render = %q, want parens on the left operand", rendered)
	}
	reparsed := mustParseBody(t, rendered, 1, 1)
	if !reflect.DeepEqual(left, reparsed) {
		t.Fatal("left-nested implies did not round-trip AST-equal")
	}

	right := mustParseBody(t, "a implies (b implies c)", 1, 1)
	if got := syntax.RenderBody(right); got != "a implies b implies c" {
		t.Fatalf("right-nested render = %q, want no parens", got)
	}
	unparen := mustParseBody(t, "a implies b implies c", 1, 1)
	if syntax.RenderBody(right) != syntax.RenderBody(unparen) {
		t.Fatal("right-nested implies should be the unparenthesized tree")
	}
}

// TestLegacyIfElseMigrationHint pins the M9a removal: if/else is a parse error
// that names the migration rather than silently treating `if` as an identifier.
func TestLegacyIfElseMigrationHint(t *testing.T) {
	_, err := syntax.ParseBody("if n < 0 {\n  1\n} else {\n  2\n}", 2, 1)
	if err == nil {
		t.Fatal("expected E_PARSE for the retired if/else form")
	}
	if err.Code != belayerr.EParse {
		t.Fatalf("code = %s, want %s", err.Code, belayerr.EParse)
	}
	joined := strings.Join(err.Hints, "\n")
	for _, want := range []string{"belay migrate", "when"} {
		if !strings.Contains(joined, want) {
			t.Errorf("hints missing %q:\n%s", want, joined)
		}
	}
}

// TestWhenConditionMustBeCitation pins citation-only conditions: an operator
// expression is a parse error with the migration/let guidance.
func TestWhenConditionMustBeCitation(t *testing.T) {
	for _, src := range []string{
		"when n < 0 {\n  1\n} else {\n  2\n}",
		"when is_positive(n + 1) {\n  1\n} else {\n  2\n}",
	} {
		_, err := syntax.ParseBody(src, 1, 1)
		if err == nil {
			t.Fatalf("expected E_PARSE for %q", src)
		}
		if err.Code != belayerr.EParse {
			t.Fatalf("code = %s, want %s", err.Code, belayerr.EParse)
		}
		joined := strings.Join(err.Hints, "\n")
		if !strings.Contains(joined, "belay migrate") && !strings.Contains(joined, "`let`") {
			t.Errorf("hints missing migration/let guidance for %q:\n%s", src, joined)
		}
	}
}

// TestWhenCanonicalRenderRoundTrip checks that `else when` chains render and
// reparse to the same tree.
func TestWhenCanonicalRenderRoundTrip(t *testing.T) {
	src := "when is_negative(n) {\n  -1\n} else when is_zero(n) {\n  0\n} else {\n  1\n}"
	b := mustParseBody(t, src, 1, 1)
	rendered := syntax.RenderBody(b)
	if rendered != src {
		t.Fatalf("render:\n%s\nwant:\n%s", rendered, src)
	}
	again := mustParseBody(t, rendered, 1, 1)
	if !reflect.DeepEqual(b, again) {
		t.Fatal("when render did not round-trip")
	}
}

// TestDispatchParseAndRender pins the dispatch statement form and its
// canonical rendering, including an empty case body.
func TestDispatchParseAndRender(t *testing.T) {
	src := `dispatch u on account {
  when is_active(u) {
    let x = 1
  }
  when is_locked(u) {}
}
0`
	b := mustParseBody(t, src, 1, 1)
	if len(b.Stmts) != 1 || b.Stmts[0].Kind != syntax.StmtDispatch {
		t.Fatalf("stmts = %#v, want one dispatch statement", b.Stmts)
	}
	if !b.HasResult {
		t.Fatal("body should end with its result expression")
	}
	d := b.Stmts[0].Dispatch
	if d.Subject != "u" || d.Partition != "account" {
		t.Fatalf("dispatch = %s on %s, want u on account", d.Subject, d.Partition)
	}
	if len(d.Cases) != 2 {
		t.Fatalf("cases = %d, want 2", len(d.Cases))
	}
	if got := syntax.RenderBody(b); got != src {
		t.Fatalf("render:\n%s\nwant:\n%s", got, src)
	}
	again := mustParseBody(t, syntax.RenderBody(b), 1, 1)
	if !reflect.DeepEqual(b, again) {
		t.Fatal("dispatch render did not round-trip")
	}
}

// TestDispatchNeedsCase checks the empty-dispatch parse error.
func TestDispatchNeedsCase(t *testing.T) {
	_, err := syntax.ParseBody("dispatch u on account {\n}", 1, 1)
	if err == nil || err.Code != belayerr.EParse {
		t.Fatalf("err = %v, want E_PARSE for an empty dispatch", err)
	}
}

// TestDispatchExprLetAndRender pins the M31 value form: a dispatch is an atom,
// so it can be a `let` value, and canonical rendering round-trips.
func TestDispatchExprLetAndRender(t *testing.T) {
	src := `let x = dispatch u on account {
  when is_active(u) {
    1
  }
  when is_locked(u) {
    2
  }
  when is_closed(u) {
    3
  }
}
x`
	b := mustParseBody(t, src, 1, 1)
	if len(b.Stmts) != 1 || b.Stmts[0].Kind != syntax.StmtLet {
		t.Fatalf("stmts = %#v, want one let binding", b.Stmts)
	}
	d, ok := b.Stmts[0].Value.(*syntax.DispatchStmt)
	if !ok {
		t.Fatalf("let value = %#v, want a dispatch expression", b.Stmts[0].Value)
	}
	if d.Subject != "u" || d.Partition != "account" || len(d.Cases) != 3 {
		t.Fatalf("dispatch = %s on %s with %d cases", d.Subject, d.Partition, len(d.Cases))
	}
	if !b.HasResult {
		t.Fatal("body should end with the bound value")
	}
	if got := syntax.RenderBody(b); got != src {
		t.Fatalf("render:\n%s\nwant:\n%s", got, src)
	}
	again := mustParseBody(t, syntax.RenderBody(b), 1, 1)
	if !reflect.DeepEqual(b, again) {
		t.Fatal("dispatch expression render did not round-trip")
	}
}

// TestDispatchTopLevelTrailingIsResult pins the M31 result rule: a dispatch
// that ends a top-level body is that body's value, with no sentinel return.
func TestDispatchTopLevelTrailingIsResult(t *testing.T) {
	src := `dispatch u on account {
  when is_active(u) {
    1
  }
  when is_locked(u) {
    2
  }
  when is_closed(u) {
    3
  }
}`
	b := mustParseBody(t, src, 1, 1)
	if len(b.Stmts) != 0 {
		t.Fatalf("stmts = %#v, want none (the dispatch is the value)", b.Stmts)
	}
	if !b.HasResult {
		t.Fatal("body should have a result")
	}
	if _, ok := b.Result.(*syntax.DispatchStmt); !ok {
		t.Fatalf("result = %#v, want a dispatch expression", b.Result)
	}
	if got := syntax.RenderBody(b); got != src {
		t.Fatalf("render:\n%s\nwant:\n%s", got, src)
	}
}

// TestDispatchBranchTrailingStaysStatement pins the M31 back-compat rule: a
// dispatch that ends a NESTED branch keeps statement semantics, so a pre-M31
// branch that discarded its dispatch value is unchanged.
func TestDispatchBranchTrailingStaysStatement(t *testing.T) {
	src := `when is_active(u) {
  dispatch u on account {
    when is_active(u) {
      1
    }
    when is_locked(u) {
      2
    }
    when is_closed(u) {
      3
    }
  }
}
0`
	b := mustParseBody(t, src, 1, 1)
	if len(b.Stmts) != 1 || b.Stmts[0].Kind != syntax.StmtWhen {
		t.Fatalf("stmts = %#v, want one when statement", b.Stmts)
	}
	then := b.Stmts[0].When.Then
	if then.HasResult {
		t.Fatal("a trailing dispatch in a nested branch must stay a statement")
	}
	if len(then.Stmts) != 1 || then.Stmts[0].Kind != syntax.StmtDispatch {
		t.Fatalf("branch stmts = %#v, want one dispatch statement", then.Stmts)
	}
}

// TestDispatchParenthesized pins `(dispatch ...)` as an expression atom.
func TestDispatchParenthesized(t *testing.T) {
	src := `(dispatch u on account {
  when is_active(u) {
    1
  }
  when is_locked(u) {
    2
  }
  when is_closed(u) {
    3
  }
})`
	b := mustParseBody(t, src, 1, 1)
	if _, ok := b.Result.(*syntax.DispatchStmt); !ok {
		t.Fatalf("result = %#v, want a dispatch expression", b.Result)
	}
	// Parens are encoded in tree shape; the canonical form drops them and
	// must still re-parse to the same rendered form. (Positions shift with the
	// removed paren, so compare the canonical text, not the position-bearing
	// trees.)
	want := src[1 : len(src)-1]
	if got := syntax.RenderBody(b); got != want {
		t.Fatalf("render:\n%s\nwant:\n%s", got, want)
	}
	again := mustParseBody(t, syntax.RenderBody(b), 1, 1)
	if got := syntax.RenderBody(again); got != want {
		t.Fatalf("round-trip render:\n%s\nwant:\n%s", got, want)
	}
}

// TestDispatchInterpolationRejected pins the M31 grammar decision: a dispatch
// cannot appear inside a single-line `${...}` hole (its canonical form is a
// multi-line block), and the diagnostic names the reviewed repair.
func TestDispatchInterpolationRejected(t *testing.T) {
	src := `"v=${dispatch u on account { when is_active(u) { 1 } }}"`
	_, err := syntax.ParseBody(src, 1, 1)
	if err == nil || err.Code != belayerr.EParse {
		t.Fatalf("err = %v, want E_PARSE for a dispatch in an interpolation hole", err)
	}
	joined := err.Msg + "\n" + strings.Join(err.Hints, "\n")
	if !strings.Contains(joined, "bind it first") {
		t.Errorf("hint missing the reviewed repair:\n%s", joined)
	}
}

// TestConcatPrecedence pins `++` at the additive tier: left-associative,
// tighter than comparison, looser than `*`.
func TestConcatPrecedence(t *testing.T) {
	t.Run("left-assoc", func(t *testing.T) {
		e := parseBodyResult(t, "a ++ b ++ c")
		bin, ok := e.(*syntax.BinExpr)
		if !ok || bin.Op != "++" {
			t.Fatalf("root = %#v, want ++", e)
		}
		if left, ok := bin.Left.(*syntax.BinExpr); !ok || left.Op != "++" {
			t.Fatalf("left = %#v, want nested ++", bin.Left)
		}
		if got := syntax.RenderBodyExpr(e); got != "a ++ b ++ c" {
			t.Errorf("render = %q", got)
		}
	})

	t.Run("tighter-than-comparison", func(t *testing.T) {
		e := parseBodyResult(t, "a ++ b == c")
		bin, ok := e.(*syntax.BinExpr)
		if !ok || bin.Op != "==" {
			t.Fatalf("root = %#v, want ==", e)
		}
		if left, ok := bin.Left.(*syntax.BinExpr); !ok || left.Op != "++" {
			t.Fatalf("left = %#v, want ++", bin.Left)
		}
		if got := syntax.RenderBodyExpr(e); got != "a ++ b == c" {
			t.Errorf("render = %q", got)
		}
	})

	t.Run("looser-than-mul", func(t *testing.T) {
		e := parseBodyResult(t, "a ++ b * c")
		bin, ok := e.(*syntax.BinExpr)
		if !ok || bin.Op != "++" {
			t.Fatalf("root = %#v, want ++", e)
		}
		if right, ok := bin.Right.(*syntax.BinExpr); !ok || right.Op != "*" {
			t.Fatalf("right = %#v, want *", bin.Right)
		}
		if got := syntax.RenderBodyExpr(e); got != "a ++ b * c" {
			t.Errorf("render = %q", got)
		}
	})

	t.Run("parens-preserved-by-shape", func(t *testing.T) {
		e := parseBodyResult(t, "a ++ (b ++ c)")
		bin := e.(*syntax.BinExpr)
		if right, ok := bin.Right.(*syntax.BinExpr); !ok || right.Op != "++" {
			t.Fatalf("right = %#v, want nested ++", bin.Right)
		}
		if got := syntax.RenderBodyExpr(e); got != "a ++ (b ++ c)" {
			t.Errorf("render = %q", got)
		}
	})
}

// TestParseInterpStringSegments pins the M17a AST shape: literal runs, bare
// `$name` symbols (carrying both the authored name and a SymExpr), and
// `${expr}` holes, with the authored shape surviving canonical rendering.
func TestParseInterpStringSegments(t *testing.T) {
	b := mustParseBody(t, `"Hi $name, n=${n + 1}!"`, 1, 1)
	interp, ok := b.Result.(*syntax.InterpStringExpr)
	if !ok {
		t.Fatalf("result = %#v, want InterpStringExpr", b.Result)
	}
	if len(interp.Segs) != 5 {
		t.Fatalf("segments = %d, want 5: %#v", len(interp.Segs), interp.Segs)
	}
	if interp.Segs[0].Kind != syntax.InterpLit || interp.Segs[0].Lit != "Hi " {
		t.Errorf("segment 0 = %#v", interp.Segs[0])
	}
	if interp.Segs[1].Kind != syntax.InterpSym || interp.Segs[1].Sym != "name" {
		t.Errorf("segment 1 = %#v", interp.Segs[1])
	}
	if sym, ok := interp.Segs[1].Expr.(*syntax.SymExpr); !ok || sym.Name != "name" {
		t.Errorf("bare segment expr = %#v, want SymExpr(name)", interp.Segs[1].Expr)
	}
	if interp.Segs[3].Kind != syntax.InterpExpr {
		t.Errorf("segment 3 = %#v, want an expression hole", interp.Segs[3])
	}
	if _, ok := interp.Segs[3].Expr.(*syntax.BinExpr); !ok {
		t.Errorf("hole expr = %#v, want a BinExpr", interp.Segs[3].Expr)
	}
	if got, want := syntax.RenderBodyExpr(interp), `"Hi $name, n=${n + 1}!"`; got != want {
		t.Errorf("render = %s, want %s", got, want)
	}
}

// TestRenderInterpStringKeepsAuthoredShape pins the canonical form's
// conservative rule: a braced single-symbol hole is NOT collapsed to `$name`
// (the author wrote `${name}`), and a literal dollar is re-escaped.
func TestRenderInterpStringKeepsAuthoredShape(t *testing.T) {
	cases := []struct{ src, want string }{
		{`"$name"`, `"$name"`},
		{`"${name}"`, `"${name}"`},
		{`"cost \$5"`, `"cost \$5"`},
		{`"${a}${b}"`, `"${a}${b}"`},
		{`"$a.\$b"`, `"$a.\$b"`},
	}
	for _, tc := range cases {
		b := mustParseBody(t, tc.src, 1, 1)
		got := syntax.RenderBodyExpr(b.Result)
		if got != tc.want {
			t.Errorf("%s rendered %s, want %s", tc.src, got, tc.want)
		}
		// Rendering must re-parse to the same rendered form.
		again := mustParseBody(t, got, 1, 1)
		if round := syntax.RenderBodyExpr(again.Result); round != got {
			t.Errorf("%s not stable: %s -> %s", tc.src, got, round)
		}
	}
}

// TestParseMultiLineLiteral pins the multi-line node: Multi is set, Text is the
// stripped value, and canonical rendering re-emits a `"""` block that parses
// back to the same value.
func TestParseMultiLineLiteral(t *testing.T) {
	src := "\"\"\"\n  line1\n    deeper\n\n  \"\"\""
	b := mustParseBody(t, src, 1, 1)
	lit, ok := b.Result.(*syntax.LitBodyExpr)
	if !ok {
		t.Fatalf("result = %#v, want LitBodyExpr", b.Result)
	}
	if !lit.Multi {
		t.Error("Multi = false, want true")
	}
	if want := "line1\n  deeper\n"; lit.Text != want {
		t.Fatalf("Text = %q, want %q", lit.Text, want)
	}
	rendered := syntax.RenderBodyExpr(lit)
	if want := "\"\"\"\nline1\n  deeper\n\n\"\"\""; rendered != want {
		t.Fatalf("render = %q, want %q", rendered, want)
	}
	again := mustParseBody(t, rendered, 1, 1)
	relit, ok := again.Result.(*syntax.LitBodyExpr)
	if !ok || relit.Text != lit.Text || !relit.Multi {
		t.Fatalf("round trip = %#v, want %#v", again.Result, lit)
	}
}

// TestInterpolationRejectedOutsideValues pins the three M17a rejection sites:
// a type literal, a contract argument, and a law claim are all outside the
// value grammar, so interpolation there is a parse error with the
// citation-only hint.
func TestInterpolationRejectedOutsideValues(t *testing.T) {
	cases := []struct{ name, src, wantSub string }{
		{
			name:    "type literal",
			src:     "fn f() -> School(\"$name\") {}\n",
			wantSub: "type literal cannot use string interpolation",
		},
		{
			name:    "contract argument",
			src:     "fn f() -> String\n  requires owned(\"$name\")\n{}\n",
			wantSub: "contract argument cannot use string interpolation",
		},
		{
			name:    "law claim",
			src:     "law l:\n  for a: String\n  a == \"$name\"\n",
			wantSub: "claim cannot use string interpolation",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := syntax.Parse("test.belay", []byte(tc.src))
			if err == nil {
				t.Fatalf("expected a parse error for:\n%s", tc.src)
			}
			var derr *belayerr.Err
			if !errors.As(err, &derr) {
				t.Fatalf("error is not a structured diagnostic: %v", err)
			}
			if !strings.Contains(derr.Msg, tc.wantSub) {
				t.Fatalf("message = %q, want %q", derr.Msg, tc.wantSub)
			}
		})
	}
}

// TestWhenExpressionConditionHint pins the M31 teaching hint: a bare
// comparison as a `when` condition names the reviewed repair.
func TestWhenExpressionConditionHint(t *testing.T) {
	_, err := syntax.ParseBody("when a < b {\n  1\n} else {\n  0\n}", 1, 1)
	if err == nil || err.Code != belayerr.EParse {
		t.Fatalf("err = %v, want E_PARSE for an operator when condition", err)
	}
	joined := err.Msg + "\n" + strings.Join(err.Hints, "\n")
	if !strings.Contains(joined, "name the predicate so it can be reviewed") {
		t.Errorf("hint missing the naming lesson:\n%s", joined)
	}
	if !strings.Contains(joined, "`let a_first = a < b`") {
		t.Errorf("hint missing the concrete repair:\n%s", joined)
	}
}

// TestUnitBodyEndsWithEffect pins the M31 unit-body rule: a body whose final
// statement is an effect has no result expression and is legal.
func TestUnitBodyEndsWithEffect(t *testing.T) {
	src := `out.print("audit")
when is_positive(n) {
  out.print("positive")
}`
	b := mustParseBody(t, src, 1, 1)
	if b.HasResult {
		t.Fatal("an effect-ending body must not invent a result expression")
	}
	if len(b.Stmts) != 2 || b.Stmts[1].Kind != syntax.StmtWhen {
		t.Fatalf("stmts = %#v, want a call then a when statement", b.Stmts)
	}
	if got := syntax.RenderBody(b); got != src {
		t.Fatalf("render:\n%s\nwant:\n%s", got, src)
	}
}

// TestBodyEndingInLetStillNeedsValue pins the boundary of the unit-body rule:
// a body ending in a binding is still not a value.
func TestBodyEndingInLetStillNeedsValue(t *testing.T) {
	_, err := syntax.ParseBody("let x = 1", 1, 1)
	if err == nil || err.Code != belayerr.EParse {
		t.Fatalf("err = %v, want E_PARSE for a body ending in a let", err)
	}
}
