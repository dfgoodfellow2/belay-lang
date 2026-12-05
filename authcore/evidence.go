package authcore

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// Auth evidence is the ONLY identity data that crosses the foreign seam. It is
// a plain record: a subject id, a role claim, a scope, timestamps, the provider
// name, and an opaque session token. It cannot contain a Belay Principal, a
// Session, or a capability handle; the interpreter mints those from this
// evidence after the audited core answers (design §2.10).
//
// The status field is an AuthError case name: ok, denied, expired, csrf,
// locked, missing, unavailable. An auth failure is evidence with a non-ok
// status, never a protocol error and never a crash (rule 10).
type Evidence struct {
	Status    string `json:"status"`
	Subject   string `json:"subject,omitempty"`
	Role      string `json:"role,omitempty"`
	Scope     string `json:"scope,omitempty"`
	Provider  string `json:"provider,omitempty"`
	IssuedAt  int64  `json:"issued_at,omitempty"`
	ExpiresAt int64  `json:"expires_at,omitempty"`
	Token     string `json:"token,omitempty"`
	// ScopeValue mirrors Scope under the alias the Belay `AuthEvidence`
	// record declares (M37). `scope` is a declaration keyword, so the record
	// field is `scope_value`; `scope` remains the preferred wire key and the
	// runtime reads either. Emitting both keeps the direct seam honest without
	// creating a second source of truth.
	ScopeValue   string `json:"scope_value,omitempty"`
	ClaimsDigest string `json:"claims_digest,omitempty"`
	Revoked      bool   `json:"revoked,omitempty"`
	// Reason explains a non-ok status the caller can act on. It is populated
	// for `unavailable`: the configuration failure (a malformed
	// BELAY_AUTH_USERS, a missing session key) is otherwise constructed and
	// discarded, leaving the operator with a bare status and no next move
	// (M39/S1/A1). It never carries a password, token, or key.
	Reason string `json:"reason,omitempty"`
}

// Auth status constants. They are the AuthError enum's case names.
const (
	StatusOK          = "ok"
	StatusDenied      = "denied"
	StatusExpired     = "expired"
	StatusCSRF        = "csrf"
	StatusLocked      = "locked"
	StatusMissing     = "missing"
	StatusUnavailable = "unavailable"
)

// User is one provisioned account. The email -> role/scope map is the
// authorization authority (design §2.10): it is configuration, not user-
// editable at runtime.
type User struct {
	ID    string `json:"id"`
	Email string `json:"email"`
	Role  string `json:"role"`
	Scope string `json:"scope,omitempty"`
	Hash  string `json:"hash"` // Argon2id PHC string; never a plaintext secret
}

// LoadUsers parses BELAY_AUTH_USERS, a JSON array of User. An empty value is
// an empty table (every login denied), not an error.
func LoadUsers(raw string) ([]User, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	var users []User
	if err := json.Unmarshal([]byte(raw), &users); err != nil {
		return nil, fmt.Errorf("authcore: BELAY_AUTH_USERS is not a JSON array of users: %w", err)
	}
	for i, u := range users {
		if u.ID == "" || u.Email == "" || u.Role == "" || u.Hash == "" {
			return nil, fmt.Errorf("authcore: BELAY_AUTH_USERS[%d] is missing id, email, role, or hash", i)
		}
	}
	return users, nil
}

// findUser compares the email against every entry in constant time and returns
// the matching index. No early return: an unknown email and a known email take
// the same path through the table before the KDF runs.
func findUser(users []User, email string) (int, bool) {
	match := -1
	for i := range users {
		if subtle.ConstantTimeCompare([]byte(email), []byte(users[i].Email)) == 1 {
			match = i
		}
	}
	return match, match >= 0
}

// Login verifies a password and mints a session. An unknown email still runs
// DummyVerify so the timing does not reveal account existence (design §2.11).
// VerifyPrincipal performs the credential check WITHOUT minting a session: it
// resolves the user and verifies the secret (constant-time), returning principal
// evidence (status/subject/role/scope) on success and `denied` on a miss. It is
// the auth-core backend's `verify` op (AP-2a) — the production counterpart of the
// gym's seeded check.
func VerifyPrincipal(users []User, email, secret string) Evidence {
	idx, ok := findUser(users, email)
	if !ok {
		DummyVerify(secret)
		return Evidence{Status: StatusDenied}
	}
	if !Verify(users[idx].Hash, secret) {
		return Evidence{Status: StatusDenied}
	}
	u := users[idx]
	return Evidence{
		Status:     StatusOK,
		Subject:    u.ID,
		Role:       u.Role,
		Scope:      u.Scope,
		ScopeValue: u.Scope,
		Provider:   "password",
	}
}

