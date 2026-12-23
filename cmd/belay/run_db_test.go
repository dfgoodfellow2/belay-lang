package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/belay-lang/belay/check"
	"github.com/belay-lang/belay/syntax"
)

var (
	dbBinaryOnce sync.Once
	dbBinaryPath string
	dbBinaryErr  error
)

// belayDBBinary builds cmd/belay-db once per test process. The CLI tests spawn
// the real binary the harness would spawn; the fixture stays honest.
func belayDBBinary(t *testing.T) string {
	t.Helper()
	dbBinaryOnce.Do(func() {
		wd, err := os.Getwd()
		if err != nil {
			dbBinaryErr = err
			return
		}
		root := filepath.Dir(filepath.Dir(wd))
		dir, err := os.MkdirTemp("", "belay-db-cli-")
		if err != nil {
			dbBinaryErr = err
			return
		}
		out := filepath.Join(dir, "belay-db")
		cmd := exec.Command("go", "build", "-o", out, "./cmd/belay-db")
		cmd.Dir = root
		if build, err := cmd.CombinedOutput(); err != nil {
			dbBinaryErr = err
			t.Logf("go build output: %s", build)
			return
		}
		dbBinaryPath = out
	})
	if dbBinaryErr != nil {
		t.Fatalf("build belay-db: %v", dbBinaryErr)
	}
	return dbBinaryPath
}

// writeDBRepo lays out a repo with the human-owned policy, a real
// `.belay-audit` pin for go.sqlite, and the program. It returns the program
// path and the repo root.
func writeDBRepo(t *testing.T, name, content string, grants ...string) (program, root string) {
	t.Helper()
	program = writeRepoProgram(t, name, content, grants...)
	root = filepath.Dir(filepath.Dir(program))

	f, err := syntax.Parse(programDisplayName(name, content), []byte(content))
	if err != nil {
		t.Fatalf("parse fixture: %v", err)
	}
	var audit string
	for _, d := range f.Decls {
		if fd, ok := d.(*syntax.ForeignDecl); ok && fd.Name == "go.sqlite" {
			audit = "trusted go.sqlite hash " + check.ForeignHash(fd) + "\n"
		}
	}
	if audit == "" {
		t.Fatal("fixture has no go.sqlite declaration")
	}
	if err := os.WriteFile(filepath.Join(root, ".belay-audit"), []byte(audit), 0o644); err != nil {
		t.Fatal(err)
	}
	return program, root
}

func dbFixture(t *testing.T) string {
	t.Helper()
	raw, err := os.ReadFile(fixture(filepath.Join("identity", "db_sqlite.belay")))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	return string(raw)
}

// dbSealStore provisions the unlocked store + headless keyfile a sealed-at-
// rest mapped run or serve needs (sealed-at-rest I6, §9.2.1): the store is
// EMPTY — `db.key` auto-generates into it on the first sealed use, the
// postgres.dsn pattern — and the 0600 key file is the `--secrets-key-file`
// unlock door for the no-prompt test surface. It returns the key file.
func dbSealStore(t *testing.T, root string) string {
	t.Helper()
	dsnStore(t, root, "pw")
	keyFile := filepath.Join(t.TempDir(), "secrets.key")
	if err := os.WriteFile(keyFile, []byte("pw"), 0o600); err != nil {
		t.Fatal(err)
	}
	return keyFile
}

// seedDBRun runs the fixture's app-source seed route over the mapped child.
// A declared table starts EMPTY (storage-generalization ruling 5): the demo
// rows enter only through this run — real Belay source through the real
// identity/write path, never a hidden INSERT. keyFile is the headless
// --secrets-key-file unlock (sealed-at-rest I6: the db key auto-generates on
// this first sealed use).
func seedDBRun(t *testing.T, program, bin, dbPath, keyFile string) {
	t.Helper()
	code, stdout, stderr := runCLI(t, "",
		"run", "--as", "student",
		"--foreign", "go.sqlite="+bin,
		"--db-path", dbPath,
		"--secrets-key-file", keyFile,
		"--route", "POST /student/seed",
		program)
	if code != 0 {
		t.Fatalf("seed run: exit = %d, want 0 (stderr %q)", code, stderr)
	}
	if !strings.HasSuffix(stdout, "4\n") {
		t.Fatalf("seed run stdout = %q, want the seeded count 4", stdout)
	}
}

