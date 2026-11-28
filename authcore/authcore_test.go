package authcore

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math/big"
	"os"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/argon2"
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

// buildPHC renders a PHC string from explicit parameters, mirroring
// encodePHC but without going through Hash's pinned defaults.
func buildPHC(m, t uint32, p uint8, salt, key []byte) string {
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version, m, t, p,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(key))
}

// derivedPHC produces a well-formed, internally consistent hash for explicit
// parameters. It is the test's way to present a hash the floor/ceiling policy
// may refuse even though the password is correct.
func derivedPHC(m, t uint32, p uint8, saltLen, keyLen int, password string) string {
	salt := make([]byte, saltLen)
	key := argon2.IDKey([]byte(password), salt, t, m, p, uint32(keyLen))
	return buildPHC(m, t, p, salt, key)
}

// TestDecodeRejectsDuplicateParamKeys pins M38 Fix 1: a duplicate m/t/p key is
// malformed, not a silent last-wins override.
func TestDecodeRejectsDuplicateParamKeys(t *testing.T) {
	b64salt := base64.RawStdEncoding.EncodeToString(make([]byte, SaltLength))
	b64key := base64.RawStdEncoding.EncodeToString(make([]byte, KeyLength))
	params := []string{
		fmt.Sprintf("m=%d,m=%d,t=2,p=1", ArgonMemoryKiB, ArgonMemoryKiB),
		"m=19456,t=2,t=3,p=1",
		"m=19456,t=2,p=1,p=1",
	}
	for _, param := range params {
		encoded := fmt.Sprintf("$argon2id$v=%d$%s$%s$%s", argon2.Version, param, b64salt, b64key)
		if _, _, _, _, _, _, err := decodePHC(encoded); err != ErrMalformedHash {
			t.Errorf("decodePHC(%q) error = %v, want ErrMalformedHash", param, err)
		}
		if Verify(encoded, "anything") {
			t.Errorf("Verify accepted a hash with duplicate parameters %q", param)
		}
	}
	// A hash with each key exactly once still parses.
	ok := fmt.Sprintf("$argon2id$v=%d$m=19456,t=2,p=1$%s$%s", argon2.Version, b64salt, b64key)
	if _, _, _, _, _, _, err := decodePHC(ok); err != nil {
		t.Fatalf("decodePHC rejected a well-formed hash: %v", err)
	}
}

// TestVerifyRefusesBelowFloor pins M38 Fix 1: a stored hash below the documented
// baseline is not acceptable for authentication, even when the password is
// correct. Each case is well formed and internally consistent; only the policy
// floor makes it false. The migration is an explicit re-hash, not a silent
// acceptance.
func TestVerifyRefusesBelowFloor(t *testing.T) {
	const password = "floor-test-password"
	cases := []struct {
		name            string
		m, t            uint32
		p               uint8
		saltLen, keyLen int
	}{
		{"memory", ArgonMemoryKiB - 1, ArgonTime, ArgonThreads, SaltLength, KeyLength},
		{"time", ArgonMemoryKiB, ArgonTime - 1, ArgonThreads, SaltLength, KeyLength},
		{"salt", ArgonMemoryKiB, ArgonTime, ArgonThreads, SaltLength - 1, KeyLength},
		{"key", ArgonMemoryKiB, ArgonTime, ArgonThreads, SaltLength, KeyLength - 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			encoded := derivedPHC(tc.m, tc.t, tc.p, tc.saltLen, tc.keyLen, password)
			salt, key, m, tt, p, keyLen, err := decodePHC(encoded)
			if err != nil {
				t.Fatalf("decodePHC rejected the well-formed below-floor hash: %v", err)
			}
			if m != tc.m || tt != tc.t || p != tc.p || len(salt) != tc.saltLen || int(keyLen) != tc.keyLen {
				t.Fatalf("decoded params = m=%d t=%d p=%d salt=%d key=%d", m, tt, p, len(salt), keyLen)
			}
			// The key matches the password; the floor, not a bad key, must
			// be what refuses it.
			if subtleCompare(key, argon2.IDKey([]byte(password), salt, tt, m, p, keyLen)) != 1 {
				t.Fatal("test hash is not internally consistent")
			}
			if Verify(encoded, password) {
				t.Fatal("Verify accepted a below-floor hash")
			}
		})
	}
}

// subtleCompare is a local constant-time compare so the test does not depend on
// the production path under test.
func subtleCompare(a, b []byte) int {
	if len(a) != len(b) {
		return 0
	}
	var v byte
	for i := range a {
		v |= a[i] ^ b[i]
	}
	if v == 0 {
		return 1
	}
	return 0
}

