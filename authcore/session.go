package authcore

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Session token format (versioned, stateless):
//
//	v1.<base64url(payload)>.<base64url(hmac-sha256(key, "v1."+payload))>
//
// The payload is a JSON Claims record. The token is the only thing the
// production Identity capability hands to app code (inside an opaque
// SessionValue); the core validates it on every identity-bound call. The HMAC
// key is per-deployment, from BELAY_AUTH_KEY, and is never written to a log,
// an error, or the evidence record.
const (
	tokenVersion  = "v1"
	SessionTTL    = 15 * time.Minute
	MaxSessionTTL = 24 * time.Hour
	// ClockSkew bounds the accepted difference between the token's iat and
	// the validator's clock. It is an accepted risk named by the foreign
	// declaration.
	ClockSkew = 60 * time.Second
)

// KeyError names a missing or weak session key. The message contains no key
// material.
var KeyError = errors.New("authcore: BELAY_AUTH_KEY must be set to at least 32 bytes (hex or raw)")

// LoadKey parses a session key. A 64-character hex string is decoded; any
// other value is used as raw bytes. Fewer than 32 bytes is refused: a short
// HMAC key is a misconfiguration, not a choice.
func LoadKey(raw string) ([]byte, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, KeyError
	}
	key := []byte(raw)
	if len(raw) == 64 {
		if decoded, err := hex.DecodeString(raw); err == nil {
			key = decoded
		}
	}
	if len(key) < 32 {
		return nil, KeyError
	}
	return key, nil
}

// Claims is the session payload. It contains identity facts, never a secret.
type Claims struct {
	Subject string `json:"sub"`
	Role    string `json:"role"`
	Scope   string `json:"scope,omitempty"`
	Issued  int64  `json:"iat"`
	Expires int64  `json:"exp"`
	JTI     string `json:"jti"`
}

// Live reports whether the claims are current at now, with bounded skew.
func (c Claims) Live(now time.Time) bool {
	n := now.Unix()
	return c.Expires > n && c.Issued <= n+int64(ClockSkew/time.Second)
}

// SessionStore mints, validates, and destroys HMAC-signed session tokens. It
// is safe for concurrent use (all state is in the key and the revocation
// directory).
type SessionStore struct {
	key []byte
	// revokeDir is the optional file-backed revocation directory. The harness
	// runs one process per foreign call, so an in-memory set cannot survive a
	// logout; a directory named by BELAY_AUTH_STATE_DIR is the honest bridge.
	// Empty means revocation is unavailable: tokens are then short-lived
	// bearer tokens and the limitation is recorded as an accepted risk.
	revokeDir string
	// now is injectable for tests.
	now func() time.Time
}

// NewSessionStore builds a store from a raw key and a revocation directory.
// An empty dir is allowed (revocation unavailable); an invalid key is not.
func NewSessionStore(key []byte, revokeDir string) (*SessionStore, error) {
	if len(key) < 32 {
		return nil, KeyError
	}
	return &SessionStore{
		key:       append([]byte(nil), key...),
		revokeDir: revokeDir,
		now:       time.Now,
	}, nil
}

// NewSessionStoreFromEnv reads BELAY_AUTH_KEY and BELAY_AUTH_STATE_DIR.
func NewSessionStoreFromEnv() (*SessionStore, error) {
	key, err := LoadKey(os.Getenv("BELAY_AUTH_KEY"))
	if err != nil {
		return nil, err
	}
	return NewSessionStore(key, os.Getenv("BELAY_AUTH_STATE_DIR"))
}

// Mint creates a session token for subject/role/scope. ttl <= 0 selects
// SessionTTL; ttl is clamped to MaxSessionTTL. The jti is 128 bits from
// crypto/rand, which is also the CSRF derivation input.
func (s *SessionStore) Mint(subject, role, scope string, ttl time.Duration, provider string) (string, Claims, error) {
	if ttl <= 0 {
		ttl = SessionTTL
	}
	if ttl > MaxSessionTTL {
		ttl = MaxSessionTTL
	}
	now := s.now().UTC()
	jtiBytes := make([]byte, 16)
	if _, err := rand.Read(jtiBytes); err != nil {
		return "", Claims{}, fmt.Errorf("authcore: read jti: %w", err)
	}
	c := Claims{
		Subject: subject,
		Role:    role,
		Scope:   scope,
		Issued:  now.Unix(),
		Expires: now.Add(ttl).Unix(),
		JTI:     hex.EncodeToString(jtiBytes),
	}
	token, err := s.sign(c)
	if err != nil {
		return "", Claims{}, err
	}
	return token, c, nil
}

