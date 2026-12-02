package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// grantEnv builds one BELAY_GRANTS token JSON payload.
func grantEnv(capability, scope string, expires time.Time, source string) string {
	return fmt.Sprintf(`[{"capability":%q,"scope":%q,"expires_at":%d,"source":%q}]`,
		capability, scope, expires.Unix(), source)
}

const m42GrantFSProgram = `world local {
  fs_root: %q
  capability FsCapability: FsRead, FsWrite
}

fn main(fs: FsCapability) -> Bool
{
  fs.exists("notes.txt")
}
`

// TestM42EnvGrantSatisfiesFSRequest pins the per-run tier end to end: a
// BELAY_GRANTS token for --fs-real is the grant the run selects, so no
// standing policy line is needed.
func TestM42EnvGrantSatisfiesFSRequest(t *testing.T) {
	root := t.TempDir()
	data := filepath.Join(root, "data")
	if err := os.MkdirAll(data, 0o755); err != nil {
		t.Fatal(err)
	}
	prog := writeRepoProgram(t, "fs.belay", fmt.Sprintf(m42GrantFSProgram, data))
	// S2/TR-1: a per-run token binds to an EXACT structural scope, not a
	// substring. The need is `world <world>: <declared roots>/`.
	scope := "world local: " + data + "/"
	t.Setenv("BELAY_GRANTS", grantEnv("--fs-real", scope, time.Now().Add(time.Hour), "ci"))

	code, stdout, stderr := runCLI(t, "", "run", "--world", "local", "--fs-real", prog)
	if code != 0 {
		t.Fatalf("run exit = %d, want 0 (stderr %q)", code, stderr)
	}
	if !strings.Contains(stdout, fmt.Sprintf("policy: grant --fs-real scope %q from ci (per-run", scope)) {
		t.Fatalf("stdout = %q, want the per-run grant preamble naming %q", stdout, scope)
	}
}

// TestM42ExpiredGrantRefused pins TTL-only revocation: an expired token is
// absent and a run that needs it is a loud E_POLICY exit 2.
func TestM42ExpiredGrantRefused(t *testing.T) {
	root := t.TempDir()
	data := filepath.Join(root, "data")
	if err := os.MkdirAll(data, 0o755); err != nil {
		t.Fatal(err)
	}
	prog := writeRepoProgram(t, "fs.belay", fmt.Sprintf(m42GrantFSProgram, data))
	t.Setenv("BELAY_GRANTS", grantEnv("--fs-real", "local", time.Now().Add(-time.Minute), "stale"))

	code, _, stderr := runCLI(t, "", "run", "--world", "local", "--fs-real", prog)
	if code != 2 {
		t.Fatalf("run exit = %d, want 2 (stderr %q)", code, stderr)
	}
	if !strings.Contains(stderr, "E_POLICY") || !strings.Contains(stderr, "expired") {
		t.Fatalf("stderr = %q, want the loud expired-grant refusal", stderr)
	}
}

// TestM42TwoTierGrants pins the split: the standing .belay-policy covers
// --fs-real and the per-run token covers the trusted foreign. Neither tier
// alone would make the program green.
func TestM42TwoTierGrants(t *testing.T) {
	src := m42FSProgram + "\n" + m42ForeignProgram
	prog := writeRepoProgram(t, "two_tier.belay", src, "--fs-real")
	t.Setenv("BELAY_GRANTS", grantEnv("trusted foreign", "go.auth_core", time.Now().Add(time.Hour), "deploy"))

	t.Chdir(t.TempDir())
	code, _, stderr := runCLI(t, "", "check", "--world", "local", "--obligations", prog)
	if code != 0 {
		t.Fatalf("check exit = %d, want 0 (stderr %q)", code, stderr)
	}
	doc := decodeObligations(t, "obligations.json")
	if len(doc.Obligations) != 0 {
		t.Fatalf("obligations = %#v, want no requests when both tiers cover the needs", doc.Obligations)
	}
}

// TestM42UnusedGrantIsLoud pins "nothing unaccounted": a per-run token that
// matches no need is named, without failing a program that needs nothing.
func TestM42UnusedGrantIsLoud(t *testing.T) {
	prog := writeRepoProgram(t, "simple.belay", "fn main() -> Int { 7 }\n")
	t.Setenv("BELAY_GRANTS", grantEnv("--foreign-env", "ENV", time.Now().Add(time.Hour), "typo"))

	code, _, stderr := runCLI(t, "", "check", prog)
	if code != 0 {
		t.Fatalf("check exit = %d, want 0 (stderr %q)", code, stderr)
	}
	if !strings.Contains(stderr, "unused BELAY_GRANTS entry") || !strings.Contains(stderr, "--foreign-env") {
		t.Fatalf("stderr = %q, want the loud unused-grant line", stderr)
	}
}

// TestM42T7TTLDeprecationAndPolicyForwarding pins the migration: the ambient
// BELAY_AUTH_TTL_SECONDS is loud-but-inert, while session_ttl_seconds in the
// human policy is recorded as the authority in the run preamble.
func TestM42T7TTLDeprecationAndPolicyForwarding(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".belay-policy"), []byte("session_ttl_seconds 600\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "src")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	prog := filepath.Join(dir, "ttl.belay")
	if err := os.WriteFile(prog, []byte(withModuleHeader(prog, "fn main() -> Int { 7 }\n")), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("BELAY_AUTH_TTL_SECONDS", "900")

	code, stdout, stderr := runCLI(t, "", "run", prog)
	if code != 0 {
		t.Fatalf("run exit = %d, want 0 (stderr %q)", code, stderr)
	}
	if !strings.Contains(stderr, "deprecation") || !strings.Contains(stderr, "BELAY_AUTH_TTL_SECONDS") {
		t.Fatalf("stderr = %q, want the ambient-TTL deprecation", stderr)
	}
	if !strings.Contains(stdout, "policy: grant session_ttl_seconds 600 pre-authorized by ") {
		t.Fatalf("stdout = %q, want the policy-owned TTL recorded", stdout)
	}
}
