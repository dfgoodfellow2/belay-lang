package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/belay-lang/belay/authcore"
	"github.com/belay-lang/belay/check"
)

// TestResolveDataTierLocalKeyless pins phase-1 compatibility: the undeclared
// (local) tier resolves no key and keeps the v1 trusted-consumer wire.
func TestResolveDataTierLocalKeyless(t *testing.T) {
	var stderr bytes.Buffer
	trust, ok := resolveDataTier("", -1, "", &stderr)
	if !ok {
		t.Fatalf("local tier refused: %s", stderr.String())
	}
	if trust.Tier != authcore.TierLocal {
		t.Fatalf("tier = %q, want local", trust.Tier)
	}
	if len(trust.Key) != 0 {
		t.Fatal("local keyless tier resolved a key, want none")
	}
	if line := dataTierLine(defaultTierChoice(), trust); !strings.Contains(line, "trusted-consumer local") {
		t.Fatalf("local tier line = %q", line)
	}
}

// TestResolveDataTierAttestedNeedsKey pins the fail-closed rule: an attested
// tier with no key at all is E_DEPLOYMENT (attestation required, no element),
// never a silent downgrade. A configured-but-refused source stays E_KEY.
func TestResolveDataTierAttestedNeedsKey(t *testing.T) {
	var stderr bytes.Buffer
	if _, ok := resolveDataTier("shared", -1, "", &stderr); ok {
		t.Fatal("shared tier with no key resolved, want E_DEPLOYMENT")
	}
	if !strings.Contains(stderr.String(), "E_DEPLOYMENT") {
		t.Fatalf("stderr = %q, want E_DEPLOYMENT", stderr.String())
	}
}

// TestResolveDataTierAttestedEnvKeyRefused pins the provenance ladder: BELAY_KEY
// is local-only transport, so an attested tier refuses it.
func TestResolveDataTierAttestedEnvKeyRefused(t *testing.T) {
	t.Setenv("BELAY_KEY", strings.Repeat("k", 32))
	var stderr bytes.Buffer
	if _, ok := resolveDataTier("ci", -1, "", &stderr); ok {
		t.Fatal("ci tier accepted BELAY_KEY, want E_KEY")
	}
	if !strings.Contains(stderr.String(), "E_KEY") {
		t.Fatalf("stderr = %q, want E_KEY", stderr.String())
	}
}

