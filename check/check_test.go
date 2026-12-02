package check_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/belay-lang/belay/check"
	belayerr "github.com/belay-lang/belay/errors"
)

// checkSource parses and checks an inline source string.
func checkSource(t *testing.T, src string) *check.Result {
	t.Helper()
	normalized := ensureModule("test.belay", []byte(src))
	f, err := parseTestSource("test.belay", normalized)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	return check.Check(normalized, f)
}

// checkFixture parses and checks a file from testdata.
func checkFixture(t *testing.T, name string) *check.Result {
	t.Helper()
	src, err := os.ReadFile(filepath.Join("..", "testdata", name))
	if err != nil {
		t.Fatalf("read fixture %s: %v", name, err)
	}
	f, err := parseTestSource(name, src)
	if err != nil {
		t.Fatalf("parse fixture %s: %v", name, err)
	}
	return check.Check(src, f)
}

// checkProjectFixture parses and checks several testdata files as one project.
// A file that cites composites declared in another file needs this context.
func checkProjectFixture(t *testing.T, names ...string) *check.Project {
	t.Helper()
	sources := make([]check.Source, 0, len(names))
	for _, name := range names {
		path := filepath.Join("..", "testdata", name)
		src, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read fixture %s: %v", name, err)
		}
		sources = append(sources, check.Source{Name: path, Src: src})
	}
	return loadProject(sources)
}

func TestUnify(t *testing.T) {
	intT := check.Type{Text: "Int"}
	strT := check.Type{Text: "String"}
	unknown := check.UnknownType()
	union := check.Type{Text: "Principal<Student> | Principal<Teacher>"}

	tests := []struct {
		name      string
		got, want check.Type
		ok        bool
	}{
		{"same", intT, intT, true},
		{"different", intT, strT, false},
		{"unknown got", unknown, intT, true},
		{"unknown want", intT, unknown, true},
		{"both unknown", unknown, unknown, true},
		{"union alternative", check.Type{Text: "Principal<Student>"}, union, true},
		{"union mismatch", check.Type{Text: "Report<Private>"}, union, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := check.Unify(tt.got, tt.want); got != tt.ok {
				t.Errorf("Unify(%s, %s) = %v, want %v", tt.got, tt.want, got, tt.ok)
			}
		})
	}
}

func TestIsCapability(t *testing.T) {
	tests := []struct {
		text string
		want bool
	}{
		{`DbCapability<School("apsis")>`, true},
		{"NetCapability", true},
		{"AuthCapability", true},
		{"Principal<Student>", false},
		{"Principal<Student> | NetCapability", true},
		{"Tainted<Bytes>", false},
		{`School("apsis")`, false},
	}
	for _, tt := range tests {
		t.Run(tt.text, func(t *testing.T) {
			typ := check.Type{Text: tt.text}
			if got := typ.IsCapability(); got != tt.want {
				t.Errorf("IsCapability(%q) = %v, want %v", tt.text, got, tt.want)
			}
		})
	}
	if check.UnknownType().IsCapability() {
		t.Error("Unknown must not be a capability")
	}
}

func TestScopeShadowingAndCandidates(t *testing.T) {
	intT := check.Type{Text: "Int"}
	strT := check.Type{Text: "String"}

	outer := check.NewScope(nil)
	outer.Define(check.Symbol{Name: "p", Type: intT, Kind: check.SymParam})
	outer.Define(check.Symbol{Name: "z", Type: strT, Kind: check.SymLocal})

	inner := check.NewScope(outer)
	inner.Define(check.Symbol{Name: "p", Type: strT, Kind: check.SymLocal})
	inner.Define(check.Symbol{Name: "a", Type: intT, Kind: check.SymLocal})

	sym, ok := inner.Lookup("p")
	if !ok || sym.Type.Text != "String" {
		t.Fatalf("inner p = %#v, ok=%v; inner should shadow outer", sym, ok)
	}
	if outerSym, _ := outer.Lookup("p"); outerSym.Type.Text != "Int" {
		t.Errorf("outer p changed: %#v", outerSym)
	}

	names := inner.Names()
	want := []string{"a", "p", "z"}
	if strings.Join(names, ",") != strings.Join(want, ",") {
		t.Errorf("Names() = %v, want %v", names, want)
	}
	// Shadowed names must appear once.
	if len(inner.Symbols()) != 3 {
		t.Errorf("Symbols() = %d entries, want 3 (shadowed p once)", len(inner.Symbols()))
	}
}

