// seal_test.go is sealed-at-rest I6 (§9) at the belay-db process surface:
// the at-rest round trip, the loud wrong-key refusal, the dual-era window,
// the declared `plain` mode's answer to a sealed row, the legacy plaintext
// row's migration-on-write, and the fail-closed startup refusals. Every test
// spawns the real binary through the env contract the interpreter uses
// (BELAY_DB_SEAL / BELAY_DB_SEAL_KEY / BELAY_DB_SEAL_KEY_PREV, never argv).
package main

import (
	"bufio"
	"bytes"
	"encoding/hex"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/belay-lang/belay/internal/dbproto"
)

// sealKey renders a seal-key env value for the tests: `era=<n>:<64 hex>`,
// the grammar the door delivers, seeded from one byte so each test key is
// distinct and the failure diffs stay readable.
func sealKey(era int, seed byte) string {
	return "era=" + itoaTest(era) + ":" + hex.EncodeToString(bytes.Repeat([]byte{seed}, 32))
}

func itoaTest(n int) string {
	return string(rune('0' + n))
}

// scrubSealEnv drops every seal-mode variable the parent process may carry,
// so a startup-refusal test sees the delivered configuration exactly.
func scrubSealEnv() []string {
	out := []string{"PATH=" + os.Getenv("PATH")}
	return out
}

// declareAndInsert drives one declared table with one seeded row through the
// spawned child, returning the insert response.
func declareAndInsert(t *testing.T, p *dbProc, marker string) dbproto.Response {
	t.Helper()
	if resp := p.send(t, dbproto.Request{ID: 1, Op: dbproto.OpDeclare, Schema: demoSchemaMeta()}); !resp.OK {
		t.Fatalf("declare %s = %+v (stderr %q)", demoTable, resp, p.stderr.String())
	}
	ins := p.send(t, dbproto.Request{
		ID:    2,
		Op:    dbproto.OpInsertFor,
		Table: demoTable,
		Scope: &dbproto.Scope{Kind: "Student", Owner: "s1", Org: "sch1", Write: true},
		Row: map[string]dbproto.Value{
			"name":  dbproto.NewString(marker),
			"tag":   dbproto.NewAtom(".alpha"),
			"value": dbproto.NewInt(10),
		},
	})
	if !ins.OK || ins.Denied {
		t.Fatalf("insert = %+v (stderr %q)", ins, p.stderr.String())
	}
	return ins
}

