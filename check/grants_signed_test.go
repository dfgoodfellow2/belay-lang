package check

import (
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/belay-lang/belay/authcore"
)

// signedGrantJSON builds a one-token BELAY_GRANTS payload whose MAC covers the
// canonical claim the verifier will reconstruct. The token fields are the
// trimmed wire values; the MAC is the authcore grant/v1 primitive.
func signedGrantJSON(t *testing.T, key []byte, claim authcore.GrantClaim) string {
	t.Helper()
	mac, err := claim.MAC(key)
	if err != nil {
		t.Fatalf("GrantClaim.MAC: %v", err)
	}
	return grantTokenJSON(t, GrantToken{
		Capability: claim.Capability,
		Scope:      claim.Scope,
		ExpiresAt:  claim.ExpiresAt,
		Source:     claim.Source,
		GrantID:    claim.GrantID,
		MAC:        mac,
	})
}

// grantTokenJSON marshals one token. It is separate so a test can deliberately
// corrupt a field after signing.
func grantTokenJSON(t *testing.T, tok GrantToken) string {
	t.Helper()
	b, err := json.Marshal([]GrantToken{tok})
	if err != nil {
		t.Fatalf("marshal token: %v", err)
	}
	return string(b)
}

func signedClaim(now time.Time) authcore.GrantClaim {
	return authcore.GrantClaim{
		Capability: "fs-real",
		Scope:      "world local: data/",
		ExpiresAt:  now.Add(time.Hour).Unix(),
		Source:     "ci",
		GrantID:    "g-0001",
	}
}

func grantKey(fill byte) []byte {
	key := make([]byte, authcore.MinKeyBytes)
	for i := range key {
		key[i] = fill
	}
	return key
}

// TestSignedGrantVerifies pins the positive half in both tiers that may verify
// a signed token: an attested tier (key from the provenance ladder) and the
// local tier when a key is explicitly configured.
func TestSignedGrantVerifies(t *testing.T) {
	now := time.Now()
	key := grantKey(0x11)
	claim := signedClaim(now)
	raw := signedGrantJSON(t, key, claim)

	for _, tc := range []struct {
		name   string
		tier   authcore.Tier
		source authcore.KeySource
	}{
		{"attested", authcore.TierShared, authcore.KeySourceFD},
		{"local-with-key", authcore.TierLocal, authcore.KeySourceMount},
	} {
		tokens, diags := ParseGrantTokensWithConfig(raw, now, GrantConfig{
			Tier: tc.tier, Key: key, KeySource: tc.source,
		})
		if len(diags) != 0 {
			t.Fatalf("%s: diagnostics = %v, want none", tc.name, diags)
		}
		if len(tokens) != 1 {
			t.Fatalf("%s: tokens = %+v, want one", tc.name, tokens)
		}
		got := tokens[0]
		if !got.Signed || got.KeySource != string(tc.source) {
			t.Fatalf("%s: signed=%v source=%q, want true/%q", tc.name, got.Signed, got.KeySource, tc.source)
		}
		if got.GrantID != claim.GrantID {
			t.Fatalf("%s: grant_id=%q, want %q", tc.name, got.GrantID, claim.GrantID)
		}
		pol := Policy{Tokens: tokens}
		if !pol.Covers("--fs-real", "world local: data/") {
			t.Fatalf("%s: valid signed grant does not cover its need", tc.name)
		}
		if pol.Covers("--fs-real", "world local: database/") {
			t.Fatalf("%s: valid signed grant covered a near-miss scope", tc.name)
		}
	}
}

// TestSignedGrantForgedAbsent pins fail-closed verification: a tampered MAC is
// absent with a loud E_POLICY, never a fallback to the unauthenticated fields.
func TestSignedGrantForgedAbsent(t *testing.T) {
	now := time.Now()
	key := grantKey(0x22)
	claim := signedClaim(now)
	tokJSON := signedGrantJSON(t, key, claim)

	// Flip the last MAC character. Base64url's last character may carry
	// padding bits, so re-corrupt a decoded byte territory by changing an
	// interior character instead: build the token, tamper, and re-marshal.
	var toks []GrantToken
	if err := json.Unmarshal([]byte(tokJSON), &toks); err != nil {
		t.Fatal(err)
	}
	if toks[0].MAC == "" {
		t.Fatal("test token has no MAC")
	}
	// Flip a bit in the first byte of the decoded MAC and re-encode.
	decoded, err := base64.RawURLEncoding.DecodeString(toks[0].MAC)
	if err != nil {
		t.Fatal(err)
	}
	decoded[0] ^= 0x01
	toks[0].MAC = base64.RawURLEncoding.EncodeToString(decoded)
	raw := grantTokenJSON(t, toks[0])

	tokens, diags := ParseGrantTokensWithConfig(raw, now, GrantConfig{
		Tier: authcore.TierShared, Key: key, KeySource: authcore.KeySourceFD,
	})
	if len(tokens) != 0 {
		t.Fatalf("forged token accepted: %+v", tokens)
	}
	if len(diags) != 1 || diags[0].Code != "E_POLICY" {
		t.Fatalf("diagnostics = %+v, want one E_POLICY", diags)
	}
	if !strings.Contains(diags[0].Msg, "MAC does not verify") {
		t.Fatalf("message = %q, want the forged-MAC refusal", diags[0].Msg)
	}
}