func TestCheckReportFixtureSummary(t *testing.T) {
	// report.belay cites composites declared in the project's VERBS registry,
	// so it is checked in project context: a composite citation that is not in
	// scope is an E_UNMATCHED_WORD (M23).
	p := checkProjectFixture(t, "report.belay", "verbs.belay")
	pf, ok := p.File(filepath.Join("..", "testdata", "report.belay"))
	if !ok {
		t.Fatal("project missing report.belay")
	}
	res := pf.Result
	if res == nil {
		t.Fatal("report.belay was not checked")
	}
	if len(res.Errors) != 0 {
		t.Fatalf("report.belay should check clean, got %v", res.Errors)
	}
	fn, ok := res.Summary.Function("student_report")
	if !ok {
		t.Fatal("summary missing student_report")
	}
	if fn.Kind != "fn" {
		t.Errorf("kind = %q", fn.Kind)
	}
	if fn.Return.Text != "Report<Private>" || fn.Return.Unknown {
		t.Errorf("return = %#v", fn.Return)
	}
	if len(fn.Params) != 3 || !fn.Params[1].Capability {
		t.Errorf("params = %#v", fn.Params)
	}
	if len(fn.Capabilities) != 1 || fn.Capabilities[0] != "student_db" {
		t.Errorf("capabilities = %v, want [student_db]", fn.Capabilities)
	}
	if len(fn.Effects) != 1 {
		t.Fatalf("effects = %#v, want one capability call", fn.Effects)
	}
	eff := fn.Effects[0]
	if eff.Function != "student_report" || eff.Capability != "student_db" || eff.Method != "row_for" {
		t.Errorf("effect = %#v", eff)
	}
	if eff.Line == 0 || eff.Col == 0 {
		t.Errorf("effect position = %d:%d, want real coordinates", eff.Line, eff.Col)
	}
	// The M3 seam records both the capability call and the static type call.
	if len(fn.Calls) != 2 {
		t.Errorf("calls = %#v, want 2 recorded callees", fn.Calls)
	}
}

func TestUnknownSymbolWithCandidates(t *testing.T) {
	res := checkSource(t, `fn f(n: Int) -> Int
{
  nn
}
`)
	if len(res.Errors) != 1 {
		t.Fatalf("errors = %v, want one", res.Errors)
	}
	e := res.Errors[0]
	if e.Code != belayerr.EUnmatchedWord {
		t.Errorf("code = %s, want %s", e.Code, belayerr.EUnmatchedWord)
	}
	if e.Line != 4 || e.Col != 3 {
		t.Errorf("position = %d:%d, want 4:3", e.Line, e.Col)
	}
	if !strings.Contains(e.Msg, "nn") {
		t.Errorf("message = %q", e.Msg)
	}
	joined := strings.Join(e.Hints, "\n")
	if !strings.Contains(joined, "`n`") {
		t.Errorf("hints should suggest n:\n%s", joined)
	}
}

func TestReturnTypeMismatch(t *testing.T) {
	res := checkSource(t, `fn f() -> Int
{
  "x"
}
`)
	if len(res.Errors) != 1 {
		t.Fatalf("errors = %v, want one", res.Errors)
	}
	e := res.Errors[0]
	if e.Code != belayerr.EType {
		t.Errorf("code = %s, want %s", e.Code, belayerr.EType)
	}
	if e.Line != 4 || e.Col != 3 {
		t.Errorf("position = %d:%d, want 4:3", e.Line, e.Col)
	}
	for _, want := range []string{"String", "Int", "got `String` at 4:3", "want `Int` at 2:1"} {
		if !strings.Contains(e.Msg+strings.Join(e.Hints, "\n"), want) {
			t.Errorf("diagnostic missing %q: %v", want, e)
		}
	}
}

