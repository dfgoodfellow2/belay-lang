package main

// db_dsn_test.go is pack-ization increment 4's cmd/belay test surface (design-
// sqlite-postgres-spec §2): resolveDBDSN's two honest refusals (no unlocked
// store / no `postgres.dsn` secret) are pinned verbatim at the unit surface,
// and the run + serve doors prove the refusal lands before any child spawns
// — never a silent fallback to sqlite.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/belay-lang/belay/check"
	belayerr "github.com/belay-lang/belay/errors"
	"github.com/belay-lang/belay/secretsstore"
	"github.com/belay-lang/belay/syntax"
)

// dsnStore provisions a real store at dir and returns the unlocked handle.
func dsnStore(t *testing.T, dir, pass string, kv ...string) *secretsstore.Handle {
	t.Helper()
	if err := secretsstore.Init(dir, pass); err != nil && err != secretsstore.ErrExists {
		t.Fatalf("init store: %v", err)
	}
	for i := 0; i+1 < len(kv); i += 2 {
		if err := secretsstore.Set(dir, pass, kv[i], kv[i+1], true); err != nil {
			t.Fatalf("set %s: %v", kv[i], err)
		}
	}
	h, err := secretsstore.Open(dir, pass)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(h.Close)
	return h
}

// TestResolveDBDSNFromUnlockedStore pins the happy path: the value leaves the
// handle exactly once, verbatim.
func TestResolveDBDSNFromUnlockedStore(t *testing.T) {
	h := dsnStore(t, t.TempDir(), "pw", "postgres.dsn", "postgres://belay:sekret@example.invalid:5432/app")
	dsn, rerr := resolveDBDSN(h)
	if rerr != nil {
		t.Fatalf("resolveDBDSN: %v", rerr)
	}
	if dsn != "postgres://belay:sekret@example.invalid:5432/app" {
		t.Fatalf("dsn = %q, want the provisioned value", dsn)
	}
}

// TestResolveDBDSNNoUnlockedStore pins refusal 1 verbatim: a nil handle (no
// store on disk, or none was opened) refuses naming the store and both the
// provisioning command and the unlock door — never a silent fallback.
func TestResolveDBDSNNoUnlockedStore(t *testing.T) {
	dsn, rerr := resolveDBDSN(nil)
	if rerr == nil {
		t.Fatal("resolveDBDSN(nil) = nil refusal, want E_SECRET_MISSING")
	}
	if dsn != "" {
		t.Fatalf("dsn = %q, want empty", dsn)
	}
	if rerr.Code != belayerr.ESecretMissing {
		t.Fatalf("code = %s, want E_SECRET_MISSING", rerr.Code)
	}
	if want := "the go.postgres engine reads its connection DSN from the `.belay-secrets` store, but no store was unlocked"; rerr.Msg != want {
		t.Fatalf("message = %q, want %q", rerr.Msg, want)
	}
	hints := strings.Join(rerr.Hints, "\n")
	for _, want := range []string{
		"provision the DSN: `belay secrets set postgres.dsn`",
		"answer the passphrase prompt, or pass --secrets-key-file <file> on headless hosts",
	} {
		if !strings.Contains(hints, want) {
			t.Fatalf("hints = %q, want %q", hints, want)
		}
	}
}

// TestResolveDBDSNSecretMissing pins refusal 2 verbatim: an unlocked store
// without `postgres.dsn` refuses with the canonical E_SECRET_MISSING shape —
// the exact secret name and the provisioning command.
func TestResolveDBDSNSecretMissing(t *testing.T) {
	h := dsnStore(t, t.TempDir(), "pw")
	dsn, rerr := resolveDBDSN(h)
	if rerr == nil {
		t.Fatal("resolveDBDSN without the secret = nil refusal, want E_SECRET_MISSING")
	}
	if dsn != "" {
		t.Fatalf("dsn = %q, want empty", dsn)
	}
	if want := "declared secret `postgres.dsn` has no provisioned value"; rerr.Msg != want {
		t.Fatalf("message = %q, want %q", rerr.Msg, want)
	}
	hints := strings.Join(rerr.Hints, "\n")
	if !strings.Contains(hints, "belay secrets set postgres.dsn") {
		t.Fatalf("hints = %q, want the provisioning command", hints)
	}
}

// TestResolveDBDSNEmptySecretRefused pins the whitespace guard: an empty or
// blank provisioned value is a refusal, never a silently delivered empty
// connect string.
func TestResolveDBDSNEmptySecretRefused(t *testing.T) {
	h := dsnStore(t, t.TempDir(), "pw", "postgres.dsn", "   ")
	dsn, rerr := resolveDBDSN(h)
	if rerr == nil {
		t.Fatal("resolveDBDSN with a blank secret = nil refusal, want E_SECRET_MISSING")
	}
	if dsn != "" {
		t.Fatalf("dsn = %q, want empty", dsn)
	}
	if !strings.Contains(rerr.Msg, "secret `postgres.dsn` is provisioned but empty") {
		t.Fatalf("message = %q, want the blank-secret refusal", rerr.Msg)
	}
}