// TestSealRoundTripAndAtRestBlob spawns a sealed child, writes one row, and
// pins both halves of the contract: the wire answer is the PLAINTEXT fields
// (the child opens before fill), and the bytes ON DISK carry the sealed
// framing (`sealed:<era>:<nonce>:<ct>`) instead of the marker string.
func TestSealRoundTripAndAtRestBlob(t *testing.T) {
	bin := buildBelayDB(t)
	dbPath := filepath.Join(t.TempDir(), "app.sqlite")
	p := startTestDBEnv(t, bin, dbPath, []string{"BELAY_DB_SEAL_KEY=" + sealKey(1, 0x11)})
	defer p.stop(t)

	const marker = "seal-rt-marker-ada"
	declareAndInsert(t, p, marker)

	read := p.send(t, dbproto.Request{ID: 3, Op: dbproto.OpRowFor, Table: demoTable, Scope: &dbproto.Scope{Kind: "Student", Owner: "s1"}, RowID: 1})
	if !read.OK || !read.Found || read.Row == nil {
		t.Fatalf("row_for = %+v (stderr %q)", read, p.stderr.String())
	}
	if got := *read.Row.Fields["name"].S; got != marker {
		t.Fatalf("name after sealed round trip = %q, want the plaintext %q", got, marker)
	}

	// At rest: the file holds the sealed framing, not the marker. The blob is
	// a TEXT column, so the framing bytes survive into the database file's
	// page data verbatim.
	blob, err := os.ReadFile(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(blob, []byte(dbsealPrefix+"1:")) {
		t.Fatalf("stored file has no sealed blob framing; want %q in the page data", dbsealPrefix+"1:")
	}
	if bytes.Contains(blob, []byte(marker)) {
		t.Fatalf("stored file contains the plaintext marker %q — the fields blob is NOT sealed at rest", marker)
	}
}

// dbsealPrefix mirrors dbseal.Prefix for the at-rest byte check above; the
// test keeps the literal local so the assertion survives without importing
// the dialect driver (the quarantine stays main.go-only).
const dbsealPrefix = "sealed:"

// TestSealWrongKeyLoud pins the canary rule: a child started under a
// DIFFERENT key refuses a sealed row with the loud, specific error — never
// silent garbage, never a plaintext fallback.
func TestSealWrongKeyLoud(t *testing.T) {
	bin := buildBelayDB(t)
	dbPath := filepath.Join(t.TempDir(), "app.sqlite")

	writer := startTestDBEnv(t, bin, dbPath, []string{"BELAY_DB_SEAL_KEY=" + sealKey(1, 0x11)})
	declareAndInsert(t, writer, "wrong-key-marker")
	writer.stop(t)

	reader := startTestDBEnv(t, bin, dbPath, []string{"BELAY_DB_SEAL_KEY=" + sealKey(1, 0x22)})
	defer reader.stop(t)
	if resp := reader.send(t, dbproto.Request{ID: 1, Op: dbproto.OpDeclare, Schema: demoSchemaMeta()}); !resp.OK {
		// The table already exists; the declare may re-register into a fresh
		// process's empty registry. Only the read below must refuse.
		_ = resp
	}
	read := reader.send(t, dbproto.Request{ID: 2, Op: dbproto.OpRowFor, Table: demoTable, Scope: &dbproto.Scope{Kind: "Student", Owner: "s1"}, RowID: 1})
	if read.OK {
		t.Fatalf("row_for under the wrong key = %+v, want the loud canary refusal", read)
	}
	if !strings.Contains(read.Error, "did not unseal") {
		t.Fatalf("error = %q, want the wrong-key refusal text", read.Error)
	}
}

// TestSealEraWindow pins the dual-era read window (§9.2.4): rows sealed
// under era 2 read under current+previous, refuse under current-only, and a
// previous era that is not exactly current−1 refuses at STARTUP.
func TestSealEraWindow(t *testing.T) {
	bin := buildBelayDB(t)
	dbPath := filepath.Join(t.TempDir(), "app.sqlite")

	// Write under era 2.
	writer := startTestDBEnv(t, bin, dbPath, []string{"BELAY_DB_SEAL_KEY=" + sealKey(2, 0x33)})
	declareAndInsert(t, writer, "era-window-marker")
	writer.stop(t)

	// The dual-era keyring (current 2 + previous 1) reads the row. The
	// registry is per-process, so the fresh child re-declares the name first
	// (the DDL is idempotent; the rows stay).
	dual := startTestDBEnv(t, bin, dbPath, []string{
		"BELAY_DB_SEAL_KEY=" + sealKey(2, 0x33),
		"BELAY_DB_SEAL_KEY_PREV=" + sealKey(1, 0x11),
	})
	if resp := dual.send(t, dbproto.Request{ID: 1, Op: dbproto.OpDeclare, Schema: demoSchemaMeta()}); !resp.OK {
		t.Fatalf("declare = %+v (stderr %q)", resp, dual.stderr.String())
	}
	read := dual.send(t, dbproto.Request{ID: 2, Op: dbproto.OpRowFor, Table: demoTable, Scope: &dbproto.Scope{Kind: "Student", Owner: "s1"}, RowID: 1})
	if !read.OK || !read.Found || read.Row == nil || *read.Row.Fields["name"].S != "era-window-marker" {
		t.Fatalf("row_for under the dual-era keyring = %+v, want the plaintext row", read)
	}
	dual.stop(t)

	// A row sealed under the previous era (rewrite it as era 1 after the
	// fact) stays readable ONLY while the window carries it.
	prevWriter := startTestDBEnv(t, bin, dbPath, []string{"BELAY_DB_SEAL_KEY=" + sealKey(1, 0x11)})
	if resp := prevWriter.send(t, dbproto.Request{ID: 1, Op: dbproto.OpDeclare, Schema: demoSchemaMeta()}); !resp.OK {
		t.Fatalf("declare = %+v (stderr %q)", resp, prevWriter.stderr.String())
	}
	prevRead := prevWriter.send(t, dbproto.Request{ID: 2, Op: dbproto.OpRowFor, Table: demoTable, Scope: &dbproto.Scope{Kind: "Student", Owner: "s1"}, RowID: 1})
	if prevRead.OK {
		t.Fatalf("row_for under era 1 alone = %+v, want the out-of-window refusal (the row is sealed under era 2)", prevRead)
	}
	if !strings.Contains(prevRead.Error, "outside the loaded keyring") {
		t.Fatalf("error = %q, want the era-window refusal text", prevRead.Error)
	}
	prevWriter.stop(t)
}

// TestSealPrevEraMustBeCurrentMinusOne pins the startup check: delivering a
// previous-era key whose era is not exactly current−1 refuses exit 2, never
// a silently widened window.
func TestSealPrevEraMustBeCurrentMinusOne(t *testing.T) {
	bin := buildBelayDB(t)
	cmd := exec.Command(bin, "--db", filepath.Join(t.TempDir(), "app.sqlite"))
	cmd.Env = []string{
		"PATH=" + os.Getenv("PATH"),
		"BELAY_DB_SEAL_KEY=" + sealKey(2, 0x33),
		"BELAY_DB_SEAL_KEY_PREV=" + sealKey(5, 0x55),
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err == nil {
		t.Fatalf("child with a non-adjacent previous era exited 0, want the loud refusal (stderr %q)", stderr.String())
	} else if !strings.Contains(stderr.String(), "exactly one era back") {
		t.Fatalf("stderr = %q, want the dual-era window refusal", stderr.String())
	}
}

// TestSealPlainModeRefusesSealedRow pins the declared plaintext mode's
// answer to a SEALED row: loud and specific, naming the era the row carries.
func TestSealPlainModeRefusesSealedRow(t *testing.T) {
	bin := buildBelayDB(t)
	dbPath := filepath.Join(t.TempDir(), "app.sqlite")

	writer := startTestDBEnv(t, bin, dbPath, []string{"BELAY_DB_SEAL_KEY=" + sealKey(1, 0x11)})
	declareAndInsert(t, writer, "plain-mode-marker")
	writer.stop(t)

	reader := startTestDB(t, bin, dbPath) // the plainSealEnv default: BELAY_DB_SEAL=plain
	defer reader.stop(t)
	if resp := reader.send(t, dbproto.Request{ID: 1, Op: dbproto.OpDeclare, Schema: demoSchemaMeta()}); !resp.OK {
		t.Fatalf("declare = %+v (stderr %q)", resp, reader.stderr.String())
	}
	read := reader.send(t, dbproto.Request{ID: 2, Op: dbproto.OpRowFor, Table: demoTable, Scope: &dbproto.Scope{Kind: "Student", Owner: "s1"}, RowID: 1})
	if read.OK {
		t.Fatalf("row_for in plain mode over a sealed row = %+v, want the loud refusal", read)
	}
	if !strings.Contains(read.Error, "plaintext") || !strings.Contains(read.Error, "key era 1") {
		t.Fatalf("error = %q, want the plain-mode refusal naming the row's era", read.Error)
	}
}

// TestSealLegacyPlaintextReadsAndSealsOnWrite pins the migration-on-write
// pattern: pre-I6 plaintext rows read as-is under a sealed child (there is
// no re-encrypt tool, so refusing them would break every existing store),
// and the row's NEXT write seals it.
func TestSealLegacyPlaintextReadsAndSealsOnWrite(t *testing.T) {
	bin := buildBelayDB(t)
	dbPath := filepath.Join(t.TempDir(), "app.sqlite")

	legacy := startTestDB(t, bin, dbPath) // plain mode: pre-I6 plaintext at rest
	declareAndInsert(t, legacy, "legacy-marker")
	legacy.stop(t)

	raw, err := os.ReadFile(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(raw, []byte("legacy-marker")) {
		t.Fatalf("precondition: the legacy row should be plaintext at rest before the sealed child runs")
	}

	sealed := startTestDBEnv(t, bin, dbPath, []string{"BELAY_DB_SEAL_KEY=" + sealKey(1, 0x11)})
	defer sealed.stop(t)
	if resp := sealed.send(t, dbproto.Request{ID: 1, Op: dbproto.OpDeclare, Schema: demoSchemaMeta()}); !resp.OK {
		t.Fatalf("declare = %+v (stderr %q)", resp, sealed.stderr.String())
	}
	read := sealed.send(t, dbproto.Request{ID: 2, Op: dbproto.OpRowFor, Table: demoTable, Scope: &dbproto.Scope{Kind: "Student", Owner: "s1"}, RowID: 1})
	if !read.OK || !read.Found || read.Row == nil || *read.Row.Fields["name"].S != "legacy-marker" {
		t.Fatalf("row_for over the legacy plaintext row = %+v, want it read as-is", read)
	}
	// The row's next write seals it (migration-on-write).
	upd := sealed.send(t, dbproto.Request{
		ID:    3,
		Op:    dbproto.OpUpdateFor,
		Table: demoTable,
		Scope: &dbproto.Scope{Kind: "Student", Owner: "s1", Write: true},
		RowID: 1,
		Row:   map[string]dbproto.Value{"name": dbproto.NewString("legacy-migrated")},
	})
	if !upd.OK || upd.Denied {
		t.Fatalf("update_for = %+v (stderr %q)", upd, sealed.stderr.String())
	}
	raw2, err := os.ReadFile(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(raw2, []byte(dbsealPrefix+"1:")) || bytes.Contains(raw2, []byte("legacy-marker")) {
		t.Fatalf("after the sealed write the row should carry the sealed framing, not the plaintext marker")
	}
	reread := sealed.send(t, dbproto.Request{ID: 4, Op: dbproto.OpRowFor, Table: demoTable, Scope: &dbproto.Scope{Kind: "Student", Owner: "s1"}, RowID: 1})
	if !reread.OK || reread.Row == nil || *reread.Row.Fields["name"].S != "legacy-migrated" {
		t.Fatalf("row_for after migration-on-write = %+v, want the merged plaintext", reread)
	}
}

// TestSealNeitherModeRefusedStartup pins the fail-closed rule: a child
// started with NEITHER the declared `plain` opt-out nor a seal key refuses
// exit 2 at startup — a missing delivery must never become a silent
// plaintext store. The contradictory delivery (both) refuses likewise.
func TestSealNeitherModeRefusedStartup(t *testing.T) {
	bin := buildBelayDB(t)
	dbPath := filepath.Join(t.TempDir(), "app.sqlite")

	t.Run("neither", func(t *testing.T) {
		cmd := exec.Command(bin, "--db", dbPath)
		cmd.Env = scrubSealEnv()
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		if err := cmd.Run(); err == nil {
			t.Fatalf("child with no at-rest mode exited 0, want the loud refusal (stderr %q)", stderr.String())
		} else if !strings.Contains(stderr.String(), "no at-rest seal mode") {
			t.Fatalf("stderr = %q, want the fail-closed refusal", stderr.String())
		}
	})
	t.Run("contradictory", func(t *testing.T) {
		cmd := exec.Command(bin, "--db", dbPath)
		cmd.Env = []string{
			"PATH=" + os.Getenv("PATH"),
			"BELAY_DB_SEAL=plain",
			"BELAY_DB_SEAL_KEY=" + sealKey(1, 0x11),
		}
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		if err := cmd.Run(); err == nil {
			t.Fatalf("child with both mode deliveries exited 0, want the loud refusal (stderr %q)", stderr.String())
		} else if !strings.Contains(stderr.String(), "both") {
			t.Fatalf("stderr = %q, want the contradictory-delivery refusal", stderr.String())
		}
	})
	t.Run("bad_seal_value", func(t *testing.T) {
		cmd := exec.Command(bin, "--db", dbPath)
		cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "BELAY_DB_SEAL=sometimes"}
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		if err := cmd.Run(); err == nil {
			t.Fatalf("child with an unknown --seal value exited 0, want the loud refusal (stderr %q)", stderr.String())
		} else if !strings.Contains(stderr.String(), "plain") {
			t.Fatalf("stderr = %q, want the grammar refusal naming the literal", stderr.String())
		}
	})
}

// TestSealFlagDelivery pins the hand-run surface: the same seal key rides
// --seal-key (env-first, the flag wins when the env is silent), so an
// operator can run the child without composing the env by hand.
func TestSealFlagDelivery(t *testing.T) {
	bin := buildBelayDB(t)
	dbPath := filepath.Join(t.TempDir(), "app.sqlite")
	cmd := exec.Command(bin, "--db", dbPath, "--seal-key", sealKey(1, 0x11))
	cmd.Env = scrubSealEnv()
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	p := &dbProc{
		cmd:    cmd,
		stdin:  stdin,
		enc:    json.NewEncoder(stdin),
		dec:    json.NewDecoder(bufio.NewReader(stdout)),
		stderr: &stderr,
	}
	defer p.stop(t)

	declareAndInsert(t, p, "flag-delivery-marker")
	raw, err := os.ReadFile(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(raw, []byte(dbsealPrefix+"1:")) {
		t.Fatalf("the --seal-key child should seal at rest (no sealed framing in the file)")
	}
}