func TestLetAnnotationMismatch(t *testing.T) {
	res := checkSource(t, `fn f() -> Int
{
  let n: Int = "x"
  n
}
`)
	if len(res.Errors) != 1 {
		t.Fatalf("errors = %v, want one", res.Errors)
	}
	e := res.Errors[0]
	if e.Code != belayerr.EType {
		t.Errorf("code = %s, want %s", e.Code, belayerr.EType)
	}
	if e.Line != 4 || e.Col != 16 {
		t.Errorf("position = %d:%d, want 4:16", e.Line, e.Col)
	}
	joined := strings.Join(e.Hints, "\n")
	for _, want := range []string{"got `String` at 4:16", "want `Int` at 4:10"} {
		if !strings.Contains(joined, want) {
			t.Errorf("hints missing %q:\n%s", want, joined)
		}
	}
}

func TestHolesFixture(t *testing.T) {
	res := checkFixture(t, "holes.belay")
	if len(res.Errors) != 2 {
		t.Fatalf("errors = %v, want two holes", res.Errors)
	}
	argHole, retHole := res.Errors[0], res.Errors[1]

	if argHole.Code != belayerr.EHole || retHole.Code != belayerr.EHole {
		t.Fatalf("codes = %s, %s; want two %s", argHole.Code, retHole.Code, belayerr.EHole)
	}
	if argHole.Line != 9 || argHole.Col != 35 {
		t.Errorf("call-argument hole at %d:%d, want 10:35", argHole.Line, argHole.Col)
	}
	if !strings.Contains(argHole.Msg, "Int") {
		t.Errorf("call-argument hole should carry the declared parameter type: %q", argHole.Msg)
	}
	if retHole.Line != 10 || retHole.Col != 3 {
		t.Errorf("return hole at %d:%d, want 10:3", retHole.Line, retHole.Col)
	}
	if !strings.Contains(retHole.Msg, "Report<Private>") {
		t.Errorf("return hole expected type missing: %q", retHole.Msg)
	}
	joined := strings.Join(retHole.Hints, "\n")
	// M18a: the capability's declared interface set makes `student_db.row(...)`
	// a `Row`, not Unknown. Precise typing therefore EXCLUDES `row` from the
	// candidates (a Row cannot produce `Report<Private>`), and the honest
	// message says so. The M2 opaque candidate is retired.
	if !strings.Contains(joined, "no in-scope symbol has type `Report<Private>`") {
		t.Errorf("return hole hints should state the precise exclusion:\n%s", joined)
	}
	if strings.Contains(joined, "row:") {
		t.Errorf("return hole hints still offer a capability result as a candidate:\n%s", joined)
	}
}

func TestHoleCandidatesFilteredByExpectedType(t *testing.T) {
	res := checkSource(t, `fn f(n: Int, s: String) -> Int
{
  let x: Int = ...
  x
}
`)
	if len(res.Errors) != 1 || res.Errors[0].Code != belayerr.EHole {
		t.Fatalf("errors = %v, want one E_HOLE", res.Errors)
	}
	e := res.Errors[0]
	if !strings.Contains(e.Msg, "Int") {
		t.Errorf("expected type missing: %q", e.Msg)
	}
	joined := strings.Join(e.Hints, "\n")
	if !strings.Contains(joined, "n: Int") {
		t.Errorf("hints should offer n: Int:\n%s", joined)
	}
	if strings.Contains(joined, "s: String") {
		t.Errorf("hints should reject incompatible s: String:\n%s", joined)
	}
}

func TestUndeclaredCapabilityHeadRejected(t *testing.T) {
	// M26: the M18a/M2 legacy boundary is closed. An undeclared `*Capability`
	// head has no declared authority set, so it is E_UNKNOWN_TYPE with
	// did-you-mean rather than an unchecked name-dispatched seam (Kimi #3,
	// Grok t10/t11).
	res := checkSource(t, `fn count(db: LedgerCapability) -> Int
{
  db.size()
}
`)
	errs := resultErrorsWithCode(res, belayerr.EUnknownType)
	if len(errs) == 0 {
		t.Fatalf("undeclared capability head: want E_UNKNOWN_TYPE, got %v", res.Errors)
	}
	if !strings.Contains(errs[0].Msg, "LedgerCapability") {
		t.Errorf("message = %q, want the undeclared head named", errs[0].Msg)
	}
}

