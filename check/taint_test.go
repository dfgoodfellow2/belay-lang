package check_test

import (
	"strings"
	"testing"

	"github.com/belay-lang/belay/check"
	belayerr "github.com/belay-lang/belay/errors"
	"github.com/belay-lang/belay/syntax"
)

// TestTaintInjectionIsTypeError is the M8 headline: Tainted<String> user input
// reaches a Validated<Sql> sink with no sanitizer, so injection is a static
// type error. The diagnostic carries the flow path: tainted source at the
// parameter declaration, sink at the call argument.
func TestTaintInjectionIsTypeError(t *testing.T) {
	res := checkFixture(t, "taint/injection.belay")
	errs := errorsWithCode(res.Errors, belayerr.ETaint)
	if len(errs) != 1 {
		t.Fatalf("E_TAINT diagnostics = %d, want 1: %v", len(errs), res.Errors)
	}
	if len(res.Errors) != 1 {
		t.Fatalf("all diagnostics = %v, want exactly one E_TAINT", res.Errors)
	}
	e := errs[0]
	if e.Line != 9 || e.Col != 13 {
		t.Errorf("sink position = %d:%d, want 9:13", e.Line, e.Col)
	}
	if !strings.Contains(e.Msg, "tainted value flows into validated position") {
		t.Errorf("message = %q, want the taint repair sentence", e.Msg)
	}
	for _, want := range []string{
		"`Tainted<String>`",
		"`Validated<Sql>`",
		"tainted source at 7:1",
		"sink expects `Validated<Sql>` at 9:13",
		"validate",
	} {
		if !strings.Contains(e.Msg+strings.Join(e.Hints, "\n"), want) {
			t.Errorf("diagnostic missing %q:\n%s\n%s", want, e.Msg, strings.Join(e.Hints, "\n"))
		}
	}
}

// TestTaintSanitizerClears proves the decontamination path: Tainted<String> ->
// sanitize -> Validated<Sql> -> sink checks clean. The sanitizer is an ordinary
// call whose declared return type is Validated<Sql>; there is no implicit
// conversion anywhere else.
func TestTaintSanitizerClears(t *testing.T) {
	res := checkFixture(t, "taint/sanitized.belay")
	if len(res.Errors) != 0 {
		t.Fatalf("sanitized flow should check clean, got %v", res.Errors)
	}
}

// TestTaintThroughLet: a tainted value stays tainted when bound by an inferred
// `let`, and the diagnostic names the binding as the source.
func TestTaintThroughLet(t *testing.T) {
	res := checkSource(t, `fn handle(user_input: Tainted<String>) -> Unit
{
  let raw = user_input
  run_query(raw)
}

fn run_query(q: Validated<Sql>) -> Unit
{
  SqlExec.run(q)
}

type Sql {
  text: String
}
`)
	errs := errorsWithCode(res.Errors, belayerr.ETaint)
	if len(errs) != 1 {
		t.Fatalf("E_TAINT diagnostics = %d, want 1: %v", len(errs), res.Errors)
	}
	e := errs[0]
	if e.Line != 4 || e.Col != 13 {
		t.Errorf("sink position = %d:%d, want 4:13", e.Line, e.Col)
	}
	joined := strings.Join(e.Hints, "\n")
	if !strings.Contains(joined, "tainted source at 3:3") {
		t.Errorf("hints should name the `let` binding as the source:\n%s", joined)
	}
}

// TestTaintNoFalsePositiveOnCleanFlow: plain String -> String, Tainted ->
// Tainted, and Validated -> its clean payload all stay clean. Taint adds
// E_TAINT; it must not add E_TYPE to ordinary flows.
func TestTaintNoFalsePositiveOnCleanFlow(t *testing.T) {
	res := checkSource(t, `fn plain(s: String) -> String
{
  s
}

fn tainted(t: Tainted<String>) -> Tainted<String>
{
  t
}

fn validated(v: Validated<String>) -> String
{
  v
}
`)
	if len(res.Errors) != 0 {
		t.Fatalf("clean flows should check clean, got %v", res.Errors)
	}
}

