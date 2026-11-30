package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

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
	if line := dataTierLine(trust); !strings.Contains(line, "trusted-consumer local") {
		t.Fatalf("local tier line = %q", line)
	}
}

// TestResolveDataTierAttestedNeedsKey pins the fail-closed rule: an attested
// tier with no key is E_KEY, never a silent downgrade.
func TestResolveDataTierAttestedNeedsKey(t *testing.T) {
	var stderr bytes.Buffer
	if _, ok := resolveDataTier("shared", -1, "", &stderr); ok {
		t.Fatal("shared tier with no key resolved, want E_KEY")
	}
	if !strings.Contains(stderr.String(), "E_KEY") {
		t.Fatalf("stderr = %q, want E_KEY", stderr.String())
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
	line := dataTierLine(trust)
	if !strings.Contains(line, "attested") || !strings.Contains(line, "key: supervisor-fd") {
		t.Fatalf("attested tier line = %q", line)
	}
}

// TestEnforceAttestedGrantsRefusesUnsignedEnv pins the grant downgrade: an
// unsigned BELAY_GRANTS token is refused in an attested tier and stays
// available in local.
func TestEnforceAttestedGrantsRefusesUnsignedEnv(t *testing.T) {
	pol := check.Policy{Tokens: []check.GrantToken{{
		Capability: "fs-real",
		Scope:      "world local: data/",
		ExpiresAt:  1,
		Source:     "env",
	}}}
	var stderr bytes.Buffer
	if enforceAttestedGrants(pol, authcore.TierShared, &stderr) {
		t.Fatal("shared tier accepted an unsigned env grant, want E_POLICY")
	}
	if !strings.Contains(stderr.String(), "E_POLICY") {
		t.Fatalf("stderr = %q, want E_POLICY", stderr.String())
	}
	var local bytes.Buffer
	if !enforceAttestedGrants(pol, authcore.TierLocal, &local) {
		t.Fatalf("local tier refused an env grant: %s", local.String())
	}
}