// TestDeclaredCapabilityPreciseTyping pins the M18a headline: a method on a
// capability whose head declares an interface set resolves the interface's
// declared return type, so Unknown is retired for declared authority.
func TestDeclaredCapabilityPreciseTyping(t *testing.T) {
	res := checkSource(t, `role Student

capability Store: DbRead

fn count(p: Principal<Student>, store: Store) -> Int
{
  store.count_for(p)
}
`)
	if len(res.Errors) != 0 {
		t.Fatalf("declared capability call should check clean, got %v", res.Errors)
	}

	// The precise return type makes a String return an E_TYPE at the return
	// boundary; with the M2 opaque rule this body would have been accepted.
	mismatch := checkSource(t, `role Student

capability Store: DbRead

fn label(p: Principal<Student>, store: Store) -> String
{
  store.count_for(p)
}
`)
	if len(mismatch.Errors) != 1 || mismatch.Errors[0].Code != belayerr.EType {
		t.Fatalf("errors = %v, want one E_TYPE naming the declared Int return", mismatch.Errors)
	}
	if !strings.Contains(mismatch.Errors[0].Msg, "Int") {
		t.Errorf("message = %q, want the declared return type", mismatch.Errors[0].Msg)
	}

	// An undeclared method on declared authority is rejected: the interface set
	// IS the capability's callable surface.
	unknown := checkSource(t, `role Student

capability Store: DbRead

fn size(p: Principal<Student>, store: Store) -> Int
{
  store.size()
}
`)
	if len(unknown.Errors) != 1 || unknown.Errors[0].Code != belayerr.EType {
		t.Fatalf("errors = %v, want one E_TYPE for the undeclared method", unknown.Errors)
	}
	if !strings.Contains(strings.Join(unknown.Errors[0].Hints, "\n"), "available methods on `Store`") {
		t.Errorf("hints should list the declared method surface: %v", unknown.Errors[0].Hints)
	}
}

func TestBodyParseFailureReported(t *testing.T) {
	res := checkSource(t, `fn f() -> Int
{
  if x { 1 }
}
`)
	if len(res.Errors) != 1 {
		t.Fatalf("errors = %v, want one", res.Errors)
	}
	e := res.Errors[0]
	if e.Code != belayerr.EParse {
		t.Errorf("code = %s, want %s", e.Code, belayerr.EParse)
	}
	if e.Line != 4 {
		t.Errorf("line = %d, want 4 (absolute body position)", e.Line)
	}
}

