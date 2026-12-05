package interp

import (
	"io"
	"strings"
	"testing"
)

func loginStudent(t *testing.T, g *Gym) SessionValue {
	t.Helper()
	checked := g.verify("student@demo.belay", "demo-student")
	ce, ok := checked.(EnumValue)
	if !ok || ce.Case != "ok" {
		t.Fatalf("verify = %v, want Result.ok", checked)
	}
	p, ok := ce.Payload.(PrincipalValue)
	if !ok {
		t.Fatalf("verify payload = %T, want PrincipalValue", ce.Payload)
	}
	v := g.login(p)
	e, ok := v.(EnumValue)
	if !ok || e.Case != "ok" {
		t.Fatalf("login = %v, want Result.ok", v)
	}
	s, ok := e.Payload.(SessionValue)
	if !ok {
		t.Fatalf("login payload = %T, want SessionValue", e.Payload)
	}
	return s
}

// AP-1: the mint carries the record — lineage, created/idle/absolute timestamps.
func TestSessionRecordMinted(t *testing.T) {
	g := NewGym(1, io.Discard)
	g.SetSessionIdleTTL(2000)
	g.SetSessionTTL(5000)
	s := loginStudent(t, g)
	if s.Lineage == 0 {
		t.Fatal("lineage was not minted")
	}
	if s.CreatedAt != g.nowMillis() {
		t.Fatalf("CreatedAt = %d, want now %d", s.CreatedAt, g.nowMillis())
	}
	if s.IdleExpiresAt != s.CreatedAt+2000 {
		t.Fatalf("IdleExpiresAt = %d, want created+2000", s.IdleExpiresAt)
	}
	if s.ExpiresAt != s.CreatedAt+5000 {
		t.Fatalf("ExpiresAt = %d, want created+5000", s.ExpiresAt)
	}
	resolved, reason := g.ResolveSessionAuth(s.ID)
	if reason != "" {
		t.Fatalf("live resolve = %q, want live", reason)
	}
	if resolved.Lineage != s.Lineage || resolved.CreatedAt != s.CreatedAt {
		t.Fatalf("resolve lost the record: %+v", resolved)
	}
}

// AP-1: the idle TTL expires a session well before its absolute TTL (the
// logical clock advances deterministically).
func TestSessionIdleExpiry(t *testing.T) {
	g := NewGym(1, io.Discard)
	g.SetSessionIdleTTL(2000)
	g.SetSessionTTL(5000)
	s := loginStudent(t, g)
	// 3 logical steps = 3000 ms > idle 2000, < absolute 5000.
	g.AdvanceRequestClock()
	g.AdvanceRequestClock()
	g.AdvanceRequestClock()
	if _, reason := g.ResolveSessionAuth(s.ID); reason != "expired" {
		t.Fatalf("idle-expired resolve = %q, want expired", reason)
	}
}

// AP-1: the absolute TTL expires even when the idle window is wide.
func TestSessionAbsoluteExpiry(t *testing.T) {
	g := NewGym(1, io.Discard)
	g.SetSessionIdleTTL(1 << 40) // wide idle
	g.SetSessionTTL(5000)
	s := loginStudent(t, g)
	for i := 0; i < 6; i++ { // 6000 ms > absolute 5000
		g.AdvanceRequestClock()
	}
	if _, reason := g.ResolveSessionAuth(s.ID); reason != "expired" {
		t.Fatalf("absolute-expired resolve = %q, want expired", reason)
	}
}

// AP-1: activity refreshes the idle window; the absolute cap never moves.
func TestSessionIdleRefresh(t *testing.T) {
	g := NewGym(1, io.Discard)
	g.SetSessionIdleTTL(2000)
	g.SetSessionTTL(100000)
	s := loginStudent(t, g)
	// Advance just under idle, resolve (refresh), then advance under idle again:
	// without the refresh the second resolve would be expired.
	g.AdvanceRequestClock() // 1000
	if _, reason := g.ResolveSessionAuth(s.ID); reason != "" {
		t.Fatalf("first resolve = %q", reason)
	}
	g.AdvanceRequestClock() // 2000 (idle refreshed to 1000+2000=3000)
	if _, reason := g.ResolveSessionAuth(s.ID); reason != "" {
		t.Fatalf("refreshed resolve = %q, want live", reason)
	}
}

// AP-1: revoke (single) makes the id resolve denied, not expired.
func TestSessionRevoke(t *testing.T) {
	g := NewGym(1, io.Discard)
	s := loginStudent(t, g)
	delete(g.sessions, s.ID)
	if _, reason := g.ResolveSessionAuth(s.ID); reason != "denied" {
		t.Fatalf("revoked resolve = %q, want denied", reason)
	}
}

// AP-1: the token/handle is not displayable — Render shows an opaque form.
func TestSessionAntiOracleRender(t *testing.T) {
	g := NewGym(1, io.Discard)
	s := loginStudent(t, g)
	got := Render(s)
	if !strings.HasPrefix(got, "<session ") {
		t.Fatalf("Render(session) = %q, want the opaque `<session ...>` form", got)
	}
	if strings.Contains(got, "s1") || strings.Contains(got, "token") {
		t.Fatalf("Render(session) leaked the handle: %q", got)
	}
}

// AP-1: the gym is deterministic — two runs mint the same id/lineage/created.
func TestSessionGymDeterminism(t *testing.T) {
	a := loginStudent(t, NewGym(7, io.Discard))
	b := loginStudent(t, NewGym(7, io.Discard))
	if a.ID != b.ID || a.Lineage != b.Lineage || a.CreatedAt != b.CreatedAt {
		t.Fatalf("two runs diverged: %+v vs %+v", a, b)
	}
}
