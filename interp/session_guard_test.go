package interp

// The session-store guard's concurrent pins (the concurrency arc I2, design
// §9.2 + ruling 3). ONE sync.RWMutex (sessionMu) guards the store and its mint
// counters — THE HOST-OWNS-MUTATION RULE's code face. These tests drive
// concurrent logins, resolutions, rotations, revocations, CSRF elevations, and
// logouts against one Gym and assert the invariants a shared serve depends on:
// no lost or duplicated mint, no torn record, no resurrection after a
// revocation or logout, and the two-phase ResolveSessionAuth staying correct —
// the fresh-record fast path a pure read, the maintenance writes converging.
// The race detector is the primary witness; the counters are the lost-update
// witness.

import (
	"fmt"
	"io"
	"sync"
	"sync/atomic"
	"testing"
)

// mintSessionFor logs one principal in on g and returns the live record.
func mintSessionFor(t *testing.T, g *Gym, role, user string) SessionValue {
	t.Helper()
	v := g.login(PrincipalValue{Role: role, User: user, Org: "sch1"})
	e, ok := v.(EnumValue)
	if !ok || e.Case != "ok" {
		t.Fatalf("login(%s/%s) = %v, want Result.ok", role, user, v)
	}
	s, ok := e.Payload.(SessionValue)
	if !ok {
		t.Fatalf("login payload = %T, want SessionValue", e.Payload)
	}
	return s
}

// TestSessionGuardConcurrentLoginsMintUniquely pins the mint counters under
// the guard: N concurrent logins mint N sessions with N DISTINCT ids and
// N distinct lineages — sessionNext and lineageNext never lose or duplicate an
// update, and the store holds exactly N internally-consistent records.
func TestSessionGuardConcurrentLoginsMintUniquely(t *testing.T) {
	g := NewGym(1, io.Discard)
	const n = 64
	ids := make(chan int64, n)
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			role, user := "Student", fmt.Sprintf("s%d", i)
			if i%2 == 0 {
				role, user = "Teacher", fmt.Sprintf("t%d", i)
			}
			s := mintSessionFor(t, g, role, user)
			if s.Role != role || s.User != user || s.Lineage == 0 {
				t.Errorf("login %d minted %+v, want %s/%s with a lineage", i, s, role, user)
				return
			}
			ids <- s.ID
		}(i)
	}
	wg.Wait()
	close(ids)

	seen := make(map[int64]bool, n)
	for id := range ids {
		if seen[id] {
			t.Fatalf("session id %d minted twice — a duplicated or lost update under the guard", id)
		}
		seen[id] = true
	}
	if len(seen) != n {
		t.Fatalf("minted %d distinct ids, want %d", len(seen), n)
	}
	g.sessionMu.RLock()
	defer g.sessionMu.RUnlock()
	if len(g.sessions) != n {
		t.Fatalf("store holds %d records, want %d", len(g.sessions), n)
	}
	if g.sessionNext != n {
		t.Fatalf("sessionNext = %d, want %d (no lost mint)", g.sessionNext, n)
	}
	if g.lineageNext != n {
		t.Fatalf("lineageNext = %d, want %d (no lost lineage)", g.lineageNext, n)
	}
	for _, s := range g.sessions {
		if s.Role == "" || s.User == "" || s.Lineage == 0 {
			t.Errorf("stored record %+v is torn", s)
		}
	}
}

// lineageLiveCount counts the live records one lineage holds right now — the
// test reads the guard's store directly (it is in-package and under the same
// RLock every resolver takes). Between rotations a lineage holds exactly one
// live record; after its revocation, zero. The revocation-won branch of the
// churn pin uses it to verify a denial is an honest, complete death.
func lineageLiveCount(g *Gym, lineage int64) int {
	g.sessionMu.RLock()
	defer g.sessionMu.RUnlock()
	n := 0
	for _, s := range g.sessions {
		if s.Lineage == lineage {
			n++
		}
	}
	return n
}