// TestOperatorTyping pins the M7.2 operator typing rules: Int arithmetic and
// ordering, Bool comparisons and connectives, and if/else branch unification.
func TestOperatorTyping(t *testing.T) {
	tests := []struct {
		name    string
		src     string
		wantErr int
		hints   []string
	}{
		{
			name: "arithmetic precedence",
			src: `fn f(a: Int, b: Int) -> Int
{
  let x = a + b * 2 - 1
  x
}
`,
		},
		{
			name: "unary negation",
			src: `fn f(a: Int) -> Int
{
  -a + -1
}
`,
		},
		{
			name: "comparison to Bool",
			src: `fn f(a: Int, b: Int) -> Bool
{
  a < b
}
`,
		},
		{
			name: "boolean connectives",
			src: `fn f(a: Int, b: Int) -> Bool
{
  (a < b) and (b <= a) implies (a == b)
}
`,
		},
		{
			name: "when branches unify",
			src: `fn f(a: Int, b: Int) -> Int
{
  when is_less_than(a, b) { a } else { b }
}
`,
		},
		{
			name: "when statement with branch lets",
			src: `fn f(a: Int, out: PrintCapability) -> Int
{
  when is_negative(a) {
    let msg = "negative"
    let _ = out.print(msg)
  } else {}
  0
}
`,
		},
		{
			name: "capability result unifies with int arithmetic",
			src: `role Student

fn f(p: Principal<Student>, db: DbCapability) -> Int
{
  db.count_for(p) + 1
}
`,
		},
		{
			name:    "non-int arithmetic",
			src:     "fn f(s: String) -> Int\n{\n  s + 1\n}\n",
			wantErr: 1,
			hints:   []string{"arithmetic `+` is defined over Int", "got `String`"},
		},
		{
			name:    "non-int unary",
			src:     "fn f(s: String) -> Int\n{\n  -s\n}\n",
			wantErr: 1,
			hints:   []string{"unary `-` is defined over Int"},
		},
		{
			// M20: String ordering is now defined (byte order), so the
			// non-orderable case is Bool.
			name:    "ordering over bool",
			src:     "fn f(s: Bool) -> Bool\n{\n  s < s\n}\n",
			wantErr: 2,
			hints:   []string{"ordering `<` is defined over Int or String"},
		},
		{
			name:    "condition not bool",
			src:     "fn f(a: Int) -> Int\n{\n  when a { 1 } else { 2 }\n}\n",
			wantErr: 1,
			hints:   []string{"`when` conditions are Bool", "got `Int`"},
		},
		{
			name:    "statement when condition not bool",
			src:     "fn f(a: Int) -> Int\n{\n  when a {\n    0\n  } else {}\n  0\n}\n",
			wantErr: 1,
			hints:   []string{"`when` conditions are Bool"},
		},
		{
			name:    "branch mismatch names both types",
			src:     "fn f(a: Int) -> Int\n{\n  when is_less_than(a, 1) { 1 } else { \"x\" }\n}\n",
			wantErr: 1,
			hints:   []string{"type mismatch", "got `String`", "want `Int`", "branches must produce the same type"},
		},
		{
			name:    "connectives need bool",
			src:     "fn f(a: Int) -> Bool\n{\n  a and (a < 1)\n}\n",
			wantErr: 1,
			hints:   []string{"`and` combines Bool conditions", "got `Int`"},
		},
		{
			name:    "equality needs matching types",
			src:     "fn f(a: Int, s: String) -> Bool\n{\n  a == s\n}\n",
			wantErr: 1,
			hints:   []string{"type mismatch", "compares two values of the same type"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res := checkSource(t, tt.src)
			if len(res.Errors) != tt.wantErr {
				t.Fatalf("errors = %d (%v), want %d", len(res.Errors), res.Errors, tt.wantErr)
			}
			if tt.wantErr == 0 {
				return
			}
			for _, e := range res.Errors {
				if e.Code != belayerr.EType {
					t.Errorf("code = %s, want %s", e.Code, belayerr.EType)
				}
			}
			var text strings.Builder
			for _, e := range res.Errors {
				text.WriteString(e.Msg)
				text.WriteString("\n")
				text.WriteString(strings.Join(e.Hints, "\n"))
				text.WriteString("\n")
			}
			got := text.String()
			for _, want := range tt.hints {
				if !strings.Contains(got, want) {
					t.Errorf("diagnostics missing %q:\n%s", want, got)
				}
			}
		})
	}
}