// pgFixture is the minimal demo-world program whose foreign resolves to the
// go.postgres engine. It mirrors testdata/identity/db_sqlite.belay with the
// `engine:` clause.
const pgFixture = `module db_pg exposing ()

role Student
scope Student(id: Int) for Student

foreign trusted go.pg
  (op: String) -> Row
  engine: go.postgres

route POST /student/count
  (p: Principal<Student, Write>, db: DbCapability) -> Int
{
  let s = db.scoped(p)
  s.count()
}
`

// writePGRepo lays out the repo with the human-owned policy and a real
// `.belay-audit` pin for the pg foreign (the same shape writeDBRepo builds
// for go.sqlite).
func writePGRepo(t *testing.T, name, content, foreign string, grants ...string) (program, root string) {
	t.Helper()
	program = writeRepoProgram(t, name, content, grants...)
	root = filepath.Dir(filepath.Dir(program))

	f, err := syntax.Parse(programDisplayName(name, content), []byte(content))
	if err != nil {
		t.Fatalf("parse fixture: %v", err)
	}
	var audit string
	for _, d := range f.Decls {
		if fd, ok := d.(*syntax.ForeignDecl); ok && fd.Name == foreign {
			audit = "trusted " + foreign + " hash " + check.ForeignHash(fd) + "\n"
		}
	}
	if audit == "" {
		t.Fatalf("fixture has no %s declaration", foreign)
	}
	if err := os.WriteFile(filepath.Join(root, ".belay-audit"), []byte(audit), 0o644); err != nil {
		t.Fatal(err)
	}
	return program, root
}

// TestRunDoorPostgresNoStoreRefuses is the run-door end-to-end: a
// go.postgres program with NO secrets store refuses loudly (E_SECRET_MISSING
// naming the store and `belay secrets set postgres.dsn`) before any child
// spawns — the sqlite child it was mapped to never runs, so there is no
// silent fallback.
func TestRunDoorPostgresNoStoreRefuses(t *testing.T) {
	program, _ := writePGRepo(t, "app.belay", pgFixture, "go.pg", "--as")
	bin := belayDBBinary(t)
	dbPath := filepath.Join(t.TempDir(), "app.sqlite")

	code, stdout, stderr := runCLI(t, "",
		"run", "--as", "student",
		"--foreign", "go.pg="+bin,
		"--db-path", dbPath,
		"--route", "POST /student/count",
		program)
	if code != 1 {
		t.Fatalf("exit = %d, want 1 (stdout %q stderr %q)", code, stdout, stderr)
	}
	if !strings.Contains(stderr, "no store was unlocked") {
		t.Fatalf("stderr = %q, want the no-store refusal", stderr)
	}
	if !strings.Contains(stderr, "belay secrets set postgres.dsn") {
		t.Fatalf("stderr = %q, want the provisioning command", stderr)
	}
	if strings.Contains(stdout, "db:") {
		t.Fatalf("stdout = %q, want no data-backend preamble", stdout)
	}
}

// TestRunDoorPostgresUnlockedButNoSecretRefuses is the second honest refusal
// at the door: the store IS unlocked (--secrets-key-file, the headless path)
// but holds no `postgres.dsn`, so the run refuses with the canonical
// E_SECRET_MISSING naming the secret and the provisioning command.
func TestRunDoorPostgresUnlockedButNoSecretRefuses(t *testing.T) {
	program, root := writePGRepo(t, "app.belay", pgFixture, "go.pg", "--as")
	bin := belayDBBinary(t)
	dbPath := filepath.Join(t.TempDir(), "app.sqlite")
	dsnStore(t, root, "pw") // provisioned store, no postgres.dsn

	keyFile := filepath.Join(t.TempDir(), "key")
	if err := os.WriteFile(keyFile, []byte("pw"), 0o600); err != nil {
		t.Fatal(err)
	}

	code, stdout, stderr := runCLI(t, "",
		"run", "--as", "student",
		"--foreign", "go.pg="+bin,
		"--db-path", dbPath,
		"--route", "POST /student/count",
		"--secrets-key-file", keyFile,
		program)
	if code != 1 {
		t.Fatalf("exit = %d, want 1 (stdout %q stderr %q)", code, stdout, stderr)
	}
	if !strings.Contains(stderr, "declared secret `postgres.dsn` has no provisioned value") {
		t.Fatalf("stderr = %q, want the missing-secret refusal", stderr)
	}
	if !strings.Contains(stderr, "belay secrets set postgres.dsn") {
		t.Fatalf("stderr = %q, want the provisioning command", stderr)
	}
	if strings.Contains(stdout, "db:") {
		t.Fatalf("stdout = %q, want no data-backend preamble", stdout)
	}
}