// TestRunDBDemoScopedRead is the CLI end-to-end: the demo world binds s1
// through `--as`, the seed route fills the EMPTY declared table through the
// real write path (I5, ruling 5), the mapped go.sqlite foreign answers from a
// REAL .sqlite file, and the row comes back with the store-stamped owner atom.
func TestRunDBDemoScopedRead(t *testing.T) {
	program, root := writeDBRepo(t, "app.belay", dbFixture(t), "--as")
	bin := belayDBBinary(t)
	dbPath := filepath.Join(t.TempDir(), "app.sqlite")
	keyFile := dbSealStore(t, root)
	seedDBRun(t, program, bin, dbPath, keyFile)

	code, stdout, stderr := runCLI(t, "",
		"run", "--as", "student",
		"--foreign", "go.sqlite="+bin,
		"--db-path", dbPath,
		"--secrets-key-file", keyFile,
		"--route", "POST /student/:id/report", "--param", "id=1",
		program)
	if code != 0 {
		t.Fatalf("exit = %d, want 0 (stderr %q)", code, stderr)
	}
	if stderr != "" {
		t.Fatalf("stderr = %q, want empty", stderr)
	}
	if !strings.Contains(stdout, "db: go.sqlite (sqlite foreign, persistent)") {
		t.Fatalf("stdout = %q, want the data-backend preamble", stdout)
	}
	if !strings.Contains(stdout, "Row{id: 1,") || !strings.Contains(stdout, "owner: .s1") {
		t.Fatalf("stdout = %q, want the owned row 1", stdout)
	}

	// The file is a real SQLite database, created under the configured path.
	raw, err := os.ReadFile(dbPath)
	if err != nil {
		t.Fatalf("read db file: %v", err)
	}
	if len(raw) < 16 || string(raw[:16]) != "SQLite format 3\x00" {
		t.Fatalf("db file is not SQLite: %q", raw[:min(16, len(raw))])
	}
}

// TestRunDBDemoOutOfScopeIsMissing is the anti-oracle over real SQL: after the
// app-source seed, s1 asking for s2's id returns the SAME answer as a missing
// row (404), not a denial that would reveal the row exists. The seed matters
// here: with an empty store the 404 proves nothing, so the miss must be
// demonstrated against a store where s1's own rows 1-4 are live.
func TestRunDBDemoOutOfScopeIsMissing(t *testing.T) {
	program, root := writeDBRepo(t, "app.belay", dbFixture(t), "--as")
	bin := belayDBBinary(t)
	dbPath := filepath.Join(t.TempDir(), "app.sqlite")
	keyFile := dbSealStore(t, root)
	seedDBRun(t, program, bin, dbPath, keyFile)

	code, stdout, stderr := runCLI(t, "",
		"run", "--as", "student",
		"--foreign", "go.sqlite="+bin,
		"--db-path", dbPath,
		"--secrets-key-file", keyFile,
		"--route", "POST /student/:id/report", "--param", "id=5",
		program)
	if code != 0 {
		t.Fatalf("exit = %d, want 0 (stderr %q)", code, stderr)
	}
	if !strings.Contains(stdout, `{"status":404,"error":"LookupError.missing"}`) {
		t.Fatalf("stdout = %q, want the 404 missing mapping", stdout)
	}
}

// TestRunDBDemoScopedCount reads the count through the scoped verb: after the
// app-source seed, s1's write scope owns exactly the four rows it inserted.
func TestRunDBDemoScopedCount(t *testing.T) {
	program, root := writeDBRepo(t, "app.belay", dbFixture(t), "--as")
	bin := belayDBBinary(t)
	dbPath := filepath.Join(t.TempDir(), "app.sqlite")
	keyFile := dbSealStore(t, root)
	seedDBRun(t, program, bin, dbPath, keyFile)

	code, stdout, stderr := runCLI(t, "",
		"run", "--as", "student",
		"--foreign", "go.sqlite="+bin,
		"--db-path", dbPath,
		"--secrets-key-file", keyFile,
		"--route", "POST /student/count",
		program)
	if code != 0 {
		t.Fatalf("exit = %d, want 0 (stderr %q)", code, stderr)
	}
	if !strings.HasSuffix(stdout, "4\n") {
		t.Fatalf("stdout = %q, want the scoped count 4", stdout)
	}
}

// TestRunDBUnmappedKeepsScratch is the regression: a run without --foreign is
// byte-identical to the sandbox tier (all ten rows, no db preamble, no file).
func TestRunDBUnmappedKeepsScratch(t *testing.T) {
	program, root := writeDBRepo(t, "app.belay", dbFixture(t), "--as")

	code, stdout, stderr := runCLI(t, "",
		"run", "--as", "student",
		"--route", "POST /student/count", program)
	if code != 0 {
		t.Fatalf("exit = %d, want 0 (stderr %q)", code, stderr)
	}
	if strings.Contains(stdout, "db: go.sqlite") {
		t.Fatalf("stdout = %q, want no data preamble on the ScratchDB tier", stdout)
	}
	// ScratchDB's scoped count for s1 is still the four rows of the sandbox's
	// determinism fixture (the sandbox tier KEEPS its fixture under ruling 5 —
	// only the foreign children seed nothing): the unmapped tier is unchanged,
	// not a different shape.
	if !strings.HasSuffix(stdout, "4\n") {
		t.Fatalf("stdout = %q, want the sandbox scoped count 4", stdout)
	}
	if _, err := os.Stat(filepath.Join(root, "src", "data", "belay.sqlite")); !os.IsNotExist(err) {
		t.Fatalf("unmapped run created a db file: %v", err)
	}
}

