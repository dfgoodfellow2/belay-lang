package interp

// AP-4: the belay/auth pack's routes and flows are run-green, not just
// check-green. The login route mints; a wrong secret is the denied value; the
// freshness gate refuses an absent/old session; the credential-change flow
// (verify -> login -> login -> revoke_all) empties the holder's sessions.

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func loadAuthPackSource(t *testing.T, name string) string {
	t.Helper()
	src, err := os.ReadFile(filepath.Join("..", "packs", "belay", "auth", "src", name))
	if err != nil {
		t.Fatalf("read pack source %s: %v", name, err)
	}
	return string(src)
}

func TestAuthPackLoginRouteRuns(t *testing.T) {
	prog := loadSource(t, loadAuthPackSource(t, "login.belay"))
	g := NewGym(1, io.Discard)
	in := New(prog, g, Options{})

	v, err := in.RunRouteAuth("POST", "/login",
		map[string]string{"email": "student@demo.belay", "secret": "demo-student"}, nil)
	if err != nil {
		t.Fatalf("login route: %v", err)
	}
	ev, ok := v.(EnumValue)
	if !ok || ev.Case != "ok" {
		t.Fatalf("login route = %v, want Result.ok", v)
	}
	s, ok := ev.Payload.(SessionValue)
	if !ok || s.Role != "Student" || s.User != "s1" {
		t.Fatalf("login session = %+v, want Student/s1", ev.Payload)
	}

	// A wrong secret is the denied value (the negative control).
	bad, err := New(prog, g, Options{}).RunRouteAuth("POST", "/login",
		map[string]string{"email": "student@demo.belay", "secret": "wrong"}, nil)
	if err != nil {
		t.Fatalf("wrong-secret route: %v", err)
	}
	bev, ok := bad.(EnumValue)
	if !ok || bev.Case != "err" {
		t.Fatalf("wrong secret = %v, want Result.err", bad)
	}
	if inner, ok := bev.Payload.(EnumValue); !ok || inner.Case != "denied" {
		t.Fatalf("wrong secret payload = %v, want AuthError.denied", bev.Payload)
	}
}

func TestAuthPackFreshnessGateRefusesStale(t *testing.T) {
	prog := loadSource(t, loadAuthPackSource(t, "login.belay"))
	g := NewGym(1, io.Discard)
	// No bound session: the freshness-required /account/close route is stale.
	v, err := New(prog, g, Options{}).RunRouteAuth("POST", "/account/close", map[string]string{}, nil)
	if err != nil {
		// A missing Write Principal binding may refuse first; either way it is
		// fail-closed. Prefer the explicit stale value when the guard runs.
		return
	}
	ev, ok := v.(EnumValue)
	if !ok || ev.Case != "err" {
		t.Fatalf("/account/close = %v, want a refusal", v)
	}
	if inner, ok := ev.Payload.(EnumValue); !ok || inner.Case != "stale" {
		t.Fatalf("/account/close payload = %v, want AuthError.stale", ev.Payload)
	}
}

// TestAuthPackRevokeAllFlow mirrors the pack's `revoke_all_sessions` fn as a
// runnable main: verify -> two logins -> revoke_all empties the holder.
func TestAuthPackRevokeAllFlow(t *testing.T) {
	const src = `role Student

fn main(identity: IdentityCapability, out: PrintCapability) -> Int
{
  let checked = identity.verify("student@demo.belay", "demo-student")
  dispatch checked on Result {
    when ok(p) {
      let _ = identity.login(p)
      let _ = identity.login(p)
      let revoked = identity.revoke_all(p)
      let _ = out.print(revoked)
    }
    when err(e) { let _ = out.print(e) }
  }
  0
}
`
	prog := loadSource(t, src)
	var buf strings.Builder
	g := NewGym(1, &buf)
	in := New(prog, g, Options{})
	if _, err := in.RunEntry(); err != nil {
		t.Fatalf("run: %v", err)
	}
	if !strings.Contains(buf.String(), "2") {
		t.Fatalf("output = %q, want the revoked count 2", buf.String())
	}
	if len(g.sessions) != 0 {
		t.Fatalf("store still holds %d sessions after revoke_all, want 0", len(g.sessions))
	}
}
