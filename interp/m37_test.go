package interp

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	belayerr "github.com/belay-lang/belay/errors"
	"github.com/belay-lang/belay/syntax"
)

// TestAuthCoreBinaryPin pins M37 Fix A: the grant can bind the executable, not
// only the declaration. The correct binary passes; a substituted binary is
// E_FOREIGN before exec. The hash is computed dynamically because the test
// builds cmd/auth-core per run (a checked-in hash would be stale).
func TestAuthCoreBinaryPin(t *testing.T) {
	decl := authCoreFixtureDecl(t)
	bin := authCoreBinary(t)
	want, err := fileSHA256(bin)
	if err != nil {
		t.Fatalf("hash built binary: %v", err)
	}
	h, env := authHarness(t, decl)
	h.ExpectedBinaryHash = map[string]string{decl.Name: want}

	v, ferr := h.Call(decl, []Value{AtomValue(".login"), StringValue("student@prod.belay"), StringValue("prod-secret")}, 1, 1)
	if ferr != nil {
		t.Fatalf("pinned correct binary should run: %v", ferr)
	}
	if got := coreRowString(v.(*RowValue), "status"); got != "ok" {
		t.Fatalf("login status = %q, want ok", got)
	}

	// Substitution: the same declaration, a different executable. The pin is
	// the auth core's hash, so /bin/true must be refused.
	wrong := &Harness{
		Binaries:           map[string]string{decl.Name: "/bin/true"},
		Timeout:            h.Timeout,
		Env:                env,
		ExpectedBinaryHash: map[string]string{decl.Name: want},
	}
	_, ferr = wrong.Call(decl, []Value{AtomValue(".login"), StringValue("a"), StringValue("b")}, 1, 1)
	if ferr == nil {
		t.Fatal("substituted binary passed the binary pin")
	}
	if ferr.Code != belayerr.EForeign {
		t.Fatalf("substitution code = %s, want E_FOREIGN", ferr.Code)
	}
	if !strings.Contains(ferr.Msg, "does not match its audit pin") {
		t.Fatalf("substitution message = %q, want the binary-pin mismatch", ferr.Msg)
	}
}

// TestAuthCoreBinaryPreamble pins the loud declaration-only note and the pinned
// line. The note is the operator's signal that the grant does not bind code.
func TestAuthCoreBinaryPreamble(t *testing.T) {
	decl := authCoreFixtureDecl(t)
	h := &Harness{Binaries: map[string]string{decl.Name: "/bin/true"}, Timeout: 1}
	lines := strings.Join(h.Records(decl), "\n")
	if !strings.Contains(lines, "binary not pinned (declaration-only grant)") {
		t.Fatalf("declaration-only preamble missing the loud note:\n%s", lines)
	}
	if strings.Contains(lines, "binary pinned sha256=") {
		t.Fatalf("unpinned foreign claimed a binary pin:\n%s", lines)
	}

	h.ExpectedBinaryHash = map[string]string{decl.Name: strings.Repeat("ab", 32)}
	lines = strings.Join(h.Records(decl), "\n")
	if !strings.Contains(lines, "binary pinned sha256="+strings.Repeat("ab", 32)) {
		t.Fatalf("pinned preamble missing the hash:\n%s", lines)
	}
	if strings.Contains(lines, "binary not pinned") {
		t.Fatalf("pinned foreign also claimed to be unpinned:\n%s", lines)
	}
}

// TestAuthCoreScopeAlias pins M37 Fix B end to end: the wire carries `scope`
// (preferred) and the Belay record's `scope_value` alias, so the direct seam
// observes a populated scope.
func TestAuthCoreScopeAlias(t *testing.T) {
	decl := authCoreFixtureDecl(t)
	h, _ := authHarness(t, decl)
	v, ferr := h.Call(decl, []Value{AtomValue(".login"), StringValue("student@prod.belay"), StringValue("prod-secret")}, 1, 1)
	if ferr != nil {
		t.Fatalf("login: %v", ferr)
	}
	row := v.(*RowValue)
	if got := coreRowString(row, "scope"); got != "Student(s1)" {
		t.Fatalf("scope = %q, want Student(s1)", got)
	}
	if got := coreRowString(row, "scope_value"); got != "Student(s1)" {
		t.Fatalf("scope_value alias = %q, want Student(s1) (the fixture's field)", got)
	}
	// The runtime's fallback accepts an alias-only row too.
	aliasOnly := &RowValue{Fields: map[string]Value{"scope_value": StringValue("School(sch1)")}}
	if got := evidenceScope(aliasOnly); got != "School(sch1)" {
		t.Fatalf("evidenceScope(alias-only) = %q", got)
	}
}

// TestVerifySeamOmitsToken pins M37 Fix D: the fixture's direct `verify` seam
// returns the non-secret evidence fields and never the raw session token. The
// token prefix `v1.` must not appear in the rendered output.
func TestVerifySeamOmitsToken(t *testing.T) {
	decl := authCoreFixtureDecl(t)
	h, _ := authHarness(t, decl)
	src, err := os.ReadFile(filepath.Join("..", "testdata", "identity", "auth_core.belay"))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	program := string(src) + `
fn main(out: PrintCapability) -> Int
{
  let ev = verify("student@prod.belay", "prod-secret")
  let _ = out.print(ev)
  0
}
`
	f, perr := syntax.Parse("auth_core_m37.belay", []byte(program))
	if perr != nil {
		t.Fatalf("parse: %v", perr)
	}
	prog, lerr := LoadInWorld([]byte(program), f, "demo")
	if lerr != nil {
		t.Fatalf("load: %v", lerr)
	}
	var buf bytes.Buffer
	gym := NewGym(1, &buf)
	gym.SetForeignHarness(h)
	in := New(prog, gym, Options{})
	if _, rerr := in.RunEntry(); rerr != nil {
		t.Fatalf("run verify seam: %v", rerr)
	}
	out := buf.String()
	if strings.Contains(out, "v1.") {
		t.Fatalf("verify seam exposed a session token:\n%s", out)
	}
	if !strings.Contains(out, "Student(s1)") {
		t.Fatalf("verify seam did not surface the non-secret scope:\n%s", out)
	}
	if !strings.Contains(out, "ok") {
		t.Fatalf("verify seam did not surface the status:\n%s", out)
	}
}
