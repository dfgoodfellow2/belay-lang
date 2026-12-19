package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/belay-lang/belay/backend"
)

// requireCCCLI skips C-backend CLI tests when no compiler is present.
func requireCCCLI(t *testing.T) {
	t.Helper()
	if _, ok := backend.FindCC(); !ok {
		t.Skip("no C compiler found (cc, gcc, clang); skipping C backend CLI test")
	}
}

func backendFixture(parts ...string) string {
	all := append([]string{"..", "..", "backend", "testdata"}, parts...)
	return filepath.Join(all...)
}

// TestBuildCLIDifferential is the headline through the real driver: for the
// same file and seed, `belay run` and `belay build` + executing the binary
// produce byte-identical stdout.
func TestBuildCLIDifferential(t *testing.T) {
	requireCCCLI(t)
	programs := []string{
		backendFixture("differential", "branches_statements.belay"),
	}
	for _, program := range programs {
		for _, seed := range []int64{1, 42} {
			name := filepath.Base(program) + "/seed=" + strconv.FormatInt(seed, 10)
			t.Run(name, func(t *testing.T) {
				code, want, stderr := runCLI(t, "", "run", "--seed", strconv.FormatInt(seed, 10), program)
				if code != 0 {
					t.Fatalf("run exit = %d (stderr %q)", code, stderr)
				}
				out := filepath.Join(t.TempDir(), "prog")
				code, stdout, stderr := runCLI(t, "", "build", "--seed", strconv.FormatInt(seed, 10), program, "-o", out)
				if code != 0 {
					t.Fatalf("build exit = %d (stdout %q stderr %q)", code, stdout, stderr)
				}
				if stdout != "" {
					t.Fatalf("build stdout = %q, want empty", stdout)
				}
				got, err := exec.Command(out).Output()
				if err != nil {
					t.Fatalf("run compiled binary: %v", err)
				}
				if string(got) != want {
					t.Fatalf("output diverged:\n--- run ---\n%s\n--- compiled ---\n%s", want, got)
				}
			})
		}
	}
}

// TestBuildHolesExitsTwo keeps incompleteness on the program-error side.
func TestBuildHolesExitsTwo(t *testing.T) {
	requireCCCLI(t)
	out := filepath.Join(t.TempDir(), "prog")
	code, stdout, stderr := runCLI(t, "", "build", fixture("holes.belay"), "-o", out)
	if code != 2 {
		t.Fatalf("exit = %d, want 2 (stderr %q)", code, stderr)
	}
	if stdout != "" {
		t.Fatalf("stdout = %q, want empty", stdout)
	}
	list := decodeErrList(t, stderr)
	found := false
	for _, e := range list {
		if e.Code == "E_HOLE" {
			found = true
		}
	}
	if !found {
		t.Fatalf("diagnostics = %s, want E_HOLE", stderr)
	}
}

// TestBuildForeignLowers pins C1-2b through the real driver: a mapped foreign
// is lowered to the compiled harness, so the binary runs the foreign and prints
// its result behind the harness preamble rather than dying at a pending
// boundary.
func TestBuildForeignLowers(t *testing.T) {
	requireCCCLI(t)
	bin := demoForeign(t)
	out := filepath.Join(t.TempDir(), "prog")
	code, stdout, stderr := runCLI(t, "", "build", "--foreign", "ping="+bin, fixture("foreign_ping.belay"), "-o", out)
	if code != 0 {
		t.Fatalf("build exit = %d, want 0 (stderr %q)", code, stderr)
	}
	if stdout != "" {
		t.Fatalf("build stdout = %q, want empty", stdout)
	}
	cmd := exec.Command(out)
	var runOut, runErr strings.Builder
	cmd.Stdout = &runOut
	cmd.Stderr = &runErr
	if err := cmd.Run(); err != nil {
		t.Fatalf("run compiled: %v\nstderr: %s", err, runErr.String())
	}
	for _, want := range []string{"harness: foreign ping tier=sandboxed", "true\n"} {
		if !strings.Contains(runOut.String(), want) {
			t.Fatalf("compiled stdout missing %q:\n%s", want, runOut.String())
		}
	}
	if strings.Contains(runErr.String(), "C1-2") {
		t.Fatalf("compiled foreign still names the pending boundary: %s", runErr.String())
	}
}