// TestArgonCeilingResolution pins the deployment budget: 128 MiB by default, a
// valid BELAY_ARGON_MAX_MIB raises it (up to 1 GiB), and a typo or an
// out-of-range value falls back to the default instead of bricking auth.
func TestArgonCeilingResolution(t *testing.T) {
	if DefaultArgonMaxMiB != 128 {
		t.Fatalf("DefaultArgonMaxMiB = %d, want 128", DefaultArgonMaxMiB)
	}
	cases := []struct {
		raw  string
		want uint32
	}{
		{"", DefaultArgonMaxMiB * 1024},
		{"256", 256 * 1024},
		{"19", 19 * 1024},
		{"8", DefaultArgonMaxMiB * 1024},    // below the baseline floor
		{"4096", DefaultArgonMaxMiB * 1024}, // above 1 GiB
		{"nope", DefaultArgonMaxMiB * 1024},
		{"0", DefaultArgonMaxMiB * 1024},
	}
	for _, tc := range cases {
		if got := resolveArgonMaxKiB(tc.raw); got != tc.want {
			t.Errorf("resolveArgonMaxKiB(%q) = %d, want %d", tc.raw, got, tc.want)
		}
	}
}

// TestArgonCeilingFallbackIsLoud pins M39/S1: an invalid, below-floor, or
// above-cap BELAY_ARGON_MAX_MIB still falls back to the safe default, but the
// operator gets a stderr line naming the rejected value and the budget in
// force. The fallback is never silent.
func TestArgonCeilingFallbackIsLoud(t *testing.T) {
	cases := []struct {
		raw   string
		wants []string
	}{
		{"nope", []string{`"nope"`, "not an integer", "128 MiB default"}},
		{"16", []string{"16", "below the 19 MiB floor", "128 MiB default"}},
		{"4096", []string{"4096", "above the 1024 MiB cap", "128 MiB default"}},
	}
	for _, tc := range cases {
		var buf strings.Builder
		got := ResolveArgonMaxKiB(tc.raw, &buf)
		if got != DefaultArgonMaxMiB*1024 {
			t.Errorf("ResolveArgonMaxKiB(%q) = %d, want the default %d", tc.raw, got, DefaultArgonMaxMiB*1024)
		}
		line := buf.String()
		for _, want := range tc.wants {
			if !strings.Contains(line, want) {
				t.Errorf("warning for %q = %q, want it to contain %q", tc.raw, line, want)
			}
		}
	}
	// An unset or valid value is not a warning: the default and a reviewed
	// ceiling are both intentional configurations.
	for _, raw := range []string{"", "256"} {
		var buf strings.Builder
		ResolveArgonMaxKiB(raw, &buf)
		if buf.Len() != 0 {
			t.Errorf("ResolveArgonMaxKiB(%q) warned %q, want silence", raw, buf.String())
		}
	}
}

// TestVerifyRefusesAboveCeiling pins M38 Fix 1's DoS guard: a hostile stored
// hash asking for 1 GiB is refused by decode, before argon2 allocates.
func TestVerifyRefusesAboveCeiling(t *testing.T) {
	hostile := buildPHC(1<<20, ArgonTime, ArgonThreads, make([]byte, SaltLength), make([]byte, KeyLength))
	if _, _, _, _, _, _, err := decodePHC(hostile); err != ErrMalformedHash {
		t.Fatalf("decodePHC accepted a 1 GiB hash: %v", err)
	}
	if Verify(hostile, "anything") {
		t.Fatal("Verify accepted a hash above the deployment ceiling")
	}
}

// TestArgonCeilingOverrideAdmitsReviewedHash proves the knob: the same hash is
// refused under a lower budget and verified once the budget (as resolved from
// BELAY_ARGON_MAX_MIB) is raised. The test exercises the same resolve function
// that runs at process start.
func TestArgonCeilingOverrideAdmitsReviewedHash(t *testing.T) {
	const password = "ceiling-override-password"
	const m = 40 * 1024 // 40 MiB, above the 19 MiB baseline but cheap to compute
	encoded := derivedPHC(m, ArgonTime, ArgonThreads, SaltLength, KeyLength, password)

	prev := argonMaxKiB
	defer func() { argonMaxKiB = prev }()
	argonMaxKiB = ArgonMemoryKiB // a 19 MiB budget
	if Verify(encoded, password) {
		t.Fatal("40 MiB hash verified under a 19 MiB ceiling")
	}

	// Simulate a process started with BELAY_ARGON_MAX_MIB=64: the same hash
	// is admitted because the budget is now higher.
	t.Setenv("BELAY_ARGON_MAX_MIB", "64")
	argonMaxKiB = resolveArgonMaxKiB(os.Getenv("BELAY_ARGON_MAX_MIB"))
	if !Verify(encoded, password) {
		t.Fatal("40 MiB hash rejected under a 64 MiB ceiling")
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
