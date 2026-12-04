package syntax_test

import (
	"strings"
	"testing"

	belayerr "github.com/belay-lang/belay/errors"
	belayfmt "github.com/belay-lang/belay/fmt"
	"github.com/belay-lang/belay/syntax"
)

// eg2EnumOne and eg2EnumMulti are the same enum in the two sanctioned
// spellings. Only the enum payload list may span lines in this fixture.
const eg2EnumOne = `module eg2_enum exposing (Msg)

enum Msg {
  Pair(a: Int, b: Int)
  Single(n: Int)
}
`

const eg2EnumMulti = `module eg2_enum exposing (Msg)

enum Msg {
  Pair(
    a: Int,
    b: Int
  )
  Single(
    n: Int
  )
}
`

func TestEG2EnumPayloadNewlines(t *testing.T) {
	one := parseFile(t, "eg2_enum.belay", eg2EnumOne)
	multi := parseFile(t, "eg2_enum.belay", eg2EnumMulti)
	a := one.Decls[0].(*syntax.EnumDecl)
	b := multi.Decls[0].(*syntax.EnumDecl)
	if len(a.Cases) != len(b.Cases) {
		t.Fatalf("cases = %d vs %d", len(a.Cases), len(b.Cases))
	}
	for i := range a.Cases {
		ca, cb := a.Cases[i], b.Cases[i]
		if ca.Name != cb.Name {
			t.Errorf("case %d name = %q vs %q", i, ca.Name, cb.Name)
		}
		pa, pb := ca.CaseParams(), cb.CaseParams()
		if len(pa) != len(pb) {
			t.Fatalf("case %s payloads = %d vs %d", ca.Name, len(pa), len(pb))
		}
		for j := range pa {
			if pa[j].Name != pb[j].Name || typeText(pa[j].Type) != typeText(pb[j].Type) {
				t.Errorf("case %s payload %d = %s:%s vs %s:%s", ca.Name, j,
					pa[j].Name, typeText(pa[j].Type), pb[j].Name, typeText(pb[j].Type))
			}
		}
	}
}

const eg2CtorOne = `module eg2_ctor exposing (make)

type Row {
  a: Int
  b: Int
}

fn make() -> Row
{
  Row(a: 1, b: 2)
}
`

const eg2CtorMulti = `module eg2_ctor exposing (make)

type Row {
  a: Int
  b: Int
}

fn make() -> Row
{
  Row(
    a: 1,
    b: 2
  )
}
`

func TestEG2ConstructorNewlines(t *testing.T) {
	one := parseFile(t, "eg2_ctor.belay", eg2CtorOne)
	multi := parseFile(t, "eg2_ctor.belay", eg2CtorMulti)
	ra := bodyResult(t, one)
	rb := bodyResult(t, multi)
	if got, want := syntax.RenderBodyExpr(rb), syntax.RenderBodyExpr(ra); got != want {
		t.Fatalf("constructor render = %q, want %q", got, want)
	}
}

const eg2ArmsOne = `module eg2_arms exposing (boot, handle)

enum Msg {
  Pair(a: Int, b: Int)
}

type S {
  n: Int
}

fn boot() -> S
{
  S(n: 0)
}

fn handle(s: S, a: Int, b: Int) -> Result<S, LookupError>
{
  Result.ok(s)
}

runloop loop
  on inbox(Msg)
  capacity 8
  drain at_most(16)
  state S
  init boot()
  pin "eg2_arms.pin"
{
  when Msg.Pair(a, b) -> handle(s, a, b)
}
`

const eg2ArmsMulti = `module eg2_arms exposing (boot, handle)

enum Msg {
  Pair(a: Int, b: Int)
}

type S {
  n: Int
}

fn boot() -> S
{
  S(n: 0)
}

fn handle(s: S, a: Int, b: Int) -> Result<S, LookupError>
{
  Result.ok(s)
}

runloop loop
  on inbox(Msg)
  capacity 8
  drain at_most(16)
  state S
  init boot()
  pin "eg2_arms.pin"
{
  when Msg.Pair(
    a,
    b
  ) -> handle(s, a, b)
}
`

