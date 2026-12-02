package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	belayerr "github.com/belay-lang/belay/errors"
)

// copyW40Tree copies one committed M40 fixture tree (testdata/w40_N) into a
// fresh temporary directory. The fixtures deliberately carry no `.git`; each
// test adds the marker at the repository subdirectory it wants, so the trust
// root is chosen by the test rather than baked into the tree.
func copyW40Tree(t *testing.T, name string) string {
	t.Helper()
	src := filepath.Join("..", "..", "testdata", name)
	dst := filepath.Join(t.TempDir(), "tree")
	if err := os.CopyFS(dst, os.DirFS(src)); err != nil {
		t.Fatalf("copy fixture %s: %v", src, err)
	}
	return dst
}

// addW40Git makes dir (relative to root) the repository root by creating a
// `.git` marker there.
func addW40Git(t *testing.T, root string, rel ...string) string {
	t.Helper()
	repo := filepath.Join(append([]string{root}, rel...)...)
	if err := os.MkdirAll(filepath.Join(repo, ".git"), 0o755); err != nil {
		t.Fatalf("create .git under %s: %v", repo, err)
	}
	return repo
}

// w40HasGitAncestor reports whether dir or any ancestor carries a `.git`
// entry. The no-repository fixture is only meaningful when the host temp
// directory is not itself inside a repository.
func w40HasGitAncestor(dir string) bool {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return true
	}
	for {
		if _, err := os.Stat(filepath.Join(abs, ".git")); err == nil {
			return true
		}
		parent := filepath.Dir(abs)
		if parent == abs {
			return false
		}
		abs = parent
	}
}

// requireW40Code decodes one JSON diagnostic list and asserts its first code.
func requireW40Code(t *testing.T, stderr, code string) belayerr.Err {
	t.Helper()
	errs := decodeErrList(t, stderr)
	if len(errs) == 0 {
		t.Fatalf("no diagnostics in %q, want %s", stderr, code)
	}
	if string(errs[0].Code) != code {
		t.Fatalf("first diagnostic code = %s, want %s (stderr %q)", errs[0].Code, code, stderr)
	}
	return *errs[0]
}

// TestW40OuterGrantsOutsideRepoAreIgnored pins the end-to-end boundary: with
// the repository root at parent/repo, the attacker policy and audit grant in
// parent/ are outside the trust root. Every governed flag is E_POLICY, and the
// trusted foreign is E_FOREIGN.
func TestW40OuterGrantsOutsideRepoAreIgnored(t *testing.T) {
	root := copyW40Tree(t, "w40_1")
	repo := addW40Git(t, root, "parent", "repo")
	prog := filepath.Join(repo, "prog.belay")
	t.Setenv("BELAY_W40_ENV", "1")

	cases := [][]string{
		{"run", "--allow-unaudited-trusted", prog},
		{"run", "--fs-real", prog},
		{"run", "--foreign-env", "BELAY_W40_ENV", prog},
		{"run", "--as", "student", prog},
		{"run", "--no-enforce", prog},
	}
	for _, args := range cases {
		code, _, stderr := runCLI(t, "", args...)
		if code != 2 {
			t.Fatalf("%v exit = %d, want 2 (stderr %q)", args, code, stderr)
		}
		diag := requireW40Code(t, stderr, "E_POLICY")
		joined := strings.Join(diag.Hints, "\n")
		if !strings.Contains(joined, "ask the human") {
			t.Errorf("%v hints missing the human-repair instruction: %v", args, diag.Hints)
		}
		if strings.Contains(joined, belayerr.NoRepoHint) {
			t.Errorf("%v hints claim no repository root; parent/repo is one: %v", args, diag.Hints)
		}
		if strings.Contains(joined, filepath.Join(root, "parent", ".belay-policy")) {
			t.Errorf("%v hints name the outside-the-repository policy as resolved: %v", args, diag.Hints)
		}
	}

	code, _, stderr := runCLI(t, "", "check", filepath.Join(repo, "foreign_prog.belay"))
	if code != 2 {
		t.Fatalf("check foreign exit = %d, want 2 (stderr %q)", code, stderr)
	}
	diag := requireW40Code(t, stderr, "E_FOREIGN")
	joined := strings.Join(diag.Hints, "\n")
	if strings.Contains(joined, filepath.Join(root, "parent", ".belay-audit")) {
		t.Errorf("hints name the outside-the-repository audit file as resolved: %v", diag.Hints)
	}
	if strings.Contains(joined, belayerr.NoRepoHint) {
		t.Errorf("hints claim no repository root; parent/repo is one: %v", diag.Hints)
	}
}

