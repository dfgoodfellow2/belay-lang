// harness_test drives the spec-review fixtures through the belay checker.
// This file lives in .redteam, not in the target repo.
package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/belay-lang/belay/check"
	"github.com/belay-lang/belay/migrate"
	"github.com/belay-lang/belay/syntax"
)

func checkSrc(t *testing.T, src string) {
	t.Helper()
	f, perr := syntax.Parse("fixture.belay", []byte(src))
	if perr != nil {
		t.Logf("PARSE ERROR: %v", perr)
		return
	}
	res := check.Check([]byte(src), f)
	if len(res.Errors) == 0 {
		t.Logf("OK (no errors)")
		return
	}
	for _, e := range res.Errors {
		t.Logf("ERROR %d:%d %s", e.Line, e.Col, e.Msg)
		for _, h := range e.Hints {
			t.Logf("  hint: %s", h)
		}
	}
}

func TestFixtureFile(t *testing.T) {
	dir := os.Getenv("RT_FIXTURES")
	if dir == "" {
		dir = "../fixtures"
	}
	name := os.Getenv("RT_FILE")
	if name == "" {
		t.Skip("no RT_FILE")
	}
	b, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	checkSrc(t, string(b))
}

// Inline cases for grammar-vs-doc drift checks.
func TestMigrateCases(t *testing.T) {
	cases := map[string]string{
		// Dotted condition symbol: proposal params must be legal parameter names
		"dotted-condition": `fn f(db: DbCapability) -> Bool {
  if db.ready { true } else { false }
}
`,
		// Comparison with a string literal operand
		"string-comparison": `fn f(s: String) -> Bool {
  if s == "x" { true } else { false }
}
`,
		// comparison naming rule reproduction
		"comparison-under": `fn f(a: Int, b: Int) -> Bool {
  if a < b { true } else { false }
}
`,
		// dotted operands in a comparison: proposal params must be legal idents
		"dotted-comparison": `fn f(db: DbCapability, n: Int) -> Bool {
  if db.ready < n { true } else { false }
}
`,
		// comparison with an integer literal operand (naming rule over ints)
		"int-literal-comparison": `fn f(n: Int) -> Bool {
  if n < 10 { true } else { false }
}
`,
	}
	for name, src := range cases {
		t.Run(name, func(t *testing.T) {
			res, err := migrate.Migrate("fixture.belay", []byte(src))
			if err != nil {
				t.Logf("MIGRATE ERROR: %v", err)
				return
			}
			t.Logf("MIGRATED ok, proposals=%d, escapes=%d:\n%s", len(res.Proposals), res.Escapes, res.Source)
		})
	}
}

// Rule 6 promises unknown contract words are rejected loudly; the proof layer
// side: an unknown ensures must never come out PROVEN.
func TestUnknownContractWordProof(t *testing.T) {
	src := `fn f(n: Int) -> Int
  requires no_such_verb(n)
  ensures no_such_guarantee(n)
{
  n
}
`
	f, perr := syntax.Parse("fixture.belay", []byte(src))
	if perr != nil {
		t.Logf("PARSE ERROR: %v", perr)
		return
	}
	solver := check.NewZ3(5 * time.Second)
	pr := check.Prove([]byte(src), f, solver, check.ProofOptions{})
	for _, c := range pr.Claims {
		t.Logf("CLAIM %q kind=%s verdict=%s", c.Claim, c.Kind, c.Verdict.Kind)
	}
}

func TestVerbCallArgTyping(t *testing.T) {
	// wrong type: verb param Int, cited with String
	checkSrc(t, `verb is_pos(n: Int):
  ensures is_positive(n)

fn f(s: String) -> Int
{
  when is_pos(s) {
    1
  } else {
    0
  }
  7
}
`)
	// wrong arity: verb takes 1, cited with 2
	checkSrc(t, `verb is_pos(n: Int):
  ensures is_positive(n)

fn f(s: String) -> Int
{
  when is_pos(s, s) {
    1
  } else {
    0
  }
  7
}
`)
	// unknown citation word
	checkSrc(t, `fn f(n: Int) -> Int
{
  when is_totally_unknown(n) {
    1
  } else {
    0
  }
  7
}
`)
	// unknown citation word, no args
	checkSrc(t, `fn f(n: Int) -> Int
{
  when bogus_no_args {
    1
  } else {
    0
  }
  7
}
`)
}

