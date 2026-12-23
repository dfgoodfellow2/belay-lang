package interp

// dbcore_dsn_test.go is pack-ization increment 4's test surface (design-
// sqlite-postgres-spec §2): the DSN rides the sealed store into the child's
// spawn env (BELAY_DB_DSN), an engine that needs a DSN and gets none fails
// loudly at the spawn seam, and the sqlite child's env gains nothing.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/belay-lang/belay/syntax"
)

// envSpyChild writes a tiny executable that records the environment the
// harness hands it and answers one healthy handshake. It is the spawn-level
// observation point for the DSN env contract: the child sees exactly the env
// the parent built, so the record file is the honest evidence. The binary is
// a stand-in for belay-db-pg at the seam (the real child needs a live
// Postgres; the env contract does not).
func envSpyChild(t *testing.T, dir string) (bin, envFile string) {
	t.Helper()
	envFile = filepath.Join(dir, "child.env")
	bin = filepath.Join(dir, "env-spy-child")
	script := "#!/bin/sh\nenv > " + envFile + "\necho '{\"id\":1,\"ok\":true}'\n"
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatalf("write env spy: %v", err)
	}
	return bin, envFile
}

// envLines reads the spy's record into a name→value map.
func envLines(t *testing.T, path string) map[string]string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read child env record: %v", err)
	}
	out := map[string]string{}
	for _, line := range strings.Split(string(raw), "\n") {
		if k, v, ok := strings.Cut(line, "="); ok && k != "" {
			out[k] = v
		}
	}
	return out
}

func pgDecl() *syntax.ForeignDecl {
	return &syntax.ForeignDecl{Name: "go.pg", Trusted: true, Engine: "go.postgres"}
}

// TestPostgresDSNRidesChildEnv pins the delivery contract: the resolved DSN
// travels to the child as spawn env BELAY_DB_DSN, on the same channel as
// BELAY_DB_PATH/TIER (design-sqlite-postgres-spec §1.3) — never argv,
// never the wire, and never in the harness's recorded lines.
func TestPostgresDSNRidesChildEnv(t *testing.T) {
	dir := t.TempDir()
	bin, envFile := envSpyChild(t, dir)
	h := &Harness{
		Binaries: map[string]string{"go.pg": bin},
		Timeout:  10 * time.Second,
	}
	g := NewGym(1, nil)
	g.SetForeignHarness(h)
	dsn := "postgres://belay:sekret@example.invalid:5432/app"
	if err := g.SetDBForeign(pgDecl(), filepath.Join(dir, "app.sqlite"), dsn, DBSeal{Key: testSealKeyEnv}); err != nil {
		t.Fatalf("SetDBForeign: %v", err)
	}
	defer g.Close()

	env := envLines(t, envFile)
	if got := env["BELAY_DB_DSN"]; got != dsn {
		t.Fatalf("child BELAY_DB_DSN = %q, want the resolved DSN", got)
	}
	// Sealed-at-rest I6: the seal key rides the same env channel, and the
	// at-rest mode is DELIVERED, never inferred — the pg foreign is sealed
	// (no `plain` opt-out), so the key arrives, not the plain marker.
	if got := env["BELAY_DB_SEAL_KEY"]; got != testSealKeyEnv {
		t.Fatalf("child BELAY_DB_SEAL_KEY = %q, want the resolved seal key", got)
	}
	if got, ok := env["BELAY_DB_SEAL"]; ok {
		t.Fatalf("child env carries %s=%q for a sealed foreign", "BELAY_DB_SEAL", got)
	}
	// The DSN is never recorded: the harness's enforcement lines carry foreign
	// NAMES (and env allowlist names), never a secret's value.
	for _, line := range h.Records(pgDecl()) {
		if strings.Contains(line, dsn) {
			t.Fatalf("harness record carries the DSN: %q", line)
		}
	}
	if got := g.DBBackend(); !strings.Contains(got, "go.pg") || strings.Contains(got, dsn) {
		t.Fatalf("DBBackend = %q: names the foreign, never the secret", got)
	}
}

