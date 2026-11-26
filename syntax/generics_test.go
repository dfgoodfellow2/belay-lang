package syntax_test

import (
	"strings"
	"testing"

	belayfmt "github.com/belay-lang/belay/fmt"
	"github.com/belay-lang/belay/syntax"
)

// TestGenericFnParseCanonical pins the M20 inline type-parameter grammar for a
// generic `fn`: `<T: Bound>` after the name, bounds optional, and a stable
// canonical rendering.
func TestGenericFnParseCanonical(t *testing.T) {
	src := `fn sort<T: Ordered>(xs: List<T>) -> List<T> {
  xs
}
`
	f, err := syntax.Parse("generic.belay", []byte(src))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(f.Decls) != 1 {
		t.Fatalf("got %d declarations, want 1", len(f.Decls))
	}
	fn, ok := f.Decls[0].(*syntax.FnDecl)
	if !ok {
		t.Fatalf("declaration is %T, want *FnDecl", f.Decls[0])
	}
	if len(fn.TypeParams) != 1 {
		t.Fatalf("got %d type params, want 1", len(fn.TypeParams))
	}
	tp := fn.TypeParams[0]
	if tp.Name != "T" {
		t.Errorf("type param name = %q, want T", tp.Name)
	}
	if len(tp.Bounds) != 1 || tp.Bounds[0] != "Ordered" {
		t.Errorf("bounds = %v, want [Ordered]", tp.Bounds)
	}

	out, err := belayfmt.FormatSource("generic.belay", []byte(src))
	if err != nil {
		t.Fatalf("format: %v", err)
	}
	got := string(out)
	if !strings.Contains(got, "fn sort<T: Ordered>(xs: List<T>) -> List<T>") {
		t.Errorf("canonical form lost the type parameters:\n%s", got)
	}
	// Format is idempotent: the canonical bytes parse and re-render the same.
	again, err := belayfmt.FormatSource("generic.belay", out)
	if err != nil {
		t.Fatalf("re-format: %v", err)
	}
	if string(again) != got {
		t.Errorf("format is not idempotent:\nfirst:\n%s\nsecond:\n%s", got, again)
	}
}

// TestGenericVerbParseCanonical pins type parameters on a verb declaration.
func TestGenericVerbParseCanonical(t *testing.T) {
	src := `verb sorted<T: Ordered>(xs: List<T>):
  ensures ordered(xs)
`
	f, err := syntax.Parse("verbs.belay", []byte(src))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	v, ok := f.Decls[0].(*syntax.VerbDecl)
	if !ok {
		t.Fatalf("declaration is %T, want *VerbDecl", f.Decls[0])
	}
	if len(v.TypeParams) != 1 || v.TypeParams[0].Name != "T" {
		t.Fatalf("type params = %+v, want one T", v.TypeParams)
	}
	if len(v.TypeParams[0].Bounds) != 1 || v.TypeParams[0].Bounds[0] != "Ordered" {
		t.Errorf("bounds = %v, want [Ordered]", v.TypeParams[0].Bounds)
	}
	out, err := belayfmt.FormatSource("verbs.belay", []byte(src))
	if err != nil {
		t.Fatalf("format: %v", err)
	}
	if !strings.Contains(string(out), "verb sorted<T: Ordered>(xs: List<T>):") {
		t.Errorf("canonical verb lost its type parameters:\n%s", out)
	}
}

// TestGenericTypeParamCommaRule pins the documented comma disambiguation:
// a comma followed by an identifier that is itself followed by `:` starts a new
// parameter; otherwise the identifier is another bound.
func TestGenericTypeParamCommaRule(t *testing.T) {
	cases := []struct {
		name string
		head string
		want []syntax.TypeParam
	}{
		{
			name: "two unbounded",
			head: "T, U",
			want: []syntax.TypeParam{{Name: "T"}, {Name: "U"}},
		},
		{
			name: "two bounds",
			head: "T: A, B",
			want: []syntax.TypeParam{{Name: "T", Bounds: []string{"A", "B"}}},
		},
		{
			name: "new bounded param after a bound",
			head: "T: A, U: B",
			want: []syntax.TypeParam{{Name: "T", Bounds: []string{"A"}}, {Name: "U", Bounds: []string{"B"}}},
		},
		{
			name: "unbounded first then bounded",
			head: "T, U: A",
			want: []syntax.TypeParam{{Name: "T"}, {Name: "U", Bounds: []string{"A"}}},
		},
		{
			name: "trailing comma",
			head: "T,",
			want: []syntax.TypeParam{{Name: "T"}},
		},
		{
			name: "single",
			head: "T",
			want: []syntax.TypeParam{{Name: "T"}},
		},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			src := "fn f<" + tt.head + ">() -> Int {\n  0\n}\n"
			f, err := syntax.Parse("comma.belay", []byte(src))
			if err != nil {
				t.Fatalf("parse %q: %v", tt.head, err)
			}
			fn := f.Decls[0].(*syntax.FnDecl)
			if len(fn.TypeParams) != len(tt.want) {
				t.Fatalf("got %d params, want %d: %+v", len(fn.TypeParams), len(tt.want), fn.TypeParams)
			}
			for i := range tt.want {
				if fn.TypeParams[i].Name != tt.want[i].Name {
					t.Errorf("param %d name = %q, want %q", i, fn.TypeParams[i].Name, tt.want[i].Name)
				}
				if strings.Join(fn.TypeParams[i].Bounds, ",") != strings.Join(tt.want[i].Bounds, ",") {
					t.Errorf("param %d bounds = %v, want %v", i, fn.TypeParams[i].Bounds, tt.want[i].Bounds)
				}
			}
		})
	}
}