func TestEG2EventArmNewlines(t *testing.T) {
	one := parseFile(t, "eg2_arms.belay", eg2ArmsOne)
	multi := parseFile(t, "eg2_arms.belay", eg2ArmsMulti)
	a := one.Decls[len(one.Decls)-1].(*syntax.RunloopDecl)
	b := multi.Decls[len(multi.Decls)-1].(*syntax.RunloopDecl)
	if len(a.Arms) != len(b.Arms) {
		t.Fatalf("arms = %d vs %d", len(a.Arms), len(b.Arms))
	}
	for i := range a.Arms {
		x, y := a.Arms[i], b.Arms[i]
		if x.Variant != y.Variant || x.Handler != y.Handler ||
			syntax.CanonicalArgs(x.Bindings) != syntax.CanonicalArgs(y.Bindings) ||
			syntax.CanonicalArgs(x.Args) != syntax.CanonicalArgs(y.Args) {
			t.Errorf("arm %d = %#v vs %#v", i, x, y)
		}
	}
}

// TestEG2PrematureBreakNamesRule pins the actionable P3 refusal: a newline
// outside the three permitted balanced positions names the single-line rule
// and points at the allowed places.
func TestEG2PrematureBreakNamesRule(t *testing.T) {
	src := `min(1,
      2)
`
	_, e := syntax.ParseBody(src, 1, 1)
	if e == nil {
		t.Fatal("premature line break parsed, want E_PARSE")
	}
	if e.Code != belayerr.EParse {
		t.Fatalf("err = %v, want E_PARSE", e)
	}
	joined := e.Msg + "\n" + strings.Join(e.Hints, "\n")
	for _, want := range []string{"line break is not allowed here", "enum payload lists", "record-constructor argument lists", "`when`-arm event declarations"} {
		if !strings.Contains(joined, want) {
			t.Errorf("refusal missing %q:\n%s", want, joined)
		}
	}
}

// TestEG2FormatterNormalizesToOneLine pins the chosen fmt policy: multi-line
// input is accepted by the parser and normalized to the canonical one-line
// form; formatting that output is a fixed point.
func TestEG2FormatterNormalizesToOneLine(t *testing.T) {
	for _, tc := range []struct {
		name string
		one  string
		mult string
	}{
		{"enum", eg2EnumOne, eg2EnumMulti},
		{"constructor", eg2CtorOne, eg2CtorMulti},
		{"arms", eg2ArmsOne, eg2ArmsMulti},
	} {
		t.Run(tc.name, func(t *testing.T) {
			one, err := belayfmt.FormatSource(eg2ModuleFor(tc.name)+".belay", []byte(tc.one))
			if err != nil {
				t.Fatalf("format one-line: %v", err)
			}
			mult, err := belayfmt.FormatSource(eg2ModuleFor(tc.name)+".belay", []byte(tc.mult))
			if err != nil {
				t.Fatalf("format multi-line: %v", err)
			}
			if string(one) != string(mult) {
				t.Fatalf("formatter did not normalize:\n--- one ---\n%s\n--- multi ---\n%s", one, mult)
			}
			again, err := belayfmt.FormatSource(eg2ModuleFor(tc.name)+".belay", mult)
			if err != nil {
				t.Fatalf("reformat: %v", err)
			}
			if string(again) != string(mult) {
				t.Fatalf("formatter is not a fixed point:\n--- first ---\n%s\n--- second ---\n%s", mult, again)
			}
		})
	}
}

func eg2ModuleFor(kind string) string {
	switch kind {
	case "enum":
		return "eg2_enum"
	case "constructor":
		return "eg2_ctor"
	default:
		return "eg2_arms"
	}
}

func parseFile(t *testing.T, name, src string) *syntax.File {
	t.Helper()
	f, err := syntax.Parse(name, []byte(src))
	if err != nil {
		t.Fatalf("parse %s: %v", name, err)
	}
	return f
}

func bodyResult(t *testing.T, f *syntax.File) syntax.BodyExpr {
	t.Helper()
	for _, d := range f.Decls {
		if fn, ok := d.(*syntax.FnDecl); ok && fn.Name == "make" {
			if fn.BodyParsed == nil || !fn.BodyParsed.HasResult {
				t.Fatalf("fn make has no parsed result")
			}
			return fn.BodyParsed.Result
		}
	}
	t.Fatal("fn make not found")
	return nil
}

func typeText(t *syntax.Type) string {
	if t == nil {
		return ""
	}
	return t.String()
}
