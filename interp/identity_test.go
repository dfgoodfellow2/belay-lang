package interp

import (
	"bytes"
	"strings"
	"testing"
)

const loginProgram = `role Student

fn main(identity: IdentityCapability, session: Session<Guest>, out: PrintCapability) -> Int
{
  let checked = identity.verify("student@demo.belay", "demo-student")
  let r = dispatch checked on Result {
    when ok(p) { identity.login(p) }
    when err(e) { Result.err(e) }
  }
  let _ = out.print(r)
  0
}
`

// TestSeededLoginIsDeterministic pins the gym's fixed-user flow: two runs with
// the same seed print the same authenticated session. The credential is a
// documented test credential, and the session id is deterministic per run.
func TestSeededLoginIsDeterministic(t *testing.T) {
	a := runSource(t, loginProgram, 7, Options{})
	b := runSource(t, loginProgram, 7, Options{})
	if a.err != nil || b.err != nil {
		t.Fatalf("errors = %v / %v", a.err, b.err)
	}
	if a.out != b.out {
		t.Fatalf("runs diverged:\n%s\n%s", a.out, b.out)
	}
	if !strings.Contains(a.out, "Result.ok(<session Student>)") {
		t.Fatalf("output = %q, want an authenticated session", a.out)
	}
}

// TestSeededLoginWrongSecretIsAValue pins rule 10: a wrong credential is
// Result.err(AuthError.denied), never a crash and never an account oracle.
func TestSeededLoginWrongSecretIsAValue(t *testing.T) {
	src := strings.Replace(loginProgram, "demo-student", "demo-wrong", 1)
	res := runSource(t, src, 1, Options{})
	if res.err != nil {
		t.Fatalf("wrong secret crashed: %v", res.err)
	}
	if !strings.Contains(res.out, "Result.err(AuthError.denied)") {
		t.Fatalf("output = %q, want AuthError.denied", res.out)
	}

	unknown := strings.Replace(loginProgram, "student@demo.belay", "ghost@demo.belay", 1)
	res = runSource(t, unknown, 1, Options{})
	if res.err != nil {
		t.Fatalf("unknown user crashed: %v", res.err)
	}
	if !strings.Contains(res.out, "Result.err(AuthError.denied)") {
		t.Fatalf("unknown user = %q, want the same denied value (no oracle)", res.out)
	}
}

// TestLogoutInvalidatesSession pins the server-side store: after logout,
// current-identity (`principal`) fails closed with denied.
func TestLogoutInvalidatesSession(t *testing.T) {
	src := `role Student

fn main(identity: IdentityCapability, session: Session<Guest>, out: PrintCapability) -> Int
{
  let checked = identity.verify("student@demo.belay", "demo-student")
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
	res := runSource(t, src, 1, Options{})
	if res.err != nil {
		t.Fatalf("logout program error: %v", res.err)
	}
	for _, want := range []string{
		"Result.ok(<principal Student>)",
		"Result.ok(())",
		"Result.err(AuthError.denied)",
	} {
		if !strings.Contains(res.out, want) {
			t.Errorf("output missing %q:\n%s", want, res.out)
		}
	}
}

// TestHarnessAsIsLoudAndAudited pins the `--as` contract at the gym layer: the
// banner names the seeded user and scope, and the delegation is an audit event
// with `delegated_by: .test_harness`.
func TestHarnessAsIsLoudAndAudited(t *testing.T) {
	g := NewGym(1, nil)
	g.SetAsRole("Teacher", "t1")
	banner := g.IdentityBanner("Teacher")
	if banner != "identity: t1 (Teacher, scope School(sch1))" {
		t.Fatalf("banner = %q", banner)
	}
	entries := g.AuditEntries()
	if len(entries) != 1 {
		t.Fatalf("audit entries = %d, want the delegation event", len(entries))
	}
	event, _ := entries[0].Event.(StringValue)
	if !strings.Contains(string(event), "delegated_by: .test_harness") || !strings.Contains(string(event), "Teacher") {
		t.Fatalf("audit event = %q, want the delegated identity", event)
	}
}

// TestHarnessAsOverridesAnnotation pins the binder precedence: `--as` wins over
// the parameter's annotation, and without it the annotation is the fallback.
func TestHarnessAsOverridesAnnotation(t *testing.T) {
	src := `role Student

fn main(p: Principal<Student>, out: PrintCapability) -> Int
{
  let _ = out.print(p)
  0
}
`
	program := func(asRole string) string {
		prog := loadSource(t, src)
		var buf bytes.Buffer
		gym := NewGym(1, &buf)
		if asRole != "" {
			gym.SetAsRole(asRole, "a1")
		}
		in := New(prog, gym, Options{})
		if _, err := in.RunEntry(); err != nil {
			t.Fatalf("run: %v", err)
		}
		return buf.String()
	}
	if got := program("Admin"); !strings.Contains(got, "<principal Admin>") {
		t.Fatalf("--as Admin output = %q, want the override", got)
	}
	if got := program(""); !strings.Contains(got, "<principal Student>") {
		t.Fatalf("annotation fallback output = %q, want Student", got)
	}
}
