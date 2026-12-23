package interp

import (
	"crypto/subtle"
	"strings"

	belayerr "github.com/belay-lang/belay/errors"
	"github.com/belay-lang/belay/syntax"
)

// The M36a gym identity tier. It implements the Identity interface with a
// FIXED, documented user table. The secrets are test credentials, not secrets:
// the point is the flow (login -> session -> Principal -> scope), not the
// crypto, which is the production tier's audited foreign (M36c).
//
// Determinism: the table is constant (not seed-derived), and session ids come
// from a per-run monotonic counter, so two runs of the same program with the
// same seed observe the same identities and the same session handles. `--seed`
// changes the database rows and the random stream, never the user table.

// SeedUser is one fixed demo account.
type SeedUser struct {
	ID     string
	Email  string
	Secret string
	// DeviceSecret is the long-lived remember-device credential (F-A-1): a
	// SEPARATE secret from the login password (the OWASP separate-credential
	// refinement). `identity.bind` checks THIS, never the email. A real app
	// provisions it in its own device-enrollment flow; the gym seeds it.
	DeviceSecret string
	Role         string
	Scope        string
}

// SeededUsers returns the fixed demo user table in declaration order. The
// returned slice is a fresh copy so a caller cannot mutate the gym's table.
func SeededUsers() []SeedUser {
	return []SeedUser{
		{ID: "s1", Email: "student@demo.belay", Secret: "demo-student", DeviceSecret: "device-s1", Role: "Student", Scope: "Student(s1)"},
		{ID: "s2", Email: "other@demo.belay", Secret: "demo-other", DeviceSecret: "device-s2", Role: "Student", Scope: "Student(s2)"},
		{ID: "t1", Email: "teacher@demo.belay", Secret: "demo-teacher", DeviceSecret: "device-t1", Role: "Teacher", Scope: "Org(sch1)"},
		{ID: "t2", Email: "teacher2@demo.belay", Secret: "demo-teacher2", DeviceSecret: "device-t2", Role: "Teacher", Scope: "Org(sch2)"},
		{ID: "a1", Email: "admin@demo.belay", Secret: "demo-admin", DeviceSecret: "device-a1", Role: "Admin", Scope: "All"},
	}
}

// SeededUserForRole returns the first seeded user with the requested role.
func SeededUserForRole(role string) (SeedUser, bool) {
	for _, u := range SeededUsers() {
		if u.Role == role {
			return u, true
		}
	}
	return SeedUser{}, false
}

// RoleForAs maps the `--as` selector to a declared role. The selector is a
// lowercase convenience; the role is the language name.
func RoleForAs(as string) (string, bool) {
	switch strings.ToLower(as) {
	case "student":
		return "Student", true
	case "teacher":
		return "Teacher", true
	case "admin":
		return "Admin", true
	}
	return "", false
}

// SetAsRole installs the test-harness identity selected by `--as`. The role is
// recorded as delegated to the harness in the audit log, so a demo run can
// never be confused with a real login. Empty means "no harness override".
func (g *Gym) SetAsRole(role, user string) {
	g.asRole = role
	g.asUser = user
	if role == "" {
		return
	}
	// The audit event is the provenance: delegation carries its origin and
	// dies with the harness (the vault's test-as model). The append is a
	// write under the audit guard (the census, §2.2).
	g.auditMu.Lock()
	g.audit = append(g.audit, AuditEntryValue{
		Seq:   int64(len(g.audit)) + 1,
		Event: StringValue("identity.as: " + role + " delegated_by: .test_harness"),
	})
	g.auditMu.Unlock()
}

// AsRole returns the harness-selected role, or "".
func (g *Gym) AsRole() string { return g.asRole }

// AuditEntries returns the audit log (a copy) for tests and callers. The read
// takes the audit guard's read lock, so a concurrent record never races it.
func (g *Gym) AuditEntries() []AuditEntryValue {
	g.auditMu.RLock()
	defer g.auditMu.RUnlock()
	return append([]AuditEntryValue(nil), g.audit...)
}

