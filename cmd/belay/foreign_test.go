package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/belay-lang/belay/interp"
)

var (
	demoOnce sync.Once
	demoPath string
	demoErr  error
)

// demoForeign builds cmd/foreign-demo once and returns its path.
func demoForeign(t *testing.T) string {
	t.Helper()
	demoOnce.Do(func() {
		dir, err := os.Getwd()
		if err != nil {
			demoErr = err
			return
		}
		for {
			if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
				break
			}
			parent := filepath.Dir(dir)
			if parent == dir {
				demoErr = os.ErrNotExist
				return
			}
			dir = parent
		}
		outDir, err := os.MkdirTemp("", "belay-cli-demo-")
		if err != nil {
			demoErr = err
			return
		}
		out := filepath.Join(outDir, "foreign-demo")
		cmd := exec.Command("go", "build", "-o", out, "./cmd/foreign-demo")
		cmd.Dir = dir
		if build, err := cmd.CombinedOutput(); err != nil {
			demoErr = err
			t.Logf("go build output: %s", build)
			return
		}
		demoPath = out
	})
	if demoErr != nil {
		t.Fatalf("build foreign demo: %v", demoErr)
	}
	return demoPath
}

// TestRunForeignProtocol drives a mapped foreign end to end through the real
// driver: the harness preamble, the call, and the rendered final value.
func TestRunForeignProtocol(t *testing.T) {
	bin := demoForeign(t)
	path := writeTemp(t, "ping.belay", `foreign ping() -> Bool

fn main() -> Tainted<Bool>
{
  ping()
}
`)
	code, stdout, stderr := runCLI(t, "", "run", "--foreign", "ping="+bin, path)
	if code != 0 {
		t.Fatalf("exit = %d, want 0 (stderr %q)", code, stderr)
	}
	if stderr != "" {
		t.Fatalf("stderr = %q, want empty", stderr)
	}
	if !strings.Contains(stdout, "harness: foreign ping tier=sandboxed") {
		t.Fatalf("stdout = %q, want a harness preamble", stdout)
	}
	if !strings.HasSuffix(stdout, "\ntrue\n") {
		t.Fatalf("stdout = %q, want the final value true", stdout)
	}
}

// TestRunForeignMissingMapping: a call without --foreign is E_FOREIGN, exit 4.
func TestRunForeignMissingMapping(t *testing.T) {
	path := writeTemp(t, "ping.belay", `foreign ping() -> Bool

fn main() -> Tainted<Bool>
{
  ping()
}
`)
	code, stdout, stderr := runCLI(t, "", "run", path)
	if code != 4 {
		t.Fatalf("exit = %d, want 4 (stderr %q)", code, stderr)
	}
	if stdout != "" {
		t.Fatalf("stdout = %q, want empty", stdout)
	}
	err := decodeErr(t, stderr)
	if err.Code != "E_FOREIGN" {
		t.Fatalf("diagnostic = %s, want E_FOREIGN", stderr)
	}
	if !strings.Contains(err.Msg, "no binary provided for foreign `ping`") {
		t.Fatalf("message = %q", err.Msg)
	}
}

// TestRunUncalledForeignNeedsNoBinary: a declared foreign that is never called
// needs no mapping.
func TestRunUncalledForeignNeedsNoBinary(t *testing.T) {
	path := writeTemp(t, "uncalled.belay", `foreign ping() -> Bool

fn main() -> Int
{
  7
}
`)
	code, stdout, stderr := runCLI(t, "", "run", path)
	if code != 0 {
		t.Fatalf("exit = %d, want 0 (stderr %q)", code, stderr)
	}
	if stdout != "7\n" {
		t.Fatalf("stdout = %q, want \"7\\n\"", stdout)
	}
}

// TestRunForeignUndeclaredMapping rejects a typo'd mapping before the run.
func TestRunForeignUndeclaredMapping(t *testing.T) {
	code, _, stderr := runCLI(t, "", "run", "--foreign", "nope=/bin/true", fixture("run_demo.belay"))
	if code != 2 {
		t.Fatalf("exit = %d, want 2 (stderr %q)", code, stderr)
	}
	if !strings.Contains(stderr, `no foreign declaration named "nope"`) {
		t.Fatalf("stderr = %q", stderr)
	}
}

// TestRunForeignAcceptedRiskRecorded: the run output names every accepted risk
// and reports declared net bounds as coarsened rather than enforced.
func TestRunForeignAcceptedRiskRecorded(t *testing.T) {
	bin := demoForeign(t)
	path := writeTemp(t, "risk.belay", `foreign ping
  bounds net.to(.gemini_api)
  () -> Bool
  accepted_risk: egress

fn main() -> Tainted<Bool>
{
  ping()
}
`)
	code, stdout, stderr := runCLI(t, "", "run", "--foreign", "ping="+bin, path)
	if code != 0 {
		t.Fatalf("exit = %d, want 0 (stderr %q)", code, stderr)
	}
	for _, want := range []string{
		"tier=sandboxed net=declared (coarsened to allow-all in M5a)",
		"harness: bound ping: net.to(.gemini_api)",
		"harness: accepted_risk ping: egress",
		"harness: warning ping: declared net bounds coarsen",
	} {
		if !strings.Contains(stdout, want) {
			t.Fatalf("stdout missing %q:\n%s", want, stdout)
		}
	}
}