// TestSessionGuardConcurrentResolveRotateRevoke is the mixed-churn pin: for
// every session one goroutine rotates it four times while a concurrent wave
// revokes every other lineage. The pinned invariants: a rotation is atomic
// (the old id is unresolvable the instant rotation returns, and the new id
// carries the same lineage/holder); a lineage always holds exactly one live
// record, so each revocation kills exactly one; and the mint counters equal
// exactly the mints the run performed — no lost update anywhere.
//
// The test owns its ordering (the I5 diagnosis of the once-seen flake): the
// revocation wave targets every OTHER lineage, so a rotator of a targeted
// lineage can commit its rotation just before the revoker deletes the whole
// lineage — the OWASP all-descendants rule working as designed, the fresh
// descendant dying with it. "Rotation ok ⇒ the fresh id resolves" is
// therefore sound ONLY for the never-revoked lineages (they keep the strict
// pin below; nothing else deletes and the harness clock never moves, so no
// expiry delete can fire). A targeted lineage's rotator accepts either the
// fresh id resolving, or the revocation having won — verified honestly dead:
// the lineage holds ZERO live records under the guard, never a half-live one.
func TestSessionGuardConcurrentResolveRotateRevoke(t *testing.T) {
	g := NewGym(1, io.Discard)
	const n = 32
	ids := make([]int64, n)
	lineages := make([]int64, n)
	roles := make([]string, n)
	users := make([]string, n)
	for i := 0; i < n; i++ {
		role, user := "Student", fmt.Sprintf("s%d", i)
		if i%2 == 0 {
			role, user = "Teacher", fmt.Sprintf("t%d", i)
		}
		s := mintSessionFor(t, g, role, user)
		ids[i], lineages[i], roles[i], users[i] = s.ID, s.Lineage, role, user
	}

	var rotOK atomic.Int64
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			id := ids[i]
			for r := 0; r < 4; r++ {
				s, ok := g.RotateSession(id)
				if !ok {
					// A concurrent revocation may have killed this lineage
					// first; the id must be honestly dead, never half-live.
					if _, reason := g.ResolveSessionAuth(id); reason != "denied" {
						t.Errorf("rotation of %d failed but the id still resolves (%q)", id, reason)
					}
					return
				}
				rotOK.Add(1)
				if s.Lineage != lineages[i] || s.User != users[i] || s.Role != roles[i] {
					t.Errorf("rotated record drifted from %s/%s: %+v", roles[i], users[i], s)
					return
				}
				if i%2 == 1 {
					// This lineage is a revocation target: the revoker may
					// kill the fresh record between the rotation's commit and
					// this resolve — the all-descendants rule, not a guard
					// window. Either the fresh id resolves (the revocation
					// has not fired yet), or the revocation won and the
					// lineage is entirely gone: never half-live.
					live, reason := g.ResolveSessionAuth(s.ID)
					switch {
					case reason == "":
						if live.User != users[i] || live.Lineage != lineages[i] {
							t.Errorf("resolved %+v, want lineage %d holder %s", live, lineages[i], users[i])
							return
						}
						if _, reason := g.ResolveSessionAuth(id); reason != "denied" {
							t.Errorf("old id %d still resolves after rotation (%q)", id, reason)
							return
						}
					case reason == "denied":
						if n := lineageLiveCount(g, lineages[i]); n != 0 {
							t.Errorf("freshly rotated id %d denied but lineage %d holds %d live records — a half-live rotation", s.ID, lineages[i], n)
						}
						return
					default:
						t.Errorf("freshly rotated id %d resolved as %q (no clock moves in this test, so only live or denied is honest)", s.ID, reason)
						return
					}
				} else {
					// The never-revoked lineage keeps the strict pin: a
					// rotation that returned ok MUST have left a resolving
					// fresh id.
					live, reason := g.ResolveSessionAuth(s.ID)
					if reason != "" {
						t.Errorf("freshly rotated id %d does not resolve: %s", s.ID, reason)
						return
					}
					if live.User != users[i] || live.Lineage != lineages[i] {
						t.Errorf("resolved %+v, want lineage %d holder %s", live, lineages[i], users[i])
						return
					}
					// The old id died in the same locked section that minted
					// the new one: it can never resolve again.
					if _, reason := g.ResolveSessionAuth(id); reason != "denied" {
						t.Errorf("old id %d still resolves after rotation (%q)", id, reason)
						return
					}
				}
				id = s.ID
			}
		}(i)
	}
	// The concurrent revocation wave: every even-indexed lineage (index odd
	// in the 0-based arrays) dies while the others rotate underneath it.
	for i := 1; i < n; i += 2 {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			if got := g.revokeLineage(lineages[i]); got != 1 {
				t.Errorf("revokeLineage(%d) = %d, want exactly 1 (one live record per lineage at every instant)", lineages[i], got)
			}
		}(i)
	}
	wg.Wait()

	// The counters are the lost-update witness: one mint per login plus one
	// per successful rotation, exactly. Lineages came only from the logins.
	if got, want := g.sessionNext, int64(n)+rotOK.Load(); got != want {
		t.Fatalf("sessionNext = %d, want %d (%d logins + %d rotations; a lost or duplicated update)", got, want, n, rotOK.Load())
	}
	if got := g.lineageNext; got != int64(n) {
		t.Fatalf("lineageNext = %d, want %d", got, n)
	}

	// The store holds exactly the unrevoked lineages' latest records, each
	// internally consistent and resolving under the guard.
	g.sessionMu.RLock()
	if len(g.sessions) != n/2 {
		t.Errorf("store holds %d records, want %d (the unrevoked lineages)", len(g.sessions), n/2)
	}
	survivors := make(map[int64]SessionValue, n/2)
	for id, s := range g.sessions {
		if s.Lineage%2 == 0 {
			t.Errorf("revoked lineage %d still has record %d", s.Lineage, id)
			continue
		}
		if s.Role == "" || s.User == "" {
			t.Errorf("surviving record %d is torn: %+v", id, s)
		}
		if _, dup := survivors[s.Lineage]; dup {
			t.Errorf("lineage %d has two live records — a rotation lost its delete", s.Lineage)
		}
		survivors[s.Lineage] = s
	}
	g.sessionMu.RUnlock()
	if len(survivors) != n/2 {
		t.Fatalf("store holds %d survivor lineages, want %d", len(survivors), n/2)
	}

	// The holder sweep ends the run: every remaining record dies by holder,
	// the empty-user guard refuses to sweep nothing, and the store empties.
	total := 0
	for _, s := range survivors {
		if got := g.revokeAllForHolder(s.User, s.Role); got != 1 {
			t.Errorf("revokeAllForHolder(%s, %s) = %d, want 1", s.User, s.Role, got)
		}
		total++
	}
	if got := g.revokeAllForHolder("", "Student"); got != 0 {
		t.Errorf("revokeAllForHolder with no user revoked %d, want 0", got)
	}
	if total != n/2 {
		t.Fatalf("holder sweep touched %d holders, want %d", total, n/2)
	}
	g.sessionMu.RLock()
	empty := len(g.sessions)
	g.sessionMu.RUnlock()
	if empty != 0 {
		t.Fatalf("store still holds %d records after the full sweep", empty)
	}
}

