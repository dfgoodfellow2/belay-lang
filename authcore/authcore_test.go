package authcore

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"strings"
	"testing"
	"time"
)

func TestArgon2idPHCRoundTrip(t *testing.T) {
	encoded, err := Hash("correct horse battery staple")
	if err != nil {
		t.Fatalf("Hash: %v", err)
	}
	if !strings.HasPrefix(encoded, "$argon2id$v=19$m=19456,t=2,p=1$") {
		t.Fatalf("PHC prefix = %q, want the pinned Argon2id parameters", encoded)
	}
	if !Verify(encoded, "correct horse battery staple") {
		t.Fatal("Verify rejected the correct password")
	}
	if Verify(encoded, "correct horse battery stapl") {
		t.Fatal("Verify accepted a wrong password")
	}
	if Verify(encoded, "") {
		t.Fatal("Verify accepted an empty password")
	}
	// Two hashes of the same password use different salts.
	other, err := Hash("correct horse battery staple")
	if err != nil {
		t.Fatalf("Hash: %v", err)
	}
	if other == encoded {
		t.Fatal("two hashes share a salt; the salt is not fresh")
	}
}

func TestArgon2idMalformedIsFalse(t *testing.T) {
	cases := []string{
		"",
		"plaintext",
		"$argon2i$v=19$m=19456,t=2,p=1$c2FsdA$aGFzaA",
		"$argon2id$v=18$m=19456,t=2,p=1$c2FsdA$aGFzaA",
		"$argon2id$v=19$m=99999999,t=2,p=1$c2FsdA$aGFzaA",
	}
	for _, c := range cases {
		if Verify(c, "anything") {
			t.Errorf("Verify(%q) = true, want false", c)
		}
	}
}

func testStore(t *testing.T) *SessionStore {
	t.Helper()
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		t.Fatalf("key: %v", err)
	}
	s, err := NewSessionStore(key, t.TempDir())
	if err != nil {
		t.Fatalf("NewSessionStore: %v", err)
	}
	return s
}

func TestSessionMintValidateTamper(t *testing.T) {
	store := testStore(t)
	token, claims, err := store.Mint("s1", "Student", "Student(s1)", time.Minute, "password")
	if err != nil {
		t.Fatalf("Mint: %v", err)
	}
	if claims.Subject != "s1" || claims.Role != "Student" || claims.JTI == "" {
		t.Fatalf("claims = %+v", claims)
	}
	got, err := store.Validate(token)
	if err != nil {
		t.Fatalf("Validate: %v", err)
	}
	if got.Subject != "s1" {
		t.Fatalf("subject = %q", got.Subject)
	}

	// A tampered signature is denied, not a crash. Flip a decoded byte, not a
	// base64 character: the trailing character can share its significant bits.
	parts := strings.Split(token, ".")
	sig, _ := base64.RawURLEncoding.DecodeString(parts[2])
	sig[0] ^= 0xff
	bad := parts[0] + "." + parts[1] + "." + base64.RawURLEncoding.EncodeToString(sig)
	if _, err := store.Validate(bad); err == nil || err.Error() != "denied" {
		t.Fatalf("tampered token error = %v, want denied", err)
	}
	// A tampered payload with the original signature is denied.
	parts = strings.Split(token, ".")
	parts[1] = base64.RawURLEncoding.EncodeToString([]byte(`{"sub":"a1","role":"Admin","exp":9999999999,"jti":"x"}`))
	if _, err := store.Validate(strings.Join(parts, ".")); err == nil || err.Error() != "denied" {
		t.Fatalf("tampered payload error = %v, want denied", err)
	}
}

func TestSessionExpiry(t *testing.T) {
	store := testStore(t)
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	store.now = func() time.Time { return base }
	token, _, err := store.Mint("s1", "Student", "", time.Minute, "password")
	if err != nil {
		t.Fatalf("Mint: %v", err)
	}
	store.now = func() time.Time { return base.Add(2 * time.Minute) }
	if _, err := store.Validate(token); err == nil || err.Error() != "expired" {
		t.Fatalf("expired token error = %v, want expired", err)
	}
}

func TestSessionDestroyRevokes(t *testing.T) {
	store := testStore(t)
	token, _, err := store.Mint("s1", "Student", "", time.Minute, "password")
	if err != nil {
		t.Fatalf("Mint: %v", err)
	}
	if _, durable := store.Destroy(token); !durable {
		t.Fatal("Destroy reported no durable revocation with a state dir")
	}
	if _, err := store.Validate(token); err == nil || err.Error() != "denied" {
		t.Fatalf("revoked token error = %v, want denied", err)
	}
	// Destroy is idempotent.
	if _, durable := store.Destroy(token); !durable {
		t.Fatal("second Destroy should still report durable")
	}
}

// TestDestroyExpiredIsHonest pins M37 Fix C: destroying an expired token writes
// nothing, so the evidence must not claim a durable revocation. The status is
// `expired` and revoked is false even when a state directory is configured.
func TestDestroyExpiredIsHonest(t *testing.T) {
	store := testStore(t)
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	store.now = func() time.Time { return base }
	token, _, err := store.Mint("s1", "Student", "Student(s1)", time.Minute, "password")
	if err != nil {
		t.Fatalf("Mint: %v", err)
	}
	store.now = func() time.Time { return base.Add(2 * time.Minute) }
	ev := DestroyToken(store, token)
	if ev.Status != StatusExpired {
		t.Fatalf("destroy(expired) status = %q, want expired", ev.Status)
	}
	if ev.Revoked {
		t.Fatal("destroy(expired) claimed a durable revocation, but nothing was written")
	}
}