// TestRunForeignSandboxBlocksNet is the milestone headline at the CLI level: a
// sandboxed foreign cannot reach the network because the harness removes it.
func TestRunForeignSandboxBlocksNet(t *testing.T) {
	if !interp.UnshareAvailable() {
		t.Skip("unshare -r -n is unavailable on this host; enforcement is degraded")
	}
	bin := demoForeign(t)
	path := writeTemp(t, "net.belay", `foreign try_net() -> String

fn main() -> Tainted<String>
{
  try_net()
}
`)
	code, stdout, stderr := runCLI(t, "", "run", "--foreign", "try_net="+bin, "--foreign-timeout", "10s", path)
	if code != 4 {
		t.Fatalf("exit = %d, want 4 (stdout %q, stderr %q)", code, stdout, stderr)
	}
	err := decodeErr(t, stderr)
	if err.Code != "E_FOREIGN" {
		t.Fatalf("diagnostic = %s, want E_FOREIGN", stderr)
	}
	if !strings.Contains(err.Msg, "network unavailable") {
		t.Fatalf("message = %q, want the network to be unreachable inside the namespace", err.Msg)
	}
	if !strings.Contains(stdout, "net=isolated") {
		t.Fatalf("stdout = %q, want the harness to record net isolation", stdout)
	}
}

// TestRunForeignTrustedTier: the trusted tier keeps the harness but drops the
// namespace wrapper. The real network may or may not answer; what is asserted
// is the recorded plan, because that is the tier's whole contract (declared,
// audit-facing bounds).
func TestRunForeignTrustedTier(t *testing.T) {
	bin := demoForeign(t)
	path := writeRepoProgram(t, "trusted.belay", `foreign trusted go.try_net() -> String
  accepted_risk: egress

fn main() -> String
{
  go.try_net()
}
`, "--allow-unaudited-trusted")
	code, stdout, stderr := runCLI(t, "", "run", "--allow-unaudited-trusted", "--foreign", "go.try_net="+bin, path)
	if code != 0 && code != 4 {
		t.Fatalf("exit = %d, want 0 (network) or 4 (no network) (stderr %q)", code, stderr)
	}
	if code == 4 {
		if e := decodeErr(t, stderr); e.Code != "E_FOREIGN" {
			t.Fatalf("diagnostic = %s, want E_FOREIGN", stderr)
		}
	}
	if !strings.Contains(stdout, "tier=trusted net=declared") {
		t.Fatalf("stdout = %q, want tier=trusted net=declared", stdout)
	}
	if strings.Contains(stdout, "net=isolated") {
		t.Fatalf("stdout = %q, trusted must not claim enforcement", stdout)
	}
	if !strings.Contains(stdout, "policy: grant --allow-unaudited-trusted pre-authorized by ") {
		t.Errorf("stdout missing the policy pre-authorization record:\n%s", stdout)
	}
}

// TestRunForeignNoEnforceRecordsDegradation: --no-enforce is visible, not
// silent.
func TestRunForeignNoEnforceRecordsDegradation(t *testing.T) {
	bin := demoForeign(t)
	path := writeRepoProgram(t, "ping.belay", `foreign ping() -> Bool

fn main() -> Tainted<Bool>
{
  ping()
}
`, "--no-enforce")
	code, stdout, stderr := runCLI(t, "", "run", "--no-enforce", "--foreign", "ping="+bin, path)
	if code != 0 {
		t.Fatalf("exit = %d, want 0 (stderr %q)", code, stderr)
	}
	if !strings.Contains(stdout, "warning ping: enforcement disabled (--no-enforce)") {
		t.Fatalf("stdout = %q, want a recorded degradation", stdout)
	}
	if !strings.Contains(stdout, "policy: grant --no-enforce pre-authorized by ") {
		t.Errorf("stdout missing the policy pre-authorization record:\n%s", stdout)
	}
}

// TestRunForeignTimeoutKilled: the per-call knob kills a hung foreign.
func TestRunForeignTimeoutKilled(t *testing.T) {
	script := filepath.Join(t.TempDir(), "slow.sh")
	if err := os.WriteFile(script, []byte("#!/bin/sh\nread line\nsleep 30\n"), 0o755); err != nil {
		t.Fatalf("write script: %v", err)
	}
	path := writeTemp(t, "slow.belay", `foreign ping() -> Bool

fn main() -> Tainted<Bool>
{
  ping()
}
`)
	start := time.Now()
	code, _, stderr := runCLI(t, "", "run", "--foreign", "ping="+script, "--foreign-timeout", "200ms", path)
	if code != 4 {
		t.Fatalf("exit = %d, want 4 (stderr %q)", code, stderr)
	}
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Fatalf("run took %s, want a prompt timeout", elapsed)
	}
	err := decodeErr(t, stderr)
	if err.Code != "E_FOREIGN" || !strings.Contains(err.Msg, "timeout") {
		t.Fatalf("diagnostic = %s, want a timeout E_FOREIGN", stderr)
	}
}

// TestCheckAcceptsForeignFlag keeps one command line usable for check and run.
func TestCheckAcceptsForeignFlag(t *testing.T) {
	code, _, stderr := runCLI(t, "", "check", "--foreign", "ping=/bin/true", fixture("report.belay"), fixture("verbs.belay"))
	if code != 0 {
		t.Fatalf("exit = %d, want 0 (stderr %q)", code, stderr)
	}
}