// TestSessionGuardConcurrentResolveRefreshStaysLive pins the two-phase
// ResolveSessionAuth under a moving harness clock: resolvers hammer one live
// session while AdvanceRequestClock advances reqSteps concurrently, so some
// resolves take the fresh-record fast path (a pure read under RLock) and some
// escalate to the sliding refresh write. The session must stay live, its
// identity bytes never drift, its absolute cap never move, and — once the
// clock settles — the idle window converges to exactly now+idleTTL.
func TestSessionGuardConcurrentResolveRefreshStaysLive(t *testing.T) {
	g := NewGym(1, io.Discard)
	s := mintSessionFor(t, g, "Student", "s1")
	if s.IdleExpiresAt != s.CreatedAt+DefaultSessionIdleTTLMillis {
		t.Fatalf("mint idle window = %d, want CreatedAt+idleTTL = %d", s.IdleExpiresAt, s.CreatedAt+DefaultSessionIdleTTLMillis)
	}

	// Phase A: the clock is unmoved, so every resolve is the fresh fast path.
	// Heavy concurrent reads share the read lock and change nothing.
	var wg sync.WaitGroup
	const resolvers = 32
	const rounds = 50
	for i := 0; i < resolvers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for r := 0; r < rounds; r++ {
				got, reason := g.ResolveSessionAuth(s.ID)
				if reason != "" {
					t.Errorf("fresh resolve failed: %s", reason)
					return
				}
				if got.User != "s1" || got.Role != "Student" || got.Lineage != s.Lineage {
					t.Errorf("resolve drifted: %+v", got)
					return
				}
				if got.IdleExpiresAt != s.IdleExpiresAt || got.ExpiresAt != s.ExpiresAt {
					t.Errorf("unmoved clock mutated the record: %+v -> %+v", s, got)
					return
				}
			}
		}()
	}
	wg.Wait()

	// Phase B: the harness clock advances concurrently with the resolves.
	// Escalation happens for real; the refresh write converges and the
	// absolute cap is untouched.
	const steps = 200
	done := make(chan struct{})
	var advWg sync.WaitGroup
	advWg.Add(1)
	go func() {
		defer advWg.Done()
		for i := 0; i < steps; i++ {
			g.AdvanceRequestClock()
		}
		close(done)
	}()
	for i := 0; i < resolvers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-done:
					return
				default:
				}
				got, reason := g.ResolveSessionAuth(s.ID)
				if reason != "" {
					t.Errorf("resolve during clock advance failed: %s", reason)
					return
				}
				if got.User != "s1" || got.Role != "Student" {
					t.Errorf("resolve drifted during advance: %+v", got)
					return
				}
				if got.ExpiresAt != s.ExpiresAt {
					t.Errorf("the absolute cap moved: %d -> %d", s.ExpiresAt, got.ExpiresAt)
					return
				}
				if got.IdleExpiresAt < s.IdleExpiresAt {
					t.Errorf("the idle window slid backwards: %d -> %d", s.IdleExpiresAt, got.IdleExpiresAt)
					return
				}
			}
		}()
	}
	advWg.Wait()
	wg.Wait()

	// Converged: one settled resolve refreshes the idle window to exactly
	// now+idleTTL and the session is live (the default 12 h absolute cap
	// never fired across 200 logical seconds).
	got, reason := g.ResolveSessionAuth(s.ID)
	if reason != "" {
		t.Fatalf("settled resolve failed: %s", reason)
	}
	if want := g.nowMillis() + DefaultSessionIdleTTLMillis; got.IdleExpiresAt != want {
		t.Fatalf("settled idle window = %d, want exactly now+idleTTL = %d", got.IdleExpiresAt, want)
	}
	if got.ExpiresAt != s.ExpiresAt {
		t.Fatalf("absolute cap drifted: %d -> %d", s.ExpiresAt, got.ExpiresAt)
	}
}

