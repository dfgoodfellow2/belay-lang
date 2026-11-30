package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/belay-lang/belay/check"
	belayerr "github.com/belay-lang/belay/errors"
)

const policyProgram = `fn main() -> Int
{
  7
}
`

// TestGovernedFlagWithoutPolicyIsEPolicy pins M39/S2: a governed flag is a
// selection among human pre-authorized grants, never the grant itself. With no
// `.belay-policy` above the source, every one of the six is E_POLICY exit 2,
// and the hint tells the agent to ask the human (never to self-authorize).
func TestGovernedFlagWithoutPolicyIsEPolicy(t *testing.T) {
	t.Setenv("BELAY_POLICY_TEST_ENV", "1")
	path := writeTemp(t, "bare.belay", policyProgram)
	cases := [][]string{
		{"run", "--allow-unaudited-trusted", path},
		{"run", "--fs-real", path},
		{"run", "--foreign-env", "BELAY_POLICY_TEST_ENV", path},
		{"run", "--as", "student", path},
		{"run", "--no-enforce", path},
		{"serve", "--listen", "127.0.0.1:0", path},
	}
	for _, args := range cases {
		code, stdout, stderr := runCLI(t, "", args...)
		if code != 2 {
			t.Fatalf("%v exit = %d, want 2 (stdout %q, stderr %q)", args, code, stdout, stderr)
		}
		errs := decodeErrList(t, stderr)
		if len(errs) == 0 || errs[0].Code != "E_POLICY" {
			t.Fatalf("%v diagnostic = %s, want E_POLICY", args, stderr)
		}
		e := errs[0]
		joined := strings.Join(e.Hints, "\n")
		if !strings.Contains(joined, "ask the human") {
			t.Errorf("%v hints missing the human-repair instruction: %v", args, e.Hints)
		}
		if !strings.Contains(joined, "grant "+args[1]) {
			t.Errorf("%v hints missing the line to add: %v", args, e.Hints)
		}
		// The temp dir has no `.git` ancestor, so there is no repository
		// boundary: the resolver refuses outright and the diagnostic says so
		// (M40 batch 2). The hint must name the missing root, never suggest
		// that a file above the source could authorize anything.
		if !strings.Contains(joined, belayerr.NoRepoHint) {
			t.Errorf("%v hints missing the no-root explanation: %v", args, e.Hints)
		}
		// The enumeration hint is derived from check.GovernedFlags, not a
		// hand-written list: every governed flag must appear in it. This is
		// the pin that catches a newly governed flag whose hint went stale.
		governedHint := ""
		for _, h := range e.Hints {
			if strings.Contains(h, "governed flags:") {
				governedHint = h
				break
			}
		}
		if governedHint == "" {
			t.Fatalf("%v hints missing the governed-flag enumeration: %v", args, e.Hints)
		}
		for _, flag := range check.GovernedFlags {
			if !strings.Contains(governedHint, flag) {
				t.Errorf("%v governed-flag hint = %q, missing %s", args, governedHint, flag)
			}
		}
	}
}

// TestGovernedFlagWithPolicyIsGreenAndLoud pins the positive half: the same
// flags run when the human pre-authorized them, and the preamble names the
// grant and the authorizing file. `--fs-real` has its own end-to-end test; the
// remaining four need no world fixture.
func TestGovernedFlagWithPolicyIsGreenAndLoud(t *testing.T) {
	t.Setenv("BELAY_POLICY_TEST_ENV", "1")
	cases := []struct {
		flag string
		args []string
	}{
		{"--allow-unaudited-trusted", []string{"--allow-unaudited-trusted"}},
		{"--foreign-env", []string{"--foreign-env", "BELAY_POLICY_TEST_ENV"}},
		{"--as", []string{"--as", "student"}},
		{"--no-enforce", []string{"--no-enforce"}},
	}
	for _, tc := range cases {
		path := writeRepoProgram(t, "green.belay", policyProgram, tc.flag)
		args := append([]string{"run"}, tc.args...)
		args = append(args, path)
		code, stdout, stderr := runCLI(t, "", args...)
		if code != 0 {
			t.Fatalf("%v exit = %d, want 0 (stderr %q)", args, code, stderr)
		}
		want := "policy: grant " + tc.flag + " pre-authorized by " + policyPathFor(path)
		if !strings.Contains(stdout, want) {
			t.Errorf("%v stdout missing %q:\n%s", args, want, stdout)
		}
	}
}