// TestSignedGrantExpiredAbsent pins TTL-only revocation for the signed wire: a
// MAC-valid token whose expiry passed grants nothing.
func TestSignedGrantExpiredAbsent(t *testing.T) {
	now := time.Now()
	key := grantKey(0x33)
	claim := signedClaim(now)
	claim.ExpiresAt = now.Add(-time.Minute).Unix()
	raw := signedGrantJSON(t, key, claim)

	tokens, diags := ParseGrantTokensWithConfig(raw, now, GrantConfig{
		Tier: authcore.TierShared, Key: key, KeySource: authcore.KeySourceFD,
	})
	if len(tokens) != 0 {
		t.Fatalf("expired signed token accepted: %+v", tokens)
	}
	if len(diags) != 1 || diags[0].Code != "E_POLICY" || !strings.Contains(diags[0].Msg, "expired") {
		t.Fatalf("diagnostics = %+v, want one E_POLICY expired", diags)
	}
}

// TestSignedGrantWrongKeyAbsent pins key binding: a token signed by one key
// does not verify under another, and is absent with E_POLICY.
func TestSignedGrantWrongKeyAbsent(t *testing.T) {
	now := time.Now()
	signingKey := grantKey(0x44)
	otherKey := grantKey(0x55)
	raw := signedGrantJSON(t, signingKey, signedClaim(now))

	tokens, diags := ParseGrantTokensWithConfig(raw, now, GrantConfig{
		Tier: authcore.TierShared, Key: otherKey, KeySource: authcore.KeySourceFD,
	})
	if len(tokens) != 0 {
		t.Fatalf("wrong-key token accepted: %+v", tokens)
	}
	if len(diags) != 1 || diags[0].Code != "E_POLICY" || !strings.Contains(diags[0].Msg, "MAC does not verify") {
		t.Fatalf("diagnostics = %+v, want one E_POLICY MAC refusal", diags)
	}
}

// TestSignedGrantWrongDomainAbsent pins domain separation: a scope/v1 MAC is
// not a grant/v1 MAC, even with the same key and analogous values.
func TestSignedGrantWrongDomainAbsent(t *testing.T) {
	now := time.Now()
	key := grantKey(0x66)
	scope := authcore.ScopeClaim{
		Kind:      "Student",
		Owner:     "s1",
		ExpiresAt: now.Add(time.Hour).Unix(),
	}
	scopeMAC, err := scope.MAC(key)
	if err != nil {
		t.Fatal(err)
	}
	raw := grantTokenJSON(t, GrantToken{
		Capability: "fs-real",
		Scope:      "world local: data/",
		ExpiresAt:  now.Add(time.Hour).Unix(),
		Source:     "ci",
		GrantID:    "g-0001",
		MAC:        scopeMAC,
	})

	tokens, diags := ParseGrantTokensWithConfig(raw, now, GrantConfig{
		Tier: authcore.TierShared, Key: key, KeySource: authcore.KeySourceFD,
	})
	if len(tokens) != 0 {
		t.Fatalf("cross-domain MAC accepted: %+v", tokens)
	}
	if len(diags) != 1 || diags[0].Code != "E_POLICY" {
		t.Fatalf("diagnostics = %+v, want one E_POLICY", diags)
	}
}

// TestSignedGrantNoKeyAbsent pins that a signed token is never trusted without
// the verifier key: it is absent with E_POLICY, not accepted on shape alone.
func TestSignedGrantNoKeyAbsent(t *testing.T) {
	now := time.Now()
	raw := signedGrantJSON(t, grantKey(0x77), signedClaim(now))

	tokens, diags := ParseGrantTokensWithConfig(raw, now, GrantConfig{Tier: authcore.TierCI})
	if len(tokens) != 0 {
		t.Fatalf("signed token accepted without a key: %+v", tokens)
	}
	if len(diags) != 1 || diags[0].Code != "E_DEPLOYMENT" ||
		!strings.Contains(strings.Join(diags[0].Hints, "\n"), "grant verification key") {
		t.Fatalf("diagnostics = %+v, want one E_DEPLOYMENT no-key refusal", diags)
	}
}

