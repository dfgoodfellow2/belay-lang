package interp

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/belay-lang/belay/authcore"
	"github.com/belay-lang/belay/syntax"
)

var (
	authCoreOnce sync.Once
	authCoreBin  string
	authCoreErr  error
)

// authCoreBinary builds cmd/auth-core once per test process. Building at test
// time keeps the fixture honest: the binary the harness spawns is the source in
// this repository, not a checked-in blob.
func authCoreBinary(t *testing.T) string {
	t.Helper()
	authCoreOnce.Do(func() {
		root, err := testRepoRoot()
		if err != nil {
			authCoreErr = err
			return
		}
		dir, err := os.MkdirTemp("", "belay-auth-core-")
		if err != nil {
			authCoreErr = err
			return
		}
		out := filepath.Join(dir, "auth-core")
		cmd := exec.Command("go", "build", "-o", out, "./cmd/auth-core")
		cmd.Dir = root
		if build, err := cmd.CombinedOutput(); err != nil {
			authCoreErr = err
			t.Logf("go build output: %s", build)
			return
		}
		authCoreBin = out
	})
	if authCoreErr != nil {
		t.Fatalf("build auth-core: %v", authCoreErr)
	}
	return authCoreBin
}

// authCoreFixtureDecl parses the production fixture and returns its
// go.auth_core declaration. The declaration is the audit surface: this test
// exercises exactly the text the .belay-audit line pins.
func authCoreFixtureDecl(t *testing.T) *syntax.ForeignDecl {
	t.Helper()
	src, err := os.ReadFile(filepath.Join("..", "testdata", "identity", "auth_core.belay"))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	f, err := syntax.Parse("auth_core.belay", src)
	if err != nil {
		t.Fatalf("parse fixture: %v", err)
	}
	for _, d := range f.Decls {
		if fd, ok := d.(*syntax.ForeignDecl); ok && fd.Name == "go.auth_core" {
			return fd
		}
	}
	t.Fatal("fixture has no go.auth_core declaration")
	return nil
}

// authHarness builds a harness with a provisioned user and a per-test key and
// revocation directory. The key is fresh random bytes: nothing is hardcoded.
func authHarness(t *testing.T, decl *syntax.ForeignDecl) (*Harness, map[string]string) {
	t.Helper()
	hash, err := authcore.Hash("prod-secret")
	if err != nil {
		t.Fatalf("hash: %v", err)
	}
	users, _ := json.Marshal([]authcore.User{{
		ID: "s1", Email: "student@prod.belay", Role: "Student",
		Scope: "Student(s1)", Hash: hash,
	}})
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		t.Fatalf("key: %v", err)
	}
	state := t.TempDir()
	env := map[string]string{
		"BELAY_AUTH_USERS":       string(users),
		"BELAY_AUTH_KEY":         hex.EncodeToString(key),
		"BELAY_AUTH_STATE_DIR":   state,
		"BELAY_AUTH_TTL_SECONDS": "900",
	}
	h := &Harness{
		Binaries: map[string]string{decl.Name: authCoreBinary(t)},
		Timeout:  5 * time.Second,
		Env:      env,
	}
	return h, env
}

// TestAuthCoreForeignRoundTrip drives the audited binary through the harness:
// login, validate, destroy, validate-after-destroy, tampered token, and a
// wrong password. Every auth failure is an evidence value, never a protocol
// error (rule 10).
func TestAuthCoreForeignRoundTrip(t *testing.T) {
	decl := authCoreFixtureDecl(t)
	h, _ := authHarness(t, decl)

	login := func(email, secret string) *RowValue {
		t.Helper()
		v, err := h.Call(decl, []Value{AtomValue(".login"), StringValue(email), StringValue(secret)}, 1, 1)
		if err != nil {
			t.Fatalf("login %s: %v", email, err)
		}
		row, ok := v.(*RowValue)
		if !ok {
			t.Fatalf("login result = %T, want AuthEvidence object", v)
		}
		return row
	}

	ev := login("student@prod.belay", "prod-secret")
	if got := coreRowString(ev, "status"); got != "ok" {
		t.Fatalf("login status = %q, want ok", got)
	}
	if got := coreRowString(ev, "role"); got != "Student" {
		t.Fatalf("login role = %q", got)
	}
	// The JSON key is `scope` (the Belay struct field is `scope_value` only
	// because `scope` is a declaration keyword). The runtime reads the wire
	// key, so this pins the contract end to end.
	if got := coreRowString(ev, "scope"); got != "Student(s1)" {
		t.Fatalf("login scope = %q, want Student(s1) (wire key is `scope`)", got)
	}
	token := coreRowString(ev, "token")
	if token == "" {
		t.Fatal("login evidence has no session token")
	}

	validate := func(tok string) string {
		t.Helper()
		v, err := h.Call(decl, []Value{AtomValue(".validate"), StringValue(tok), StringValue("")}, 1, 1)
		if err != nil {
			t.Fatalf("validate: %v", err)
		}
		return coreRowString(v.(*RowValue), "status")
	}
	if got := validate(token); got != "ok" {
		t.Fatalf("validate status = %q, want ok", got)
	}
	if got := validate(token + "x"); got != "denied" {
		t.Fatalf("tampered token status = %q, want denied", got)
	}

	destroy := func(tok string) *RowValue {
		t.Helper()
		v, err := h.Call(decl, []Value{AtomValue(".destroy"), StringValue(tok), StringValue("")}, 1, 1)
		if err != nil {
			t.Fatalf("destroy: %v", err)
		}
		return v.(*RowValue)
	}
	if got := coreRowString(destroy(token), "status"); got != "ok" {
		t.Fatalf("destroy status = %q, want ok", got)
	}
	if got := validate(token); got != "denied" {
		t.Fatalf("validate-after-destroy = %q, want denied", got)
	}

	if got := coreRowString(login("student@prod.belay", "wrong"), "status"); got != "denied" {
		t.Fatalf("wrong password status = %q, want denied", got)
	}
	if got := coreRowString(login("ghost@prod.belay", "prod-secret"), "status"); got != "denied" {
		t.Fatalf("unknown user status = %q, want denied", got)
	}
}

