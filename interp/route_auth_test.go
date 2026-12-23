package interp

import (
	"strings"
	"testing"
)

// RUN-2 Phase 1: the socket transport's interp seam. The adapter resolves an
// opaque cookie to a live per-process session; these tests pin the store lookup
// and the harness-only Principal mint that the route binder consumes.

const routeAuthProgram = `rows Students {
  name: String
  value: Int
}

role Student

route POST /login public
  (session: Session<Guest>, email: Tainted<String>, secret: Tainted<String>,
   identity: IdentityCapability) -> Result<Session<R>, AuthError>
{
  let checked = identity.verify(email, secret)
  dispatch checked on Result {
    when ok(p) { identity.login(p) }
    when err(e) { Result.err(e) }
  }
}

route GET /student/:id/report
  (p: Principal<Student>, db: DbRead, id: Int) -> Result<Row, LookupError>
{
  db.row_for(p, id)
}
`

// liveSession logs the seeded user in through the gym (verify-then-login) and
// returns the stored SessionValue, exactly what ResolveSession will hand the
// adapter.
func liveSession(t *testing.T, g *Gym, email, secret string) SessionValue {
	t.Helper()
	checked := g.verify(email, secret)
	ce, ok := checked.(EnumValue)
	if !ok || ce.Type != baseResultType || ce.Case != "ok" {
		t.Fatalf("verify %s = %v, want Result.ok", email, checked)
	}
	p, ok := ce.Payload.(PrincipalValue)
	if !ok {
		t.Fatalf("verify payload = %T, want PrincipalValue", ce.Payload)
	}
	v := g.login(p)
	e, ok := v.(EnumValue)
	if !ok || e.Type != baseResultType || e.Case != "ok" {
		t.Fatalf("login %s = %v, want Result.ok", email, v)
	}
	s, ok := e.Payload.(SessionValue)
	if !ok {
		t.Fatalf("login payload = %T, want SessionValue", e.Payload)
	}
	return s
}

// TestResolveSessionLive pins the per-process store lookup: a freshly minted
// session resolves, and an unknown id is exactly a Guest request.
func TestResolveSessionLive(t *testing.T) {
	g := NewGym(1, nil)
	s := liveSession(t, g, "student@demo.belay", "demo-student")
	if s.ID == 0 || s.Role != "Student" {
		t.Fatalf("session = %+v, want a live Student id", s)
	}
	got, ok := g.ResolveSession(s.ID)
	if !ok {
		t.Fatalf("ResolveSession(%d) = false, want the live session", s.ID)
	}
	if got.User != "s1" || got.Role != "Student" {
		t.Fatalf("resolved = %+v, want s1/Student", got)
	}
	if _, ok := g.ResolveSession(s.ID + 1000); ok {
		t.Error("ResolveSession(unknown) = true, want false")
	}
	if _, ok := g.ResolveSession(0); ok {
		t.Error("ResolveSession(0) = true, want false (no session)")
	}
}

// TestResolveSessionExpiry pins the TTL check: the store lookup applies the
// session lifetime against the gym's logical clock, so an expired handle falls
// back to Guest exactly like a missing one.
func TestResolveSessionExpiry(t *testing.T) {
	g := NewGym(1, nil)
	g.SetSessionTTL(2000)
	s := liveSession(t, g, "student@demo.belay", "demo-student")
	if _, ok := g.ResolveSession(s.ID); !ok {
		t.Fatal("fresh session did not resolve")
	}
	// P7-B4a: expiry reads the harness request counter, not the program-
	// observable one, so advance reqSteps (what a served request does).
	g.reqSteps.Add(3) // the harness clock advances 1s per served request
	if _, ok := g.ResolveSession(s.ID); ok {
		t.Fatal("expired session resolved, want Guest (false)")
	}
}

// TestResolveSessionLogout pins the revocation path: logout deletes the server
// record, so the old handle stops resolving even though the cookie still names
// it. There is no stateless-cookie design (D-SESS).
func TestResolveSessionLogout(t *testing.T) {
	g := NewGym(1, nil)
	s := liveSession(t, g, "student@demo.belay", "demo-student")
	delete(g.sessions, s.ID)
	if _, ok := g.ResolveSession(s.ID); ok {
		t.Fatal("logged-out session resolved, want Guest (false)")
	}
}

// TestRunRouteAuthMintsPrincipalFromSession pins D-ROUTE over the socket: a
// route Principal is minted from the harness-resolved live session, and the
// resulting scope still enforces the IDOR invariant (another student's row is
// LookupError.missing, never a denial).
func TestRunRouteAuthMintsPrincipalFromSession(t *testing.T) {
	prog := loadInWorld(t, routeAuthProgram, "demo")
	g := NewGym(1, nil)
	s := liveSession(t, g, "student@demo.belay", "demo-student")
	auth := &RouteAuth{Session: &s}

	for _, tc := range []struct {
		id       string
		wantCase string
	}{
		{"1", "ok"},
		{"5", "err"}, // s2's row: the anti-oracle
	} {
		in := New(prog, g, Options{})
		v, err := in.RunRouteAuth("GET", "/student/:id/report", map[string]string{"id": tc.id}, auth)
		if err != nil {
			t.Fatalf("row %s: %v", tc.id, err)
		}
		if got, _ := resultOf(t, v); got != tc.wantCase {
			t.Fatalf("row %s = %s, want %s", tc.id, got, tc.wantCase)
		}
		if tc.wantCase == "err" && errCase(t, v) != "missing" {
			t.Fatalf("row %s error = %s, want LookupError.missing", tc.id, errCase(t, v))
		}
	}
}

// TestRunRouteAuthDeniesMissingOrWrongSession pins the belt: even if the
// adapter's preflight were bypassed, the binder refuses to fabricate a
// Principal. No session, and a session for the wrong role, both fail closed.
func TestRunRouteAuthDeniesMissingOrWrongSession(t *testing.T) {
	prog := loadInWorld(t, routeAuthProgram, "demo")
	g := NewGym(1, nil)

	in := New(prog, g, Options{})
	if _, err := in.RunRouteAuth("GET", "/student/:id/report", map[string]string{"id": "1"}, &RouteAuth{}); err == nil {
		t.Fatal("missing session minted a Principal, want a refusal")
	}

	teacher := liveSession(t, g, "teacher@demo.belay", "demo-teacher")
	in = New(prog, g, Options{})
	_, err := in.RunRouteAuth("GET", "/student/:id/report", map[string]string{"id": "1"}, &RouteAuth{Session: &teacher})
	if err == nil {
		t.Fatal("Teacher session minted a Student Principal, want a refusal")
	}
	if !strings.Contains(err.Msg, "not authorized") {
		t.Fatalf("message = %q, want the role refusal", err.Msg)
	}
}

// TestRunRouteAuthGuestSessionPlaceholder pins the session binder's socket
// face: a non-nil auth with no live cookie binds Guest (not the declared state
// placeholder used by the non-socket binder), so the login template still runs
// and any `identity.principal` read denies.
func TestRunRouteAuthGuestSessionPlaceholder(t *testing.T) {
	prog := loadInWorld(t, routeAuthProgram, "demo")
	g := NewGym(1, nil)
	in := New(prog, g, Options{})
	v, err := in.RunRouteAuth("POST", "/login", map[string]string{
		"email":  "student@demo.belay",
		"secret": "demo-student",
	}, &RouteAuth{})
	if err != nil {
		t.Fatalf("guest login: %v", err)
	}
	if got, _ := resultOf(t, v); got != "ok" {
		t.Fatalf("guest login = %s, want ok", got)
	}
}