// IdentityBanner renders the loud run preamble line. It is the demo's answer
// to "which identity am I?". It names the role and scope, never a token.
func (g *Gym) IdentityBanner(role string) string {
	if role == "" {
		role = g.asRole
	}
	user, ok := SeededUserForRole(role)
	if !ok {
		return "identity: none"
	}
	return "identity: " + user.ID + " (" + user.Role + ", scope " + user.Scope + ")"
}

// callIdentity dispatches one Identity capability method. Failures are
// AuthError VALUES (rule 10); only a bypassed checker or a corrupted session
// handle is a runtime diagnostic.
func (c *gymCap) callIdentity(method string, args []Value, line, col int) (Value, *belayerr.Err) {
	g := c.g
	// M36c: the production tier. When the audited foreign is installed, the
	// capability is backed by it; the gym's seeded table is the test tier and
	// is never consulted in a production run.
	if g.authCore != nil {
		return c.callAuthCore(method, args, line, col)
	}
	switch method {
	case "login":
		if err := wantArgs(c.kind, method, args, 1, line, col); err != nil {
			return nil, err
		}
		p, err := argPrincipal(c.kind, method, args, 0, line, col)
		if err != nil {
			return nil, err
		}
		return g.login(p), nil
	case "verify":
		// AP-2a: the demo's credential check. Resolve a seeded email AND check
		// the secret (constant-time), returning the verified Principal. Wrong
		// secret / unknown email -> AuthError.denied (the negative control).
		if err := wantArgs(c.kind, method, args, 2, line, col); err != nil {
			return nil, err
		}
		email, err := argString(c.kind, method, args, 0, line, col)
		if err != nil {
			return nil, err
		}
		secret, err := argCredential(c.kind, method, args, 1, line, col)
		if err != nil {
			return nil, err
		}
		return g.verify(email, secret), nil
	case "bind":
		if err := wantArgs(c.kind, method, args, 2, line, col); err != nil {
			return nil, err
		}
		email, err := argString(c.kind, method, args, 0, line, col)
		if err != nil {
			return nil, err
		}
		deviceSecret, err := argCredential(c.kind, method, args, 1, line, col)
		if err != nil {
			return nil, err
		}
		return g.bind(email, deviceSecret), nil
	case "principal":
		if err := wantArgs(c.kind, method, args, 1, line, col); err != nil {
			return nil, err
		}
		session, err := argSession(c.kind, method, args, 0, line, col)
		if err != nil {
			return nil, err
		}
		return g.principal(session), nil
	case "logout":
		if err := wantArgs(c.kind, method, args, 1, line, col); err != nil {
			return nil, err
		}
		session, err := argSession(c.kind, method, args, 0, line, col)
		if err != nil {
			return nil, err
		}
		// A store write under the session guard (the named rule).
		g.sessionMu.Lock()
		delete(g.sessions, session.ID)
		g.sessionMu.Unlock()
		return resultOK(UnitValue{}), nil
	case "revoke_lineage":
		// AP-3: kill every session in the presented session's lineage (the
		// rotated descendants die with the logical session). Returns the count.
		if err := wantArgs(c.kind, method, args, 1, line, col); err != nil {
			return nil, err
		}
		session, err := argSession(c.kind, method, args, 0, line, col)
		if err != nil {
			return nil, err
		}
		return resultOK(IntValue(g.revokeLineage(session.Lineage))), nil
	case "revoke_all":
		// AP-3: revoke every session held by the principal's holder (the
		// credential-change rule: a password reset revokes all sessions).
		if err := wantArgs(c.kind, method, args, 1, line, col); err != nil {
			return nil, err
		}
		p, err := argPrincipal(c.kind, method, args, 0, line, col)
		if err != nil {
			return nil, err
		}
		return resultOK(IntValue(g.revokeAllForHolder(p.User, p.Role))), nil
	case "verify_csrf":
		if err := wantArgs(c.kind, method, args, 2, line, col); err != nil {
			return nil, err
		}
		session, err := argSession(c.kind, method, args, 0, line, col)
		if err != nil {
			return nil, err
		}
		token, err := argString(c.kind, method, args, 1, line, col)
		if err != nil {
			return nil, err
		}
		if token != "demo-csrf-"+session.User {
			return resultErrAuth("csrf"), nil
		}
		// verify_csrf is ELEVATION: a store read that upgrades the record's
		// state/write bits, so it takes the session guard's write lock.
		g.sessionMu.Lock()
		s, ok := g.sessions[session.ID]
		if !ok {
			g.sessionMu.Unlock()
			return resultErrAuth("denied"), nil
		}
		if s.ExpiresAt > 0 && g.nowMillis() > s.ExpiresAt {
			g.sessionMu.Unlock()
			return resultErrAuth("expired"), nil
		}
		s.State = s.Role
		s.Write = true
		g.sessions[s.ID] = s
		g.sessionMu.Unlock()
		return resultOK(s), nil
	}
	return nil, belayerr.Runtime(line, col, "capability `identity` has no method `"+method+"`")
}

