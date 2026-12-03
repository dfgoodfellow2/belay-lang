package main

import (
	"errors"
	"os"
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

// TestBuildForeignCompilesPending pins the C1-1b foreign boundary through the
// real driver: the declaration compiles (a call is the only pending part), so
// build succeeds; running the binary dies naming C1-2, never forging a reply.
func TestBuildForeignCompilesPending(t *testing.T) {
	requireCCCLI(t)
	out := filepath.Join(t.TempDir(), "prog")
	code, stdout, stderr := runCLI(t, "", "build", fixture("foreign_ping.belay"), "-o", out)
	if code != 0 {
		t.Fatalf("build exit = %d, want 0 (stderr %q)", code, stderr)
	}
	if stdout != "" {
		t.Fatalf("build stdout = %q, want empty", stdout)
	}
	cmd := exec.Command(out)
	var runErr strings.Builder
	cmd.Stderr = &runErr
	if err := cmd.Run(); err == nil {
		t.Fatal("compiled foreign call exited 0; want it to die naming C1-2")
	}
	if !strings.Contains(runErr.String(), "C1-2") {
		t.Fatalf("stderr = %q, want it to name C1-2", runErr.String())
	}
	if !strings.Contains(runErr.String(), "E_FOREIGN") {
		t.Fatalf("stderr = %q, want E_FOREIGN", runErr.String())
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
