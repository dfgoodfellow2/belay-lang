package syntax_test

import (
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
		{"when without else in value position", "when x { 1 }"},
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
	if len(sites) != 3 {
		t.Fatalf("decl sites = %d, want 3", len(sites))
	}
	if sites[0].Kind != syntax.TokScope || sites[2].Kind != syntax.TokFn {
		t.Errorf("decl kinds = %v, %v, %v", sites[0].Kind, sites[1].Kind, sites[2].Kind)
	}
	if sites[2].Line != 9 || sites[2].Col != 1 {
		t.Errorf("fn site = %d:%d, want 9:1", sites[2].Line, sites[2].Col)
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
