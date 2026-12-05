package interp

import (
	"io"
	"testing"
)

// AP-2b: the kernel does not know passwords. `Gym.login` mints for a VERIFIED
// principal — it takes no credentials and performs no lookup; the route body
// checks the credential (identity.verify, or its own db+hash) and passes the
// Principal. This test proves the mint carries the principal's identity and
// that a session minted this way resolves in the store.
func TestGymLoginMintsFromPrincipal(t *testing.T) {
	g := NewGym(1, io.Discard)

	// A Principal the gym never saw a credential for still mints a session: the
	// authority being exercised is the session store, not credential authority.
	p := PrincipalValue{Role: "Teacher", User: "t1", School: "sch1"}
	v := g.login(p)
	e, ok := v.(EnumValue)
	if !ok || e.Case != "ok" {
		t.Fatalf("login(principal) = %v, want Result.ok", v)
	}
	s, ok := e.Payload.(SessionValue)
	if !ok {
		t.Fatalf("login payload = %T, want SessionValue", e.Payload)
	}
	if s.Role != "Teacher" || s.User != "t1" {
		t.Fatalf("session = %+v, want Teacher/t1 from the principal", s)
	}
	if s.Lineage == 0 {
		t.Fatal("lineage was not minted")
	}

	got, ok := g.ResolveSession(s.ID)
	if !ok {
		t.Fatalf("ResolveSession(%d) = false, want the freshly minted session", s.ID)
	}
	if got.Role != "Teacher" || got.User != "t1" {
		t.Fatalf("resolved = %+v, want Teacher/t1", got)
	}
}

// TestGymLoginIgnoresSeededCredentials pins the contract change: login no longer
// consults the seeded user table. The seeded table serves only `verify` now, so
// login's argument list is a Principal and carries no secret.
func TestGymLoginIgnoresSeededCredentials(t *testing.T) {
	g := NewGym(1, io.Discard)

	// The seeded verify check is the credential door; login is the mint door.
	if v := g.verify("student@demo.belay", "demo-student"); !resultIsOK(v) {
		t.Fatalf("verify(seeded) = %v, want ok", v)
	}
	if v := g.verify("student@demo.belay", "wrong"); resultIsOK(v) {
		t.Fatalf("verify(wrong) = %v, want denied (the negative control)", v)
	}

	// Login mints for a bare principal with no credential at all, proving the
	// seeded check is not re-run inside login.
	v := g.login(PrincipalValue{Role: "Student", User: "s1"})
	if !resultIsOK(v) {
		t.Fatalf("login(principal) = %v, want ok", v)
	}
}

func resultIsOK(v Value) bool {
	e, ok := v.(EnumValue)
	return ok && e.Case == "ok"
}