func TestCSRFDerivation(t *testing.T) {
	store := testStore(t)
	token, claims, err := store.Mint("s1", "Student", "", time.Minute, "password")
	if err != nil {
		t.Fatalf("Mint: %v", err)
	}
	csrf := store.CSRFToken(claims)
	if csrf == "" || csrf == token {
		t.Fatal("CSRF token must be non-empty and distinct from the session token")
	}
	if !store.VerifyCSRF(claims, csrf) {
		t.Fatal("VerifyCSRF rejected the derived token")
	}
	if store.VerifyCSRF(claims, csrf+"0") {
		t.Fatal("VerifyCSRF accepted a tampered token")
	}
}

func TestOIDCRS256(t *testing.T) {
	priv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	e := big.NewInt(int64(priv.E)).Bytes()
	jwks, _ := json.Marshal(map[string]any{
		"keys": []any{map[string]any{
			"kty": "RSA", "kid": "k1", "alg": "RS256", "use": "sig",
			"n": base64.RawURLEncoding.EncodeToString(priv.N.Bytes()),
			"e": base64.RawURLEncoding.EncodeToString(e),
		}},
	})
	now := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	claims := map[string]any{
		"sub": "u1", "email": "student@demo.belay", "iss": "https://idp.test",
		"aud": "belay", "exp": now.Add(time.Hour).Unix(), "iat": now.Unix(),
		"nonce": "n-1", "azp": "belay",
	}
	token := signRS256(t, priv, "k1", claims)
	cfg := OIDCConfig{JWKS: jwks, Issuer: "https://idp.test", Audience: "belay", Nonce: "n-1"}
	got, err := VerifyIDToken(cfg, token, now)
	if err != nil {
		t.Fatalf("VerifyIDToken: %v", err)
	}
	if got.Email != "student@demo.belay" || got.Subject != "u1" {
		t.Fatalf("claims = %+v", got)
	}
	// Wrong audience, wrong nonce, expired, and alg=none are all denied.
	bad := cfg
	bad.Audience = "other"
	if _, err := VerifyIDToken(bad, token, now); err == nil || err.Error() != "denied" {
		t.Fatalf("wrong audience = %v, want denied", err)
	}
	bad = cfg
	bad.Nonce = "n-2"
	if _, err := VerifyIDToken(bad, token, now); err == nil || err.Error() != "denied" {
		t.Fatalf("wrong nonce = %v, want denied", err)
	}
	if _, err := VerifyIDToken(cfg, token, now.Add(2*time.Hour)); err == nil || err.Error() != "expired" {
		t.Fatalf("expired = %v, want expired", err)
	}
	parts := strings.Split(token, ".")
	noneHeader := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"none","kid":"k1"}`))
	if _, err := VerifyIDToken(cfg, noneHeader+"."+parts[1]+"."+parts[2], now); err == nil {
		t.Fatal("alg=none was accepted")
	}
	// M37 Fix F: an empty kid is not a wildcard. A token with no key id must
	// not select a key out of the pinned set.
	emptyKid := signRS256(t, priv, "", claims)
	if _, err := VerifyIDToken(cfg, emptyKid, now); err == nil || err.Error() != "denied" {
		t.Fatalf("empty kid = %v, want denied", err)
	}
	// An unknown kid is denied too: the match must be exact.
	unknownKid := signRS256(t, priv, "other", claims)
	if _, err := VerifyIDToken(cfg, unknownKid, now); err == nil || err.Error() != "denied" {
		t.Fatalf("unknown kid = %v, want denied", err)
	}
}

func TestLoginUnknownRunsDummy(t *testing.T) {
	store := testStore(t)
	hash, err := Hash("secret")
	if err != nil {
		t.Fatalf("Hash: %v", err)
	}
	users := []User{{ID: "s1", Email: "s@x", Role: "Student", Hash: hash}}
	if ev := Login(users, store, "s@x", "secret", time.Minute); ev.Status != StatusOK {
		t.Fatalf("login status = %q, want ok", ev.Status)
	}
	if ev := Login(users, store, "s@x", "wrong", time.Minute); ev.Status != StatusDenied {
		t.Fatalf("wrong password status = %q, want denied", ev.Status)
	}
	if ev := Login(users, store, "missing@x", "secret", time.Minute); ev.Status != StatusDenied {
		t.Fatalf("unknown email status = %q, want denied", ev.Status)
	}
}

func signRS256(t *testing.T, priv *rsa.PrivateKey, kid string, claims map[string]any) string {
	t.Helper()
	header, _ := json.Marshal(map[string]any{"alg": "RS256", "kid": kid, "typ": "JWT"})
	payload, _ := json.Marshal(claims)
	hp := base64.RawURLEncoding.EncodeToString(header) + "." + base64.RawURLEncoding.EncodeToString(payload)
	sum := sha256.Sum256([]byte(hp))
	sig, err := rsa.SignPKCS1v15(rand.Reader, priv, crypto.SHA256, sum[:])
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	return hp + "." + base64.RawURLEncoding.EncodeToString(sig)
}