// Wrong-typed Base-verb citation: what does the proof layer do with
// is_positive(s) where s: String? The docs say Int-shaped verbs have
// fragment-decidable SMT encodings (`is_positive(n)` is `(< n 0)`).
func TestWrongTypedBaseVerbCitation(t *testing.T) {
	src := `fn f(s: String) -> Int
{
  when is_positive(s) {
    1
  } else {
    0
  }
  7
}
`
	f, perr := syntax.Parse("fixture.belay", []byte(src))
	if perr != nil {
		t.Logf("PARSE ERROR: %v", perr)
		return
	}
	res := check.Check([]byte(src), f)
	t.Logf("check errors: %d", len(res.Errors))
	for _, e := range res.Errors {
		t.Logf("ERROR %d:%d %s", e.Line, e.Col, e.Msg)
	}
	solver := check.NewZ3(5 * time.Second)
	pr := check.Prove([]byte(src), f, solver, check.ProofOptions{})
	if pr == nil {
		return
	}
	for _, c := range pr.Claims {
		t.Logf("CLAIM %q verdict=%s", c.Claim, c.Verdict.Kind)
		if c.VC != nil {
			t.Logf("  goal: %s", c.VC.Goal)
			for _, a := range c.VC.Assumptions {
				t.Logf("  asm: %s", a)
			}
		}
	}
}

func TestMigratedOutputChecks(t *testing.T) {
	migrated := `verb is_condition_s(s: Int):
  ensures is_condition_s(s)

fn f(s: String) -> Int
{
  when is_condition_s(s) {
    1
  } else {
    0
  }
}
`
	checkSrc(t, migrated)
}

// Capability-method argument typing: M18a rule 9 says exact argument typing is
// "part of M18b". M18b and M20 have landed; check whether it did.
func TestCapabilityArgTyping(t *testing.T) {
	checkSrc(t, `fn f(p: PrintCapability) -> Unit {
  p.print(42)
}
`)
	checkSrc(t, `fn f(db: DbCapability) -> Bool {
  db.delete("not-an-int")
}
`)
}

func TestInlineCases(t *testing.T) {
	cases := map[string]string{
		// Contract-line words: rule 6 promises E_UNMATCHED_WORD for unknown ones
		"contract-unknown-verb": `fn f(n: Int) -> Int
  requires no_such_verb(n)
  ensures no_such_guarantee(n)
{
  n
}
`,
		// contract line with wrong arity against a declared verb
		"contract-wrong-arity": `verb is_pos(n: Int):
  ensures is_positive(n)

fn f(m: Int) -> Int
  requires is_pos(m, m)
{
  m
}
`,
		// M20 rule 1: multi-bound comma rule
		"generic-multibound": `fn f<T: A, B>(x: T) -> Int {
  0
}
`,
		// M20 rule 1: unbounded param must come first
		"generic-unbounded-second": `fn f<T: A, U>(x: T, y: U) -> Int {
  0
}
`,
		// TypeParams conflict: M14a says "< ident,...>" (no bounds); M20 adds bounds.
		// Does an enum accept a bounded type parameter?
		"enum-bounded-typeparam": `enum Box<T: Ordered> { some(value: T)  none }
fn f(b: Box<Int>) -> Int {
  0
}
`,
		// interface read after extends (grammar: read precedes extends)
		"iface-read-after-extends": `interface Foo extends Bar read {
  fn m() -> Int
}
`,
		// M16 rule 5: dispatch on Result with payload bindings (vs M9b
		// DispatchCase := "when" Citation "{" Body "}", Citation = Bool verb/symbol)
		"dispatch-result-payload2": `fn f(r: Result<Int, LookupError>) -> Int {
  dispatch r on Result {
    when ok(v) { 1 }
    when err(e) { 0 }
  }
  7
}
`,
		// M14a rule 9: enum dispatch payload binding
		"dispatch-enum-payload": `enum State { authed(p: Int)  guest }
fn f(s: State) -> Int {
  dispatch s on State {
    when authed(p) { p }
    when guest { 0 }
  }
  7
}
`,
		// M9b grammar: DispatchCase := "when" Citation "{" Body "}" — a payload case is not a Citation`,
		// M20 normative-block FnDecl has no TypeParams; supplemental says it does.
		"generic-fn": `fn sort<T: Ordered>(xs: List<T>) -> List<T> {
  xs
}
`,
		// reserved words: use interface/impl/capability/world/module/exposing/extends as identifiers
		"kw-interface": `fn f(interface: Int) -> Int {
  interface
}
`,
		"kw-world": `fn f(world: Int) -> Int {
  world
}
`,
		"kw-extends": `fn f(extends: Int) -> Int {
  extends
}
`,
		"kw-module": `fn f(module: Int) -> Int {
  module
}
`,
		"kw-use": `fn f(use: Int) -> Int {
  use
}
`,
		"kw-exposing": `fn f(exposing: Int) -> Int {
  exposing
}
`,
		"kw-impl": `fn f(impl: Int) -> Int {
  impl
}
`,
		"kw-capability": `fn f(capability: Int) -> Int {
  capability
}
`,
	}
	for name, src := range cases {
		t.Run(name, func(t *testing.T) {
			checkSrc(t, src)
		})
	}
}
