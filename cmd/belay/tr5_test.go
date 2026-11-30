package main

// TR-5: the deployment matrix's CLI seam. These fixtures pin the tier SOURCE
// and the `E_DEPLOYMENT` refusal at the door, alongside the wire-level closure
// set that already exists:
//
//   - asserted scope refused / forged scope MAC absent:
//     interp/dbcore_test.go TestSQLiteAttestedScope,
//     cmd/belay-db/main_test.go TestAttestedScopeVerification;
//   - attested tier with no key at the foreign: cmd/belay-db/main_test.go
//     TestAttestedNoKeyFailsClosed (now E_DEPLOYMENT);
//   - local keyless v1 still works: cmd/belay-db/main_test.go TestLocalKeylessV1.
//
// The four tests here prove the remaining door-level claims: the world's
// declared tier is primary, an explicit --deployment override is loud, a
// shared world with no key is E_DEPLOYMENT, and a plain BELAY_GRANTS token in a
// shared world is E_DEPLOYMENT (the "no verified claim" case).

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

const tr5PlainWorld = `world apsis {
  deployment: local
}

fn main() -> Int
{
  7
}
`

const tr5SharedWorld = `world apsis {
  deployment: shared
}

fn main() -> Int
{
  7
}
`

// isolateTier clears the ambient tier/key configuration so a test observes only
// what it declares.
func isolateTier(t *testing.T) {
	t.Helper()
	t.Setenv("BELAY_DEPLOYMENT", "")
	t.Setenv("BELAY_KEY", "")
	t.Setenv("BELAY_KEY_FD", "")
	t.Setenv("BELAY_KEY_MOUNT", "")
	t.Setenv("BELAY_GRANTS", "")
}

// tr5KeyFD writes a 32-byte key to a temp file and returns its open descriptor.
func tr5KeyFD(t *testing.T) int {
	t.Helper()
	f, err := os.CreateTemp(filepath.Join(os.TempDir()), "belay-tr5-key-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		f.Close()
		os.Remove(f.Name())
	})
	if _, err := f.Write([]byte(strings.Repeat("k", 32))); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Seek(0, 0); err != nil {
		t.Fatal(err)
	}
	return int(f.Fd())
}

// TestTR5WorldTierIsPrimary pins that the world's declared tier is the source
// the door reports: a local world prints "world apsis: declared local" in the
// tier line when grants are in play (the line is quiet otherwise, to keep a
// plain local check byte-stable).
func TestTR5WorldTierIsPrimary(t *testing.T) {
	isolateTier(t)
	prog := writeRepoProgram(t, "tier.belay", tr5PlainWorld)
	t.Setenv("BELAY_GRANTS", grantEnv("--fs-real", "world apsis: data/", time.Now().Add(time.Hour), "test"))

	code, _, stderr := runCLI(t, "", "check", "--world", "apsis", prog)
	if code != 0 {
		t.Fatalf("check exit = %d, want 0 (stderr %q)", code, stderr)
	}
	if !strings.Contains(stderr, "world apsis: declared local") {
		t.Fatalf("stderr = %q, want the world-declared tier in the tier line", stderr)
	}
	if strings.Contains(stderr, "WARNING") {
		t.Fatalf("stderr = %q, want no override warning without an override", stderr)
	}
}

// TestTR5DeploymentOverrideIsLoud pins that an explicit --deployment that
// contradicts the world is printed loudly and then honoured (the operator asked
// for it deliberately). The attested override supplies a key fd so the door
// proceeds.
func TestTR5DeploymentOverrideIsLoud(t *testing.T) {
	isolateTier(t)
	prog := writeRepoProgram(t, "tier.belay", tr5PlainWorld)
	fd := tr5KeyFD(t)

	code, _, stderr := runCLI(t, "", "check", "--world", "apsis", "--deployment", "shared", "--key-fd", strconv.Itoa(fd), prog)
	if code != 0 {
		t.Fatalf("check exit = %d, want 0 (stderr %q)", code, stderr)
	}
	if !strings.Contains(stderr, `WARNING: --deployment=shared overrides world "apsis" declared deployment: local`) {
		t.Fatalf("stderr = %q, want the loud mismatch warning", stderr)
	}
	if !strings.Contains(stderr, "overridden by --deployment=shared") {
		t.Fatalf("stderr = %q, want the tier line to name the override source", stderr)
	}
	if !strings.Contains(stderr, "data tier: attested") {
		t.Fatalf("stderr = %q, want the attested tier line", stderr)
	}
}

// TestTR5SharedWorldNoKeyIsDeployment pins E_DEPLOYMENT for "attestation
// required but no key": a world that declares shared with no configured key
// fails closed at the door rather than silently running local.
func TestTR5SharedWorldNoKeyIsDeployment(t *testing.T) {
	isolateTier(t)
	prog := writeRepoProgram(t, "tier.belay", tr5SharedWorld)

	code, _, stderr := runCLI(t, "", "check", "--world", "apsis", prog)
	if code != 2 {
		t.Fatalf("check exit = %d, want 2 (stderr %q)", code, stderr)
	}
	if !strings.Contains(stderr, "E_DEPLOYMENT") || !strings.Contains(stderr, "no signing key") {
		t.Fatalf("stderr = %q, want E_DEPLOYMENT naming the missing key", stderr)
	}
	if strings.Contains(stderr, "E_KEY") {
		t.Fatalf("stderr = %q, want E_DEPLOYMENT, not E_KEY (no source was configured)", stderr)
	}
}

// TestTR5PlainGrantInSharedIsDeployment pins the grant-side "no verified claim"
// case: a plain (unkeyed) BELAY_GRANTS token in a shared world is E_DEPLOYMENT,
// not E_POLICY. Forged/expired/malformed tokens remain E_POLICY (see
// check/grants_signed_test.go).
func TestTR5PlainGrantInSharedIsDeployment(t *testing.T) {
	isolateTier(t)
	prog := writeRepoProgram(t, "tier.belay", tr5SharedWorld)
	fd := tr5KeyFD(t)
	t.Setenv("BELAY_GRANTS", grantEnv("--fs-real", "world apsis: data/", time.Now().Add(time.Hour), "test"))

	code, _, stderr := runCLI(t, "", "check", "--world", "apsis", "--key-fd", strconv.Itoa(fd), prog)
	if code != 2 {
		t.Fatalf("check exit = %d, want 2 (stderr %q)", code, stderr)
	}
	if !strings.Contains(stderr, "E_DEPLOYMENT") || !strings.Contains(stderr, "unsigned") {
		t.Fatalf("stderr = %q, want E_DEPLOYMENT unsigned refusal", stderr)
	}
}
