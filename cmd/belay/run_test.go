package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	belayerr "github.com/belay-lang/belay/errors"
)

// decodeErr decodes the single structured diagnostic that a runtime failure
// writes (check failures write a JSON array; runtime failures write one object).
func decodeErr(t *testing.T, stream string) *belayerr.Err {
	t.Helper()
	var e belayerr.Err
	if err := json.Unmarshal([]byte(stream), &e); err != nil {
		t.Fatalf("decode diagnostic %q: %v", stream, err)
	}
	return &e
}

// TestRunDemoHappyPath runs the worked demo fixture through the real driver.
func TestRunDemoHappyPath(t *testing.T) {
	code, stdout, stderr := runCLI(t, "", "run", "--seed", "42", fixture("run_demo.belay"))
	if code != 0 {
		t.Fatalf("exit = %d, want 0 (stderr %q)", code, stderr)
	}
	if stderr != "" {
		t.Fatalf("stderr = %q, want empty", stderr)
	}
	if !strings.Contains(stdout, "Row{id: 1, name: ") {
		t.Fatalf("stdout = %q, want a rendered row", stdout)
	}
	if !strings.Contains(stdout, "/scratch/row.txt") {
		t.Fatalf("stdout = %q, want the fs effect", stdout)
	}
	// M36b: the teacher scope sees the 8 rows in school sch1; `count_for(p)`
	// is scoped, so the demo's final value is 8 rather than the unscoped 10.
	if !strings.HasSuffix(stdout, "\n8\n") {
		t.Fatalf("stdout = %q, want the rendered final value 8", stdout)
	}
	// C1-3a: the entry binder mints the canonical `mint:` receipt ahead of the
	// program's effects (both tiers, cross-tier parity). The output is now the
	// mint line, 7 effect lines, and the final value; TrimSuffix drops the final
	// newline, leaving 8 separators.
	if !strings.HasPrefix(stdout, "mint: h=1 role=Teacher user=t1 school=sch1 write=0 exp=0\n") {
		t.Fatalf("stdout = %q, want the entry mint receipt first", stdout)
	}
	if got := strings.Count(strings.TrimSuffix(stdout, "\n"), "\n"); got != 8 {
		t.Fatalf("lines before the final value = %d, want 8\nstdout = %q", got, stdout)
	}
}

// TestRunReproducible proves the same seed produces byte-identical output on
// two separate runs (fresh process state, fresh gym).
func TestRunReproducible(t *testing.T) {
	firstCode, firstOut, firstErr := runCLI(t, "", "run", "--seed", "42", fixture("run_demo.belay"))
	secondCode, secondOut, secondErr := runCLI(t, "", "run", "--seed", "42", fixture("run_demo.belay"))
	if firstCode != 0 || secondCode != 0 {
		t.Fatalf("exits = %d, %d (stderr %q / %q)", firstCode, secondCode, firstErr, secondErr)
	}
	if firstOut != secondOut {
		t.Fatalf("same seed diverged:\nfirst:\n%s\nsecond:\n%s", firstOut, secondOut)
	}
}

// TestRunSeedChangesOutput shows the seed actually drives ScratchDb rows and
// the random stream.
func TestRunSeedChangesOutput(t *testing.T) {
	_, one, errOne := runCLI(t, "", "run", "--seed", "1", fixture("run_demo.belay"))
	_, two, errTwo := runCLI(t, "", "run", "--seed", "2", fixture("run_demo.belay"))
	if errOne != "" || errTwo != "" {
		t.Fatalf("stderr = %q / %q", errOne, errTwo)
	}
	if one == two {
		t.Fatalf("different seeds produced identical output:\n%s", one)
	}
}

// TestRunFuelExitsFour drives an unbounded recursion past a small fuel budget.
func TestRunFuelExitsFour(t *testing.T) {
	path := writeTemp(t, "spin.belay", `fn spin(n: Int) -> Int
{
  spin(n)
}

role Student

fn main(p: Principal<Student>, db: DbCapability<Int>) -> Int
{
  spin(1)
}
`)
	code, stdout, stderr := runCLI(t, "", "run", "--fuel", "20", path)
	if code != 4 {
		t.Fatalf("exit = %d, want 4 (stderr %q)", code, stderr)
	}
	// C1-3a: the entry binder mints the Principal receipt before the body runs,
	// so the mint line legitimately precedes the fuel exit. The binder is
	// identity infrastructure, not program work, and charges no fuel; `spin(1)`
	// then exhausts the budget before producing any effect. Adapting to the real
	// behavior here, not weakening it: the fuel stop still wins the exit code.
	wantMint := "mint: h=1 role=Student user=s1 school= write=0 exp=0\n"
	if stdout != wantMint {
		t.Fatalf("stdout = %q, want the entry mint receipt %q", stdout, wantMint)
	}
	err := decodeErr(t, stderr)
	if err.Code != "E_FUEL" {
		t.Fatalf("diagnostic = %s, want E_FUEL", stderr)
	}
}

