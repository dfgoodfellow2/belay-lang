package fmt_test

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	belayfmt "github.com/belay-lang/belay/fmt"
	"github.com/belay-lang/belay/syntax"
)

func formatSource(t *testing.T, src string) string {
	t.Helper()
	f, err := syntax.Parse("test.belay", []byte(src))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	return string(belayfmt.Format(f))
}

func TestContractSectionsAndSorting(t *testing.T) {
	got := formatSource(t, `fn f() -> T
  ensures zebra()
  requires beta()
  requires alpha(x)
{}
`)
	want := `fn f() -> T
  requires alpha(x)
  requires beta()
  ensures zebra()
{}
`
	if got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestRouteLayoutAndAlias(t *testing.T) {
	got := formatSource(t, `route POST /login as login_route
(email: Tainted<Email>, pw: Tainted<Password>) -> SessionCookie<authed>
  requires at_most(10, auth)
  ensures audited(.login, by: result)
{}
`)
	want := `route POST /login as login_route
  (email: Tainted<Email>, pw: Tainted<Password>)
  -> SessionCookie<authed>
  requires at_most(10, auth)
  ensures audited(.login, by: result)
{}
`
	if got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestForeignLayout(t *testing.T) {
	got := formatSource(t, `foreign go.parse_meal
  bounds net.to(.gemini_api)
  (img: Tainted<Bytes>, net: NetCapability) -> Tainted<Meal>
  accepted_risk: cost, latency
`)
	want := `foreign go.parse_meal
  bounds net.to(.gemini_api)
  (img: Tainted<Bytes>, net: NetCapability) -> Tainted<Meal>
  accepted_risk: cost, latency
`
	if got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

// TestForeignEngineClauseSurvives pins the engine clause (pack-ization
// increment 2) through formatting: the clause is part of the audited
// declaration and selects the db child, so a format that dropped it would
// silently retarget a postgres declaration to the sqlite default. The
// clause is emitted in its parse position, after `accepted_risk:`.
func TestForeignEngineClauseSurvives(t *testing.T) {
	got := formatSource(t, `foreign trusted go.postgres
  (op: String) -> Row
  engine: go.postgres
`)
	want := `foreign trusted go.postgres
  (op: String) -> Row
  engine: go.postgres
`
	if got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestLawClaimGroupingAndIndent(t *testing.T) {
	got := formatSource(t, `law l:
for e: E
(a or b) and c
a and (b and c)
`)
	want := `law l:
  for e: E
  (a or b) and c
  a and (b and c)
`
	if got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestVerbLayout(t *testing.T) {
	got := formatSource(t, `verb safe_llm_call(call: LlmCall):
  ensures never_logs(call.payload)
  ensures sends_only(call, .allowlisted)
`)
	want := `verb safe_llm_call(call: LlmCall):
  ensures never_logs(call.payload)
  ensures sends_only(call, .allowlisted)
`
	if got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestTrailingNewlineAndEmptyFile(t *testing.T) {
	if got := string(belayfmt.Format(&syntax.File{})); got != "" {
		t.Errorf("empty file formatted as %q, want empty", got)
	}
	got := formatSource(t, "fn f() -> T {}")
	if !strings.HasSuffix(got, "\n") {
		t.Errorf("output must end with a newline: %q", got)
	}
	if strings.HasSuffix(got, "\n\n") {
		t.Errorf("output must end with exactly one newline: %q", got)
	}
	if !strings.Contains(got, "fn f() -> T\n{}\n") {
		t.Errorf("empty body should collapse to {}:\n%s", got)
	}
}

func TestBodyIndentation(t *testing.T) {
	got := formatSource(t, `fn f() -> T
{
    let x = 1
    if x {
      x
    }
}
`)
	want := `fn f() -> T
{
  let x = 1
  if x {
    x
  }
}
`
	if got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestFormatLawsFixtureMatchesExpected(t *testing.T) {
	src, err := os.ReadFile(filepath.Join("..", "testdata", "laws.belay"))
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile(filepath.Join("..", "testdata", "laws.expected.belay"))
	if err != nil {
		t.Fatal(err)
	}
	got, err := belayfmt.FormatSource("laws.belay", src)
	if err != nil {
		t.Fatalf("format: %v", err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestFormatSourcePropagatesErrors(t *testing.T) {
	if _, err := belayfmt.FormatSource("bad.belay", []byte("fn")); err == nil {
		t.Fatal("expected a parse error")
	}
}

// TestDispatchExpressionRoundTrip pins both M31 dispatch positions through the
// formatter: the let-bound atom and the top-level trailing result each
// round-trip to the authored canonical form, and formatting is idempotent.
func TestDispatchExpressionRoundTrip(t *testing.T) {
	src := `law account:
  for u: Account
  is_active(u) or is_locked(u) or is_closed(u)

fn f(u: Account) -> Int
{
  let x = dispatch u on account {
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
`
	got := formatSource(t, src)
	if got != src {
		t.Fatalf("format:\n%s\nwant:\n%s", got, src)
	}
	if again := formatSource(t, got); again != got {
		t.Fatalf("format is not idempotent:\n%s\nwant:\n%s", again, got)
	}
}

// TestFormatAllTestdataFixtures pins the round-trip property on every fixture
// under testdata/** (recursively): parse -> format -> parse yields an equal AST,
// and the formatter is a fixed point. Walking the whole tree (not just the
// top-level glob) means fixtures in subdirectories are covered automatically —
// this is the drift-pin that caught formatDecl silently dropping `body` decls:
// all eight affected fixtures lived in subdirectories the old glob never saw.
//
// Files that are not standalone sources (expected-output fixtures, negative
// fixtures that fail to parse on purpose) fail the initial parse and are
// skipped; their grammar is pinned by the parser corpus. A formatter regression
// that makes a previously-valid source UNPARSEABLE is still caught at the
// reparse step below, so the pin keeps its teeth.
func TestFormatAllTestdataFixtures(t *testing.T) {
	root := filepath.Join("..", "testdata")
	var paths []string
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(path, ".belay") {
			return nil
		}
		paths = append(paths, path)
		return nil
	})
	if err != nil {
		t.Fatalf("walk fixtures: %v", err)
	}
	if len(paths) == 0 {
		t.Fatal("no testdata fixtures found")
	}
	for _, path := range paths {
		path := path
		t.Run(filepath.ToSlash(path), func(t *testing.T) {
			src, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("read: %v", err)
			}
			want, err := syntax.Parse(path, src)
			if err != nil {
				t.Skipf("not a standalone source: %v", err)
			}
			first, err := belayfmt.FormatSource(path, src)
			if err != nil {
				t.Fatalf("format: %v", err)
			}
			clearASTPositions(reflect.ValueOf(want).Elem())
			got, err := syntax.Parse(path+" (formatted)", first)
			if err != nil {
				t.Fatalf("reparse formatted: %v\n%s", err, first)
			}
			clearASTPositions(reflect.ValueOf(got).Elem())
			if !reflect.DeepEqual(want, got) {
				t.Fatalf("AST changed after round trip")
			}
			second, err := belayfmt.FormatSource(path+" (formatted)", first)
			if err != nil {
				t.Fatalf("format twice: %v", err)
			}
			if !bytes.Equal(first, second) {
				t.Fatalf("formatter is not a fixed point:\n--- first ---\n%s\n--- second ---\n%s", first, second)
			}
		})
	}
}

// clearASTPositions zeroes every source-position field in the AST rooted at v.
// Positions are coordinates into the ORIGINAL text; formatting deliberately
// drops comments and re-lays-out constructs, so the same program necessarily
// lands on different lines. The round-trip property is structural equality of
// the AST, not equality of source coordinates, so both parses are normalized
// before comparison.
func clearASTPositions(v reflect.Value) {
	if !v.IsValid() {
		return
	}
	switch v.Kind() {
	case reflect.Interface, reflect.Ptr:
		if !v.IsNil() {
			clearASTPositions(v.Elem())
		}
	case reflect.Struct:
		for i := 0; i < v.NumField(); i++ {
			field := v.Type().Field(i)
			switch field.Name {
			case "Line", "Col",
				"CondLine", "CondCol",
				"BoundLine", "BoundCol",
				"AnnLine", "AnnCol",
				"PartitionLine", "PartitionCol":
				if v.Field(i).CanSet() {
					v.Field(i).SetInt(0)
				}
			default:
				clearASTPositions(v.Field(i))
			}
		}
	case reflect.Slice, reflect.Array:
		for i := 0; i < v.Len(); i++ {
			clearASTPositions(v.Index(i))
		}
	}
}

func TestCanonicalOperatorExpressions(t *testing.T) {
	got := formatSource(t, `fn p(a: Int, b: Int, c: Int) -> Int
{
  let x=(a)
  let y = a+b*c
  let z = (a+b)*c
  let w = (a implies b) implies c
  let v = a implies (b implies c)
  let u = -(-a) * b
  x + y + z + w + v + u
}
`)
	want := `fn p(a: Int, b: Int, c: Int) -> Int
{
  let x = a
  let y = a + b * c
  let z = (a + b) * c
  let w = (a implies b) implies c
  let v = a implies b implies c
  let u = --a * b
  x + y + z + w + v + u
}
`
	if got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

// TestFormatM7Fixtures pins the round-trip property on the M7 fixture
// subdirectory: parse -> format -> parse yields an equal AST, and the
// formatter is a fixed point.
func TestFormatM7Fixtures(t *testing.T) {
	paths, err := filepath.Glob(filepath.Join("..", "testdata", "m7", "*.belay"))
	if err != nil {
		t.Fatalf("glob fixtures: %v", err)
	}
	if len(paths) == 0 {
		t.Fatal("no M7 fixtures found")
	}
	for _, path := range paths {
		path := path
		t.Run(filepath.Base(path), func(t *testing.T) {
			if filepath.Base(path) == "laws.expected.belay" {
				t.Skip("expected output fixture, not a source")
			}
			src, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("read: %v", err)
			}
			want, err := syntax.Parse(path, src)
			if err != nil {
				t.Fatalf("parse: %v", err)
			}
			if want.Module != nil {
				m := *want.Module
				m.Line, m.Col = 0, 0
				want.Module = &m
			}
			first, err := belayfmt.FormatSource(path, src)
			if err != nil {
				t.Fatalf("format: %v", err)
			}
			got, err := syntax.Parse(path+" (formatted)", first)
			if err != nil {
				t.Fatalf("reparse formatted: %v\n%s", err, first)
			}
			if got.Module != nil {
				m := *got.Module
				m.Line, m.Col = 0, 0
				got.Module = &m
			}
			if !reflect.DeepEqual(want, got) {
				t.Fatalf("AST changed after round trip:\n%s", first)
			}
			second, err := belayfmt.FormatSource(path+" (formatted)", first)
			if err != nil {
				t.Fatalf("format twice: %v", err)
			}
			if !bytes.Equal(first, second) {
				t.Fatalf("formatter is not a fixed point:\n--- first ---\n%s\n--- second ---\n%s", first, second)
			}
		})
	}
}

// bodyLiteralValue returns the value of the first string literal in a parsed
// body, following a when chain, or "" when there is none.
func bodyLiteralValue(b *syntax.Body) (string, bool) {
	if b == nil {
		return "", false
	}
	switch x := b.Result.(type) {
	case *syntax.LitBodyExpr:
		if x.Kind == syntax.LitString {
			return x.Text, true
		}
	case *syntax.WhenExpr:
		if v, ok := bodyLiteralValue(x.Then); ok {
			return v, true
		}
		return bodyLiteralValue(x.Else)
	}
	return "", false
}

// TestMultiLineLiteralFormatRoundTrip pins the M17a formatting contract for
// `"""` literals, which carries the formatter's one new asymmetry: the closing
// delimiter's indentation IS the stripping baseline, and the formatter indents
// every body line. The contract is therefore (a) the VALUE survives
// format->parse and (b) the formatted text is a fixed point, including inside
// nested `when` blocks where the formatter's per-level indent accumulates.
func TestMultiLineLiteralFormatRoundTrip(t *testing.T) {
	cases := []struct{ name, src string }{
		{
			name: "top level, blank line and trailing newline",
			src:  "fn f() -> String\n{\n  \"\"\"\n  line1\n    indented\n\n  \"\"\"\n}\n",
		},
		{
			name: "single line content",
			src:  "fn f() -> String\n{\n  \"\"\"\n  only\n  \"\"\"\n}\n",
		},
		{
			name: "nested branch",
			src:  "fn f(ok: Bool) -> String\n{\n  when ok {\n    \"\"\"\n    a\n      b\n    \"\"\"\n  } else {\n    \"x\"\n  }\n}\n",
		},
		{
			name: "doubly nested branch",
			src:  "fn f(ok: Bool) -> String\n{\n  when ok {\n    when ok {\n      \"\"\"\n      a\n      \"\"\"\n    } else {\n      \"y\"\n    }\n  } else {\n    \"x\"\n  }\n}\n",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			original, err := syntax.Parse("test.belay", []byte(tc.src))
			if err != nil {
				t.Fatalf("parse: %v", err)
			}
			want, ok := bodyLiteralValue(original.Decls[0].(*syntax.FnDecl).BodyParsed)
			if !ok {
				t.Fatal("fixture has no string literal")
			}
			first := string(belayfmt.Format(original))

			reparsed, err := syntax.Parse("test.belay", []byte(first))
			if err != nil {
				t.Fatalf("reparse formatted: %v\n%s", err, first)
			}
			got, ok := bodyLiteralValue(reparsed.Decls[0].(*syntax.FnDecl).BodyParsed)
			if !ok {
				t.Fatalf("formatted body lost its literal:\n%s", first)
			}
			if got != want {
				t.Fatalf("literal value changed across format: %q -> %q\n%s", want, got, first)
			}
			second := string(belayfmt.Format(reparsed))
			if second != first {
				t.Fatalf("formatter is not a fixed point for a multi-line literal:\n--- first ---\n%s\n--- second ---\n%s", first, second)
			}
		})
	}
}

// TestInterpolationFormatPreservesAuthoredShape pins the M17a canonical form:
// `$name` stays bare, `${expr}` stays braced (even when the hole is a single
// symbol), a literal dollar is re-escaped as `\$`, and formatting is a fixed
// point.
func TestInterpolationFormatPreservesAuthoredShape(t *testing.T) {
	src := `fn f(name: String, n: Int) -> String
{
  "Hi $name, n=${n + 1}, braced=${name}, \$5"
}
`
	got := formatSource(t, src)
	want := `fn f(name: String, n: Int) -> String
{
  "Hi $name, n=${n + 1}, braced=${name}, \$5"
}
`
	if got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
	if again := formatSource(t, got); again != got {
		t.Fatalf("not a fixed point:\n%s\n%s", got, again)
	}
}

// TestNestedMultiLineAlignment pins the M17b polish: a multi-line literal in a
// nested block is indented with the statement, so the opening delimiter, the
// content, and the closing delimiter all share the block's indentation. The
// closing delimiter's indent IS the stripping baseline, so this alignment also
// preserves the value on the next parse.
func TestNestedMultiLineAlignment(t *testing.T) {
	src := `fn f(ok: Bool) -> String
{
  when ok {
    when ok {
      """
      a
        b
      """
    } else {
      "y"
    }
  } else {
    "x"
  }
}
`
	got := formatSource(t, src)
	if got != src {
		t.Fatalf("nested multi-line literal not aligned:\n%s", got)
	}
	// The value survives: `a` then two spaces then `b`.
	f, err := syntax.Parse("t.belay", []byte(got))
	if err != nil {
		t.Fatalf("reparse: %v", err)
	}
	fn := f.Decls[0].(*syntax.FnDecl)
	outer, ok := fn.BodyParsed.Result.(*syntax.WhenExpr)
	if !ok {
		t.Fatalf("result = %#v", fn.BodyParsed.Result)
	}
	inner, ok := outer.Then.Result.(*syntax.WhenExpr)
	if !ok {
		t.Fatalf("inner = %#v", outer.Then.Result)
	}
	lit, ok := inner.Then.Result.(*syntax.LitBodyExpr)
	if !ok {
		t.Fatalf("literal = %#v", inner.Then.Result)
	}
	if want := "a\n  b"; lit.Text != want {
		t.Fatalf("value = %q, want %q", lit.Text, want)
	}
	if again := formatSource(t, got); again != got {
		t.Fatalf("not a fixed point:\n%s", again)
	}
}

// TestInterfaceDeclarationsCanonical pins the M18a declaration layouts:
// interface (read modifier, extends, method contracts), impl (method bodies and
// contracts), and capability (one-line interface set). Format is a fixed point:
// the canonical output parses back to the same bytes.
func TestInterfaceDeclarationsCanonical(t *testing.T) {
	src := `capability Store: DbRead, DbWrite

interface Reader read extends Base, Other {
  fn fetch(id: Int) -> Row requires live(id) ensures is_at_least(id, 0)
  fn size() -> Int
}

impl Reader for MockReader {
  fn fetch(id: Int) -> Row requires live(id) {
    ...
  }
  fn size() -> Int {
    0
  }
}
`
	want := `capability Store: DbRead, DbWrite

interface Reader read extends Base, Other {
  fn fetch(id: Int) -> Row
    requires live(id)
    ensures is_at_least(id, 0)
  fn size() -> Int
}

impl Reader for MockReader {
  fn fetch(id: Int) -> Row
    requires live(id)
  {
    ...
  }
  fn size() -> Int
  {
    0
  }
}
`
	got := formatSource(t, src)
	if got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
	// Fixed point: formatting the canonical text yields itself.
	if again := formatSource(t, got); again != got {
		t.Fatalf("format is not a fixed point:\n%s", again)
	}
}

// TestInterfaceReadModifierOrderCanonicalizes pins that `read` and `extends`
// may be written in either order and render canonically as `read extends`.
func TestInterfaceReadModifierOrderCanonicalizes(t *testing.T) {
	got := formatSource(t, `interface A extends B read {
  fn m() -> Int
}
`)
	want := `interface A read extends B {
  fn m() -> Int
}
`
	if got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

// TestWorldLayoutCanonical pins the M18b world layout: a named profile with
// entries sorted by capability name, and a fixed point after formatting.
func TestWorldLayoutCanonical(t *testing.T) {
	src := `world apsis {
  capability NetCapability: Net
  capability DbCapability: DbRead, DbWrite
}
`
	want := `world apsis {
  capability DbCapability: DbRead, DbWrite
  capability NetCapability: Net
}
`
	got := formatSource(t, src)
	if got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
	if again := formatSource(t, got); again != got {
		t.Fatalf("format is not a fixed point:\n%s", again)
	}
}

// TestWorldLayoutFSRoots pins the M28b canonical world body: roots and
// capability entries sorted together as one set, and a fixed point.
func TestWorldLayoutFSRoots(t *testing.T) {
	src := `world local {
  capability FsCapability: FsWrite, FsRead
  fs_root: "./zeta"
  fs_root: "./data"
}
`
	want := `world local {
  capability FsCapability: FsWrite, FsRead
  fs_root: "./data"
  fs_root: "./zeta"
}
`
	got := formatSource(t, src)
	if got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
	if again := formatSource(t, got); again != got {
		t.Fatalf("format is not a fixed point:\n%s", again)
	}
}

// TestWorldLayoutDeployment pins the TR-5 canonical world body: the operator
// tier renders as `deployment: <tier>` in the same sorted entry set, and the
// form is a fixed point.
func TestWorldLayoutDeployment(t *testing.T) {
	src := `world apsis {
  fs_root: "./data"
  deployment: shared
  capability DbCapability: DbRead
}
`
	want := `world apsis {
  capability DbCapability: DbRead
  deployment: shared
  fs_root: "./data"
}
`
	got := formatSource(t, src)
	if got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
	if again := formatSource(t, got); again != got {
		t.Fatalf("format is not a fixed point:\n%s", again)
	}
}

// declarations, the `scope ... for ROLE` mapping (and the legacy scope with no
// mapping), the `binds_identity` modifier on an interface and a capability, and
// the `public` / `public_write` route modifiers. Every case must be a fixed
// point, because formatting is the one canonical form.
func TestIdentitySyntaxLayout(t *testing.T) {
	src := `role Student
role Teacher

scope Student(id: Int) for Student
scope Legacy(id: Int)

interface DbRead read binds_identity extends Base {
  fn count() -> Int
}

capability DbCapability: DbRead, DbWrite binds_identity

route GET /health public
  () -> String
{ "ok" }

route POST /signup public_write
  (name: Tainted<String>) -> Unit
{ }
`
	want := `role Student

role Teacher

scope Student(id: Int) for Student

scope Legacy(id: Int)

interface DbRead read binds_identity extends Base {
  fn count() -> Int
}

capability DbCapability: DbRead, DbWrite binds_identity

route GET /health public
  ()
  -> String
{
  "ok"
}

route POST /signup public_write
  (name: Tainted<String>)
  -> Unit
{}
`
	got := formatSource(t, src)
	if got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
	if again := formatSource(t, got); again != got {
		t.Fatalf("format is not a fixed point:\n%s", again)
	}
}

// TestIdentityModifierOrderCanonicalizes pins that the contextual modifiers are
// re-emitted in one order regardless of how they were authored: `read` before
// `binds_identity` before `extends`.
func TestIdentityModifierOrderCanonicalizes(t *testing.T) {
	got := formatSource(t, `interface DbRead binds_identity extends Base read {
  fn count() -> Int
}
`)
	want := `interface DbRead read binds_identity extends Base {
  fn count() -> Int
}
`
	if got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

// TestSealedPrincipalConstructionRoundTrip pins the narrow parser exception:
// the design's forge spelling `Principal<Student>(id)` parses, preserves its
// explicit type argument through formatting, and is a fixed point. The checker
// rejects it as E_IDENTITY_FORGE; the formatter must not mangle it.
func TestSealedPrincipalConstructionRoundTrip(t *testing.T) {
	src := `role Student

fn f(id: Int) -> Int
{
  let p = Principal<Student>(id)
  0
}
`
	got := formatSource(t, src)
	if got != src {
		t.Fatalf("got:\n%s\nwant:\n%s", got, src)
	}
	if again := formatSource(t, got); again != got {
		t.Fatalf("format is not a fixed point:\n%s", again)
	}
}

// TestBodyDeclAndRouteBodyClauseFormat pins the canonical form of the T-1
// `body NAME { ... }` declaration and the route's `body NAME` clause. Both were
// silently dropped by the formatter (the F1 data-loss bug): the declaration
// fell through formatDecl's `default: return ""`, and formatRoute never emitted
// BodyType, turning a body route into a form route. The recursive fixture walk
// catches the regression on real files; this test pins the exact spelling and
// the fixed point.
func TestBodyDeclAndRouteBodyClauseFormat(t *testing.T) {
	src := `module test exposing ()

body NewClaim {
  name: Tainted<String>
  value: Int
}

role Admin

route POST /claims
  (p: Principal<Admin, Write>)
  body NewClaim
  -> Int
{
  body.value
}
`
	got := formatSource(t, src)
	if got != src {
		t.Fatalf("got:\n%s\nwant:\n%s", got, src)
	}
	if again := formatSource(t, got); again != got {
		t.Fatalf("formatter is not a fixed point:\n%s", again)
	}
}

// R1: an enum payload that is itself an enum type formats intact, and a
// multi-payload case keeps every payload (the CaseParams truncation class).
func TestFormatEnumPayloadPreserved(t *testing.T) {
	src := []byte("module m exposing ()\n\nenum AttendanceCode {\n  Present\n  Late\n}\n\nenum AttendanceMsg {\n  Judged(code: AttendanceCode, weight: Int)\n  Closed\n}\n")
	out, err := belayfmt.FormatSource("m.belay", src)
	if err != nil {
		t.Fatalf("format: %v", err)
	}
	got := string(out)
	for _, want := range []string{
		"Judged(code: AttendanceCode, weight: Int)",
		"  Closed\n",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("formatted output missing %q:\n%s", want, got)
		}
	}
}

// TestScopeKindClauseRoundTrip pins the I2 kind clause emission (tenancy RFC
// ruling Q1): `formatScope` emits ` kind <token>` after the `for` role when
// the declaration carries one, and the emission round-trips — format, reparse,
// reformat is stable and the clause survives.
func TestScopeKindClauseRoundTrip(t *testing.T) {
	src := `role Agent
role Librarian
scope AgentRows(id: Int) for Agent kind owner
scope Library(id: Int) for Librarian kind org
scope Legacy(id: Int) kind admin
scope Plain(id: Int) for Agent
`
	got := formatSource(t, src)
	want := `role Agent

role Librarian

scope AgentRows(id: Int) for Agent kind owner

scope Library(id: Int) for Librarian kind org

scope Legacy(id: Int) kind admin

scope Plain(id: Int) for Agent
`
	if got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
	if again := formatSource(t, got); again != got {
		t.Fatalf("format is not a fixed point:\n%s", again)
	}

	f, err := syntax.Parse("roundtrip.belay", []byte(got))
	if err != nil {
		t.Fatalf("reparse: %v", err)
	}
	kinds := map[string]string{}
	for _, d := range f.Decls {
		if sc, ok := d.(*syntax.ScopeDecl); ok {
			kinds[sc.Name] = sc.Kind
		}
	}
	for name, token := range map[string]string{
		"AgentRows": "owner", "Library": "org", "Legacy": "admin", "Plain": "",
	} {
		if kinds[name] != token {
			t.Errorf("reparse kind[%s] = %q, want %q", name, kinds[name], token)
		}
	}
}

// TestRowsKeyFieldRoundTrip pins the natural-key marker's formatter face
// (record-surface arc I1, design-record-surface §4.1): a `key`-marked rows
// field keeps its marker through format — reparse, reformat is the fixed
// point — and a PLAIN field named `key` gains no marker (the loose same-line
// form canonicalizes to one field per line, the formatter's standing struct
// shape; its parse-level byte-for-byte preservation is the syntax layer's
// pin, TestKeyStaysALegalFieldName there).
func TestRowsKeyFieldRoundTrip(t *testing.T) {
	src := `rows Entry {
  path: String key
  title: String
}

rows Holder {
  name: String
  key: Int
}
`
	got := formatSource(t, src)
	if got != src {
		t.Fatalf("got:\n%s\nwant:\n%s", got, src)
	}
	if again := formatSource(t, got); again != got {
		t.Fatalf("formatter is not a fixed point:\n%s", again)
	}
}
