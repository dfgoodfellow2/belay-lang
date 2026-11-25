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
		{"unsupported block", "if x { 1 }"},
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

// Bodies outside the M2 grammar stay opaque so formatting still round-trips.
func TestUnsupportedBodyStaysOpaque(t *testing.T) {
	f, err := syntax.Parse("opaque.belay", []byte("fn f() -> T\n{\n  if x {\n    1\n  }\n}\n"))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	fn := f.Decls[0].(*syntax.FnDecl)
	if fn.BodyParsed != nil {
		t.Errorf("unsupported body should not be parsed: %#v", fn.BodyParsed)
	}
	if !strings.Contains(fn.Body, "if x") {
		t.Errorf("canonical body text lost: %q", fn.Body)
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