// TestPolicySiblingIsRefused pins the audit-sibling precedent: a policy in the
// source's own directory is agent-writable territory and grants nothing. There
// is no escape flag, because the escape would itself need policy authority.
//
// The repository root is `root` (the `.git` marker lives there, M40 batch 2).
// The program and its policy sit together in the `proj` subdirectory, so the
// policy is a sibling of the source rather than the root's own file: the root
// file would be human-owned and canonical, but a sibling below it never is.
func TestPolicySiblingIsRefused(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	proj := filepath.Join(root, "proj")
	if err := os.MkdirAll(proj, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(proj, "prog.belay")
	if err := os.WriteFile(path, []byte(policyProgram), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(proj, ".belay-policy"), []byte("grant --as\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, _, stderr := runCLI(t, "", "run", "--as", "student", path)
	if code != 2 {
		t.Fatalf("exit = %d, want 2 (stderr %q)", code, stderr)
	}
	errs := decodeErrList(t, stderr)
	if len(errs) == 0 || errs[0].Code != "E_POLICY" {
		t.Fatalf("diagnostic = %s, want E_POLICY", stderr)
	}
	e := errs[0]
	if joined := strings.Join(e.Hints, "\n"); !strings.Contains(joined, "agent-writable") {
		t.Errorf("hints missing the sibling-refusal explanation: %v", e.Hints)
	}
}

// TestPolicyHumanOwnedAncestorWorks pins the location rule: a policy at the
// repository root (above the source) is canonical and works from a subdir.
func TestPolicyHumanOwnedAncestorWorks(t *testing.T) {
	path := writeRepoProgram(t, "nested.belay", policyProgram, "--as")
	code, stdout, stderr := runCLI(t, "", "run", "--as", "student", path)
	if code != 0 {
		t.Fatalf("exit = %d, want 0 (stderr %q)", code, stderr)
	}
	if !strings.Contains(stdout, "policy: grant --as pre-authorized by "+policyPathFor(path)) {
		t.Errorf("stdout missing the policy record:\n%s", stdout)
	}
}

// TestPolicyArgonRequiresGrant pins the policy gate on the M38 ceiling:
// forwarding BELAY_ARGON_MAX_MIB by name is not authority; the policy must
// declare `argon_max_mib`.
func TestPolicyArgonRequiresGrant(t *testing.T) {
	t.Setenv("BELAY_ARGON_MAX_MIB", "64")
	path := writeRepoProgram(t, "argon.belay", policyProgram, "--foreign-env")
	code, _, stderr := runCLI(t, "", "run", "--foreign-env", "BELAY_ARGON_MAX_MIB", path)
	if code != 2 {
		t.Fatalf("exit = %d, want 2 (stderr %q)", code, stderr)
	}
	errs := decodeErrList(t, stderr)
	if len(errs) == 0 || errs[0].Code != "E_POLICY" || !strings.Contains(errs[0].Msg, "argon_max_mib") {
		t.Fatalf("diagnostic = %s, want E_POLICY naming argon_max_mib", stderr)
	}
}

// TestPolicyArgonGrantIsLoud pins the positive half: a declared ceiling is
// forwarded and recorded in the preamble. The policy value wins over the
// ambient name.
func TestPolicyArgonGrantIsLoud(t *testing.T) {
	t.Setenv("BELAY_ARGON_MAX_MIB", "64")
	path := writeRepoProgram(t, "argon.belay", policyProgram, "--foreign-env", "argon_max_mib 256")
	code, stdout, stderr := runCLI(t, "", "run", "--foreign-env", "BELAY_ARGON_MAX_MIB", path)
	if code != 0 {
		t.Fatalf("exit = %d, want 0 (stderr %q)", code, stderr)
	}
	want := "policy: grant argon_max_mib 256 pre-authorized by " + policyPathFor(path)
	if !strings.Contains(stdout, want) {
		t.Errorf("stdout missing %q:\n%s", want, stdout)
	}
}

// TestPolicyArgonInvalidIsLoud pins the batch-1 fallback under the policy: an
// out-of-range `argon_max_mib` keeps the default and says so on stderr.
func TestPolicyArgonInvalidIsLoud(t *testing.T) {
	path := writeRepoProgram(t, "argon.belay", policyProgram, "argon_max_mib 16")
	code, _, stderr := runCLI(t, "", "run", path)
	if code != 0 {
		t.Fatalf("exit = %d, want 0 (stderr %q)", code, stderr)
	}
	for _, want := range []string{"argon_max_mib", "16", "invalid", "128 MiB default"} {
		if !strings.Contains(stderr, want) {
			t.Errorf("stderr = %q, want it to name %q", stderr, want)
		}
	}
}

// TestCheckAndProofRefuseUnauditedWithoutPolicy pins the two static doors:
// `--allow-unaudited-trusted` is gated identically wherever it exists.
func TestCheckAndProofRefuseUnauditedWithoutPolicy(t *testing.T) {
	path := writeTemp(t, "bare.belay", policyProgram)
	for _, door := range []string{"check", "proof"} {
		code, _, stderr := runCLI(t, "", door, "--allow-unaudited-trusted", path)
		if code != 2 {
			t.Fatalf("%s exit = %d, want 2 (stderr %q)", door, code, stderr)
		}
		errs := decodeErrList(t, stderr)
		if len(errs) == 0 || errs[0].Code != "E_POLICY" {
			t.Fatalf("%s diagnostic = %s, want E_POLICY", door, stderr)
		}
		e := errs[0]
		if !strings.Contains(strings.Join(e.Hints, "\n"), "ask the human") {
			t.Errorf("%s hints missing the human-repair instruction: %v", door, e.Hints)
		}
	}
}

// TestCheckWithPolicyGrantIsGreen pins that the canonical policy unblocks the
// static door too.
func TestCheckWithPolicyGrantIsGreen(t *testing.T) {
	path := writeRepoProgram(t, "green.belay", policyProgram, "--allow-unaudited-trusted")
	if code, _, stderr := runCLI(t, "", "check", "--allow-unaudited-trusted", path); code != 0 {
		t.Fatalf("check exit = %d, want 0 (stderr %q)", code, stderr)
	}
}

// TestProofClaimFreeRecordsNothing pins M39/P2: a file with no claims is not a
// silent zero-count success. The explicit record says nothing was considered,
// and the exit stays 0 because there was nothing to fail.
func TestProofClaimFreeRecordsNothing(t *testing.T) {
	path := writeTemp(t, "claimless.belay", policyProgram)
	code, stdout, stderr := runCLI(t, "", "proof", path)
	if code != 0 {
		t.Fatalf("exit = %d, want 0 (stderr %q)", code, stderr)
	}
	if !strings.Contains(stdout, "proof: 0 proven, 0 unknown, 0 violated, 0 vacuous") {
		t.Errorf("stdout missing the counts line:\n%s", stdout)
	}
	if !strings.Contains(stdout, "proof: nothing considered") {
		t.Errorf("stdout missing the explicit nothing-considered record:\n%s", stdout)
	}
}