// TestTaintForeignSeam is the seam's honesty rule: an untrusted foreign's
// result is Tainted by default, while a trusted-tier foreign's result is clean
// because the audit bought that. The untrusted result into a Validated sink is
// E_TAINT; the trusted result into a plain sink is fine. The declarations are
// in another file, so this also exercises the project-wide signature table.
func TestTaintForeignSeam(t *testing.T) {
	p := check.LoadProjectWithOptions([]check.Source{
		{Name: "seam.belay", Src: []byte(`foreign ext.fetch (id: String) -> String
foreign trusted ext.trusted_fetch (c: Tainted<String>) -> String
`)},
		{Name: "sink.belay", Src: []byte(`fn sink(q: Validated<String>) -> Unit
{
  exec(q)
}

fn sink_clean(s: String) -> Unit
{
  exec(s)
}
`)},
		{Name: "caller.belay", Src: []byte(`fn bad(id: String) -> Unit
{
  sink(ext.fetch(id))
}

fn good(c: Tainted<String>) -> Unit
{
  sink_clean(ext.trusted_fetch(c))
}
`)},
	}, check.ProjectOptions{AuditGrants: map[string]string{"ext.trusted_fetch": foreignHashFor(t, []byte("foreign trusted ext.trusted_fetch (c: Tainted<String>) -> String\n"), "ext.trusted_fetch")}})
	errs := errorsWithCode(p.AllErrors(), belayerr.ETaint)
	if len(errs) != 1 {
		t.Fatalf("E_TAINT diagnostics = %d, want 1: %v", len(errs), p.AllErrors())
	}
	e := errs[0]
	if !strings.Contains(e.Msg, "`Tainted<String>`") || !strings.Contains(e.Msg, "`Validated<String>`") {
		t.Errorf("message = %q, want Tainted<String> -> Validated<String>", e.Msg)
	}
	if e.Line != 3 {
		t.Errorf("sink line = %d, want 3 (only the untrusted path)", e.Line)
	}
	// The trusted path must not produce a taint error.
	for _, other := range p.AllErrors() {
		if other.Line == 8 {
			t.Errorf("trusted foreign path should be clean, got %v", other)
		}
	}
}

// TestTaintRule8ProvabilityMonotone pins spec rule 8: taint is a check-level
// error, not a proof-level one. A provable arithmetic claim stays PROVEN in the
// same file where an E_TAINT is reported.
func TestTaintRule8ProvabilityMonotone(t *testing.T) {
	requireZ3(t)
	src := `fn sink(q: Validated<Sql>) -> Unit
{
  SqlExec.run(q)
}

fn bad(user_input: Tainted<String>) -> Unit
{
  sink(user_input)
}

fn arithmetic(a: Int) -> Int
  requires smt.le(0, a)
  ensures smt.le(0, a)
{
  a + 1
}

type Sql {
  text: String
}
`
	f := parse(t, src)
	checked := check.Check([]byte(src), f)
	if errs := errorsWithCode(checked.Errors, belayerr.ETaint); len(errs) != 1 {
		t.Fatalf("E_TAINT diagnostics = %d, want 1: %v", len(errs), checked.Errors)
	}

	proof := check.Prove([]byte(src), f, z3Solver(), check.ProofOptions{})
	c := claimByText(t, proof, "ensures smt.le(0, a)")
	if c.Verdict.Kind != check.VerdictProven {
		t.Fatalf("verdict = %s (%s), want PROVEN alongside E_TAINT", c.Verdict.Kind, c.Verdict.Reason)
	}
	if proof.Proven < 1 {
		t.Fatalf("proven claims = %d, want at least the arithmetic claim", proof.Proven)
	}
}

// TestTaintTrustedForeignCleanIntoValidated documents the other decontamination
// path: a trusted foreign may declare a Validated return, and that clean value
// reaches a Validated sink.
func TestTaintTrustedForeignCleanIntoValidated(t *testing.T) {
	p := check.LoadProjectWithOptions([]check.Source{
		{Name: "seam.belay", Src: []byte(`foreign trusted ext.checked_email (raw: Tainted<String>) -> Validated<Email>

type Email {
  address: String
}
`)},
		{Name: "caller.belay", Src: []byte(`fn handle(raw: Tainted<String>) -> Unit
{
  send(ext.checked_email(raw))
}

fn send(to: Validated<Email>) -> Unit
{
  exec(to)
}
`)},
	}, check.ProjectOptions{AuditGrants: map[string]string{"ext.checked_email": foreignHashFor(t, []byte("foreign trusted ext.checked_email (raw: Tainted<String>) -> Validated<Email>\n"), "ext.checked_email")}})
	if errs := p.AllErrors(); len(errs) != 0 {
		t.Fatalf("trusted Validated foreign should check clean, got %v", errs)
	}
}

// TestTaintSourceSyntaxRoundTrip keeps the fixtures parseable by the canonical
// formatter's grammar (the wrapper syntax is the existing type application).
func TestTaintSourceSyntaxRoundTrip(t *testing.T) {
	src := `fn f(x: Tainted<String>) -> Validated<Email>
{
  g(x)
}
`
	f := parse(t, src)
	if len(f.Decls) != 1 {
		t.Fatalf("decls = %d, want 1", len(f.Decls))
	}
	fn, ok := f.Decls[0].(*syntax.FnDecl)
	if !ok {
		t.Fatalf("decl = %T, want *syntax.FnDecl", f.Decls[0])
	}
	if got := fn.Return.String(); got != "Validated<Email>" {
		t.Errorf("return = %q, want Validated<Email>", got)
	}
	if got := fn.Params[0].Type.String(); got != "Tainted<String>" {
		t.Errorf("param = %q, want Tainted<String>", got)
	}
}
