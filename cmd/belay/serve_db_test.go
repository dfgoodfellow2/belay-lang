package main

import (
	"bytes"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/belay-lang/belay/interp"
)

// RUN-4: the listener over real data. These tests bind a real loopback port,
// log in with the cookie jar, and read a scoped row that comes from a real
// SQLite file behind the audited go.sqlite foreign. The anti-oracle and the
// unmapped ScratchDB regression are pinned over HTTP, not just at the CLI.

func serveDBFixture(t *testing.T) string {
	t.Helper()
	raw, err := os.ReadFile(fixture(filepath.Join("identity", "serve_db.belay")))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	return string(raw)
}

// loadDBRuntime loads a serve runtime with an explicit db mapping. The gym is
// closed at test end, exactly as runServe closes it after serving.
func loadDBRuntime(t *testing.T, program string, cfg serveConfig) *serveRuntime {
	t.Helper()
	var out, errText bytes.Buffer
	rt, code := loadServe(oneSourceFile(program), program, cfg, &out, &errText)
	if rt == nil {
		t.Fatalf("loadServe = code %d, want a runtime (stderr %q)", code, errText.String())
	}
	t.Cleanup(rt.gym.Close)
	return rt
}

// dbServeConfig is the demo-world mapping the CLI uses: the audited foreign,
// an absolute test-surface path, and the demo identity.
func dbServeConfig(bin, dbPath string) serveConfig {
	return serveConfig{
		seed:     1,
		fuel:     interp.DefaultFuel,
		world:    "demo",
		foreigns: foreignFlag{"go.sqlite": bin},
		dbPath:   dbPath,
	}
}

// postForm POSTs a form body with the client's cookie jar and returns the
// status and body.
func postForm(t *testing.T, client *http.Client, base, path, form string) (int, string) {
	t.Helper()
	resp, err := client.Post(base+path, "application/x-www-form-urlencoded", strings.NewReader(form))
	if err != nil {
		t.Fatalf("POST %s: %v", path, err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(body)
}

// elevateAndSeed runs the documented test-tier write flow over the socket:
// verify_csrf elevates the fresh login session with the demo token (setting
// the write bit), then the app-source seed route fills the EMPTY declared
// table (storage-generalization ruling 5).
func elevateAndSeed(t *testing.T, client *http.Client, base string) {
	t.Helper()
	if status, body := postForm(t, client, base, "/csrf", "token=demo-csrf-s1"); status != http.StatusOK {
		t.Fatalf("csrf status = %d, want 200 (body %q)", status, body)
	}
	if status, body := postForm(t, client, base, "/student/seed", ""); status != http.StatusOK {
		t.Fatalf("seed status = %d, want 200 (body %q)", status, body)
	}
}

// TestServeDBOverWireScopedRead is the RUN-4 headline at the socket: login
// mints the cookie, the seed route fills the EMPTY store through the real
// write path (I5, ruling 5), the cookie reads its own row from REAL SQL (200),
// and a non-owned id is the same 404 as a missing row (anti-oracle over HTTP).
func TestServeDBOverWireScopedRead(t *testing.T) {
	program, root := writeDBRepo(t, "app.belay", serveDBFixture(t), "--listen")
	bin := belayDBBinary(t)
	dbPath := filepath.Join(t.TempDir(), "app.sqlite")
	keyFile := dbSealStore(t, root)

	cfg := dbServeConfig(bin, dbPath)
	cfg.secretsKeyFile = keyFile
	rt := loadDBRuntime(t, program, cfg)
	if !rt.dbMapped {
		t.Fatal("runtime did not map go.sqlite")
	}
	base := startHandler(t, rt)
	client := jarClient(t)

	resp, body := login(t, client, base, "student@demo.belay", "demo-student")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("login status = %d, body %q", resp.StatusCode, body)
	}
	sessionCookie(t, resp)
	elevateAndSeed(t, client, base)

	// The same jar carries the cookie; row 1 is s1's, answered by SQLite.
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

	// s1 reading s2's row is the same answer as missing: 404, never an
	// existence oracle.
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

	// The scoped count is the SQLite answer (the seed inserted four rows
	// under s1's write scope).
	resp, err = client.Get(base + "/student/count")
	if err != nil {
		t.Fatalf("GET count: %v", err)
	}
	countBody, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || strings.TrimSpace(string(countBody)) != "4" {
		t.Fatalf("count = %d %q, want 200 and 4", resp.StatusCode, countBody)
	}

	// The file is a real SQLite database created under the configured path.
	raw, err := os.ReadFile(dbPath)
	if err != nil {
		t.Fatalf("read db file: %v", err)
	}
	if len(raw) < 16 || string(raw[:16]) != "SQLite format 3\x00" {
		t.Fatalf("db file is not SQLite: %q", raw[:min(16, len(raw))])
	}
}

// TestServeDBBannerStatesDataAndConfinement pins the consent surface: the db
// file and its root, and the kernel tier (ABI + port pin) are all present.
func TestServeDBBannerStatesDataAndConfinement(t *testing.T) {
	program, root := writeDBRepo(t, "app.belay", serveDBFixture(t), "--listen")
	bin := belayDBBinary(t)
	dbPath := filepath.Join(t.TempDir(), "app.sqlite")
	keyFile := dbSealStore(t, root)
	cfg := dbServeConfig(bin, dbPath)
	cfg.secretsKeyFile = keyFile
	rt := loadDBRuntime(t, program, cfg)

	conf := interp.SelfConfinement{Applied: true, ABI: 4, PortRuled: true, Mechanism: "landlock"}
	got := strings.Join(rt.bannerLines("127.0.0.1:43210", conf), "\n")
	if !strings.Contains(got, "data: reads/writes "+dbPath) {
		t.Errorf("banner does not name the db file:\n%s", got)
	}
	if !strings.Contains(got, "under no declared fs root (demo test surface)") {
		t.Errorf("banner does not name the db root:\n%s", got)
	}
	if !strings.Contains(got, "confinement: kernel-enforced by Landlock ABI 4") {
		t.Errorf("banner does not state kernel confinement:\n%s", got)
	}
	if !strings.Contains(got, "bind TCP port 43210 only") {
		t.Errorf("banner does not state the port pin:\n%s", got)
	}
	if !strings.Contains(got, "listen: 127.0.0.1:43210") {
		t.Errorf("banner does not name the listen address:\n%s", got)
	}
}

// TestServeDBUnmappedKeepsScratch is the regression: without the mapping the
// listener is byte-for-byte the sandbox tier (ScratchDB, no file), and the
// banner says so.
func TestServeDBUnmappedKeepsScratch(t *testing.T) {
	program, _ := writeDBRepo(t, "app.belay", serveDBFixture(t), "--listen")
	rt := loadDBRuntime(t, program, serveConfig{seed: 1, fuel: interp.DefaultFuel, world: "demo"})
	if rt.dbMapped {
		t.Fatal("unmapped runtime reports a db mapping")
	}

	conf := interp.SelfConfinement{Applied: true, ABI: 4, PortRuled: true, Mechanism: "landlock"}
	banner := strings.Join(rt.bannerLines("127.0.0.1:43211", conf), "\n")
	if !strings.Contains(banner, "data: ScratchDB") {
		t.Errorf("banner does not state the ScratchDB tier:\n%s", banner)
	}

	base := startHandler(t, rt)
	client := jarClient(t)
	if resp, body := login(t, client, base, "student@demo.belay", "demo-student"); resp.StatusCode != http.StatusOK {
		t.Fatalf("login status = %d, body %q", resp.StatusCode, body)
	}
	resp, err := client.Get(base + "/student/1/report")
	if err != nil {
		t.Fatalf("GET own row: %v", err)
	}
	own, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(own), "id: 1") {
		t.Fatalf("own row = %d %q, want the ScratchDB row", resp.StatusCode, own)
	}
}