// TestSessionGuardLogoutNeverResurrects pins the delete rule over the real
// capability seam: concurrent logouts and concurrent resolves race, and once
// the store no longer holds the record it can never come back — a resolve of
// a dead id is denied, never a stale phase-1 copy written back to life.
func TestSessionGuardLogoutNeverResurrects(t *testing.T) {
	g := NewGym(1, io.Discard)
	s := mintSessionFor(t, g, "Student", "s1")
	idCap := &gymCap{g: g, kind: "identity"}

	var wg sync.WaitGroup
	const workers = 32
	// Concurrent resolves of the live record: every one is live and byte-
	// identical to the mint, because the clock is unmoved and nothing writes.
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for r := 0; r < 50; r++ {
				got, reason := g.ResolveSessionAuth(s.ID)
				if reason != "" {
					t.Errorf("live resolve failed before logout: %s", reason)
					return
				}
				if got.User != "s1" || got.IdleExpiresAt != s.IdleExpiresAt {
					t.Errorf("resolve drifted before logout: %+v", got)
					return
				}
			}
		}()
	}
	wg.Wait()

	// The logout wave: 32 concurrent logouts (idempotent deletes under the
	// guard) racing 32 resolvers. A resolver's answer is live-or-denied, and
	// whatever it is, it never puts the record back.
	var once sync.Once
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for r := 0; r < 20; r++ {
				got, reason := g.ResolveSessionAuth(s.ID)
				if reason != "" && reason != "denied" {
					t.Errorf("resolve after logout wave = %q, want live or denied", reason)
					return
				}
				if reason == "" && (got.User != "s1" || got.IdleExpiresAt != s.IdleExpiresAt) {
					t.Errorf("resolve drifted during logout wave: %+v", got)
					return
				}
			}
		}()
		wg.Add(1)
		go func() {
			defer wg.Done()
			once.Do(func() {}) // every goroutine logs out; the delete is idempotent
			v, err := idCap.Call(nil, "logout", []Value{s}, 1, 1)
			if err != nil {
				t.Errorf("logout call: %v", err)
				return
			}
			e, ok := v.(EnumValue)
			if !ok || e.Case != "ok" {
				t.Errorf("logout = %v, want ok", v)
			}
		}()
	}
	wg.Wait()

	// Settled: the record is gone and stays gone.
	if _, reason := g.ResolveSessionAuth(s.ID); reason != "denied" {
		t.Fatalf("logged-out id resolves as %q, want denied (resurrection)", reason)
	}
	g.sessionMu.RLock()
	present := len(g.sessions)
	g.sessionMu.RUnlock()
	if present != 0 {
		t.Fatalf("store holds %d records after logout, want 0", present)
	}
}