// login mints a session for a VERIFIED principal (AP-2b). The credential check
// is the route body's explicit work (`identity.verify`, or the app's own
// db+hash); the kernel never sees a password. A fresh server-side session id is
// minted and the session carries the principal's role and user.
func (g *Gym) login(p PrincipalValue) Value {
	// A store write under the session guard (the named rule): the mint
	// counters and the record land atomically with respect to any other
	// request's login, resolve, or revocation.
	g.sessionMu.Lock()
	g.sessionNext++
	g.lineageNext++
	now := g.nowMillis()
	s := SessionValue{
		ID:            g.sessionNext,
		State:         p.Role,
		Role:          p.Role,
		User:          p.User,
		Lineage:       g.lineageNext,
		CreatedAt:     now,
		IdleExpiresAt: now + g.sessionIdleTTLMillis,
		ExpiresAt:     now + g.sessionTTLMillis,
	}
	g.sessions[s.ID] = s
	g.sessionMu.Unlock()
	return resultOK(s)
}

// RotateSession mints a fresh session id for the record behind id, carrying the
// SAME lineage and the SAME created instant, then deletes the old id. It is the
// session-fixation defense (Django cycle_key, OWASP): a new handle with the same
// logical session. Freshness survives rotation because created is preserved (a
// rotation is not a re-authentication). Returns the new record and true, or
// false when id is not live.
func (g *Gym) RotateSession(id int64) (SessionValue, bool) {
	// A store write under the session guard (the named rule): the fresh id
	// and the old id's death land atomically with respect to any other
	// request's resolve or revocation.
	g.sessionMu.Lock()
	defer g.sessionMu.Unlock()
	s, ok := g.sessions[id]
	if !ok {
		return SessionValue{}, false
	}
	g.sessionNext++
	s.ID = g.sessionNext
	g.sessions[s.ID] = s
	delete(g.sessions, id)
	return s, true
}

// revokeLineage deletes every session in a lineage (the rotated descendants die
// with the logical session — OWASP's verbatim "all session IDs belonging to the
// same logical session must be revoked together"). Returns the number revoked.
func (g *Gym) revokeLineage(lineage int64) int {
	if lineage == 0 {
		return 0
	}
	// A store write under the session guard (the named rule).
	g.sessionMu.Lock()
	defer g.sessionMu.Unlock()
	n := 0
	for id, s := range g.sessions {
		if s.Lineage == lineage {
			delete(g.sessions, id)
			n++
		}
	}
	return n
}

// revokeAllForHolder deletes every session held by user+role (the Better-Auth
// credential-change rule: a password reset revokes all the holder's sessions).
// An empty user matches nothing. Returns the number revoked.
func (g *Gym) revokeAllForHolder(user, role string) int {
	if user == "" {
		return 0
	}
	// A store write under the session guard (the named rule).
	g.sessionMu.Lock()
	defer g.sessionMu.Unlock()
	n := 0
	for id, s := range g.sessions {
		if s.User == user && s.Role == role {
			delete(g.sessions, id)
			n++
		}
	}
	return n
}

// verify is AP-2a's credential-check affordance: the gym demo's stand-in for an
// app's real check (a db lookup + a hash verify). It resolves a seeded email and
// compares the secret constant-time; a miss is AuthError.denied. The kernel's
// login never sees passwords — a real app verifies via its own store, then calls
// login with the verified Principal (AP-2b).
func (g *Gym) verify(email, secret string) Value {
	match := -1
	for i, u := range SeededUsers() {
		eqEmail := subtle.ConstantTimeCompare([]byte(email), []byte(u.Email))
		eqSecret := subtle.ConstantTimeCompare([]byte(secret), []byte(u.Secret))
		if eqEmail&eqSecret == 1 {
			match = i
		}
	}
	if match < 0 {
		return resultErrAuth("denied")
	}
	u := SeededUsers()[match]
	return resultOK(PrincipalValue{
		Role: u.Role,
		User: u.ID,
		Org:  orgForUser(u),
	})
}