// TestStringOperatorAndMethodTyping pins M10's static surface: `++` is
// String-only at the additive tier, `+` rejects String with the deliberate
// hint, and builtin method calls type from the receiver while Unknown
// receivers keep the M2 opaque rule.
func TestStringOperatorAndMethodTyping(t *testing.T) {
	tests := []struct {
		name    string
		src     string
		wantErr int
		hints   []string
	}{
		{
			name: "concat ok",
			src: `fn f(a: String, b: String) -> String
{
  a ++ b
}
`,
		},
		{
			name:    "concat with int operand",
			src:     "fn f(a: String, n: Int) -> String\n{\n  a ++ n\n}\n",
			wantErr: 1,
			hints:   []string{"`++` concatenates String values", "got `Int`"},
		},
		{
			name:    "plus on strings points at concat",
			src:     "fn f(s: String, t: String) -> Int\n{\n  s + t\n}\n",
			wantErr: 2,
			hints:   []string{"arithmetic `+` is defined over Int", "use `++` for string concatenation"},
		},
		{
			name: "builtin methods type from receiver",
			src: `fn f(s: String, n: Int) -> String
{
  let size = s.len()
  let pre = s.prefix(n)
  let suf = s.suffix(1)
  let has = s.contains(pre)
  let q = s.quote()
  let t = n.to_str()
  let keep: Bool = has
  let total = size + n
  q ++ t ++ suf
}
`,
		},
		{
			name:    "method arity names the signature",
			src:     "fn f(s: String) -> String\n{\n  s.prefix()\n}\n",
			wantErr: 1,
			hints:   []string{"signature: `String.prefix(n: Int) -> String`", "0 argument(s)"},
		},
		{
			name:    "method argument type names the signature",
			src:     "fn f(s: String) -> String\n{\n  s.prefix(\"x\")\n}\n",
			wantErr: 1,
			hints:   []string{"signature: `String.prefix(n: Int) -> String`", "got `String`"},
		},
		{
			name:    "unknown method on string",
			src:     "fn f(s: String) -> String\n{\n  s.reverse()\n}\n",
			wantErr: 1,
			hints:   []string{"available methods on `String`", "trim, upper"},
		},
		{
			name:    "unknown method on int",
			src:     "fn f(n: Int) -> Int\n{\n  n.len()\n}\n",
			wantErr: 1,
			hints:   []string{"available methods on `Int`", "to_str"},
		},
		{
			// M26: an undeclared capability head is now a declaration-time
			// E_UNKNOWN_TYPE, not an opaque receiver.
			name:    "undeclared capability head rejected",
			src:     "fn f(db: LedgerCapability) -> Int\n{\n  let x = db.lens()\n  0\n}\n",
			wantErr: 1,
			hints:   []string{"declare it first: `type LedgerCapability"},
		},
		{
			name: "tainted receiver is not a builtin receiver",
			src: `fn f(s: Tainted<String>) -> Int
{
  let n = s.len()
  0
}
`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res := checkSource(t, tt.src)
			if len(res.Errors) != tt.wantErr {
				t.Fatalf("errors = %d, want %d: %v", len(res.Errors), tt.wantErr, res.Errors)
			}
			for _, want := range tt.hints {
				found := false
				for _, e := range res.Errors {
					if strings.Contains(strings.Join(e.Hints, "\n"), want) {
						found = true
						break
					}
				}
				if !found {
					t.Errorf("no diagnostic hint contains %q; errors: %v", want, res.Errors)
				}
			}
		})
	}
}

// TestInterpolationDisplayability pins the M17b display rule: Int, String,
// Bool, Atom, a declared record, a declared enum, and a Validated<String> are
// displayable; a collection and a capability are not (E_TYPE). Unknown stays
// allowed — the checker never refutes what it cannot see.
func TestInterpolationDisplayability(t *testing.T) {
	head := `role Student

type Point {
  x: Int
}

enum Shape {
  dot
  circle(r: Int)
}

`
	cases := []struct {
		name    string
		params  string
		expr    string
		wantErr int
		hint    string
	}{
		{"int", "n: Int", `"n=$n"`, 0, ""},
		{"string", "s: String", `"s=$s"`, 0, ""},
		{"bool", "b: Bool", `"b=$b"`, 0, ""},
		{"atom", "s: String", `"${.tag}"`, 0, ""},
		{"record", "p: Point", `"p=$p"`, 0, ""},
		{"enum", "st: Shape", `"st=$st"`, 0, ""},
		{"validated string is clean", "v: Validated<String>", `"v=$v"`, 0, ""},
		{"list is not displayable", "xs: List<Int>", `"xs=$xs"`, 1, "no canonical text form"},
		{"map is not displayable", "m: Map<String, Int>", `"m=$m"`, 1, "no canonical text form"},
		{"capability is not displayable", "p: Principal<Student>, db: DbCapability", `"db=$db"`, 1, "no canonical text form"},
		{"nested hole is checked too", "xs: List<Int>", `"${xs.len()}"`, 0, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			src := head + "fn f(" + tc.params + ") -> String\n{\n  " + tc.expr + "\n}\n"
			res := checkSource(t, src)
			if len(res.Errors) != tc.wantErr {
				t.Fatalf("errors = %d, want %d: %v", len(res.Errors), tc.wantErr, res.Errors)
			}
			if tc.hint != "" && !strings.Contains(strings.Join(res.Errors[0].Hints, "\n"), tc.hint) {
				t.Errorf("hints missing %q: %v", tc.hint, res.Errors[0].Hints)
			}
		})
	}
}