// TestSessionGuardConcurrentCSRFConverges pins the elevation write: many
// concurrent verify_csrf calls upgrade the SAME record's state/write bits
// while resolvers read it. Every elevation succeeds, the record converges to
// the elevated value (no lost or torn write), and the session stays live.
func TestSessionGuardConcurrentCSRFConverges(t *testing.T) {
	g := NewGym(1, io.Discard)
	s := mintSessionFor(t, g, "Student", "s1")
	idCap := &gymCap{g: g, kind: "identity"}

	var wg sync.WaitGroup
	const workers = 32
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for r := 0; r < 25; r++ {
				v, err := idCap.Call(nil, "verify_csrf", []Value{s, StringValue("demo-csrf-s1")}, 1, 1)
				if err != nil {
					t.Errorf("verify_csrf call: %v", err)
					return
				}
				e, ok := v.(EnumValue)
				if !ok || e.Case != "ok" {
					t.Errorf("verify_csrf = %v, want ok", v)
					return
				}
				up, ok := e.Payload.(SessionValue)
				if !ok {
					t.Errorf("verify_csrf payload = %T, want SessionValue", e.Payload)
					return
				}
				if !up.Write || up.State != "Student" || up.User != "s1" {
					t.Errorf("elevation drifted: %+v", up)
					return
				}
			}
		}()
		wg.Add(1)
		go func() {
			defer wg.Done()
			for r := 0; r < 25; r++ {
				got, reason := g.ResolveSessionAuth(s.ID)
				if reason != "" {
					t.Errorf("resolve during CSRF wave failed: %s", reason)
					return
				}
				if got.User != "s1" || got.Role != "Student" || got.Lineage != s.Lineage {
					t.Errorf("resolve drifted during CSRF wave: %+v", got)
					return
				}
			}
		}()
	}
	wg.Wait()

	// Converged: the record is elevated exactly once worth of bits and live.
	got, reason := g.ResolveSessionAuth(s.ID)
	if reason != "" {
		t.Fatalf("settled resolve failed: %s", reason)
	}
	if !got.Write || got.State != "Student" {
		t.Fatalf("settled record = %+v, want the elevated Write/State", got)
	}
	if got.ExpiresAt != s.ExpiresAt || got.CreatedAt != s.CreatedAt || got.Lineage != s.Lineage {
		t.Fatalf("elevation rewrote identity fields: %+v -> %+v", s, got)
	}
}
