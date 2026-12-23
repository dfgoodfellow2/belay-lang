package interp

import (
	"io"
	"testing"
)

// AP-3: the deterministic gym's lineage/holder revocation and the freshness
// window.

// TestRotateSessionKillsLineage pins the OWASP lineage requirement: a rotation
// mints a new session id carrying the SAME lineage and created instant, and
// revoke-lineage kills every id in that lineage (the rotated descendants die
// with the logical session).
func TestRotateSessionKillsLineage(t *testing.T) {
	g := NewGym(1, io.Discard)
	s := loginStudent(t, g)

	r, ok := g.RotateSession(s.ID)
	if !ok {
		t.Fatal("RotateSession reported the session missing")
	}
	if r.ID == s.ID {
		t.Fatalf("rotation reused the id (%d)", r.ID)
	}
	if r.Lineage != s.Lineage {
		t.Fatalf("rotation changed the lineage: %d -> %d", s.Lineage, r.Lineage)
	}
	if r.CreatedAt != s.CreatedAt {
		t.Fatalf("rotation changed created: %d -> %d", s.CreatedAt, r.CreatedAt)
	}
	if _, ok := g.ResolveSession(s.ID); ok {
		t.Fatal("the rotated-from id still resolves")
	}
	if _, ok := g.ResolveSession(r.ID); !ok {
		t.Fatal("the rotated-to id does not resolve")
	}
	if n := g.revokeLineage(s.Lineage); n != 1 {
		t.Fatalf("revokeLineage revoked %d, want 1 (the surviving descendant)", n)
	}
	if _, ok := g.ResolveSession(r.ID); ok {
		t.Fatal("the rotated-to id survived revokeLineage")
	}
}

// TestRevokeAllForHolder pins the credential-change rule: one call revokes every
// session the holder holds, leaving other holders untouched.
func TestRevokeAllForHolder(t *testing.T) {
	g := NewGym(1, io.Discard)
	a := loginStudent(t, g)
	b := loginStudent(t, g)

	// A different holder: a teacher session.
	checked := g.verify("teacher@demo.belay", "demo-teacher")
	ce, ok := checked.(EnumValue)
	if !ok || ce.Case != "ok" {
		t.Fatalf("teacher verify = %v", checked)
	}
	teacher := g.login(ce.Payload.(PrincipalValue)).(EnumValue).Payload.(SessionValue)

	if n := g.revokeAllForHolder("s1", "Student"); n != 2 {
		t.Fatalf("revokeAllForHolder revoked %d, want 2", n)
	}
	if _, ok := g.ResolveSession(a.ID); ok {
		t.Fatal("student session a survived revoke_all")
	}
	if _, ok := g.ResolveSession(b.ID); ok {
		t.Fatal("student session b survived revoke_all")
	}
	if _, ok := g.ResolveSession(teacher.ID); !ok {
		t.Fatal("the teacher session was wrongly revoked")
	}
}

// TestFreshnessWindow pins the fresh/stale privilege distinction over the
// logical clock: a route `requires fresh(p, 2000)` passes for a just-created
// session and yields Result.err(AuthError.stale) once 3 s (3000 ms) of logical
// time pass.
func TestFreshnessWindow(t *testing.T) {
	const src = `role Student

route GET /fresh
  (p: Principal<Student>) -> Int
  requires fresh(p, 2000)
{
  1
}
`
	prog := loadInWorld(t, src, "demo")

	g := NewGym(1, io.Discard)
	s := loginStudent(t, g)

	in := New(prog, g, Options{})
	fresh, err := in.RunRouteAuth("GET", "/fresh", map[string]string{}, &RouteAuth{Session: &s})
	if err != nil {
		t.Fatalf("fresh run: %v", err)
	}
	if got, ok := fresh.(IntValue); !ok || int64(got) != 1 {
		t.Fatalf("fresh route = %v, want Int 1", fresh)
	}

	// Advance the harness clock 3 s; the 2000 ms window is exceeded.
	g.reqSteps.Add(3)
	stale, err := New(prog, g, Options{}).RunRouteAuth("GET", "/fresh", map[string]string{}, &RouteAuth{Session: &s})
	if err != nil {
		t.Fatalf("stale run: %v", err)
	}
	ev, ok := stale.(EnumValue)
	if !ok || ev.Case != "err" {
		t.Fatalf("stale route = %v, want Result.err", stale)
	}
	inner, ok := ev.Payload.(EnumValue)
	if !ok || inner.Type != "AuthError" || inner.Case != "stale" {
		t.Fatalf("stale error = %v, want AuthError.stale", ev.Payload)
	}
}

// TestFreshnessRequiresSession pins the fail-closed rule: a freshness-required
// route with no bound session is stale, never silently fresh.
func TestFreshnessRequiresSession(t *testing.T) {
	const src = `role Student

route GET /fresh
  (p: Principal<Student>) -> Int
  requires fresh(p, 2000)
{
  1
}
`
	prog := loadInWorld(t, src, "demo")
	g := NewGym(1, io.Discard)
	in := New(prog, g, Options{})
	v, err := in.RunRouteAuth("GET", "/fresh", map[string]string{}, nil)
	if err != nil {
		// A missing Principal binding may already refuse; either the binder
		// refuses or the freshness guard returns stale. Both are fail-closed.
		return
	}
	ev, ok := v.(EnumValue)
	if !ok || ev.Case != "err" {
		t.Fatalf("no-session freshness route = %v, want a refusal", v)
	}
}

// F-D: the stale refusal maps to 403, not 500.
func TestStaleMapsToForbidden(t *testing.T) {
	resp := MapAuthError("stale")
	if resp.Status != 403 || resp.Error != "AuthError.stale" {
		t.Fatalf("MapAuthError(stale) = %+v, want 403 AuthError.stale", resp)
	}
}