// MintFromPrincipal mints a session for an already-VERIFIED principal (AP-2b):
// the route body performed the credential check (via `verify` or its own store),
// so this only looks the user up by subject for the scope and mints a token.
// One store, one verifier — the credential check and the mint are separate.
func MintFromPrincipal(users []User, store *SessionStore, subject, role string) Evidence {
	for _, u := range users {
		if u.ID == subject {
			_, ev, err := mintEvidence(store, u, TTLFromEnv(), "principal")
			if err != nil {
				return Evidence{Status: StatusUnavailable}
			}
			return ev
		}
	}
	// No user row for the subject: mint with the given role and no scope.
	_, ev, err := mintEvidence(store, User{ID: subject, Role: role}, TTLFromEnv(), "principal")
	if err != nil {
		return Evidence{Status: StatusUnavailable}
	}
	return ev
}

func Login(users []User, store *SessionStore, email, secret string, ttl time.Duration) Evidence {
	idx, ok := findUser(users, email)
	if !ok {
		DummyVerify(secret)
		return Evidence{Status: StatusDenied}
	}
	if !Verify(users[idx].Hash, secret) {
		return Evidence{Status: StatusDenied}
	}
	u := users[idx]
	c, evidence, err := mintEvidence(store, u, ttl, "password")
	if err != nil {
		return Evidence{Status: StatusUnavailable}
	}
	_ = c
	return evidence
}

// mintEvidence mints a session and renders it as evidence. The session token
// is the only opaque value; no password or digest of one is present.
func mintEvidence(store *SessionStore, u User, ttl time.Duration, provider string) (Claims, Evidence, error) {
	token, c, err := store.Mint(u.ID, u.Role, u.Scope, ttl, provider)
	if err != nil {
		return Claims{}, Evidence{}, err
	}
	return c, Evidence{
		Status:       StatusOK,
		Subject:      c.Subject,
		Role:         c.Role,
		Scope:        c.Scope,
		ScopeValue:   c.Scope,
		Provider:     provider,
		IssuedAt:     c.Issued,
		ExpiresAt:    c.Expires,
		Token:        token,
		ClaimsDigest: claimsDigest(c),
	}, nil
}

// ValidateToken validates an existing session token and renders principal
// evidence. A tampered token is `denied`; an expired one is `expired`.
func ValidateToken(store *SessionStore, token string) Evidence {
	c, err := store.Validate(token)
	if err != nil {
		return Evidence{Status: statusFor(err)}
	}
	return Evidence{
		Status:       StatusOK,
		Subject:      c.Subject,
		Role:         c.Role,
		Scope:        c.Scope,
		ScopeValue:   c.Scope,
		Provider:     "session",
		IssuedAt:     c.Issued,
		ExpiresAt:    c.Expires,
		ClaimsDigest: claimsDigest(c),
	}
}

// DestroyToken revokes a session token. Logout is idempotent: an unknown token
// is successful cleanup. An expired token is NOT a revocation — nothing is
// written — so the evidence says `expired` with `revoked:false` rather than
// claiming a durable revocation that did not happen (M37). Revoked reports
// whether a live token's revocation was durable (BELAY_AUTH_STATE_DIR
// configured).
func DestroyToken(store *SessionStore, token string) Evidence {
	if _, err := store.Validate(token); err != nil {
		if err.Error() == StatusExpired {
			return Evidence{Status: StatusExpired, Revoked: false}
		}
		return Evidence{Status: StatusOK, Revoked: false}
	}
	_, durable := store.Destroy(token)
	return Evidence{Status: StatusOK, Revoked: durable}
}

// VerifyCSRF checks a presented CSRF token against the session's derived token.
// A bad token is an `csrf` value; a bad session is `denied`.
func VerifyCSRF(store *SessionStore, token, presented string) Evidence {
	c, err := store.Validate(token)
	if err != nil {
		return Evidence{Status: statusFor(err)}
	}
	if !store.VerifyCSRF(c, presented) {
		return Evidence{Status: StatusCSRF}
	}
	return Evidence{
		Status:       StatusOK,
		Subject:      c.Subject,
		Role:         c.Role,
		Scope:        c.Scope,
		ScopeValue:   c.Scope,
		Provider:     "session",
		IssuedAt:     c.Issued,
		ExpiresAt:    c.Expires,
		ClaimsDigest: claimsDigest(c),
	}
}

// Bind resolves evidence (a session token) to principal evidence without
// creating a session. It is the production `identity.bind` shape.
func Bind(store *SessionStore, evidence string) Evidence {
	return ValidateToken(store, evidence)
}

// statusFor maps a store error to an AuthError case. Unknown errors are
// `denied`, never a leaked internal string.
func statusFor(err error) string {
	switch err.Error() {
	case StatusExpired:
		return StatusExpired
	case StatusLocked:
		return StatusLocked
	case StatusCSRF:
		return StatusCSRF
	default:
		return StatusDenied
	}
}

// claimsDigest is a non-secret fingerprint of the identity claims. It lets an
// audit record correlate a session without carrying the token itself.
func claimsDigest(c Claims) string {
	sum := sha256.Sum256([]byte(c.Subject + "|" + c.Role + "|" + c.Scope + "|" + c.JTI))
	return hex.EncodeToString(sum[:])
}