// TestServeDBPathEscapeConfined pins the conjunction's path element on serve:
// a --db-path that leaves the declared root is E_FS_CONFINE before a socket
// opens.
func TestServeDBPathEscapeConfined(t *testing.T) {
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
	program, root := writeDBRepo(t, "app.belay", src, "--listen")
	if err := os.MkdirAll(filepath.Join(root, "src", "data"), 0o755); err != nil {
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

// TestServeDBAuditMissingRefused pins the conjunction's audit element: a
// mapped trusted foreign with no `.belay-audit` grant is E_FOREIGN before any
// socket opens.
func TestServeDBAuditMissingRefused(t *testing.T) {
	program := writeRepoProgram(t, "app.belay", serveDBFixture(t), "--listen")
	bin := belayDBBinary(t)
	dbPath := filepath.Join(t.TempDir(), "app.sqlite")

	code, _, stderr := runCLI(t, "",
		"serve", "--listen", "127.0.0.1:0",
		"--foreign", "go.sqlite="+bin,
		"--db-path", dbPath,
		program)
	if code != 2 {
		t.Fatalf("exit = %d, want 2 (stderr %q)", code, stderr)
	}
	errs := decodeErrList(t, stderr)
	if len(errs) == 0 || errs[0].Code != "E_FOREIGN" {
		t.Fatalf("diagnostic = %s, want E_FOREIGN", stderr)
	}
	if !strings.Contains(errs[0].Msg, "go.sqlite") {
		t.Fatalf("message = %q, want the missing foreign named", errs[0].Msg)
	}
}

// TestServeDBNoRootRefused pins the conjunction's root element: the demo world
// has no declared root, so a relative --db-path is E_WORLD rather than a file
// in the caller's working directory.
func TestServeDBNoRootRefused(t *testing.T) {
	program, _ := writeDBRepo(t, "app.belay", serveDBFixture(t), "--listen")
	bin := belayDBBinary(t)

	code, _, stderr := runCLI(t, "",
		"serve", "--listen", "127.0.0.1:0",
		"--foreign", "go.sqlite="+bin,
		"--db-path", "app.sqlite",
		program)
	if code != 4 {
		t.Fatalf("exit = %d, want 4 (stderr %q)", code, stderr)
	}
	err := decodeErr(t, stderr)
	if err.Code != "E_WORLD" && err.Code != "E_FS_CONFINE" {
		t.Fatalf("code = %s, want E_WORLD/E_FS_CONFINE", err.Code)
	}
}