// TestBuildForeignRunParity is the headline: for the same mapping, `belay run`
// and `belay build` + executing the binary produce byte-identical stdout,
// including the harness preamble. The preamble is the enforcement plan, not
// decoration, so a divergence there is a real tier mismatch.
func TestBuildForeignRunParity(t *testing.T) {
	requireCCCLI(t)
	bin := demoForeign(t)
	program := fixture("foreign_ping.belay")
	code, want, stderr := runCLI(t, "", "run", "--foreign", "ping="+bin, program)
	if code != 0 {
		t.Fatalf("run exit = %d, want 0 (stderr %q)", code, stderr)
	}
	out := filepath.Join(t.TempDir(), "prog")
	code, stdout, stderr := runCLI(t, "", "build", "--foreign", "ping="+bin, program, "-o", out)
	if code != 0 {
		t.Fatalf("build exit = %d, want 0 (stdout %q stderr %q)", code, stdout, stderr)
	}
	got, err := exec.Command(out).Output()
	if err != nil {
		t.Fatalf("run compiled binary: %v", err)
	}
	if string(got) != want {
		t.Fatalf("run and compiled diverged:\n--- run ---\n%s\n--- compiled ---\n%s", want, got)
	}
}

// TestBuildForeignTimeoutKill bakes the per-call budget into the binary: a
// foreign that sleeps past --foreign-timeout is killed with E_FOREIGN, just as
// the interpreter's harness kills it.
func TestBuildForeignTimeoutKill(t *testing.T) {
	requireCCCLI(t)
	dir := t.TempDir()
	script := filepath.Join(dir, "slow.sh")
	if err := os.WriteFile(script, []byte("#!/bin/sh\nread line\nsleep 30\n"), 0o755); err != nil {
		t.Fatalf("write script: %v", err)
	}
	path := writeTemp(t, "slow.belay", `foreign ping() -> Bool

fn main() -> Tainted<Bool>
{
  ping()
}
`)
	out := filepath.Join(dir, "prog")
	code, stdout, stderr := runCLI(t, "", "build", "--foreign", "ping="+script, "--foreign-timeout", "200ms", path, "-o", out)
	if code != 0 {
		t.Fatalf("build exit = %d, want 0 (stdout %q stderr %q)", code, stdout, stderr)
	}
	start := time.Now()
	cmd := exec.Command(out)
	var runErr strings.Builder
	cmd.Stderr = &runErr
	err := cmd.Run()
	elapsed := time.Since(start)
	if err == nil {
		t.Fatal("compiled foreign call exited 0; want a timeout")
	}
	exitErr, ok := err.(*exec.ExitError)
	if !ok || exitErr.ExitCode() != 4 {
		t.Fatalf("compiled exit = %v, want 4 (stderr %q)", err, runErr.String())
	}
	if elapsed > 5*time.Second {
		t.Fatalf("compiled timeout took %s, want a prompt kill", elapsed)
	}
	if !strings.Contains(runErr.String(), "timeout") || !strings.Contains(runErr.String(), "E_FOREIGN") {
		t.Fatalf("stderr = %q, want a timeout E_FOREIGN", runErr.String())
	}
}

