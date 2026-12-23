// seal_test.go is sealed-at-rest I6 (§9) at the belay-db process surface:
// the at-rest round trip, the loud wrong-key refusal, the dual-era window,
// the declared `plain` mode's answer to a sealed row, the legacy plaintext
// row's migration-on-write, and the fail-closed startup refusals. The I7
// Secret-field tests pin the field layer's own evidence at the same surface:
// under the fields-only mode (`plain` + key) the stored bytes carry the
// `belay_secret` envelope and NOT the plaintext, the keyless canary refuses
// loudly, the sealed mode carries envelopes INSIDE the encrypted blob, and
// the declare gate refuses a Secret field into a keyless child
// byte-identically. Every test spawns the real binary through the env
// contract the interpreter uses (BELAY_DB_SEAL / BELAY_DB_SEAL_KEY /
// BELAY_DB_SEAL_KEY_PREV, never argv).
package main

import (
	"bufio"
	"bytes"
	"encoding/hex"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/belay-lang/belay/internal/dbproto"
	"github.com/belay-lang/belay/internal/dbseal"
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
// plaintext store. The FORMER contradictory delivery (`plain` plus a key) is
// no longer a refusal (I7, §9.2.3): it resolved into the fields-only mode —
// the blob is not sealed, the declared Secret fields still envelope — so the
// subtest pins the child STARTING and serving, and the at-rest Secret-field
// tests below pin what the mode stores.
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
	t.Run("plain_plus_key_is_fields_only", func(t *testing.T) {
		// `plain` plus a key resolves into the fields-only mode (I7): the
		// child STARTS — the former contradictory refusal is gone — and
		// serves the wire. What the mode stores is pinned by
		// TestSealFieldsOnlyModeAtRest below.
		p := startTestDBEnv(t, bin, filepath.Join(t.TempDir(), "app.sqlite"), []string{
			"BELAY_DB_SEAL=plain",
			"BELAY_DB_SEAL_KEY=" + sealKey(1, 0x11),
		})
		defer p.stop(t)
		if resp := p.send(t, dbproto.Request{ID: 1, Op: dbproto.OpHealth}); !resp.OK {
			t.Fatalf("fields-only child health = %+v (stderr %q)", resp, p.stderr.String())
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

// ---------------------------------------------------------------------------
// The Secret<String> field layer's at-rest evidence (I7, §9.2.3)
// ---------------------------------------------------------------------------

// secretSchemaMeta is the demo schema with one declared Secret<String> field
// (`token`): on the declare wire the Secret field rides its `s`-tag payload
// type String plus the per-field Secrecy flag — exactly what the interpreter
// sends (interp/dbcore.go dbSchemaMeta).
func secretSchemaMeta() *dbproto.SchemaMeta {
	return &dbproto.SchemaMeta{
		Table: demoTable,
		Fields: []dbproto.FieldMeta{
			{Name: "name", Type: "String"},
			{Name: "token", Type: "String"},
			{Name: "value", Type: "Int"},
		},
		Secrecy: map[string]bool{"token": true},
	}
}

// secretRow is the insert row the Secret-field tests drive: a plain String,
// the Secret field, and an Int — so the evidence can show the envelope
// replacing exactly the Secret field and nothing else.
func secretRow(token string) map[string]dbproto.Value {
	return map[string]dbproto.Value{
		"name":  dbproto.NewString("field-name-marker"),
		"token": dbproto.NewString(token),
		"value": dbproto.NewInt(10),
	}
}

// sealKeyBytes decodes a sealKey() env value into the raw 32-byte key the
// dbseal keyring holds, so the in-test opens use the same key material the
// child was started with.
func sealKeyBytes(t *testing.T, env string) []byte {
	t.Helper()
	key, err := hex.DecodeString(strings.TrimPrefix(env, "era=1:"))
	if err != nil {
		t.Fatalf("sealKeyBytes: %v", err)
	}
	return key
}

// storedFieldsBlob extracts one row's stored fields payload from a sqlite
// page dump, byte-exactly: under the blob seal the framing is
// `sealed:<era>:<48-hex nonce>:<ct hex>`, and the ciphertext's length is
// deterministic — the payload the child stored has the same SHAPE as
// dbseal.Mode{Blob:false}.StoreRow of the same fields under the same key
// (envelope sizes depend on the wire values' lengths, never the randomness),
// so ct length = 2·(payload length + the 16-byte Poly1305 tag). The caller
// opens the extracted blob; a wrong length is a loud AEAD failure, never a
// silent pass. In a plaintext-at-rest store (fields-only/plain mode) the
// payload is a JSON object the scan finds between the row's other bytes —
// the object form the at-rest evidence asserts on directly, never through
// this helper.
func storedFieldsBlob(t *testing.T, raw []byte, table string, fields map[string]dbproto.Value, secrets []string, kr *dbseal.Keyring) string {
	t.Helper()
	payload, err := (dbseal.Mode{Blob: false, Fields: kr}).StoreRow(table, fields, secrets)
	if err != nil {
		t.Fatalf("storedFieldsBlob: shape computation: %v", err)
	}
	ctHexLen := 2 * (len(payload) + 16)
	re := regexp.MustCompile(`sealed:(\d+):([0-9a-f]{48}):([0-9a-f]+)`)
	m := re.FindSubmatch(raw)
	if m == nil {
		t.Fatalf("no sealed blob framing in the stored page data")
	}
	nonce := string(m[2])
	// The regex is greedy, so it may run past the row's ct into neighboring
	// hex-looking bytes; the exact length cut is the repair.
	start := bytes.Index(raw, []byte("sealed:"+string(m[1])+":"+nonce+":"))
	end := start + len("sealed:"+string(m[1])+":") + len(nonce) + 1 + ctHexLen
	if end > len(raw) {
		t.Fatalf("sealed blob framing ran past the file (%d > %d)", end, len(raw))
	}
	return string(raw[start:end])
}

// TestSecretFieldsOnlyModeAtRest is the headline ciphertext-under-plain
// evidence (risk register (a)'s resolution made observable): a child started
// with `plain` AND a key — the fields-only mode — stores a Secret field's
// ENVELOPE, not its plaintext. The stored bytes carry the `belay_secret`
// marker, never the secret value, never the `sealed:` blob framing; the
// PLAIN fields stay plaintext at rest (the envelope replaces exactly the
// Secret field); and the wire read-back returns the plaintext — the child
// opens before fill. An update re-envelopes (merge re-seals whole).
func TestSecretFieldsOnlyModeAtRest(t *testing.T) {
	bin := buildBelayDB(t)
	dbPath := filepath.Join(t.TempDir(), "app.sqlite")
	keyEnv := sealKey(1, 0x11)
	p := startTestDBEnv(t, bin, dbPath, []string{
		"BELAY_DB_SEAL=plain",
		"BELAY_DB_SEAL_KEY=" + keyEnv,
	})
	defer p.stop(t)

	const marker = "sk-live-field-marker-omega-9"
	if resp := p.send(t, dbproto.Request{ID: 1, Op: dbproto.OpDeclare, Schema: secretSchemaMeta()}); !resp.OK {
		t.Fatalf("declare = %+v (stderr %q)", resp, p.stderr.String())
	}
	ins := p.send(t, dbproto.Request{
		ID:    2,
		Op:    dbproto.OpInsertFor,
		Table: demoTable,
		Scope: &dbproto.Scope{Kind: "Student", Owner: "s1", Org: "sch1", Write: true},
		Row:   secretRow(marker),
	})
	if !ins.OK || ins.Denied {
		t.Fatalf("insert = %+v (stderr %q)", ins, p.stderr.String())
	}
	raw, err := os.ReadFile(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(raw, []byte(dbseal.FieldEnvelopeKey)) {
		t.Fatalf("stored file has no field envelope marker — a Secret field stored PLAINTEXT under the fields-only mode")
	}
	if bytes.Contains(raw, []byte(marker)) {
		t.Fatalf("stored file contains the Secret field's plaintext %q — the envelope did not seal it", marker)
	}
	if bytes.Contains(raw, []byte(dbsealPrefix)) {
		t.Fatalf("stored file carries the sealed-blob framing under the declared `plain` mode")
	}
	if !bytes.Contains(raw, []byte("field-name-marker")) {
		t.Fatalf("the PLAIN String field should stay plaintext at rest (only Secret fields envelope)")
	}
	// The wire read-back: the child opens the envelope before fill.
	read := p.send(t, dbproto.Request{ID: 3, Op: dbproto.OpRowFor, Table: demoTable, Scope: &dbproto.Scope{Kind: "Student", Owner: "s1"}, RowID: 1})
	if !read.OK || !read.Found || read.Row == nil {
		t.Fatalf("row_for = %+v (stderr %q)", read, p.stderr.String())
	}
	if got := *read.Row.Fields["token"].S; got != marker {
		t.Fatalf("token read-back = %q, want the plaintext %q", got, marker)
	}
	// The update path envelopes too (the merged row re-seals whole).
	upd := p.send(t, dbproto.Request{
		ID:    4,
		Op:    dbproto.OpUpdateFor,
		Table: demoTable,
		Scope: &dbproto.Scope{Kind: "Student", Owner: "s1", Write: true},
		RowID: 1,
		Row:   map[string]dbproto.Value{"token": dbproto.NewString("rotated-marker-11")},
	})
	if !upd.OK || upd.Denied {
		t.Fatalf("update_for = %+v (stderr %q)", upd, p.stderr.String())
	}
	raw2, err := os.ReadFile(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(raw2, []byte("rotated-marker-11")) || bytes.Contains(raw2, []byte(marker)) {
		t.Fatalf("after the update the Secret fields should be enveloped, not plaintext, in the stored bytes")
	}
	if !bytes.Contains(raw2, []byte(dbseal.FieldEnvelopeKey)) {
		t.Fatalf("after the update the stored bytes lost the envelope marker")
	}
}

// TestSecretFieldEnvelopeKeylessCanary pins the belt behind the declare gate:
// an envelope AT REST met by a keyless child refuses loudly on read — never
// silent garbage, never a plaintext fallback — through the metadata-free
// structural path. The store is written by the fields-only child; the keyless
// child (whose only legal declare carries no secrecy flags) still opens every
// stored field value structurally, so the envelope is met on its bytes alone.
// The write-path belt (a keyless child storing a Secret field) is NOT
// wire-reachable behind the declare gate — the gate refuses the secrecy
// metadata into a keyless registry, so the write belt's nil-keyring arm is
// covered by internal/dbseal's own tests (SealStoredFields, ErrFieldNoKey).
func TestSecretFieldEnvelopeKeylessCanary(t *testing.T) {
	bin := buildBelayDB(t)
	dbPath := filepath.Join(t.TempDir(), "app.sqlite")

	writer := startTestDBEnv(t, bin, dbPath, []string{
		"BELAY_DB_SEAL=plain",
		"BELAY_DB_SEAL_KEY=" + sealKey(1, 0x11),
	})
	if resp := writer.send(t, dbproto.Request{ID: 1, Op: dbproto.OpDeclare, Schema: secretSchemaMeta()}); !resp.OK {
		t.Fatalf("declare = %+v (stderr %q)", resp, writer.stderr.String())
	}
	if ins := writer.send(t, dbproto.Request{
		ID:    2,
		Op:    dbproto.OpInsertFor,
		Table: demoTable,
		Scope: &dbproto.Scope{Kind: "Student", Owner: "s1", Org: "sch1", Write: true},
		Row:   secretRow("canary-marker-22"),
	}); !ins.OK || ins.Denied {
		t.Fatalf("insert = %+v (stderr %q)", ins, writer.stderr.String())
	}
	writer.stop(t)

	// The keyless posture: `plain`, no key — the child starts (legal for a
	// secretless schema), and the envelope it meets refuses loudly.
	keyless := startTestDB(t, bin, dbPath)
	defer keyless.stop(t)
	if resp := keyless.send(t, dbproto.Request{ID: 1, Op: dbproto.OpDeclare, Schema: demoSchemaMeta()}); !resp.OK {
		t.Fatalf("secretless re-declare = %+v (stderr %q)", resp, keyless.stderr.String())
	}
	read := keyless.send(t, dbproto.Request{ID: 2, Op: dbproto.OpRowFor, Table: demoTable, Scope: &dbproto.Scope{Kind: "Student", Owner: "s1"}, RowID: 1})
	if read.OK {
		t.Fatalf("row_for over an envelope with no key = %+v, want the loud canary", read)
	}
	if !strings.Contains(read.Error, "individually sealed Secret field") {
		t.Fatalf("error = %q, want the ErrFieldNoKey canary text", read.Error)
	}
	// A secretless-schema row the keyless child writes itself reads as-is:
	// the store honestly mixes pre-gate envelope rows (refused above) with
	// the keyless child's own plaintext rows — the legacy-plaintext analog
	// of the envelope rule, in reverse.
	ins := keyless.send(t, dbproto.Request{
		ID:    3,
		Op:    dbproto.OpInsertFor,
		Table: demoTable,
		Scope: &dbproto.Scope{Kind: "Student", Owner: "s1", Org: "sch1", Write: true},
		Row:   secretRow("keyless-plain-row-33"),
	})
	if !ins.OK || ins.Denied {
		t.Fatalf("a keyless child's own secretless-schema insert = %+v (stderr %q)", ins, keyless.stderr.String())
	}
	reread := keyless.send(t, dbproto.Request{ID: 4, Op: dbproto.OpRowFor, Table: demoTable, Scope: &dbproto.Scope{Kind: "Student", Owner: "s1"}, RowID: 2})
	if !reread.OK || reread.Row == nil || *reread.Row.Fields["token"].S != "keyless-plain-row-33" {
		t.Fatalf("row_for over the keyless child's own plaintext row = %+v, want it read as-is", reread)
	}
}

// TestSecretSealedModeAtRest pins the sealed-mode half of the double-seal
// resolution: under a sealed child the whole fields blob carries the
// `sealed:` framing, and the ENVELOPES ride INSIDE it — neither the Secret
// field's plaintext nor the envelope marker appears in the clear. The test
// extracts the exact stored blob (deterministic ct length, see
// storedFieldsBlob), opens it under the child's own key, and shows the
// envelope inside the decrypted payload — then drives the full OpenRow read
// rule over the extracted bytes.
func TestSecretSealedModeAtRest(t *testing.T) {
	bin := buildBelayDB(t)
	dbPath := filepath.Join(t.TempDir(), "app.sqlite")
	keyEnv := sealKey(1, 0x11)
	p := startTestDBEnv(t, bin, dbPath, []string{"BELAY_DB_SEAL_KEY=" + keyEnv})
	defer p.stop(t)

	const marker = "sk-live-sealed-marker-nova-4"
	if resp := p.send(t, dbproto.Request{ID: 1, Op: dbproto.OpDeclare, Schema: secretSchemaMeta()}); !resp.OK {
		t.Fatalf("declare = %+v (stderr %q)", resp, p.stderr.String())
	}
	if ins := p.send(t, dbproto.Request{
		ID:    2,
		Op:    dbproto.OpInsertFor,
		Table: demoTable,
		Scope: &dbproto.Scope{Kind: "Student", Owner: "s1", Org: "sch1", Write: true},
		Row:   secretRow(marker),
	}); !ins.OK || ins.Denied {
		t.Fatalf("insert = %+v (stderr %q)", ins, p.stderr.String())
	}
	raw, err := os.ReadFile(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(raw, []byte(dbsealPrefix+"1:")) {
		t.Fatalf("sealed-mode child stored no sealed blob framing")
	}
	if bytes.Contains(raw, []byte(marker)) || bytes.Contains(raw, []byte(dbseal.FieldEnvelopeKey)) {
		t.Fatalf("the Secret field's plaintext or the envelope marker leaked into the clear — the envelopes must ride INSIDE the encrypted blob")
	}

	kr := &dbseal.Keyring{Era: 1, Key: sealKeyBytes(t, keyEnv)}
	blob := storedFieldsBlob(t, raw, demoTable, secretRow(marker), []string{"token"}, kr)
	pt, err := kr.Open(demoTable, blob)
	if err != nil {
		t.Fatalf("the extracted stored blob did not open under the child's own key: %v (the extraction is exact or the child's write shape moved)", err)
	}
	if !bytes.Contains(pt, []byte(dbseal.FieldEnvelopeKey)) {
		t.Fatalf("the opened blob carries no field envelope — the Secret field was not enveloped before the blob seal")
	}
	if bytes.Contains(pt, []byte(marker)) {
		t.Fatalf("the opened blob carries the Secret field's plaintext outside the envelope")
	}
	// The full read rule over the exact stored bytes: OpenRow returns the
	// plaintext fields — envelope opened, blob opened, in that order.
	fields, err := (dbseal.Mode{Blob: true, Fields: kr}).OpenRow(demoTable, blob)
	if err != nil {
		t.Fatalf("OpenRow over the extracted blob: %v", err)
	}
	if got := *fields["token"].S; got != marker {
		t.Fatalf("OpenRow token = %q, want the plaintext %q", got, marker)
	}
}

// TestSecretFieldDeclareGate pins the fields-key rule at the declare op
// (I7, §9.2.3): a Secret<String> field declared into a KEYLESS plaintext
// posture is refused with the byte-identical ErrorSecretFieldNoKey text, the
// secrecy metadata's own corruption is refused (orphan flags, a flagged
// non-String), and the refusals do not consume the declare-once name.
func TestSecretFieldDeclareGate(t *testing.T) {
	bin := buildBelayDB(t)
	p := startTestDB(t, bin, filepath.Join(t.TempDir(), "app.sqlite")) // keyless plain
	defer p.stop(t)

	t.Run("no_key", func(t *testing.T) {
		resp := p.send(t, dbproto.Request{ID: 1, Op: dbproto.OpDeclare, Schema: secretSchemaMeta()})
		if resp.OK {
			t.Fatalf("a Secret field declared into a keyless child = %+v, want the fields-key refusal", resp)
		}
		if want := dbproto.ErrorSecretFieldNoKey(demoTable, "token"); resp.Error != want {
			t.Fatalf("error = %q, want the byte-identical %q", resp.Error, want)
		}
	})
	t.Run("orphan_flag", func(t *testing.T) {
		meta := demoSchemaMeta()
		meta.Secrecy = map[string]bool{"ghost": true}
		resp := p.send(t, dbproto.Request{ID: 2, Op: dbproto.OpDeclare, Schema: meta})
		if resp.OK {
			t.Fatalf("an orphan secrecy flag = %+v, want the refusal", resp)
		}
		if want := dbproto.ErrorOrphanSecrecyFlag("ghost"); resp.Error != want {
			t.Fatalf("error = %q, want the byte-identical %q", resp.Error, want)
		}
	})
	t.Run("not_string", func(t *testing.T) {
		meta := demoSchemaMeta()
		meta.Secrecy = map[string]bool{"value": true}
		resp := p.send(t, dbproto.Request{ID: 3, Op: dbproto.OpDeclare, Schema: meta})
		if resp.OK {
			t.Fatalf("a flagged non-String field = %+v, want the refusal", resp)
		}
		if want := dbproto.ErrorSecretFieldNotString("value", "Int"); resp.Error != want {
			t.Fatalf("error = %q, want the byte-identical %q", resp.Error, want)
		}
	})
	t.Run("secretless_declare_still_admitted", func(t *testing.T) {
		// Every refusal above fired BEFORE the registry take: the name was
		// never consumed (declare-once), so the secretless schema declares.
		resp := p.send(t, dbproto.Request{ID: 4, Op: dbproto.OpDeclare, Schema: demoSchemaMeta()})
		if !resp.OK {
			t.Fatalf("the declare refusals consumed the name: %+v (stderr %q)", resp, p.stderr.String())
		}
	})
}
