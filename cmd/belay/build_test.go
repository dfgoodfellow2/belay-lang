package main

import (
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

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
		fixture("run_demo.belay"),
		backendFixture("differential", "full_gym.belay"),
		backendFixture("differential", "functions_and_lists.belay"),
		backendFixture("differential", "arithmetic_branches.belay"),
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

// TestBuildForeignExitsTwoWithHarnessHint rejects foreigns in C v1 and points
// at the sandboxed harness.
func TestBuildForeignExitsTwoWithHarnessHint(t *testing.T) {
	requireCCCLI(t)
	out := filepath.Join(t.TempDir(), "prog")
	code, stdout, stderr := runCLI(t, "", "build", fixture("foreign_ping.belay"), "-o", out)
	if code != 2 {
		t.Fatalf("exit = %d, want 2 (stderr %q)", code, stderr)
	}
	if stdout != "" {
		t.Fatalf("stdout = %q, want empty", stdout)
	}
	e := decodeErr(t, stderr)
	if e.Code != "E_BUILD" {
		t.Fatalf("code = %s, want E_BUILD", e.Code)
	}
	if !strings.Contains(strings.Join(e.Hints, "\n"), "sandboxed harness") {
		t.Fatalf("hints missing sandboxed-harness hint: %v", e.Hints)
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

// TestBuildChannelsInterpreterOnly pins the M27 C boundary through the real
// driver: a checked channel program is refused before lowering with E_BUILD.
// No C compiler is required because the rejection happens before compilation.
func TestBuildChannelsInterpreterOnly(t *testing.T) {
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
	if !strings.Contains(e.Msg+"\n"+strings.Join(e.Hints, "\n"), "interpreter-only") {
		t.Fatalf("diagnostic missing the interpreter-only boundary: %s %v", e.Msg, e.Hints)
	}
}