// TestInterpolationIsATaintSink pins the security rule: a Tainted<T> part is
// E_TAINT, because splicing untrusted data into a string is the injection path
// taint exists to close. A sanitized (Validated) value is clean and allowed.
func TestInterpolationIsATaintSink(t *testing.T) {
	src := `fn f(s: Tainted<String>) -> String
{
  "user=$s"
}
`
	res := checkSource(t, src)
	if len(res.Errors) != 1 {
		t.Fatalf("errors = %d, want 1: %v", len(res.Errors), res.Errors)
	}
	if res.Errors[0].Code != belayerr.ETaint {
		t.Fatalf("code = %s, want E_TAINT", res.Errors[0].Code)
	}
	if !strings.Contains(strings.Join(res.Errors[0].Hints, "\n"), "interpolation is a sink") {
		t.Errorf("hints missing the sink rule: %v", res.Errors[0].Hints)
	}
}

// TestListJoinRequiresStringElements pins the M17b element constraint the
// parametric method table cannot express.
func TestListJoinRequiresStringElements(t *testing.T) {
	res := checkSource(t, `fn f(xs: List<Int>) -> String
{
  xs.join(",")
}
`)
	if len(res.Errors) != 1 {
		t.Fatalf("errors = %d, want 1: %v", len(res.Errors), res.Errors)
	}
	joined := strings.Join(res.Errors[0].Hints, "\n")
	if !strings.Contains(joined, "List<String>") || !strings.Contains(joined, "map the elements to String") {
		t.Errorf("hints missing the List<String> repair: %v", res.Errors[0].Hints)
	}
	// The String case is accepted.
	ok := checkSource(t, `fn f(xs: List<String>) -> String
{
  xs.join(",")
}
`)
	if len(ok.Errors) != 0 {
		t.Fatalf("List<String>.join rejected: %v", ok.Errors)
	}
}

// TestContractTypoIsUnmatchedWord pins M23: a contract citation that matches
// no candidate word is a loud E_UNMATCHED_WORD naming the typo and the nearest
// real word, not a silently opaque predicate that degrades the proof gate to
// an unexplained UNKNOWN.
func TestContractTypoIsUnmatchedWord(t *testing.T) {
	res := checkSource(t, `fn f(n: Int) -> Int
  ensures is_positve(n)
{
  n
}
`)
	matches := errorsWithCode(res.Errors, belayerr.EUnmatchedWord)
	if len(matches) != 1 {
		t.Fatalf("E_UNMATCHED_WORD count = %d, want 1: %v", len(matches), res.Errors)
	}
	e := matches[0]
	if !strings.Contains(e.Msg, "is_positve") {
		t.Errorf("message = %q, want the typo named", e.Msg)
	}
	joined := strings.Join(e.Hints, "\n")
	if !strings.Contains(joined, "is_positive") {
		t.Errorf("hints missing nearest candidate `is_positive`:\n%s", joined)
	}
}

// TestWhenTypoIsUnmatchedWord is the when-condition twin of the contract test.
func TestWhenTypoIsUnmatchedWord(t *testing.T) {
	res := checkSource(t, `fn f(n: Int) -> Int
{
  when is_postive(n) { 1 } else { 0 }
}
`)
	matches := errorsWithCode(res.Errors, belayerr.EUnmatchedWord)
	if len(matches) != 1 {
		t.Fatalf("E_UNMATCHED_WORD count = %d, want 1: %v", len(matches), res.Errors)
	}
	e := matches[0]
	if !strings.Contains(e.Msg, "is_postive") {
		t.Errorf("message = %q, want the typo named", e.Msg)
	}
	joined := strings.Join(e.Hints, "\n")
	if !strings.Contains(joined, "is_positive") {
		t.Errorf("hints missing nearest candidate `is_positive`:\n%s", joined)
	}
}

// TestCoreContractWordStaysOpaque pins the other half of M23: the core opaque
// vocabulary (live, precedes, ...) resolves, so it is not an error. Its meaning
// stays opaque to the proof fragment, which is the seam's design.
func TestCoreContractWordStaysOpaque(t *testing.T) {
	res := checkSource(t, `role Student

fn f(p: Principal<Student>) -> Int
  requires live(p)
{
  0
}
`)
	if len(res.Errors) != 0 {
		t.Fatalf("core word `live` must resolve, got %v", res.Errors)
	}
}