// TestPostgresNoDSNRefusalAtSpawnSeam pins the interp-side backstop: a
// go.postgres foreign that reaches the child seam with no resolved DSN fails
// loudly BEFORE the child spawns — no silent empty-connect. The refusal names
// the provisioning command; the spy child never runs.
func TestPostgresNoDSNRefusalAtSpawnSeam(t *testing.T) {
	dir := t.TempDir()
	bin, envFile := envSpyChild(t, dir)
	h := &Harness{
		Binaries: map[string]string{"go.pg": bin},
		Timeout:  10 * time.Second,
	}
	g := NewGym(1, nil)
	g.SetForeignHarness(h)
	err := g.SetDBForeign(pgDecl(), filepath.Join(dir, "app.sqlite"), "", DBSeal{Key: testSealKeyEnv})
	if err == nil {
		t.Fatal("SetDBForeign with an empty DSN = nil, want the loud refusal")
	}
	if err.Code != "E_FOREIGN" {
		t.Fatalf("code = %s, want E_FOREIGN", err.Code)
	}
	if !strings.Contains(err.Msg, "resolved with no connection DSN") {
		t.Fatalf("message = %q, want the no-DSN refusal", err.Msg)
	}
	hints := strings.Join(err.Hints, "\n")
	if !strings.Contains(hints, "belay secrets set postgres.dsn") {
		t.Fatalf("hints = %q, want the provisioning command", hints)
	}
	if _, statErr := os.Stat(envFile); statErr == nil {
		t.Fatal("the child spawned despite the missing DSN")
	}
}

// TestDBEngineNeedsDSNSeam pins the door-side half of the seam: the exported
// predicate resolves the engine exactly as the child seam does, so a default
// (no `engine:` clause) declaration is go.sqlite and needs no DSN.
func TestDBEngineNeedsDSNSeam(t *testing.T) {
	if DBEngineNeedsDSN(nil) {
		t.Fatal("nil declaration: want false")
	}
	if DBEngineNeedsDSN(&syntax.ForeignDecl{Name: "go.sqlite", Trusted: true}) {
		t.Fatal("default engine: want false (sqlite owns a file path)")
	}
	if DBEngineNeedsDSN(&syntax.ForeignDecl{Name: "go.sqlite", Trusted: true, Engine: "go.sqlite"}) {
		t.Fatal("explicit go.sqlite: want false")
	}
	if !DBEngineNeedsDSN(pgDecl()) {
		t.Fatal("go.postgres: want true (ruling 4.2)")
	}
}

// TestSQLiteForeignEnvGainsNoDSN pins the no-change half: the sqlite child's
// env is exactly what it was before increment 4 minus the dead seed —
// path/tier/admin (BELAY_DB_SEED is GONE since I5: the child-side demo seed
// died) — and an empty DSN adds no BELAY_DB_DSN line.
func TestSQLiteForeignEnvGainsNoDSN(t *testing.T) {
	dir := t.TempDir()
	bin, envFile := envSpyChild(t, dir)
	h := &Harness{
		Binaries: map[string]string{"go.sqlite": bin},
		Timeout:  10 * time.Second,
	}
	g := NewGym(1, nil)
	g.SetForeignHarness(h)
	decl := &syntax.ForeignDecl{Name: "go.sqlite", Trusted: true}
	if err := g.SetDBForeign(decl, filepath.Join(dir, "app.sqlite"), "", DBSeal{Key: testSealKeyEnv}); err != nil {
		t.Fatalf("SetDBForeign: %v", err)
	}
	defer g.Close()

	env := envLines(t, envFile)
	for _, name := range []string{"BELAY_DB_PATH", "BELAY_DB_TIER", "BELAY_DB_ADMIN"} {
		if env[name] == "" {
			t.Fatalf("sqlite child env lost %s: %v", name, env)
		}
	}
	if _, ok := env["BELAY_DB_SEED"]; ok {
		t.Fatalf("sqlite child env still carries BELAY_DB_SEED (dead since I5): %v", env)
	}
	if _, ok := env["BELAY_DB_DSN"]; ok {
		t.Fatalf("sqlite child env gained BELAY_DB_DSN: %v", env)
	}
	// Sealed-at-rest I6: a sealed foreign (no `plain` opt-out) carries the
	// era-prefixed seal key, not the plain marker.
	if env["BELAY_DB_SEAL_KEY"] != testSealKeyEnv {
		t.Fatalf("child BELAY_DB_SEAL_KEY = %q, want the delivered seal key", env["BELAY_DB_SEAL_KEY"])
	}
	if got, ok := env["BELAY_DB_SEAL"]; ok {
		t.Fatalf("child env carries %s=%q for a sealed foreign", "BELAY_DB_SEAL", got)
	}
}