// TestAuthCoreGymIntegration runs a Belay program against the AuthCore backend:
// login mints a Session, principal mints a Principal, logout revokes, and the
// next principal read is AuthError.denied. Nothing crashes.
func TestAuthCoreGymIntegration(t *testing.T) {
	decl := authCoreFixtureDecl(t)
	h, _ := authHarness(t, decl)

	src := `role Student

fn main(identity: IdentityCapability, session: Session<Guest>, out: PrintCapability) -> Int
{
  let checked = identity.verify("student@prod.belay", "prod-secret")
  let r = dispatch checked on Result {
    when ok(p) { identity.login(p) }
    when err(e) { Result.err(e) }
  }
  dispatch r on Result {
    when ok(s) {
      let p = identity.principal(s)
      let _ = out.print(p)
      let gone = identity.logout(s)
      let _ = out.print(gone)
      let again = identity.principal(s)
      let _ = out.print(again)
    }
    when err(e) {
      let _ = out.print(e)
    }
  }
  0
}
`
	prog := loadSource(t, src)
	var buf bytes.Buffer
	gym := NewGym(1, &buf)
	gym.SetForeignHarness(h)
	gym.SetIdentityCore(decl)
	if gym.IdentityBackend() != "auth_core (audited foreign)" {
		t.Fatalf("backend = %q, want auth_core", gym.IdentityBackend())
	}
	in := New(prog, gym, Options{})
	if _, err := in.RunEntry(); err != nil {
		t.Fatalf("run: %v", err)
	}
	out := buf.String()
	for _, want := range []string{
		"Result.ok(<principal Student>)",
		"Result.ok(())",
		"Result.err(AuthError.denied)",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}
}

// TestAuthCoreTamperedSessionIsADeniedValue constructs a Session with a
// tampered token and reads `principal`: the AuthCore backend answers with
// AuthError.denied, not an E_FOREIGN crash.
func TestAuthCoreTamperedSessionIsADeniedValue(t *testing.T) {
	decl := authCoreFixtureDecl(t)
	h, _ := authHarness(t, decl)
	gym := NewGym(1, nil)
	gym.SetForeignHarness(h)
	gym.SetIdentityCore(decl)
	cap := &gymCap{g: gym, kind: "identity"}
	v, err := cap.Call(nil, "principal", []Value{SessionValue{State: "Guest", Token: "v1.bogus.bogus"}}, 1, 1)
	if err != nil {
		t.Fatalf("tampered session crashed: %v", err)
	}
	enum, ok := v.(EnumValue)
	if !ok || enum.Case != "err" {
		t.Fatalf("principal(tampered) = %s, want Result.err", Render(v))
	}
	if got := Render(enum.Payload); got != "AuthError.denied" {
		t.Fatalf("tampered session = %s, want AuthError.denied", got)
	}
}

// TestAuthCoreEnvIsNotForwardedToSandboxedTier pins the issue-#1 boundary: the
// same explicit env is dropped for a sandboxed declaration.
func TestAuthCoreEnvIsNotForwardedToSandboxedTier(t *testing.T) {
	decl := &syntax.ForeignDecl{Name: "go.auth_core", Trusted: false}
	h := &Harness{Binaries: map[string]string{"go.auth_core": "/bin/true"}, Env: map[string]string{"BELAY_AUTH_KEY": "secret"}}
	lines := strings.Join(h.Records(decl), "\n")
	if strings.Contains(lines, "BELAY_AUTH_KEY") {
		t.Fatalf("sandboxed preamble exposed the env allowlist:\n%s", lines)
	}
	trusted := &syntax.ForeignDecl{Name: "go.auth_core", Trusted: true}
	lines = strings.Join(h.Records(trusted), "\n")
	if !strings.Contains(lines, "BELAY_AUTH_KEY") {
		t.Fatalf("trusted preamble should name the env allowlist:\n%s", lines)
	}
	if strings.Contains(lines, "secret") {
		t.Fatalf("preamble leaked an env value:\n%s", lines)
	}
}