// TestBuildForeignPinRefusal keeps pin-before-exec true in the compiled tier: a
// correct declaration hash admits the build, and the wrong binary digest baked
// from `.belay-audit` refuses the call before the foreign runs.
func TestBuildForeignPinRefusal(t *testing.T) {
	requireCCCLI(t)
	bin := demoForeign(t)
	path := writeRepoProgram(t, "pinned.belay", auditProg)
	root := filepath.Dir(filepath.Dir(path))
	wrong := strings.Repeat("0", 64)
	audit := strings.TrimSuffix(auditGrant, "\n") + " binary_sha256 " + wrong + "\n"
	if err := os.WriteFile(filepath.Join(root, ".belay-audit"), []byte(audit), 0o644); err != nil {
		t.Fatalf("write audit: %v", err)
	}
	out := filepath.Join(t.TempDir(), "prog")
	code, stdout, stderr := runCLI(t, "", "build", "--foreign", "ext.fetch="+bin, path, "-o", out)
	if code != 0 {
		t.Fatalf("build exit = %d, want 0 (stdout %q stderr %q)", code, stdout, stderr)
	}
	cmd := exec.Command(out)
	var runOut, runErr strings.Builder
	cmd.Stdout = &runOut
	cmd.Stderr = &runErr
	err := cmd.Run()
	if err == nil {
		t.Fatal("compiled foreign call exited 0; want the audit pin to refuse it")
	}
	exitErr, ok := err.(*exec.ExitError)
	if !ok || exitErr.ExitCode() != 4 {
		t.Fatalf("compiled exit = %v, want 4 (stderr %q)", err, runErr.String())
	}
	if !strings.Contains(runErr.String(), "does not match its audit pin") {
		t.Fatalf("stderr = %q, want the audit-pin refusal", runErr.String())
	}
	if !strings.Contains(runOut.String(), "binary pinned sha256="+wrong) {
		t.Fatalf("stdout = %q, want the pinned digest in the preamble", runOut.String())
	}
}

// TestBuildForeignSandboxDispatch pins the hidden shim entry in the compiled
// main: argv[1] == "__belay-fs-sandbox" dispatches before bel_gym_init, and a
// call with no scratch/target is the fail-closed 125.
func TestBuildForeignSandboxDispatch(t *testing.T) {
	requireCCCLI(t)
	out := filepath.Join(t.TempDir(), "prog")
	code, stdout, stderr := runCLI(t, "", "build", fixture("foreign_ping.belay"), "-o", out)
	if code != 0 {
		t.Fatalf("build exit = %d, want 0 (stderr %q)", code, stderr)
	}
	if stdout != "" {
		t.Fatalf("build stdout = %q, want empty", stdout)
	}
	cmd := exec.Command(out, "__belay-fs-sandbox")
	var runErr strings.Builder
	cmd.Stderr = &runErr
	err := cmd.Run()
	if err == nil {
		t.Fatal("compiled sandbox dispatch with no args exited 0; want 125")
	}
	exitErr, ok := err.(*exec.ExitError)
	if !ok || exitErr.ExitCode() != 125 {
		t.Fatalf("compiled sandbox dispatch exit = %v, want 125 (stderr %q)", err, runErr.String())
	}
}

// TestBuildMissingCCExitsOne empties PATH so the probe fails deterministically;
// this passes on machines that do and do not have a compiler.
func TestBuildMissingCCExitsOne(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	path := writeTemp(t, "ok.belay", "fn main() -> Int\n{\n  1\n}\n")
	out := filepath.Join(t.TempDir(), "prog")
	code, stdout, stderr := runCLI(t, "", "build", path, "-o", out)
	if code != 1 {
		t.Fatalf("exit = %d, want 1 (stderr %q)", code, stderr)
	}
	if stdout != "" {
		t.Fatalf("stdout = %q, want empty", stdout)
	}
	if !strings.Contains(stderr, "no C compiler") {
		t.Fatalf("stderr = %q, want the missing-compiler message", stderr)
	}
}

// TestBuildChannelsLaterChainLink pins the channel chain position through the
// real driver: a checked channel program is refused before lowering with
// E_BUILD, naming the later link. No C compiler is required because the
// rejection happens before compilation.
func TestBuildChannelsLaterChainLink(t *testing.T) {
	path := writeTemp(t, "chan.belay", `fn main(channels: ChanCapability) -> Result<Int, ChanError>
{
  let ch: chan<Int> = channels.new(2)
  let s: Result<Unit, ChanError> = channels.send(ch, 1)
  channels.recv(ch)
}
`)
	out := filepath.Join(t.TempDir(), "prog")
	code, stdout, stderr := runCLI(t, "", "build", path, "-o", out)
	if code != 2 {
		t.Fatalf("exit = %d, want 2 (stderr %q)", code, stderr)
	}
	if stdout != "" {
		t.Fatalf("stdout = %q, want empty", stdout)
	}
	e := decodeErr(t, stderr)
	if e.Code != "E_BUILD" {
		t.Fatalf("code = %s, want E_BUILD (stderr %q)", e.Code, stderr)
	}
	diag := e.Msg + "\n" + strings.Join(e.Hints, "\n")
	for _, want := range []string{"later chain link", "channel use"} {
		if !strings.Contains(diag, want) {
			t.Fatalf("diagnostic missing the chain-position boundary %q: %s %v", want, e.Msg, e.Hints)
		}
	}
}