// TestServeDoorPostgresNoStoreRefuses pins the serve door's unlocked-at-serve
// story: a go.postgres program with no secrets store refuses at loadServe,
// before a socket opens or a child spawns.
func TestServeDoorPostgresNoStoreRefuses(t *testing.T) {
	program, _ := writePGRepo(t, "app.belay", pgFixture, "go.pg", "--listen")
	bin := belayDBBinary(t)
	dbPath := filepath.Join(t.TempDir(), "app.sqlite")

	cfg := dbServeConfig(bin, dbPath)
	cfg.foreigns = foreignFlag{"go.pg": bin}
	var out, errText strings.Builder
	rt, code := loadServe(oneSourceFile(program), program, cfg, &out, &errText)
	if rt != nil || code != 1 {
		t.Fatalf("loadServe = rt %v code %d, want a refusal with code 1", rt, code)
	}
	if !strings.Contains(errText.String(), "no store was unlocked") {
		t.Fatalf("stderr = %q, want the no-store refusal", errText.String())
	}
	if strings.Contains(out.String(), "db:") {
		t.Fatalf("stdout = %q, want no data-backend banner", out.String())
	}
}

// TestServeDoorPostgresUnlockedButNoSecretRefuses covers the serve unlock
// path for a world that declares no body-facing secrets: the store is opened
// via the key file (no prompt), `postgres.dsn` is absent, and the refusal
// names the exact secret.
func TestServeDoorPostgresUnlockedButNoSecretRefuses(t *testing.T) {
	program, root := writePGRepo(t, "app.belay", pgFixture, "go.pg", "--listen")
	bin := belayDBBinary(t)
	dbPath := filepath.Join(t.TempDir(), "app.sqlite")
	dsnStore(t, root, "pw")

	keyFile := filepath.Join(t.TempDir(), "key")
	if err := os.WriteFile(keyFile, []byte("pw"), 0o600); err != nil {
		t.Fatal(err)
	}

	cfg := dbServeConfig(bin, dbPath)
	cfg.foreigns = foreignFlag{"go.pg": bin}
	cfg.secretsKeyFile = keyFile
	var out, errText strings.Builder
	rt, code := loadServe(oneSourceFile(program), program, cfg, &out, &errText)
	if rt != nil || code != 1 {
		t.Fatalf("loadServe = rt %v code %d, want a refusal with code 1", rt, code)
	}
	if !strings.Contains(errText.String(), "declared secret `postgres.dsn` has no provisioned value") {
		t.Fatalf("stderr = %q, want the missing-secret refusal", errText.String())
	}
}

// TestServeDoorPostgresDSNReachesTheChild is the serve-level delivery pin:
// with the store unlocked and `postgres.dsn` provisioned, the child seam
// receives the DSN (observed through the env spy, since the real pg child
// needs a live Postgres).
func TestServeDoorPostgresDSNReachesTheChild(t *testing.T) {
	dir := t.TempDir()
	envFile := filepath.Join(dir, "child.env")
	bin := filepath.Join(dir, "env-spy-child")
	script := "#!/bin/sh\nenv > " + envFile + "\necho '{\"id\":1,\"ok\":true}'\n"
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}

	program, root := writePGRepo(t, "app.belay", pgFixture, "go.pg", "--listen")
	dbPath := filepath.Join(dir, "app.sqlite")
	dsn := "postgres://belay:sekret@example.invalid:5432/app"
	dsnStore(t, root, "pw", "postgres.dsn", dsn)

	keyFile := filepath.Join(dir, "key")
	if err := os.WriteFile(keyFile, []byte("pw"), 0o600); err != nil {
		t.Fatal(err)
	}

	cfg := dbServeConfig(bin, dbPath)
	cfg.foreigns = foreignFlag{"go.pg": bin}
	cfg.secretsKeyFile = keyFile
	var out, errText strings.Builder
	rt, code := loadServe(oneSourceFile(program), program, cfg, &out, &errText)
	if rt == nil {
		t.Fatalf("loadServe = code %d, want a runtime (stderr %q)", code, errText.String())
	}
	defer rt.gym.Close()

	raw, err := os.ReadFile(envFile)
	if err != nil {
		t.Fatalf("read child env record: %v", err)
	}
	if !strings.Contains(string(raw), "BELAY_DB_DSN="+dsn) {
		t.Fatalf("child env = %q, want the DSN", raw)
	}
	// Sealed-at-rest I6: the second store-sourced need rides the same spawn —
	// the auto-generated `db.key` (era-1 grammar) reaches the child as
	// BELAY_DB_SEAL_KEY, and the plaintext opt-out marker is ABSENT.
	if !strings.Contains(string(raw), "BELAY_DB_SEAL_KEY=era=1:") {
		t.Fatalf("child env = %q, want the auto-generated seal key (era=1 grammar)", raw)
	}
	if strings.Contains(string(raw), "BELAY_DB_SEAL=") {
		t.Fatalf("child env = %q, want no plaintext opt-out marker alongside the key", raw)
	}
	// The value is never recorded on the consent surface.
	// The value is never recorded on the consent surface.
	if strings.Contains(out.String(), dsn) {
		t.Fatalf("banner leaked the DSN: %q", out.String())
	}
}