// ResolveSession looks a server-side session id up in this process's store.
// It is the RUN-2 transport boundary: the HTTP adapter holds only an opaque
// cookie token, maps that token to an id, and calls this to obtain the live
// SessionValue the route binder may see. Missing, logged-out, or TTL-expired
// ids resolve to false, so an old or forged handle is exactly a Guest request.
//
// The store is per-process and in memory (D-SESS). A restart forgets every
// session: the old cookie no longer resolves, and the client must log in again.
func (g *Gym) ResolveSession(id int64) (SessionValue, bool) {
	s, reason := g.ResolveSessionAuth(id)
	return s, reason == ""
}

// ResolveSessionAuth is ResolveSession plus the reason a handle did not
// resolve. It returns "" for a live session, "expired" for an id whose TTL has
// passed, and "denied" for an absent, logged-out, or malformed id. The
// transport uses the reason so a preflight refusal reaches the SAME documented
// AuthError body a route body would (expired -> 401, missing -> denied -> 401)
// instead of collapsing every case into `denied`.
//
// A TTL-expired record is deleted from the store on observation, so expiry is
// also cleanup: the map cannot retain dead ids (P6-004).
//
// The guard is two-phase (the named rule's read/write shape): the lookup and
// TTL check run under RLock — concurrent resolutions of live, already-fresh
// records share the read lock — and the lock ESCALATES to write mode only for
// the maintenance writes (an expiry's deletion, the sliding idle refresh).
// A record whose idle window is already fresh at the current clock step needs
// no write at all, so the revalidation resolve (the run's second resolve of
// the same request) is a pure read. Serial behavior is byte-identical: the
// refresh writes the same value the stored record already carries.
func (g *Gym) ResolveSessionAuth(id int64) (SessionValue, string) {
	if id == 0 {
		return SessionValue{}, "denied"
	}
	g.sessionMu.RLock()
	s, ok := g.sessions[id]
	g.sessionMu.RUnlock()
	if !ok || s.Role == "" {
		return SessionValue{}, "denied"
	}
	now := g.nowMillis()
	expired := (s.IdleExpiresAt > 0 && now > s.IdleExpiresAt) ||
		(s.ExpiresAt > 0 && now > s.ExpiresAt)
	fresh := s.IdleExpiresAt == 0 || s.IdleExpiresAt == now+g.sessionIdleTTLMillis
	if !expired && fresh {
		return s, ""
	}
	// Phase 2: the maintaining write. Re-read under the write lock — a
	// concurrent logout, revocation, or expiry may have removed the record
	// between the phases, and a stale phase-1 copy must never be written back.
	g.sessionMu.Lock()
	defer g.sessionMu.Unlock()
	s, ok = g.sessions[id]
	if !ok || s.Role == "" {
		return SessionValue{}, "denied"
	}
	now = g.nowMillis()
	// AP-1 dual TTL: idle first (the sliding window), then the fixed absolute
	// cap. Both clocks must be live for the session to resolve.
	if s.IdleExpiresAt > 0 && now > s.IdleExpiresAt {
		delete(g.sessions, id)
		return SessionValue{}, "expired"
	}
	if s.ExpiresAt > 0 && now > s.ExpiresAt {
		delete(g.sessions, id)
		return SessionValue{}, "expired"
	}
	// Activity refreshes the idle window (the write-back is the point: resolve
	// is the one place every request passes through). The absolute cap never
	// moves.
	if s.IdleExpiresAt > 0 {
		s.IdleExpiresAt = now + g.sessionIdleTTLMillis
		g.sessions[id] = s
	}
	return s, ""
}