// TestRunNoMainExitsFour rejects an ambiguous entry point as a runtime error.
func TestRunNoMainExitsFour(t *testing.T) {
	path := writeTemp(t, "no_main.belay", `fn alpha() -> Int
{
  1
}

fn beta() -> Int
{
  2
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
	if err.Code != "E_NO_MAIN" {
		t.Fatalf("diagnostic = %s, want E_NO_MAIN", stderr)
	}
}

// TestRunHolesExitTwo keeps incompleteness on the check side of the exit-code
// split: a hole is a program error (2), not a runtime stop (4).
func TestRunHolesExitTwo(t *testing.T) {
	code, stdout, stderr := runCLI(t, "", "run", fixture("holes.belay"))
	if code != 2 {
		t.Fatalf("exit = %d, want 2 (stderr %q)", code, stderr)
	}
	if stdout != "" {
		t.Fatalf("stdout = %q, want empty", stdout)
	}
	errs := decodeErrList(t, stderr)
	found := false
	for _, e := range errs {
		if e.Code == "E_HOLE" {
			found = true
		}
	}
	if !found {
		t.Fatalf("diagnostics = %s, want E_HOLE", stderr)
	}
}

// TestRunStdin reads a program from standard input named with `-` — the
// deliberate stdin source, never an implicit wait (see noSource).
func TestRunStdin(t *testing.T) {
	src := `module stdin exposing ()

fn main() -> Int
{
  5
}
`
	code, stdout, stderr := runCLI(t, src, "run", "-")
	if code != 0 {
		t.Fatalf("exit = %d, want 0 (stderr %q)", code, stderr)
	}
	if stdout != "5\n" {
		t.Fatalf("stdout = %q, want \"5\\n\"", stdout)
	}
}

// TestRunRealFSWorld pins the M28b split end to end: the same program runs in
// the sandbox and the real tier with identical stdout, the real tier writes the
// declared root, and the sandbox never touches the host.
func TestRunRealFSWorld(t *testing.T) {
	tmp := t.TempDir()
	root := filepath.Join(tmp, "data")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	src := fmt.Sprintf(`world local {
  fs_root: %q
  capability FsCapability: FsRead, FsWrite
  capability PrintCapability: Print
}

fn main(fs: FsCapability, out: PrintCapability) -> Bool
{
  let w = fs.write("notes/report.txt", "hello")
  let r = fs.read("notes/report.txt")
  out.print(r)
  let m = fs.read("/etc/passwd")
  out.print(m)
  fs.exists("notes/report.txt")
}
`, root)
	// M39: --fs-real is a governed flag, so the human grant must exist in a
	// policy above the source. writeRepoProgram lays out that fake repository.
	prog := writeRepoProgram(t, "real_fs.belay", src, "--fs-real")
	written := filepath.Join(root, "notes", "report.txt")

	// Sandbox (the default): virtual fs, no host writes.
	code, sandboxOut, sandboxErr := runCLI(t, "", "run", "--world", "local", prog)
	if code != 0 {
		t.Fatalf("sandbox exit = %d, want 0 (stderr %q)", code, sandboxErr)
	}
	if _, err := os.Stat(written); !os.IsNotExist(err) {
		t.Fatalf("sandbox run touched the host: stat = %v", err)
	}

	// Real tier: the same program, the same values, real files confined to root.
	// M39/S2: the real tier's stdout is NOT byte-identical to the sandbox's any
	// more — the grant is recorded in the preamble, naming the confinement. The
	// sandbox run stays byte-identical to the pre-M39 output.
	code, realOut, realErr := runCLI(t, "", "run", "--world", "local", "--fs-real", prog)
	if code != 0 {
		t.Fatalf("real exit = %d, want 0 (stderr %q)", code, realErr)
	}
	want := "Result.ok(\"hello\")\nResult.err(LookupError.missing)\ntrue\n"
	if sandboxOut != want {
		t.Fatalf("sandbox stdout = %q, want %q", sandboxOut, want)
	}
	resolvedRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatalf("resolve root: %v", err)
	}
	policyLine := fmt.Sprintf("policy: grant --fs-real pre-authorized by %s\n", policyPathFor(prog))
	grant := fmt.Sprintf("fs: real host I/O confined to declared roots [%s]\n", resolvedRoot)
	// M42 batch 2: a governed run also emits the claim headline before the
	// grant lines, so the tail is the unchanged M39 preamble plus the result.
	if !strings.HasSuffix(realOut, policyLine+grant+want) {
		t.Fatalf("real stdout = %q, want the policy line, grant line, and %q", realOut, want)
	}
	if !strings.Contains(realOut, "headline:") || !strings.Contains(realOut, "world: local") {
		t.Fatalf("real stdout = %q, want the M42 claim headline", realOut)
	}
	data, err := os.ReadFile(written)
	if err != nil || string(data) != "hello" {
		t.Fatalf("real file = %q, %v; want hello", data, err)
	}
}

// TestRunRealFSGrantNeedsRoots pins the two-layer gate: --fs-real needs BOTH a
// grant (standing or per-run) AND a declared confinement. Without a grant the
// run is refused at the policy door; with a grant but no world that declares a
// root, there is nothing to be granted and the run is still refused, one layer
// deeper.
func TestRunRealFSGrantNeedsRoots(t *testing.T) {
	// Layer 1 — no grant: the shipped zero-grant policy refuses the flag
	// outright, before roots are even consulted.
	code, _, stderr := runCLI(t, "", "run", "--fs-real", fixture("run_demo.belay"))
	if code != 2 {
		t.Fatalf("exit = %d, want 2", code)
	}
	if list := decodeErrList(t, stderr); len(list) == 0 || list[0].Code != belayerr.EPolicy {
		t.Fatalf("diagnostics = %v, want E_POLICY naming --fs-real", list)
	}
	// Layer 2 — grant, still no roots: the per-run token satisfies the policy
	// tier and the run now fails one layer deeper at the E_WORLD door.
	t.Setenv("BELAY_GRANTS", grantEnv("--fs-real", "ENV", time.Now().Add(time.Hour), "test"))
	code, _, stderr = runCLI(t, "", "run", "--fs-real", fixture("run_demo.belay"))
	if code != 2 {
		t.Fatalf("exit = %d, want 2", code)
	}
	e := decodeErr(t, stderr)
	if e.Code != belayerr.EWorld || !strings.Contains(e.Msg, "--fs-real") {
		t.Fatalf("diagnostic = %#v, want E_WORLD naming --fs-real", e)
	}
}

// TestRunAsBannerAndDelegation pins the M36a harness identity at the CLI:
// `--as student` prints the loud banner, binds the seeded Principal, and the
// delegation is visible to the program as an audit event.
func TestRunAsBannerAndDelegation(t *testing.T) {
	path := writeRepoProgram(t, "as.belay", `role Student

fn main(p: Principal<Student>, out: PrintCapability, log: AuditCapability) -> Int
{
  let _ = out.print(p)
  let entries = log.entries()
  let _ = out.print(entries)
  0
}
`, "--as")
	code, stdout, stderr := runCLI(t, "", "run", "--as", "student", path)
	if code != 0 {
		t.Fatalf("exit = %d, want 0 (stderr %q)", code, stderr)
	}
	if !strings.Contains(stdout, "identity: s1 (Student, scope Student(s1))") {
		t.Errorf("stdout missing the identity banner:\n%s", stdout)
	}
	if !strings.Contains(stdout, "<principal Student>") {
		t.Errorf("stdout missing the bound Principal:\n%s", stdout)
	}
	if !strings.Contains(stdout, "delegated_by: .test_harness") {
		t.Errorf("stdout missing the audit delegation:\n%s", stdout)
	}
	if !strings.Contains(stdout, "policy: grant --as pre-authorized by ") {
		t.Errorf("stdout missing the policy pre-authorization record:\n%s", stdout)
	}
}

// TestRunAsRejectsUnknownSelector pins the usage error: an unknown --as value
// is not silently ignored.
func TestRunAsRejectsUnknownSelector(t *testing.T) {
	path := writeTemp(t, "as.belay", `role Student

fn main(p: Principal<Student>) -> Int { 0 }
`)
	code, _, stderr := runCLI(t, "", "run", "--as", "wizard", path)
	if code != 2 {
		t.Fatalf("exit = %d, want 2 (stderr %q)", code, stderr)
	}
	if !strings.Contains(stderr, "want student, teacher, or admin") {
		t.Errorf("stderr = %q, want the selector usage error", stderr)
	}
}

// TestRunAsOutsideDemoIsEWorld pins the harness boundary: --as is a demo
// affordance and cannot be inherited by a production world.
func TestRunAsOutsideDemoIsEWorld(t *testing.T) {
	path := writeTemp(t, "as.belay", `role Student

fn main(p: Principal<Student>) -> Int { 0 }
`)
	code, _, stderr := runCLI(t, "", "run", "--as", "student", "--world", "apsis", path)
	if code != 2 {
		t.Fatalf("exit = %d, want 2 (stderr %q)", code, stderr)
	}
	if !strings.Contains(stderr, "E_WORLD") || !strings.Contains(stderr, "test-harness identity") {
		t.Errorf("stderr = %q, want E_WORLD naming the harness boundary", stderr)
	}
}
