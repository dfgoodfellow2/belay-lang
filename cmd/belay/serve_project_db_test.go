package main

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/belay-lang/belay/interp"
)

// RUN-5: the project-world serve E2E. The demo-world listener tests already
// pin the transport and the anti-oracle; this file proves the PRODUCTION shape:
// the world declares an fs_root, the database file lives beneath it, the
// audited foreign answers over the wire, and an escaping --db-path is refused
// before a socket opens.

func serveProjectDBFixture(t *testing.T) string {
	t.Helper()
	raw, err := os.ReadFile(fixture(filepath.Join("identity", "serve_project_db.belay")))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	return string(raw)
}

// TestServeProjectDBOverWire is the RUN-5 headline: a project world with a
// declared fs_root serves real SQL. Login mints the cookie, the cookie reads
// its own row (200), a non-owned id is the same 404 as missing (anti-oracle),
// and the file really lives under the declared root.
func TestServeProjectDBOverWire(t *testing.T) {
	program, root := writeDBRepo(t, "app.belay", serveProjectDBFixture(t), "--listen")
	dataDir := filepath.Join(root, "src", "data")
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		t.Fatal(err)
	}
	bin := belayDBBinary(t)
	keyFile := dbSealStore(t, root)

	cfg := serveConfig{
		seed:           1,
		fuel:           interp.DefaultFuel,
		world:          "local",
		foreigns:       foreignFlag{"go.sqlite": bin},
		dbPath:         "app.sqlite",
		secretsKeyFile: keyFile,
	}
	rt := loadDBRuntime(t, program, cfg)
	if !rt.dbMapped {
		t.Fatal("runtime did not map go.sqlite in the project world")
	}
	wantPath := filepath.Join(dataDir, "app.sqlite")
	if filepath.Clean(rt.dbPath) != filepath.Clean(wantPath) {
		t.Fatalf("db path = %q, want %q (beneath the declared root)", rt.dbPath, wantPath)
	}

	// The banner states the file and the declared root, not the demo surface.
	conf := interp.SelfConfinement{Applied: true, ABI: 4, PortRuled: true, Mechanism: "landlock"}
	banner := strings.Join(rt.bannerLines("127.0.0.1:43212", conf), "\n")
	if !strings.Contains(banner, "data: reads/writes "+rt.dbPath) {
		t.Errorf("banner does not name the db file:\n%s", banner)
	}
	if !strings.Contains(banner, "under fs root "+dataDir) {
		t.Errorf("banner does not name the declared root:\n%s", banner)
	}

	base := startHandler(t, rt)
	client := jarClient(t)

	resp, body := login(t, client, base, "student@demo.belay", "demo-student")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("login status = %d, body %q", resp.StatusCode, body)
	}
	sessionCookie(t, resp)
	elevateAndSeed(t, client, base)

	resp, err := client.Get(base + "/student/1/report")
	if err != nil {
		t.Fatalf("GET own row: %v", err)
	}
	own, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("own row status = %d, body %q", resp.StatusCode, own)
	}
	if !strings.Contains(string(own), "id: 1") || !strings.Contains(string(own), "owner: .s1") {
		t.Fatalf("own row = %q, want row 1 owned by s1", own)
	}

	resp, err = client.Get(base + "/student/5/report")
	if err != nil {
		t.Fatalf("GET other row: %v", err)
	}
	other, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("other row status = %d, want 404 (body %q)", resp.StatusCode, other)
	}
	if !strings.Contains(string(other), "LookupError.missing") {
		t.Fatalf("other row body = %q, want the coarse missing outcome", other)
	}

	resp, err = client.Get(base + "/student/count")
	if err != nil {
		t.Fatalf("GET count: %v", err)
	}
	countBody, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || strings.TrimSpace(string(countBody)) != "4" {
		t.Fatalf("count = %d %q, want 200 and 4", resp.StatusCode, countBody)
	}

	raw, err := os.ReadFile(rt.dbPath)
	if err != nil {
		t.Fatalf("read db file under the root: %v", err)
	}
	if len(raw) < 16 || string(raw[:16]) != "SQLite format 3\x00" {
		t.Fatalf("db file is not SQLite: %q", raw[:min(16, len(raw))])
	}
}

// TestServeProjectDBPathEscape pins the conjunction's path element in a
// project world: a --db-path that leaves the declared root is E_FS_CONFINE
// before a socket opens, and no file is created outside the root.
func TestServeProjectDBPathEscape(t *testing.T) {
	program, root := writeDBRepo(t, "app.belay", serveProjectDBFixture(t), "--listen")
	dataDir := filepath.Join(root, "src", "data")
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		t.Fatal(err)
	}
	bin := belayDBBinary(t)

	code, _, stderr := runCLI(t, "",
		"serve", "--listen", "127.0.0.1:0", "--world", "local",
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