// principalForSession mints the harness Principal for a live session. It is the
// sealed mint's socket face: only transport code (never the language) may call
// it, and only after ResolveSession found a live id. The user and role come
// from the stored session, never from request data.
func (g *Gym) principalForSession(s SessionValue, write bool) PrincipalValue {
	p := PrincipalValue{
		Role:      s.Role,
		User:      s.User,
		Write:     write,
		ExpiresAt: s.ExpiresAt,
	}
	for _, u := range SeededUsers() {
		if u.ID == s.User {
			p.Org = orgForUser(u)
			break
		}
	}
	return p
}

// principal is the current-identity read: a live session id yields its
// Principal, a missing/expired/logged-out id yields AuthError.denied/expired.
func (g *Gym) principal(session SessionValue) Value {
	s, reason := g.ResolveSessionAuth(session.ID)
	if reason == "denied" {
		return resultErrAuth("denied")
	}
	if reason != "" {
		return resultErrAuth(reason)
	}
	p := g.principalForRole(s.Role, s.Write)
	p.User = s.User
	p.ExpiresAt = s.ExpiresAt
	return resultOK(p)
}

// bind resolves evidence to a Principal. The gym's evidence is a seeded email
// (a test harness affordance); production evidence is the audited core's.
// bind resolves a remember-device credential to a Principal (F-A-1). The
// credential is the DEVICE SECRET (a separate long-lived secret), NOT the email:
// it compares email AND device_secret table-wide, constant-time, so knowing only
// the email is NOT enough (the pass-11 bind-for-email hole). Unknown email or a
// wrong device secret is AuthError.denied, no oracle.
func (g *Gym) bind(email, deviceSecret string) Value {
	match := -1
	for i, u := range SeededUsers() {
		eqEmail := subtle.ConstantTimeCompare([]byte(email), []byte(u.Email))
		eqDev := subtle.ConstantTimeCompare([]byte(deviceSecret), []byte(u.DeviceSecret))
		if eqEmail&eqDev == 1 {
			match = i
		}
	}
	if match < 0 {
		return resultErrAuth("denied")
	}
	u := SeededUsers()[match]
	return resultOK(PrincipalValue{
		Role: u.Role,
		User: u.ID,
		Org:  orgForUser(u),
	})
}

// resultErrAuth builds `Result.err(AuthError.<case>)`.
func resultErrAuth(caseName string) Value {
	return EnumValue{
		Type: baseResultType,
		Case: "err",
		Payload: EnumValue{
			Type: "AuthError",
			Case: caseName,
		},
	}
}

// argSession resolves one argument to a SessionValue. A non-session argument is
// a checker bypass.
func argSession(kind, method string, args []Value, idx, line, col int) (SessionValue, *belayerr.Err) {
	s, ok := args[idx].(SessionValue)
	if !ok {
		return SessionValue{}, argTypeErr(kind, method, idx, args[idx], "Session", line, col)
	}
	return s, nil
}

// argPrincipal resolves one argument to a PrincipalValue. A non-principal
// argument is a checker bypass (app code cannot construct one).
func argPrincipal(kind, method string, args []Value, idx, line, col int) (PrincipalValue, *belayerr.Err) {
	p, ok := args[idx].(PrincipalValue)
	if !ok {
		return PrincipalValue{}, argTypeErr(kind, method, idx, args[idx], "Principal", line, col)
	}
	return p, nil
}

// SessionState reports the state text of a `Session<State>` parameter and
// whether the type is a session at all. It is the exported form of the
// classifier the binder uses, so the compiled route table and the interpreter
// derive the same `Session<...>` binding from one rule. A bare Session (no
// state) is Guest; a non-session is "".
func SessionState(t *syntax.Type) string {
	s, _ := sessionState(t)
	return s
}

// sessionState extracts the state argument of a `Session<State>` parameter. A
// bare Session (no state) is Guest.
func sessionState(t *syntax.Type) (string, bool) {
	if t == nil {
		return "", false
	}
	if t.Kind == syntax.TypeUnion {
		for _, alt := range t.Union {
			if state, ok := sessionState(alt); ok {
				return state, true
			}
		}
		return "", false
	}
	if t.Kind != syntax.TypeName || t.Name != "Session" {
		return "", false
	}
	if len(t.Args) == 0 || t.Args[0].Kind != syntax.TypeName {
		return "Guest", true
	}
	return t.Args[0].Name, true
}