// TestBuildRefusesSecretsDeclaringProgram is the SE-2b pin through the real
// driver: the build tier has no secrets resolution, so a program whose world
// declares secrets is refused at the build door even when its body cites no
// secret and `check --world local` passes. The refusal is honest (E_BUILD,
// naming the run/serve boundary), not an accidental gate failure — and no
// binary is left behind. The fixture lives in cmd/belay/testdata, outside the
// pinned corpus, so the red-team corpus count is unchanged.
func TestBuildRefusesSecretsDeclaringProgram(t *testing.T) {
	path := filepath.Join("testdata", "redteam", "secret_build_door.belay")

	// The clean body checks clean: the refusal must fire at the build door,
	// not leak into check as an accidental diagnostic.
	if code, _, stderr := runCLI(t, "", "check", "--world", "local", path); code != 0 {
		t.Fatalf("check --world local exit = %d, want 0 (stderr %q)", code, stderr)
	}

	out := filepath.Join(t.TempDir(), "prog")
	code, stdout, stderr := runCLI(t, "", "build", path, "-o", out)
	if code != 2 {
		t.Fatalf("build exit = %d, want 2 (stdout %q stderr %q)", code, stdout, stderr)
	}
	if stdout != "" {
		t.Fatalf("build stdout = %q, want empty", stdout)
	}
	e := decodeErr(t, stderr)
	if e.Code != "E_BUILD" {
		t.Fatalf("code = %s, want E_BUILD (stderr %q)", e.Code, stderr)
	}
	if !strings.Contains(e.Msg, "secrets-declaring programs are run/serve-door only") {
		t.Fatalf("diagnostic missing the honest boundary %q: %s %v", "secrets-declaring programs are run/serve-door only", e.Msg, e.Hints)
	}
	if _, err := os.Stat(out); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("build emitted %s for a refused program (stat err = %v)", out, err)
	}
}

// TestBuildRejectsWhatTheGateRejects is the M40/F4 in-repo adaptation of the
// dissent build probe: a program `check` and `run` reject must exit 2 at the
// build door and leave no binary behind. Before M40, build lowered it with a
// bare CheckWithOptions whose options skipped the project-wide obligations, so
// the fourth door was silently green while the other three were red.
func TestBuildRejectsWhatTheGateRejects(t *testing.T) {
	// No C compiler is required: the gate rejects before lowering, which is
	// exactly the point of the regression.
	programs := []string{
		fixture(filepath.Join("m34", "discharge_undecided.belay")),
		fixture(filepath.Join("redteam", "w3_call_requires.belay")),
	}
	for _, path := range programs {
		path := path
		t.Run(filepath.Base(path), func(t *testing.T) {
			if code, _, stderr := runCLI(t, "", "check", path); code != 2 {
				t.Fatalf("check exit = %d, want 2 (stderr %q)", code, stderr)
			}
			if code, stdout, stderr := runCLI(t, "", "run", path); code != 2 {
				t.Fatalf("run exit = %d, want 2 before executing (stdout %q stderr %q)", code, stdout, stderr)
			}
			out := filepath.Join(t.TempDir(), "prog")
			code, stdout, stderr := runCLI(t, "", "build", path, "-o", out)
			if code != 2 {
				t.Fatalf("build exit = %d, want 2 (stdout %q stderr %q)", code, stdout, stderr)
			}
			if stdout != "" {
				t.Fatalf("build stdout = %q, want empty", stdout)
			}
			if _, err := os.Stat(out); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("build emitted %s for a rejected program (stat err = %v)", out, err)
			}
		})
	}
}