// TestCompoundContractClaim pins the M20 contract grammar: a line that starts
// with `!` parses as a compound Boolean claim (Contract.Claim), while an
// ordinary line keeps the verb-citation shape.
func TestCompoundContractClaim(t *testing.T) {
	src := `fn promised<T: Ordered>(a: T, b: T) -> T
  requires less(a, b)
  ensures !less(b, a)
{
  a
}
`
	f, err := syntax.Parse("contract.belay", []byte(src))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	fn := f.Decls[0].(*syntax.FnDecl)
	if len(fn.Contracts) != 2 {
		t.Fatalf("contracts = %d, want 2", len(fn.Contracts))
	}
	var ensures *syntax.Contract
	for i := range fn.Contracts {
		c := &fn.Contracts[i]
		switch c.Kind {
		case syntax.ContractRequires:
			if c.Claim != nil {
				t.Errorf("requires should stay a verb citation, got Claim %T", c.Claim)
			}
			if c.Verb.Name != "less" {
				t.Errorf("requires verb = %q, want less", c.Verb.Name)
			}
		case syntax.ContractEnsures:
			ensures = c
		}
	}
	if ensures == nil {
		t.Fatal("missing ensures contract")
	}
	if ensures.Claim == nil {
		t.Fatal("ensures !less(b, a) should be a compound Claim")
	}
	if _, ok := ensures.Claim.(*syntax.NotExpr); !ok {
		t.Errorf("claim is %T, want *NotExpr", ensures.Claim)
	}
	if got, want := ensures.Canonical(), "!less(b, a)"; got != want {
		t.Errorf("canonical = %q, want %q", got, want)
	}
}

// TestNotExprInLawClaim pins the M20 claim-tier `!`. It is a benign widening:
// the body tier still spells inequality `!=`.
func TestNotExprInLawClaim(t *testing.T) {
	src := `law ordered_irreflexive:
  for a: Int
  !less(a, a)
`
	f, err := syntax.Parse("law.belay", []byte(src))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	law := f.Decls[0].(*syntax.LawDecl)
	if len(law.Claims) != 1 {
		t.Fatalf("got %d claims, want 1", len(law.Claims))
	}
	not, ok := law.Claims[0].(*syntax.NotExpr)
	if !ok {
		t.Fatalf("claim is %T, want *NotExpr", law.Claims[0])
	}
	if _, ok := not.Operand.(*syntax.CallExpr); !ok {
		t.Errorf("negated operand is %T, want *CallExpr", not.Operand)
	}
	if got, want := syntax.RenderClaim(law.Claims[0]), "!less(a, a)"; got != want {
		t.Errorf("rendered claim = %q, want %q", got, want)
	}
}

// TestNotExprInFieldClaim pins that `!` parses in a struct field invariant too
// (field claims reuse the law term grammar).
func TestNotExprInFieldClaim(t *testing.T) {
	src := `type Counter {
  n: Int where !(n < 0)
}
`
	f, err := syntax.Parse("field.belay", []byte(src))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	td := f.Decls[0].(*syntax.TypeDecl)
	if len(td.Fields) != 1 || td.Fields[0].Claim == nil {
		t.Fatalf("field claim missing: %+v", td.Fields)
	}
	if _, ok := td.Fields[0].Claim.(*syntax.NotExpr); !ok {
		t.Errorf("claim is %T, want *NotExpr", td.Fields[0].Claim)
	}
}

// TestBaseOrderedInterface pins the Base Ordered declaration and its three
// strict-weak-order laws, rendered from the claim grammar.
func TestBaseOrderedInterface(t *testing.T) {
	var ordered *syntax.InterfaceDecl
	for _, d := range syntax.BaseInterfaces() {
		if d.Name == "Ordered" {
			ordered = d
			break
		}
	}
	if ordered == nil {
		t.Fatal("Base interfaces do not include Ordered")
	}
	if !syntax.IsBaseName("Ordered") {
		t.Error("Ordered is not reserved as a Base name")
	}
	if len(ordered.Methods) != 1 || ordered.Methods[0].Name != "less" {
		t.Fatalf("Ordered methods = %+v, want one `less`", ordered.Methods)
	}
	m := ordered.Methods[0]
	if len(m.Contracts) != 3 {
		t.Fatalf("Ordered.less has %d contracts, want 3 laws", len(m.Contracts))
	}
	want := []string{
		"!less(a, a)",
		"less(a, b) and less(b, c) implies less(a, c)",
		"less(a, b) implies !less(b, a)",
	}
	for i, c := range m.Contracts {
		if c.Kind != syntax.ContractEnsures {
			t.Errorf("law %d kind = %v, want ensures", i, c.Kind)
		}
		if c.Claim == nil {
			t.Errorf("law %d has no compound Claim", i)
			continue
		}
		if got := c.Canonical(); got != want[i] {
			t.Errorf("law %d canonical = %q, want %q", i, got, want[i])
		}
	}
}

// TestBaseImpls pins the shipped Ordered implementors.
func TestBaseImpls(t *testing.T) {
	impls := syntax.BaseImpls()
	byType := make(map[string]*syntax.ImplDecl, len(impls))
	for _, d := range impls {
		if d.Interface != "Ordered" {
			t.Errorf("Base impl interface = %q, want Ordered", d.Interface)
		}
		byType[d.For] = d
	}
	for _, typ := range []string{"Int", "String"} {
		d := byType[typ]
		if d == nil {
			t.Errorf("missing Base impl Ordered for %s", typ)
			continue
		}
		if len(d.Methods) != 1 || d.Methods[0].Name != "less" {
			t.Errorf("impl Ordered for %s methods = %+v, want one less", typ, d.Methods)
		}
	}
}