// TestResolveDataTierAttestedFD proves the supervisor-fd rung supplies the key
// and its redacted source prints in the tier line.
func TestResolveDataTierAttestedFD(t *testing.T) {
	key := bytes.Repeat([]byte{0x11}, 32)
	f, err := os.CreateTemp(filepath.Join(os.TempDir()), "belay-key-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(f.Name())
	defer f.Close()
	if _, err := f.Write(key); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Seek(0, 0); err != nil {
		t.Fatal(err)
	}
	var stderr bytes.Buffer
	trust, ok := resolveDataTier("shared", int(f.Fd()), "", &stderr)
	if !ok {
		t.Fatalf("fd key refused: %s", stderr.String())
	}
	if trust.KeySource != authcore.KeySourceFD {
		t.Fatalf("key source = %q, want supervisor-fd", trust.KeySource)
	}
	if !bytes.Equal(trust.Key, key) {
		t.Fatal("resolved key differs from the provisioned key")
	}
	line := dataTierLine(tierChoice{Tier: "shared", World: "test", Declared: "shared", Source: "world"}, trust)
	if !strings.Contains(line, "attested") || !strings.Contains(line, "key: supervisor-fd") {
		t.Fatalf("attested tier line = %q", line)
	}
}

// signedGrantRaw builds one signed BELAY_GRANTS token for the CLI-level
// matrix. The MAC covers exactly the canonical claim the checker reconstructs.
func signedGrantRaw(t *testing.T, key []byte, claim authcore.GrantClaim) string {
	t.Helper()
	mac, err := claim.MAC(key)
	if err != nil {
		t.Fatalf("GrantClaim.MAC: %v", err)
	}
	return fmt.Sprintf(`[{"capability":%q,"scope":%q,"expires_at":%d,"source":%q,"grant_id":%q,"mac":%q}]`,
		claim.Capability, claim.Scope, claim.ExpiresAt, claim.Source, claim.GrantID, mac)
}

// TestGrantConfigSignedMatrix pins the TR-4 grant verification at the CLI
// seam: a valid signed token works in an attested tier and in local-with-key;
// forged, expired, and wrong-key tokens are absent with a loud E_POLICY; and
// the plain v1 token is local-only.
func TestGrantConfigSignedMatrix(t *testing.T) {
	now := time.Now()
	key := bytes.Repeat([]byte{0x5a}, authcore.MinKeyBytes)
	claim := authcore.GrantClaim{
		Capability: "fs-real",
		Scope:      "world local: data/",
		ExpiresAt:  now.Add(time.Hour).Unix(),
		Source:     "ci",
		GrantID:    "g-cli-01",
	}
	raw := signedGrantRaw(t, key, claim)

	for _, tc := range []struct {
		name   string
		tier   authcore.Tier
		source authcore.KeySource
	}{
		{"attested", authcore.TierShared, authcore.KeySourceFD},
		{"local-with-key", authcore.TierLocal, authcore.KeySourceMount},
	} {
		tokens, diags := check.ParseGrantTokensWithConfig(raw, now, check.GrantConfig{
			Tier: tc.tier, Key: key, KeySource: tc.source,
		})
		if len(diags) != 0 || len(tokens) != 1 || !tokens[0].Signed {
			t.Fatalf("%s: tokens=%+v diags=%+v, want one verified token", tc.name, tokens, diags)
		}
	}

	// Forged: sign then change the scope after signing.
	forged := signedGrantRaw(t, key, claim)
	forged = strings.Replace(forged, `"scope":"world local: data/"`, `"scope":"world local: /"`, 1)
	tokens, diags := check.ParseGrantTokensWithConfig(forged, now, check.GrantConfig{
		Tier: authcore.TierShared, Key: key, KeySource: authcore.KeySourceFD,
	})
	if len(tokens) != 0 || len(diags) != 1 || diags[0].Code != "E_POLICY" ||
		!strings.Contains(diags[0].Msg, "MAC does not verify") {
		t.Fatalf("forged: tokens=%+v diags=%+v, want absent E_POLICY MAC refusal", tokens, diags)
	}

	// Expired with a valid MAC.
	expiredClaim := claim
	expiredClaim.ExpiresAt = now.Add(-time.Minute).Unix()
	tokens, diags = check.ParseGrantTokensWithConfig(signedGrantRaw(t, key, expiredClaim), now,
		check.GrantConfig{Tier: authcore.TierShared, Key: key, KeySource: authcore.KeySourceFD})
	if len(tokens) != 0 || len(diags) != 1 || !strings.Contains(diags[0].Msg, "expired") {
		t.Fatalf("expired: tokens=%+v diags=%+v, want absent expired", tokens, diags)
	}

	// Wrong key.
	other := bytes.Repeat([]byte{0x6b}, authcore.MinKeyBytes)
	tokens, diags = check.ParseGrantTokensWithConfig(raw, now,
		check.GrantConfig{Tier: authcore.TierShared, Key: other, KeySource: authcore.KeySourceFD})
	if len(tokens) != 0 || len(diags) != 1 || !strings.Contains(diags[0].Msg, "MAC does not verify") {
		t.Fatalf("wrong key: tokens=%+v diags=%+v, want absent E_POLICY", tokens, diags)
	}

	// Plain token: local yes, ci/shared no.
	plain := fmt.Sprintf(`[{"capability":"fs-real","scope":"world local: data/","expires_at":%d,"source":"env"}]`,
		now.Add(time.Hour).Unix())
	if tokens, diags := check.ParseGrantTokensWithConfig(plain, now,
		check.GrantConfig{Tier: authcore.TierLocal}); len(tokens) != 1 || len(diags) != 0 {
		t.Fatalf("plain local: tokens=%+v diags=%+v, want one token", tokens, diags)
	}
	for _, tier := range []authcore.Tier{authcore.TierCI, authcore.TierShared} {
		tokens, diags := check.ParseGrantTokensWithConfig(plain, now,
			check.GrantConfig{Tier: tier, Key: key})
		if len(tokens) != 0 || len(diags) != 1 || !strings.Contains(diags[0].Msg, "unsigned") {
			t.Fatalf("%s plain: tokens=%+v diags=%+v, want absent unsigned", tier, tokens, diags)
		}
	}
}

// TestResolveDataTierLocalWithKeyVerifiesGrant proves the local tier loads an
// explicitly configured key for grant verification while keeping the scope
// wire unattested (v1).
func TestResolveDataTierLocalWithKeyVerifiesGrant(t *testing.T) {
	key := bytes.Repeat([]byte{0x7c}, authcore.MinKeyBytes)
	f, err := os.CreateTemp(filepath.Join(os.TempDir()), "belay-grant-key-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(f.Name())
	defer f.Close()
	if _, err := f.Write(key); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Seek(0, 0); err != nil {
		t.Fatal(err)
	}
	var stderr bytes.Buffer
	trust, ok := resolveDataTier("local", int(f.Fd()), "", &stderr)
	if !ok {
		t.Fatalf("local tier refused its configured key: %s", stderr.String())
	}
	if trust.Tier.Attested() {
		t.Fatal("local tier became attested")
	}
	if !bytes.Equal(trust.Key, key) || trust.KeySource != authcore.KeySourceFD {
		t.Fatalf("local key = (len %d, source %q), want the fd key", len(trust.Key), trust.KeySource)
	}

	now := time.Now()
	claim := authcore.GrantClaim{
		Capability: "fs-real",
		Scope:      "world local: data/",
		ExpiresAt:  now.Add(time.Hour).Unix(),
		Source:     "local-operator",
		GrantID:    "g-local-1",
	}
	tokens, diags := check.ParseGrantTokensWithConfig(signedGrantRaw(t, key, claim), now, grantConfigFor(trust))
	if len(diags) != 0 || len(tokens) != 1 || !tokens[0].Signed {
		t.Fatalf("local signed grant: tokens=%+v diags=%+v", tokens, diags)
	}
	if tokens[0].KeySource != string(authcore.KeySourceFD) {
		t.Fatalf("key source = %q, want supervisor-fd", tokens[0].KeySource)
	}
}

// TestSignedGrantPreambleRecordsProvenance pins the loud record: a verified
// token's line names the traceable grant_id and the key-source rung.
func TestSignedGrantPreambleRecordsProvenance(t *testing.T) {
	pol := check.Policy{Tokens: []check.GrantToken{{
		Capability: "fs-real",
		Scope:      "world local: data/",
		ExpiresAt:  1790000000,
		Source:     "ci",
		GrantID:    "g-0001",
		Signed:     true,
		KeySource:  string(authcore.KeySourceFD),
	}}}
	lines := policyPreambleLines(pol, []string{"--fs-real"}, false)
	text := strings.Join(lines, "\n")
	if !strings.Contains(text, "grant_id g-0001") {
		t.Fatalf("preamble = %q, want the signed grant_id", text)
	}
	if !strings.Contains(text, "signed by supervisor-fd") {
		t.Fatalf("preamble = %q, want the key-source provenance", text)
	}
}