// Sign re-signs existing claims. It exists for tests and for a deployment
// that stores claims elsewhere; it does not refresh expiry.
func (s *SessionStore) Sign(c Claims) (string, error) { return s.sign(c) }

func (s *SessionStore) sign(c Claims) (string, error) {
	payload, err := json.Marshal(c)
	if err != nil {
		return "", fmt.Errorf("authcore: encode claims: %w", err)
	}
	body := base64.RawURLEncoding.EncodeToString(payload)
	signed := tokenVersion + "." + body
	mac := hmac.New(sha256.New, s.key)
	mac.Write([]byte(signed))
	return signed + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil)), nil
}

// Validate verifies the token's signature, expiry, and revocation state. The
// returned error is a coarse reason suitable for an AuthError case: "expired",
// "denied", or "locked". It never contains token material.
func (s *SessionStore) Validate(token string) (Claims, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 || parts[0] != tokenVersion {
		return Claims{}, errors.New("denied")
	}
	signed := parts[0] + "." + parts[1]
	mac := hmac.New(sha256.New, s.key)
	mac.Write([]byte(signed))
	want := mac.Sum(nil)
	got, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil || subtle.ConstantTimeCompare(got, want) != 1 {
		return Claims{}, errors.New("denied")
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return Claims{}, errors.New("denied")
	}
	var c Claims
	if err := json.Unmarshal(payload, &c); err != nil || c.Subject == "" || c.JTI == "" {
		return Claims{}, errors.New("denied")
	}
	if !c.Live(s.now()) {
		return Claims{}, errors.New("expired")
	}
	if s.IsRevoked(c.JTI) {
		return Claims{}, errors.New("denied")
	}
	return c, nil
}

// CSRFToken derives the per-session synchronizer token. It is a second HMAC
// domain ("csrf:") so a session token can never be presented as a CSRF token.
func (s *SessionStore) CSRFToken(c Claims) string {
	mac := hmac.New(sha256.New, s.key)
	mac.Write([]byte("csrf:" + c.JTI))
	return hex.EncodeToString(mac.Sum(nil))
}

// VerifyCSRF compares a presented token to the session's derived token in
// constant time.
func (s *SessionStore) VerifyCSRF(c Claims, presented string) bool {
	want := s.CSRFToken(c)
	return subtle.ConstantTimeCompare([]byte(presented), []byte(want)) == 1
}

// Destroy revokes a token by jti. It is idempotent: an already-revoked or
// already-expired token is a successful cleanup. Revocation is unavailable
// when no state directory is configured; the boolean says whether the
// revocation was durable.
func (s *SessionStore) Destroy(token string) (Claims, bool) {
	c, err := s.Validate(token)
	if err != nil {
		// An expired token needs no revocation; report success without a
		// claims record so logout stays idempotent.
		return Claims{}, s.revokeDir != ""
	}
	if s.revokeDir == "" {
		return c, false
	}
	if err := s.revoke(c); err != nil {
		return c, false
	}
	return c, true
}

// IsRevoked reports whether jti is present in the revocation directory. A
// missing/unreadable directory means "not revoked" (fail open only for
// revocation, never for signature or expiry).
func (s *SessionStore) IsRevoked(jti string) bool {
	if s.revokeDir == "" || jti == "" {
		return false
	}
	path := filepath.Join(s.revokeDir, "revoked-"+sanitizeJTI(jti))
	_, err := os.Stat(path)
	return err == nil
}

func (s *SessionStore) revoke(c Claims) error {
	if err := os.MkdirAll(s.revokeDir, 0o700); err != nil {
		return err
	}
	path := filepath.Join(s.revokeDir, "revoked-"+sanitizeJTI(c.JTI))
	data := []byte(strconv.FormatInt(c.Expires, 10) + "\n")
	return os.WriteFile(path, data, 0o600)
}

// sanitizeJTI keeps only hex characters so a hostile stored claims value
// cannot escape the revocation directory.
func sanitizeJTI(jti string) string {
	var b strings.Builder
	for _, r := range jti {
		if (r >= '0' && r <= '9') || (r >= 'a' && r <= 'f') || (r >= 'A' && r <= 'F') {
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		return "invalid"
	}
	return b.String()
}

// TTLFromEnv reads BELAY_AUTH_TTL_SECONDS, defaulting to SessionTTL and
// clamping to MaxSessionTTL.
func TTLFromEnv() time.Duration {
	raw := strings.TrimSpace(os.Getenv("BELAY_AUTH_TTL_SECONDS"))
	if raw == "" {
		return SessionTTL
	}
	n, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || n <= 0 {
		return SessionTTL
	}
	ttl := time.Duration(n) * time.Second
	if ttl > MaxSessionTTL {
		return MaxSessionTTL
	}
	return ttl
}