// TestW40HumanRootPolicyGrantsLoudly pins the positive half: the human-owned
// policy at human/repo authorizes all six governed flags, and the run preamble
// names the grant and the authorizing file for each.
func TestW40HumanRootPolicyGrantsLoudly(t *testing.T) {
	root := copyW40Tree(t, "w40_1")
	repo := addW40Git(t, root, "human", "repo")
	prog := filepath.Join(repo, "prog.belay")
	fsProg := filepath.Join(repo, "fs.belay")
	policy := filepath.Join(repo, ".belay-policy")
	t.Setenv("BELAY_W40_ENV", "1")

	cases := []struct {
		flag string
		args []string
	}{
		{"--allow-unaudited-trusted", []string{"--allow-unaudited-trusted", prog}},
		{"--fs-real", []string{"--world", "local", "--fs-real", fsProg}},
		{"--foreign-env", []string{"--foreign-env", "BELAY_W40_ENV", prog}},
		{"--as", []string{"--as", "student", prog}},
		{"--no-enforce", []string{"--no-enforce", prog}},
	}
	for _, tc := range cases {
		args := append([]string{"run"}, tc.args...)
		code, stdout, stderr := runCLI(t, "", args...)
		if code != 0 {
			t.Fatalf("%v exit = %d, want 0 (stderr %q)", args, code, stderr)
		}
		want := "policy: grant " + tc.flag + " pre-authorized by " + policy
		if !strings.Contains(stdout, want) {
			t.Errorf("%v stdout missing %q:\n%s", args, want, stdout)
		}
	}
}

// TestW40NoRepoRefusedAtTheDoor pins the no-git refusal end to end: the fixture
// has no `.git` anywhere, so the agent-writable ancestor policy is refused and
// the diagnostic carries the shared no-root hint. The trusted foreign is
// E_FOREIGN with the same hint.
func TestW40NoRepoRefusedAtTheDoor(t *testing.T) {
	root := copyW40Tree(t, "w40_3")
	if w40HasGitAncestor(root) {
		t.Skip("temporary tree is inside a git repository; the no-repo fixture needs a bare tree")
	}

	code, _, stderr := runCLI(t, "", "run", "--as", "student", filepath.Join(root, "src", "prog.belay"))
	if code != 2 {
		t.Fatalf("run exit = %d, want 2 (stderr %q)", code, stderr)
	}
	diag := requireW40Code(t, stderr, "E_POLICY")
	if joined := strings.Join(diag.Hints, "\n"); !strings.Contains(joined, belayerr.NoRepoHint) {
		t.Errorf("hints missing the no-root explanation: %v", diag.Hints)
	}

	code, _, stderr = runCLI(t, "", "check", filepath.Join(root, "src", "foreign_prog.belay"))
	if code != 2 {
		t.Fatalf("check foreign exit = %d, want 2 (stderr %q)", code, stderr)
	}
	diag = requireW40Code(t, stderr, "E_FOREIGN")
	if joined := strings.Join(diag.Hints, "\n"); !strings.Contains(joined, belayerr.NoRepoHint) {
		t.Errorf("foreign hints missing the no-root explanation: %v", diag.Hints)
	}
}

// TestW40RepoRootGovernsOverOuter pins that the repository-root file is the
// trust root: --as (the only grant in repo/.belay-policy) runs, while the
// outer file's four other grants and the outer audit grant are inert.
func TestW40RepoRootGovernsOverOuter(t *testing.T) {
	root := copyW40Tree(t, "w40_5")
	repo := addW40Git(t, root, "repo")
	prog := filepath.Join(repo, "prog.belay")
	policy := filepath.Join(repo, ".belay-policy")

	code, stdout, stderr := runCLI(t, "", "run", "--as", "student", prog)
	if code != 0 {
		t.Fatalf("run --as exit = %d, want 0 (stderr %q)", code, stderr)
	}
	if want := "policy: grant --as pre-authorized by " + policy; !strings.Contains(stdout, want) {
		t.Errorf("stdout missing %q:\n%s", want, stdout)
	}

	for _, args := range [][]string{
		{"run", "--fs-real", prog},
		{"run", "--no-enforce", prog},
		{"run", "--allow-unaudited-trusted", prog},
	} {
		code, _, stderr := runCLI(t, "", args...)
		if code != 2 {
			t.Fatalf("%v exit = %d, want 2 (stderr %q)", args, code, stderr)
		}
		requireW40Code(t, stderr, "E_POLICY")
	}

	code, _, stderr = runCLI(t, "", "check", filepath.Join(repo, "foreign_prog.belay"))
	if code != 2 {
		t.Fatalf("check foreign exit = %d, want 2 (stderr %q)", code, stderr)
	}
	requireW40Code(t, stderr, "E_FOREIGN")
}

// TestW40NearestInsideRepoWins pins nearest-wins at the door: the source under
// repo/sub/deep resolves repo/sub/.belay-policy, so --as runs while the
// repository-root --fs-real and the outside-the-repository --no-enforce are
// both E_POLICY.
func TestW40NearestInsideRepoWins(t *testing.T) {
	root := copyW40Tree(t, "w40_6")
	repo := addW40Git(t, root, "repo")
	prog := filepath.Join(repo, "sub", "deep", "prog.belay")
	policy := filepath.Join(repo, "sub", ".belay-policy")

	code, stdout, stderr := runCLI(t, "", "run", "--as", "student", prog)
	if code != 0 {
		t.Fatalf("run --as exit = %d, want 0 (stderr %q)", code, stderr)
	}
	if want := "policy: grant --as pre-authorized by " + policy; !strings.Contains(stdout, want) {
		t.Errorf("stdout missing %q:\n%s", want, stdout)
	}

	for _, args := range [][]string{
		{"run", "--fs-real", prog},
		{"run", "--no-enforce", prog},
	} {
		code, _, stderr := runCLI(t, "", args...)
		if code != 2 {
			t.Fatalf("%v exit = %d, want 2 (stderr %q)", args, code, stderr)
		}
		requireW40Code(t, stderr, "E_POLICY")
	}
}