// TestSignedGrantRequiresGrantID: a signed grant must be traceable.
func TestSignedGrantRequiresGrantID(t *testing.T) {
	now := time.Now()
	key := grantKey(0x88)
	claim := signedClaim(now)
	claim.GrantID = ""
	raw := signedGrantJSON(t, key, claim)

	tokens, diags := ParseGrantTokensWithConfig(raw, now, GrantConfig{
		Tier: authcore.TierShared, Key: key, KeySource: authcore.KeySourceFD,
	})
	if len(tokens) != 0 {
		t.Fatalf("grant_id-less signed token accepted: %+v", tokens)
	}
	if len(diags) != 1 || diags[0].Code != "E_POLICY" || !strings.Contains(diags[0].Msg, "grant_id") {
		t.Fatalf("diagnostics = %+v, want one E_POLICY grant_id refusal", diags)
	}
}

// TestPlainGrantLocalOnly pins the symmetric downgrade rule: the unkeyed v1
// wire is accepted only in the declared local tier and refused in ci/shared.
func TestPlainGrantLocalOnly(t *testing.T) {
	now := time.Now()
	expires := now.Add(time.Hour).Unix()
	plain := grantTokenJSON(t, GrantToken{
		Capability: "--fs-real",
		Scope:      "world local: data/",
		ExpiresAt:  expires,
		Source:     "env",
	})

	local, localDiags := ParseGrantTokensWithConfig(plain, now, GrantConfig{Tier: authcore.TierLocal})
	if len(localDiags) != 0 || len(local) != 1 {
		t.Fatalf("local: tokens=%+v diags=%+v, want one token", local, localDiags)
	}
	if local[0].Signed || local[0].KeySource != "" {
		t.Fatalf("plain local token marked signed: %+v", local[0])
	}
	if !(Policy{Tokens: local}).Covers("--fs-real", "world local: data/") {
		t.Fatal("plain local token does not cover its need")
	}

	for _, tier := range []authcore.Tier{authcore.TierCI, authcore.TierShared} {
		tokens, diags := ParseGrantTokensWithConfig(plain, now, GrantConfig{Tier: tier, Key: grantKey(0x99)})
		if len(tokens) != 0 {
			t.Fatalf("%s: plain token accepted: %+v", tier, tokens)
		}
		if len(diags) != 1 || diags[0].Code != "E_DEPLOYMENT" || !strings.Contains(diags[0].Msg, "unsigned") {
			t.Fatalf("%s: diagnostics = %+v, want one E_DEPLOYMENT unsigned refusal", tier, diags)
		}
	}
}

// TestSignedGrantScopeStructural pins that the signed token's scope still goes
// through the TR-1 structural match: normalization yes, substring no.
func TestSignedGrantScopeStructural(t *testing.T) {
	now := time.Now()
	key := grantKey(0xaa)
	claim := signedClaim(now)
	claim.Scope = "World  Local:  Data/"
	raw := signedGrantJSON(t, key, claim)

	tokens, diags := ParseGrantTokensWithConfig(raw, now, GrantConfig{
		Tier: authcore.TierShared, Key: key, KeySource: authcore.KeySourceFD,
	})
	if len(diags) != 0 || len(tokens) != 1 {
		t.Fatalf("tokens=%+v diags=%+v, want one token", tokens, diags)
	}
	pol := Policy{Tokens: tokens}
	if !pol.Covers("--fs-real", "world local: data/") {
		t.Fatal("normalized signed scope does not cover its structural need")
	}
	if pol.Covers("--fs-real", "data") || pol.Covers("--fs-real", "world local: database/") {
		t.Fatal("signed scope matched a substring near-miss")
	}
}

// TestStandingPolicyTierUnchanged pins that the human-owned standing tier is
// still the operator's wildcard and is unaffected by grant signing: only a
// per-run token is scope-qualified.
func TestStandingPolicyTierUnchanged(t *testing.T) {
	pol := Policy{Grants: map[string]bool{"--fs-real": true}}
	if !pol.Covers("--fs-real", "any/scope/at/all") {
		t.Fatal("standing grant no longer covers an arbitrary scope")
	}
	if pol.Covers("--foreign-env", "anything") {
		t.Fatal("standing grant covered a capability it did not name")
	}
}