// TestRunDBPathEscapeConfined pins the confinement: a --db-path that leaves the
// declared root is E_FS_CONFINE before the foreign can spawn.
func TestRunDBPathEscapeConfined(t *testing.T) {
	const src = `world local {
  fs_root: "./data"
  capability DbCapability: DbRead
}

foreign trusted go.sqlite
  (op: String) -> Row
  engine: go.sqlite

fn main() -> Int
{
  0
}
`
	program, root := writeDBRepo(t, "app.belay", src)
	dataDir := filepath.Join(root, "src", "data")
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		t.Fatal(err)
	}
	bin := belayDBBinary(t)

	code, _, stderr := runCLI(t, "",
		"run", "--world", "local",
		"--foreign", "go.sqlite="+bin,
		"--db-path", "../escape.sqlite",
		program)
	if code != 4 {
		t.Fatalf("exit = %d, want 4 (stderr %q)", code, stderr)
	}
	err := decodeErr(t, stderr)
	if err.Code != "E_FS_CONFINE" {
		t.Fatalf("code = %s, want E_FS_CONFINE", err.Code)
	}
	if _, statErr := os.Stat(filepath.Join(root, "src", "escape.sqlite")); !os.IsNotExist(statErr) {
		t.Fatalf("escaping db path created a file outside the root: %v", statErr)
	}
}

// TestRunDBForeignCrashLoud pins the failure model at the CLI: a mapped child
// that exits immediately is E_FOREIGN (exit 4), never a silent ScratchDB run.
func TestRunDBForeignCrashLoud(t *testing.T) {
	program, root := writeDBRepo(t, "app.belay", dbFixture(t), "--as")
	dbPath := filepath.Join(t.TempDir(), "app.sqlite")
	// The store is provisioned so the E_FOREIGN verdict stays the crash: the
	// sealed-at-rest key resolution must succeed (the db.key auto-generates,
	// §9.2.1) BEFORE the child's own failure is the loud one.
	keyFile := dbSealStore(t, root)

	code, _, stderr := runCLI(t, "",
		"run", "--as", "student",
		"--foreign", "go.sqlite=/bin/true",
		"--db-path", dbPath,
		"--secrets-key-file", keyFile,
		"--route", "POST /student/:id/report", "--param", "id=1",
		program)
	if code != 4 {
		t.Fatalf("exit = %d, want 4 (stderr %q)", code, stderr)
	}
	err := decodeErr(t, stderr)
	if err.Code != "E_FOREIGN" {
		t.Fatalf("code = %s, want E_FOREIGN", err.Code)
	}
	if !strings.Contains(err.Msg, "did not start") && !strings.Contains(err.Msg, "connection lost") {
		t.Fatalf("message = %q, want a loud startup/crash diagnostic", err.Msg)
	}
}

// TestRunDBNoStoreRefusesNamesTheInit is the sealed-by-default door refusal
// (sealed-at-rest I6, §9.2.1): a mapped sqlite engine with NO secrets store
// refuses E_SECRET_MISSING naming `belay secrets init` and the db.key
// auto-generation — a locked or missing store is never a plaintext run, and
// the refusal is the first thing the human sees.
func TestRunDBNoStoreRefusesNamesTheInit(t *testing.T) {
	program, _ := writeDBRepo(t, "app.belay", dbFixture(t), "--as")
	bin := belayDBBinary(t)
	dbPath := filepath.Join(t.TempDir(), "app.sqlite")

	code, stdout, stderr := runCLI(t, "",
		"run", "--as", "student",
		"--foreign", "go.sqlite="+bin,
		"--db-path", dbPath,
		"--route", "POST /student/count",
		program)
	if code != 1 {
		t.Fatalf("exit = %d, want 1 (stdout %q stderr %q)", code, stdout, stderr)
	}
	err := decodeErr(t, stderr)
	if err.Code != "E_SECRET_MISSING" {
		t.Fatalf("code = %s, want E_SECRET_MISSING", err.Code)
	}
	if !strings.Contains(err.Msg, "no store was unlocked") {
		t.Fatalf("message = %q, want the no-store refusal", err.Msg)
	}
	hints := strings.Join(err.Hints, "\n")
	for _, want := range []string{
		"belay secrets init",
		"db.key` auto-generates",
		"--secrets-key-file",
	} {
		if !strings.Contains(hints, want) {
			t.Fatalf("hints = %q, want %q", hints, want)
		}
	}
	// The refusal precedes any child spawn and any at-rest file.
	if strings.Contains(stdout, "db:") {
		t.Fatalf("stdout = %q, want no data-backend preamble", stdout)
	}
	if _, statErr := os.Stat(dbPath); !os.IsNotExist(statErr) {
		t.Fatalf("a refused run created the db file: %v", statErr)
	}
}