// TestDispatchPartitionTypoIsUnmatchedWord checks the dispatch case path: a
// case word that is not a partition verb is an E_UNMATCHED_WORD, while the
// correctly spelled partition is unchanged.
func TestDispatchPartitionTypoIsUnmatchedWord(t *testing.T) {
	const bad = `law status_partition:
  for s: String
  ready(s) or pending(s)

fn f(s: String) -> Int
{
  dispatch s on status_partition {
    when ready(s) { 1 }
    when pendng(s) { 2 }
  }
  0
}
`
	res := checkSource(t, bad)
	matches := errorsWithCode(res.Errors, belayerr.EUnmatchedWord)
	if len(matches) != 1 {
		t.Fatalf("E_UNMATCHED_WORD count = %d, want 1: %v", len(matches), res.Errors)
	}
	if !strings.Contains(matches[0].Msg, "pendng") {
		t.Errorf("message = %q, want the typo named", matches[0].Msg)
	}

	const good = `law status_partition:
  for s: String
  ready(s) or pending(s)

fn f(s: String) -> Int
{
  dispatch s on status_partition {
    when ready(s) { 1 }
    when pending(s) { 2 }
  }
  0
}
`
	res = checkSource(t, good)
	if len(res.Errors) != 0 {
		t.Fatalf("valid partition dispatch must check clean, got %v", res.Errors)
	}
}

// TestUnitBodyFixture pins the M31 unit-body rule end to end: a body that ends
// in effects (the audit_label pattern) checks green with `-> Unit` and no
// sentinel return.
func TestUnitBodyFixture(t *testing.T) {
	res := checkFixture(t, "unit_body.belay")
	if len(res.Errors) != 0 {
		t.Fatalf("errors = %v, want none for an effect-ending Unit body", res.Errors)
	}
}

// TestEmptyNonUnitBodyRejected pins the M31 honesty check closing the
// check-green/run-red hole: a body with no value cannot claim a non-Unit
// return type.
func TestEmptyNonUnitBodyRejected(t *testing.T) {
	for _, src := range []string{
		`fn f() -> Int
{
}
`,
		`fn f(out: PrintCapability, n: Int) -> Int
{
  out.print("x")
  when is_positive(n) {
    out.print("y")
  }
}
`,
	} {
		res := checkSource(t, src)
		var typeErrs belayerr.List
		for _, e := range res.Errors {
			if e.Code == belayerr.EType {
				typeErrs = append(typeErrs, e)
			}
		}
		if len(typeErrs) != 1 {
			t.Fatalf("E_TYPE errors = %v, want exactly one (all: %v)", typeErrs, res.Errors)
		}
		joined := typeErrs[0].Msg + "\n" + strings.Join(typeErrs[0].Hints, "\n")
		if !strings.Contains(joined, "Unit") || !strings.Contains(joined, "Int") {
			t.Errorf("diagnostic must name both types:\n%s", joined)
		}
	}
}

// TestBoolLiteralChecksGreen pins M31 Bool literals in body position.
func TestBoolLiteralChecksGreen(t *testing.T) {
	res := checkSource(t, `fn flag() -> Bool
{
  true
}

fn not_flag() -> Bool
{
  false
}
`)
	if len(res.Errors) != 0 {
		t.Fatalf("errors = %v, want none for Bool literals", res.Errors)
	}
}

// TestBoolLiteralTypeMismatch pins that a Bool literal is really Bool, not Int.
func TestBoolLiteralTypeMismatch(t *testing.T) {
	res := checkSource(t, `fn f() -> Int
{
  true
}
`)
	var typeErrs belayerr.List
	for _, e := range res.Errors {
		if e.Code == belayerr.EType {
			typeErrs = append(typeErrs, e)
		}
	}
	if len(typeErrs) != 1 {
		t.Fatalf("E_TYPE errors = %v, want exactly one (all: %v)", typeErrs, res.Errors)
	}
	if !strings.Contains(typeErrs[0].Msg, "Bool") || !strings.Contains(typeErrs[0].Msg, "Int") {
		t.Errorf("message = %q, want a Bool/Int mismatch", typeErrs[0].Msg)
	}
}
