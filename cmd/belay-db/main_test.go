package main

import (
	"bufio"
	"bytes"
	"database/sql"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	_ "modernc.org/sqlite"

	"github.com/belay-lang/belay/authcore"
	"github.com/belay-lang/belay/internal/dbproto"
)

// declareStudents declares the demo-table name through the wire
// (storage-generalization I3: the child's registry starts EMPTY — the declare
// op is the only DDL path). The declared table is created EMPTY
// (storage-generalization I5, ruling 5): declare = create-empty ONLY, so a
// test that wants rows seeds them itself through seedRows.
func (p *dbProc) declareStudents(t *testing.T) {
	t.Helper()
	if resp := p.send(t, dbproto.Request{ID: 0, Op: dbproto.OpDeclare, Schema: demoSchemaMeta()}); !resp.OK {
		t.Fatalf("declare %s = %+v, want OK", demoTable, resp)
	}
}

// seedRows inserts n rows through the wire's insert_for op with a Write scope
// for owner — the same op an app's `db.insert_for` verb rides, so the seed is
// app source through the real identity/write path (storage-generalization I5,
// ruling 5: the child-side hidden demo seed is GONE; a declared table starts
// EMPTY). fieldsFor builds row i's record; ids are stamped MAX(id)+1 and
// owner/org are stamped from the VERIFIED scope, exactly as the store does.
func (p *dbProc) seedRows(t *testing.T, table, owner string, n int, fieldsFor func(i int) map[string]dbproto.Value) {
	t.Helper()
	scope := &dbproto.Scope{Kind: "owner", Owner: owner, Org: "sch1", Write: true}
	for i := 0; i < n; i++ {
		resp := p.send(t, dbproto.Request{ID: 1000 + int64(i), Op: dbproto.OpInsertFor, Table: table, Scope: scope, Row: fieldsFor(i)})
		if !resp.OK || resp.Denied {
			t.Fatalf("seed insert %d = %+v, want OK", i+1, resp)
		}
	}
}

// demoSchemaMeta is the declare metadata for the demo-table name: the demo
// row surface (name/tag/value), the shapes the tests seed through insert_for.
func demoSchemaMeta() *dbproto.SchemaMeta {
	return &dbproto.SchemaMeta{
		Table: demoTable,
		Fields: []dbproto.FieldMeta{
			{Name: "name", Type: "String"},
			{Name: "tag", Type: "Atom"},
			{Name: "value", Type: "Int"},
		},
	}
}

// TestRowsForPushdownSQL spawns the real binary, sends a scoped rows_for over
// the persistent stdio protocol, and asserts the generated SQL pushes the
// scope into a parameterized WHERE clause. The trace field is the test hook;
// the interpreter never receives SQL.
func TestRowsForPushdownSQL(t *testing.T) {
	bin := buildBelayDB(t)
	dbPath := filepath.Join(t.TempDir(), "app.sqlite")

	cmd := exec.Command(bin, "--db", dbPath)
	cmd.Env = plainSealEnv(nil)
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
		t.Fatalf("start: %v", err)
	}

	enc := json.NewEncoder(stdin)
	dec := json.NewDecoder(bufio.NewReader(stdout))
	send := func(req dbproto.Request) dbproto.Response {
		t.Helper()
		if err := enc.Encode(req); err != nil {
			t.Fatalf("encode %s: %v", req.Op, err)
		}
		var resp dbproto.Response
		if err := dec.Decode(&resp); err != nil {
			t.Fatalf("decode %s: %v (stderr %q)", req.Op, err, stderr.String())
		}
		return resp
	}

	if resp := send(dbproto.Request{ID: 1, Op: dbproto.OpHealth}); !resp.OK {
		t.Fatalf("health = %+v", resp)
	}
	if resp := send(dbproto.Request{ID: 2, Op: dbproto.OpDeclare, Schema: demoSchemaMeta()}); !resp.OK {
		t.Fatalf("declare %s = %+v, want OK", demoTable, resp)
	}

	// Declare = create-empty (I5, ruling 5): the test seeds s1's four rows
	// through the same insert_for op the app's verb rides.
	for i := 0; i < 4; i++ {
		ins := send(dbproto.Request{
			ID:    20 + int64(i),
			Op:    dbproto.OpInsertFor,
			Table: demoTable,
			Scope: &dbproto.Scope{Kind: "owner", Owner: "s1", Write: true},
			Row:   map[string]dbproto.Value{"name": dbproto.NewString("Ada"), "tag": dbproto.NewAtom(".alpha"), "value": dbproto.NewInt(int64(10 * (i + 1)))},
		})
		if !ins.OK || ins.Denied {
			t.Fatalf("seed insert %d = %+v, want OK", i+1, ins)
		}
	}

	resp := send(dbproto.Request{
		ID:    3,
		Op:    dbproto.OpRowsFor,
		Table: demoTable,
		Scope: &dbproto.Scope{Kind: "owner", Owner: "s1"},
		Trace: true,
	})
	if !resp.OK {
		t.Fatalf("rows_for = %+v", resp)
	}
	wantSQL := "SELECT id, owner, org, fields FROM students WHERE owner = ? ORDER BY id"
	if resp.SQL != wantSQL {
		t.Fatalf("sql = %q, want %q", resp.SQL, wantSQL)
	}
	if strings.Contains(resp.SQL, "s1") || strings.Contains(resp.SQL, "'") {
		t.Fatalf("sql = %q, want a parameterized predicate, not a literal", resp.SQL)
	}
	if len(resp.Rows) != 4 {
		t.Fatalf("rows = %d, want 4 for s1", len(resp.Rows))
	}

	// Out-of-scope id: zero rows, the same answer as missing.
	out := send(dbproto.Request{
		ID:    4,
		Op:    dbproto.OpRowFor,
		Table: demoTable,
		Scope: &dbproto.Scope{Kind: "owner", Owner: "s1"},
		RowID: 5,
	})
	if !out.OK || out.Found {
		t.Fatalf("out-of-scope row_for = %+v, want not found", out)
	}
	if !strings.Contains(out.SQL, "id = ? AND owner = ?") {
		t.Fatalf("row_for sql = %q, want id + owner pushdown", out.SQL)
	}

	// A read scope cannot write.
	denied := send(dbproto.Request{
		ID:    5,
		Op:    dbproto.OpUpdateFor,
		Table: demoTable,
		Scope: &dbproto.Scope{Kind: "owner", Owner: "s1", Write: false},
		RowID: 1,
		Row:   map[string]dbproto.Value{"name": dbproto.NewString("x")},
	})
	if !denied.OK || !denied.Denied {
		t.Fatalf("read-scope update_for = %+v, want denied", denied)
	}

	if resp := send(dbproto.Request{ID: 6, Op: dbproto.OpClose}); !resp.OK {
		t.Fatalf("close = %+v", resp)
	}
	_ = stdin.Close()
	if err := cmd.Wait(); err != nil {
		t.Fatalf("wait: %v (stderr %q)", err, stderr.String())
	}
}

// TestScopedUpdateSQL pins the write-path pushdown too.
func TestScopedUpdateSQL(t *testing.T) {
	bin := buildBelayDB(t)
	dbPath := filepath.Join(t.TempDir(), "app.sqlite")
	cmd := exec.Command(bin, "--db", dbPath)
	cmd.Env = plainSealEnv(nil)
	stdin, _ := cmd.StdinPipe()
	stdout, _ := cmd.StdoutPipe()
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatalf("start: %v", err)
	}
	enc := json.NewEncoder(stdin)
	dec := json.NewDecoder(bufio.NewReader(stdout))

	// The registry starts empty (I3): declare the table the update addresses.
	if err := enc.Encode(dbproto.Request{ID: 1, Op: dbproto.OpDeclare, Schema: demoSchemaMeta()}); err != nil {
		t.Fatal(err)
	}
	var dresp dbproto.Response
	if err := dec.Decode(&dresp); err != nil {
		t.Fatalf("decode declare: %v (stderr %q)", err, stderr.String())
	}
	if !dresp.OK {
		t.Fatalf("declare %s = %+v, want OK", demoTable, dresp)
	}

	// Declare = create-empty (I5, ruling 5): seed row 1 through insert_for so
	// the update has a row to address.
	if err := enc.Encode(dbproto.Request{
		ID:    10,
		Op:    dbproto.OpInsertFor,
		Table: demoTable,
		Scope: &dbproto.Scope{Kind: "owner", Owner: "s1", Org: "sch1", Write: true},
		Row:   map[string]dbproto.Value{"name": dbproto.NewString("Ada"), "tag": dbproto.NewAtom(".alpha"), "value": dbproto.NewInt(10)},
	}); err != nil {
		t.Fatal(err)
	}
	var iresp dbproto.Response
	if err := dec.Decode(&iresp); err != nil {
		t.Fatalf("decode seed insert: %v (stderr %q)", err, stderr.String())
	}
	if !iresp.OK || iresp.Denied {
		t.Fatalf("seed insert = %+v, want OK", iresp)
	}

	if err := enc.Encode(dbproto.Request{
		ID:    2,
		Op:    dbproto.OpUpdateFor,
		Table: demoTable,
		Scope: &dbproto.Scope{Kind: "owner", Owner: "s1", Write: true},
		RowID: 1,
		Row: map[string]dbproto.Value{
			"id":    dbproto.NewInt(1),
			"owner": dbproto.NewAtom(".s1"),
			"org":   dbproto.NewAtom(".sch1"),
			"name":  dbproto.NewString("Renamed"),
		},
		Trace: true,
	}); err != nil {
		t.Fatal(err)
	}
	var resp dbproto.Response
	if err := dec.Decode(&resp); err != nil {
		t.Fatalf("decode: %v (stderr %q)", err, stderr.String())
	}
	if !resp.OK || resp.Denied || !resp.Found {
		t.Fatalf("update_for = %+v, want an updated row", resp)
	}
	if !strings.Contains(resp.SQL, "WHERE id = ? AND owner = ?") {
		t.Fatalf("sql = %q, want id + owner pushdown", resp.SQL)
	}
	if name := *resp.Row.Fields["name"].S; name != "Renamed" {
		t.Fatalf("name = %q, want Renamed", name)
	}
	_ = enc.Encode(dbproto.Request{ID: 2, Op: dbproto.OpClose})
	_ = stdin.Close()
	_ = cmd.Wait()
}

func buildBelayDB(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Dir(filepath.Dir(wd))
	out := filepath.Join(t.TempDir(), "belay-db")
	cmd := exec.Command("go", "build", "-o", out, "./cmd/belay-db")
	cmd.Dir = root
	if build, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go build: %v (%s)", err, build)
	}
	return out
}

// dbProc is one spawned belay-db child for a test: its stdin encoder, stdout
// decoder, and captured stderr. send/stop keep the protocol tests short.
type dbProc struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	enc    *json.Encoder
	dec    *json.Decoder
	stderr *bytes.Buffer
}

func startTestDB(t *testing.T, bin, dbPath string, extra ...string) *dbProc {
	t.Helper()
	return startTestDBEnv(t, bin, dbPath, nil, extra...)
}

// plainSealEnv delivers the declared plaintext opt-out to a test child
// (sealed-at-rest I6, §9): the protocol tests exercise the wire, not the
// seal, so every default spawn says BELAY_DB_SEAL=plain — the same delivery
// the interpreter makes for an engine declaration carrying `plain`. A caller
// that already delivered a seal mode or key (the seal tests) is left alone,
// and a nil env inherits the parent process either way.
func plainSealEnv(env []string) []string {
	for _, kv := range env {
		if strings.HasPrefix(kv, "BELAY_DB_SEAL=") || strings.HasPrefix(kv, "BELAY_DB_SEAL_KEY=") {
			return env
		}
	}
	return append(env, "BELAY_DB_SEAL=plain")
}

// startTestDBEnv is startTestDB with a caller-supplied environment. A nil env
// inherits the parent's; the admin test uses it to set BELAY_DB_ADMIN without
// passing the flag, which is exactly how the interpreter opts in.
func startTestDBEnv(t *testing.T, bin, dbPath string, env []string, extra ...string) *dbProc {
	t.Helper()
	args := append([]string{"--db", dbPath}, extra...)
	cmd := exec.Command(bin, args...)
	cmd.Env = plainSealEnv(env)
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
		t.Fatalf("start: %v", err)
	}
	return &dbProc{
		cmd:    cmd,
		stdin:  stdin,
		enc:    json.NewEncoder(stdin),
		dec:    json.NewDecoder(bufio.NewReader(stdout)),
		stderr: &stderr,
	}
}

func (p *dbProc) send(t *testing.T, req dbproto.Request) dbproto.Response {
	t.Helper()
	if err := p.enc.Encode(req); err != nil {
		t.Fatalf("encode %s: %v", req.Op, err)
	}
	var resp dbproto.Response
	if err := p.dec.Decode(&resp); err != nil {
		t.Fatalf("decode %s: %v (stderr %q)", req.Op, err, p.stderr.String())
	}
	return resp
}

func (p *dbProc) stop(t *testing.T) {
	t.Helper()
	_ = p.send(t, dbproto.Request{Op: dbproto.OpClose})
	_ = p.stdin.Close()
	if err := p.cmd.Wait(); err != nil {
		t.Fatalf("wait: %v (stderr %q)", err, p.stderr.String())
	}
}

// TestOversizedFrameKeepsChildAlive pins the frame cap: a frame far beyond the
// 1 MiB acceptance bound is a recoverable protocol error, never a process exit,
// and the child answers the next request.
func TestOversizedFrameKeepsChildAlive(t *testing.T) {
	bin := buildBelayDB(t)
	p := startTestDB(t, bin, filepath.Join(t.TempDir(), "app.sqlite"))
	defer p.stop(t)

	if resp := p.send(t, dbproto.Request{ID: 1, Op: dbproto.OpHealth}); !resp.OK {
		t.Fatalf("health = %+v", resp)
	}

	// A 9 MiB frame: write raw (the json encoder would build the same bytes,
	// but this keeps the intent explicit and avoids buffering a value).
	huge := `{"id":9,"op":"health","pad":"` + strings.Repeat("x", 9<<20) + `"}` + "\n"
	if _, err := io.WriteString(p.stdin, huge); err != nil {
		t.Fatalf("write oversized frame: %v", err)
	}
	var resp dbproto.Response
	if err := p.dec.Decode(&resp); err != nil {
		t.Fatalf("decode oversized response: %v (stderr %q)", err, p.stderr.String())
	}
	if resp.OK {
		t.Fatalf("oversized frame response = %+v, want a protocol error", resp)
	}
	if !strings.Contains(resp.Error, "frame exceeds") {
		t.Fatalf("oversized error = %q, want the frame-cap diagnostic", resp.Error)
	}

	// The child survived: the next op answers normally.
	if next := p.send(t, dbproto.Request{ID: 10, Op: dbproto.OpHealth}); !next.OK || next.ID != 10 {
		t.Fatalf("post-oversize health = %+v, want OK id 10 (child exited?)", next)
	}
}

// TestRawOpsRequireAdmin pins the trusted-consumer gate: the unscoped raw ops
// are refused unless the process was started with --admin, and the scoped verbs
// stay available either way.
func TestRawOpsRequireAdmin(t *testing.T) {
	bin := buildBelayDB(t)
	dbPath := filepath.Join(t.TempDir(), "app.sqlite")

	plain := startTestDB(t, bin, dbPath)
	if resp := plain.send(t, dbproto.Request{ID: 1, Op: dbproto.OpHealth}); !resp.OK {
		t.Fatalf("health = %+v", resp)
	}
	if resp := plain.send(t, dbproto.Request{ID: 2, Op: dbproto.OpDeclare, Schema: demoSchemaMeta()}); !resp.OK {
		t.Fatalf("declare %s = %+v, want OK", demoTable, resp)
	}
	// Declare = create-empty (I5, ruling 5): the seed rides insert_for —
	// the old hidden demo arithmetic (4 rows owned by s1, 6 by s2) rebuilt
	// through the real write path, so the counts below stay honest.
	plain.seedRows(t, demoTable, "s1", 4, func(i int) map[string]dbproto.Value {
		return map[string]dbproto.Value{"name": dbproto.NewString("Ada"), "tag": dbproto.NewAtom(".alpha"), "value": dbproto.NewInt(int64(10 * (i + 1)))}
	})
	plain.seedRows(t, demoTable, "s2", 6, func(i int) map[string]dbproto.Value {
		return map[string]dbproto.Value{"name": dbproto.NewString("Babbage"), "tag": dbproto.NewAtom(".beta"), "value": dbproto.NewInt(int64(100 + i))}
	})
	for _, op := range []string{"row", "rows", "count"} {
		resp := plain.send(t, dbproto.Request{ID: 3, Op: op, Table: demoTable, RowID: 1})
		if resp.OK || !strings.Contains(resp.Error, "--admin") {
			t.Fatalf("raw %s without --admin = %+v, want the admin refusal", op, resp)
		}
	}
	// Scoped reads still work, and the child is alive.
	if resp := plain.send(t, dbproto.Request{ID: 4, Op: dbproto.OpRowsFor, Table: demoTable, Scope: &dbproto.Scope{Kind: "owner", Owner: "s1"}}); !resp.OK || len(resp.Rows) != 4 {
		t.Fatalf("scoped rows_for without --admin = %+v, want 4 s1 rows", resp)
	}
	plain.stop(t)

	admin := startTestDB(t, bin, dbPath, "--admin")
	defer admin.stop(t)
	if resp := admin.send(t, dbproto.Request{ID: 1, Op: dbproto.OpDeclare, Schema: demoSchemaMeta()}); !resp.OK {
		t.Fatalf("admin declare %s = %+v, want OK", demoTable, resp)
	}
	if resp := admin.send(t, dbproto.Request{ID: 2, Op: dbproto.OpRow, Table: demoTable, RowID: 1}); !resp.OK || !resp.Found {
		t.Fatalf("admin row = %+v, want found", resp)
	}
	if resp := admin.send(t, dbproto.Request{ID: 3, Op: dbproto.OpRows, Table: demoTable}); !resp.OK || len(resp.Rows) != 10 {
		t.Fatalf("admin rows = %+v, want 10 rows", resp)
	}
	if resp := admin.send(t, dbproto.Request{ID: 4, Op: dbproto.OpCount, Table: demoTable}); !resp.OK || resp.Count == nil || *resp.Count != 10 {
		t.Fatalf("admin count = %+v, want 10", resp)
	}
}

// TestRawOpsAdminEnvOptIn pins the exact channel the interpreter uses: the
// trusted-consumer opt-in travels as BELAY_DB_ADMIN=1 (the Landlock shim drops
// argv, so the flag cannot), and an explicit 0/env-absent child is refused. A
// second consumer that merely inherits no opt-in gets no raw surface.
func TestRawOpsAdminEnvOptIn(t *testing.T) {
	bin := buildBelayDB(t)
	dbPath := filepath.Join(t.TempDir(), "app.sqlite")

	on := startTestDBEnv(t, bin, dbPath, append(os.Environ(), "BELAY_DB_ADMIN=1"))
	if resp := on.send(t, dbproto.Request{ID: 1, Op: dbproto.OpDeclare, Schema: demoSchemaMeta()}); !resp.OK {
		t.Fatalf("declare %s = %+v, want OK", demoTable, resp)
	}
	// Declare = create-empty (I5, ruling 5): seed through insert_for — 4 rows
	// owned by s1, 6 by s2 — so the raw surface has rows to answer with.
	on.seedRows(t, demoTable, "s1", 4, func(i int) map[string]dbproto.Value {
		return map[string]dbproto.Value{"name": dbproto.NewString("Ada"), "tag": dbproto.NewAtom(".alpha"), "value": dbproto.NewInt(int64(10 * (i + 1)))}
	})
	on.seedRows(t, demoTable, "s2", 6, func(i int) map[string]dbproto.Value {
		return map[string]dbproto.Value{"name": dbproto.NewString("Babbage"), "tag": dbproto.NewAtom(".beta"), "value": dbproto.NewInt(int64(100 + i))}
	})
	if resp := on.send(t, dbproto.Request{ID: 2, Op: dbproto.OpRows, Table: demoTable}); !resp.OK || len(resp.Rows) != 10 {
		t.Fatalf("BELAY_DB_ADMIN=1 rows = %+v, want 10 rows", resp)
	}
	on.stop(t)

	off := startTestDBEnv(t, bin, dbPath, append(os.Environ(), "BELAY_DB_ADMIN=0"))
	defer off.stop(t)
	if resp := off.send(t, dbproto.Request{ID: 1, Op: dbproto.OpDeclare, Schema: demoSchemaMeta()}); !resp.OK {
		t.Fatalf("declare %s = %+v, want OK", demoTable, resp)
	}
	for _, op := range []string{"row", "rows", "count"} {
		resp := off.send(t, dbproto.Request{ID: 3, Op: op, Table: demoTable, RowID: 1})
		if resp.OK || !strings.Contains(resp.Error, "--admin") {
			t.Fatalf("raw %s with BELAY_DB_ADMIN=0 = %+v, want the admin refusal", op, resp)
		}
	}
	// The scoped surface still answers: the gate is on the unscoped ops only.
	if resp := off.send(t, dbproto.Request{ID: 4, Op: dbproto.OpCountFor, Table: demoTable, Scope: &dbproto.Scope{Kind: "owner", Owner: "s1"}}); !resp.OK || resp.Count == nil || *resp.Count != 4 {
		t.Fatalf("scoped count_for with BELAY_DB_ADMIN=0 = %+v, want 4", resp)
	}
}

// TestWireValueCodecRejectsMultiAndZeroPointer pins the codec contract on the
// foreign side: a multi-pointer or zero-pointer tagged value is a protocol
// error, and the child survives to answer the next request.
func TestWireValueCodecRejectsMultiAndZeroPointer(t *testing.T) {
	bin := buildBelayDB(t)
	p := startTestDB(t, bin, filepath.Join(t.TempDir(), "app.sqlite"))
	defer p.stop(t)

	n := int64(7)
	s := "both"
	multi := p.send(t, dbproto.Request{
		ID:    1,
		Op:    dbproto.OpUpdateFor,
		Scope: &dbproto.Scope{Kind: "owner", Owner: "s1", Write: true},
		RowID: 1,
		Row:   map[string]dbproto.Value{"name": {I: &n, S: &s}},
	})
	if multi.OK || !strings.Contains(multi.Error, "exactly one") {
		t.Fatalf("multi-pointer value = %+v, want the exact-one protocol error", multi)
	}
	zero := p.send(t, dbproto.Request{
		ID:    2,
		Op:    dbproto.OpUpdateFor,
		Scope: &dbproto.Scope{Kind: "owner", Owner: "s1", Write: true},
		RowID: 1,
		Row:   map[string]dbproto.Value{"name": {}},
	})
	if zero.OK || !strings.Contains(zero.Error, "exactly one") {
		t.Fatalf("zero-pointer value = %+v, want the exact-one protocol error", zero)
	}
	if next := p.send(t, dbproto.Request{ID: 3, Op: dbproto.OpHealth}); !next.OK {
		t.Fatalf("post-codec-error health = %+v, want OK (child exited?)", next)
	}
}

// TestUpdateForMergesPartialRow pins the write semantics: `update_for` merges
// named fields into the stored row, so a partial update preserves fields it
// never mentioned (the old whole-row replace clobbered tag/value).
func TestUpdateForMergesPartialRow(t *testing.T) {
	bin := buildBelayDB(t)
	p := startTestDB(t, bin, filepath.Join(t.TempDir(), "app.sqlite"))
	defer p.stop(t)
	if resp := p.send(t, dbproto.Request{ID: 1, Op: dbproto.OpDeclare, Schema: demoSchemaMeta()}); !resp.OK {
		t.Fatalf("declare %s = %+v, want OK", demoTable, resp)
	}
	// Declare = create-empty (I5, ruling 5): seed the row the merge addresses,
	// with all three fields so the partial update has something to preserve.
	p.seedRows(t, demoTable, "s1", 1, func(int) map[string]dbproto.Value {
		return map[string]dbproto.Value{"name": dbproto.NewString("Ada"), "tag": dbproto.NewAtom(".alpha"), "value": dbproto.NewInt(10)}
	})

	scope := &dbproto.Scope{Kind: "owner", Owner: "s1", Write: true}
	before := p.send(t, dbproto.Request{ID: 2, Op: dbproto.OpRowFor, Table: demoTable, Scope: scope, RowID: 1})
	if !before.OK || !before.Found || before.Row == nil {
		t.Fatalf("row_for before = %+v", before)
	}
	tag := before.Row.Fields["tag"]
	value := before.Row.Fields["value"]

	updated := p.send(t, dbproto.Request{
		ID:    3,
		Op:    dbproto.OpUpdateFor,
		Table: demoTable,
		Scope: scope,
		RowID: 1,
		Row:   map[string]dbproto.Value{"name": dbproto.NewString("Renamed")},
	})
	if !updated.OK || updated.Denied || !updated.Found || updated.Row == nil {
		t.Fatalf("partial update_for = %+v", updated)
	}
	if got := updated.Row.Fields["name"].S; got == nil || *got != "Renamed" {
		t.Fatalf("name after update = %v, want Renamed", got)
	}
	if got := updated.Row.Fields["tag"]; !sameWire(got, tag) {
		t.Fatalf("tag after partial update = %+v, want preserved %+v", got, tag)
	}
	if got := updated.Row.Fields["value"]; !sameWire(got, value) {
		t.Fatalf("value after partial update = %+v, want preserved %+v", got, value)
	}

	after := p.send(t, dbproto.Request{ID: 4, Op: dbproto.OpRowFor, Table: demoTable, Scope: scope, RowID: 1})
	if !after.OK || after.Row == nil {
		t.Fatalf("row_for after = %+v", after)
	}
	if got := after.Row.Fields["tag"]; !sameWire(got, tag) {
		t.Fatalf("stored tag = %+v, want preserved %+v", got, tag)
	}
}

// startTestDBKey spawns an attested belay-db with the shared key on fd 3, the
// same channel the interpreter uses. extra carries flags such as
// --clock-ms/--admin. The tier travels as BELAY_DB_TIER.
func startTestDBKey(t *testing.T, bin, dbPath string, key []byte, extra ...string) *dbProc {
	t.Helper()
	args := append([]string{"--db", dbPath}, extra...)
	cmd := exec.Command(bin, args...)
	pr, pw, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	cmd.ExtraFiles = []*os.File{pr}
	cmd.Env = plainSealEnv(append(os.Environ(), "BELAY_DB_TIER=shared"))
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
	go func() {
		_, _ = pw.Write(key)
		_ = pw.Close()
	}()
	_ = pr.Close()
	return &dbProc{
		cmd:    cmd,
		stdin:  stdin,
		enc:    json.NewEncoder(stdin),
		dec:    json.NewDecoder(bufio.NewReader(stdout)),
		stderr: &stderr,
	}
}

// attestedScope builds a v2 claim for the wire, signing it with key. expires
// is absolute millis; the fixed test clock is passed to the child, never on
// the wire. table is the MAC-bound table selector the claim is minted for —
// the child rebuilds the claim with exactly the request's selector, so a
// token minted for one table cannot verify against another (§3.2). There is
// no default selector: a claim names a declared table, and the request
// repeats it.
func attestedScope(t *testing.T, key []byte, kind, owner, org, table string, write bool, expires int64) (*dbproto.Scope, error) {
	t.Helper()
	claim := authcore.ScopeClaim{
		Kind:      kind,
		Owner:     owner,
		Org:       org,
		Write:     write,
		ExpiresAt: expires,
		ScopeID:   kind,
		Table:     table,
	}
	mac, err := claim.MAC(key)
	if err != nil {
		return nil, err
	}
	return &dbproto.Scope{
		Version:   3,
		Kind:      kind,
		Owner:     owner,
		Org:       org,
		Write:     write,
		ExpiresAt: expires,
		ScopeID:   kind,
		MAC:       mac,
	}, nil
}

// TestAttestedScopeVerification is the TR-3 closure proof at the foreign seam:
// a valid MAC'd v2 scope works; an asserted Admin, a wrong-key claim, a v2 that
// carries `now`, and a v1 claim outside local are all refused; the foreign
// clock (fixed here) decides liveness; raw ops are absent even with --admin.
func TestAttestedScopeVerification(t *testing.T) {
	bin := buildBelayDB(t)
	dbPath := filepath.Join(t.TempDir(), "app.sqlite")
	key := bytes.Repeat([]byte{0x42}, 32)
	clock := int64(1790000000000)
	expires := clock + 60000

	p := startTestDBKey(t, bin, dbPath, key, "--clock-ms", strconv.FormatInt(clock, 10), "--admin")
	defer p.stop(t)

	if resp := p.send(t, dbproto.Request{ID: 1, Op: dbproto.OpHealth}); !resp.OK {
		t.Fatalf("health = %+v", resp)
	}
	// The registry starts empty (I3): the table every claim below addresses
	// is declared through the same MAC'd op stream before any CRUD rides it.
	if resp := p.send(t, dbproto.Request{ID: 2, Op: dbproto.OpDeclare, Schema: demoSchemaMeta()}); !resp.OK {
		t.Fatalf("declare %s = %+v, want OK", demoTable, resp)
	}
	// Declare = create-empty (I5, ruling 5): the seed rides insert_for under a
	// MAC'd v2 Write claim — the same path the app's verb uses at an attested
	// foreign — so s1's four rows exist for the read claim below.
	writeClaim, err := attestedScope(t, key, "owner", "s1", "", demoTable, true, expires)
	if err != nil {
		t.Fatalf("sign write scope: %v", err)
	}
	for i := 0; i < 4; i++ {
		ins := p.send(t, dbproto.Request{
			ID:    20 + int64(i),
			Op:    dbproto.OpInsertFor,
			Table: demoTable,
			Scope: writeClaim,
			Row:   map[string]dbproto.Value{"name": dbproto.NewString("Ada"), "tag": dbproto.NewAtom(".alpha"), "value": dbproto.NewInt(int64(10 * (i + 1)))},
		})
		if !ins.OK || ins.Denied {
			t.Fatalf("seed insert %d = %+v, want OK", i+1, ins)
		}
	}

	// A valid v2 claim: s1 sees its four rows over a verified MAC. The claim's
	// Table is the MAC-bound selector the request must repeat (§3.2).
	good, err := attestedScope(t, key, "owner", "s1", "", demoTable, false, expires)
	if err != nil {
		t.Fatalf("sign valid scope: %v", err)
	}
	if resp := p.send(t, dbproto.Request{ID: 3, Op: dbproto.OpRowsFor, Table: demoTable, Scope: good}); !resp.OK || len(resp.Rows) != 4 {
		t.Fatalf("valid v2 rows_for = %+v, want 4 s1 rows", resp)
	}

	// Asserted Admin with no valid MAC is refused (P6-001: the second consumer
	// can no longer assert).
	admin := *good
	admin.Kind, admin.ScopeID, admin.Owner = "admin", "admin", ""
	admin.MAC = "not-a-real-mac"
	if resp := p.send(t, dbproto.Request{ID: 4, Op: dbproto.OpRowsFor, Table: demoTable, Scope: &admin}); resp.OK {
		t.Fatalf("asserted Admin = %+v, want a refusal", resp)
	}

	// A claim signed with a different key is refused.
	wrongKey := bytes.Repeat([]byte{0x24}, 32)
	forged, err := attestedScope(t, wrongKey, "admin", "", "", demoTable, false, expires)
	if err != nil {
		t.Fatalf("sign forged scope: %v", err)
	}
	if resp := p.send(t, dbproto.Request{ID: 5, Op: dbproto.OpRowsFor, Table: demoTable, Scope: forged}); resp.OK {
		t.Fatalf("wrong-key Admin = %+v, want a refusal", resp)
	}

	// v2 must not carry a caller clock (`now` is structurally gone). A
	// non-zero `now` is refused rather than silently ignored.
	withNow := *good
	withNow.Now = clock
	if resp := p.send(t, dbproto.Request{ID: 6, Op: dbproto.OpRowsFor, Table: demoTable, Scope: &withNow}); resp.OK {
		t.Fatalf("v2 with a caller now = %+v, want a refusal", resp)
	}

	// v1 is refused outside a declared local tier (the downgrade rule).
	v1 := &dbproto.Scope{Kind: "admin", ExpiresAt: expires, Now: clock}
	if resp := p.send(t, dbproto.Request{ID: 7, Op: dbproto.OpRowsFor, Table: demoTable, Scope: v1}); resp.OK ||
		!strings.Contains(resp.Error, "v1/unkeyed claim refused") {
		t.Fatalf("v1 in shared = %+v, want the downgrade refusal", resp)
	}

	// An expired v2 claim sees nothing: the FOREIGN clock is authoritative.
	expired, err := attestedScope(t, key, "owner", "s1", "", demoTable, false, clock-1000)
	if err != nil {
		t.Fatalf("sign expired scope: %v", err)
	}
	if resp := p.send(t, dbproto.Request{ID: 8, Op: dbproto.OpRowsFor, Table: demoTable, Scope: expired}); !resp.OK || len(resp.Rows) != 0 {
		t.Fatalf("expired v2 rows_for = %+v, want zero rows (foreign clock)", resp)
	}

	// Raw ops are ABSENT from the attested wire even with --admin (Q16).
	for _, op := range []string{"row", "rows", "count"} {
		resp := p.send(t, dbproto.Request{ID: 9, Op: op, Table: demoTable, RowID: 1})
		if resp.OK || !strings.Contains(resp.Error, "absent from the attested wire") {
			t.Fatalf("attested raw %s = %+v, want the absent-surface refusal", op, resp)
		}
	}
}

// TestSelectorMACBinding pins the table selector's MAC binding end to end at
// the child seam (§3.2 — risk register (b), made structural): a v2 claim is
// minted for a declared table and its selector is INSIDE the MAC input, so
// (1) a scoped read on the minted table answers over the verified MAC, (2)
// replaying the SAME token against another table — declared or not — fails
// verification before any predicate (the child rebuilds the claim with
// exactly the request's Table), and (3) a token minted for an UNDECLARED name
// verifies fine but is refused by the declared-name allowlist before any SQL.
// The declare op's own contract rides the same stream: the metadata arrives
// inside the MAC'd op stream after the handshake, declare-ONCE refuses a
// re-declaration, and the unknown-table refusal is the allowlist speaking.
func TestSelectorMACBinding(t *testing.T) {
	bin := buildBelayDB(t)
	dbPath := filepath.Join(t.TempDir(), "app.sqlite")
	key := bytes.Repeat([]byte{0x42}, 32)
	clock := int64(1790000000000)
	expires := clock + 60000

	p := startTestDBKey(t, bin, dbPath, key, "--clock-ms", strconv.FormatInt(clock, 10), "--admin")
	defer p.stop(t)

	if resp := p.send(t, dbproto.Request{ID: 1, Op: dbproto.OpHealth}); !resp.OK {
		t.Fatalf("health = %+v", resp)
	}

	// Declare `notes` through the declare op: the metadata rides the same
	// MAC'd op stream, the child validates every name and derives its DDL.
	notesSchema := &dbproto.SchemaMeta{
		Table: "notes",
		Fields: []dbproto.FieldMeta{
			{Name: "name", Type: "String"},
			{Name: "value", Type: "Int"},
		},
	}
	if resp := p.send(t, dbproto.Request{ID: 2, Op: dbproto.OpDeclare, Schema: notesSchema}); !resp.OK {
		t.Fatalf("declare notes = %+v, want OK", resp)
	}

	// A claim MAC-bound to `notes`: scoped hits on the minted table answer
	// over the verified MAC (the table is EMPTY after its declare — I5,
	// ruling 5 — so the test seeds s1's four rows through insert_for under a
	// Write claim minted for the same table).
	notesWrite, err := attestedScope(t, key, "owner", "s1", "", "notes", true, expires)
	if err != nil {
		t.Fatalf("sign notes write scope: %v", err)
	}
	for i := 0; i < 4; i++ {
		ins := p.send(t, dbproto.Request{
			ID:    30 + int64(i),
			Op:    dbproto.OpInsertFor,
			Table: "notes",
			Scope: notesWrite,
			Row:   map[string]dbproto.Value{"name": dbproto.NewString("Ada"), "value": dbproto.NewInt(int64(10 * (i + 1)))},
		})
		if !ins.OK || ins.Denied {
			t.Fatalf("notes seed insert %d = %+v, want OK", i+1, ins)
		}
	}
	notesToken, err := attestedScope(t, key, "owner", "s1", "", "notes", false, expires)
	if err != nil {
		t.Fatalf("sign notes scope: %v", err)
	}
	if resp := p.send(t, dbproto.Request{ID: 3, Op: dbproto.OpRowsFor, Table: "notes", Scope: notesToken}); !resp.OK || len(resp.Rows) != 4 {
		t.Fatalf("notes-scoped rows_for = %+v, want 4 s1 rows over the verified MAC", resp)
	}

	// THE REPLAY: the same token against `salaries` — a table the token was
	// never minted for — is refused at verification, before any predicate.
	// The child rebuilt the claim with Request.Table = "salaries", so the MAC
	// cannot match.
	if resp := p.send(t, dbproto.Request{ID: 4, Op: dbproto.OpRowsFor, Table: "salaries", Scope: notesToken}); resp.OK {
		t.Fatalf("cross-table replay = %+v, want the MAC-binding refusal", resp)
	} else if !strings.Contains(resp.Error, "scope: claim refused") {
		t.Fatalf("cross-table replay error = %q, want the claim refusal", resp.Error)
	}

	// The same refusal holds against the demo table: the selector is bound
	// even where the selector would resolve.
	if resp := p.send(t, dbproto.Request{ID: 5, Op: dbproto.OpRowsFor, Scope: notesToken}); resp.OK {
		t.Fatalf("demo-table replay = %+v, want the MAC-binding refusal", resp)
	}

	// A token minted for an UNDECLARED name verifies (the MAC matches the
	// selector as sent) but is refused by the declared-name allowlist before
	// any SQL — the loud unknown-table refusal.
	salariesToken, err := attestedScope(t, key, "owner", "s1", "", "salaries", false, expires)
	if err != nil {
		t.Fatalf("sign salaries scope: %v", err)
	}
	if resp := p.send(t, dbproto.Request{ID: 6, Op: dbproto.OpRowsFor, Table: "salaries", Scope: salariesToken}); resp.OK ||
		resp.Error != dbproto.ErrorUndeclaredTable("salaries") {
		t.Fatalf("undeclared salaries = %+v, want %q", resp, dbproto.ErrorUndeclaredTable("salaries"))
	}

	// The admin path hits the same allowlist: a raw rows op against an
	// undeclared name is refused before SQL, with the same text.
	if resp := p.send(t, dbproto.Request{ID: 7, Op: dbproto.OpRows, Table: "salaries"}); resp.OK ||
		resp.Error != dbproto.ErrorUndeclaredTable("salaries") {
		t.Fatalf("raw rows on salaries = %+v, want %q", resp, dbproto.ErrorUndeclaredTable("salaries"))
	}

	// Declare-ONCE: a second declare of a registered name is refused — the
	// same shape or a different one; the refusal text names the table.
	if resp := p.send(t, dbproto.Request{ID: 8, Op: dbproto.OpDeclare, Schema: notesSchema}); resp.OK ||
		resp.Error != dbproto.ErrorRedeclaredTable("notes") {
		t.Fatalf("re-declare notes = %+v, want %q", resp, dbproto.ErrorRedeclaredTable("notes"))
	}
	otherShape := &dbproto.SchemaMeta{
		Table: "notes",
		Fields: []dbproto.FieldMeta{
			{Name: "body", Type: "String"},
		},
	}
	if resp := p.send(t, dbproto.Request{ID: 9, Op: dbproto.OpDeclare, Schema: otherShape}); resp.OK ||
		resp.Error != dbproto.ErrorRedeclaredTable("notes") {
		t.Fatalf("re-declare notes (other shape) = %+v, want %q", resp, dbproto.ErrorRedeclaredTable("notes"))
	}

	// An undeclared-but-legal name is only reachable through a declare: after
	// declaring `salaries` and seeding it the same way, its own minted token
	// finally answers.
	if resp := p.send(t, dbproto.Request{ID: 10, Op: dbproto.OpDeclare, Schema: &dbproto.SchemaMeta{
		Table: "salaries",
		Fields: []dbproto.FieldMeta{
			{Name: "amount", Type: "Int"},
		},
	}}); !resp.OK {
		t.Fatalf("declare salaries = %+v, want OK", resp)
	}
	salariesWrite, err := attestedScope(t, key, "owner", "s1", "", "salaries", true, expires)
	if err != nil {
		t.Fatalf("sign salaries write scope: %v", err)
	}
	for i := 0; i < 4; i++ {
		ins := p.send(t, dbproto.Request{
			ID:    40 + int64(i),
			Op:    dbproto.OpInsertFor,
			Table: "salaries",
			Scope: salariesWrite,
			Row:   map[string]dbproto.Value{"amount": dbproto.NewInt(int64(10 * (i + 1)))},
		})
		if !ins.OK || ins.Denied {
			t.Fatalf("salaries seed insert %d = %+v, want OK", i+1, ins)
		}
	}
	if resp := p.send(t, dbproto.Request{ID: 11, Op: dbproto.OpRowsFor, Table: "salaries", Scope: salariesToken}); !resp.OK || len(resp.Rows) != 4 {
		t.Fatalf("salaries-scoped rows_for = %+v, want 4 s1 rows on the now-declared table", resp)
	}

	// The empty selector is refused (I3): there is no built-in demo table for
	// it to ride — an undeclared selector (and the empty one) is the
	// child-side face of declare-first.
	demoToken, err := attestedScope(t, key, "owner", "s1", "", "", false, expires)
	if err != nil {
		t.Fatalf("sign demo scope: %v", err)
	}
	if resp := p.send(t, dbproto.Request{ID: 12, Op: dbproto.OpRowsFor, Scope: demoToken}); resp.OK {
		t.Fatalf("empty-selector rows_for = %+v, want the declare-first refusal", resp)
	}
}

// TestTableNameInjectionRefused pins the wire-level face of the identifier
// allowlist (§11.5): a table name carrying a quote or a space — the injection
// shapes — is refused before any SQL, on BOTH the declare op (the metadata's
// table never reaches the derived DDL) and the CRUD dispatch (the selector
// never reaches the interpolated query). The compiler cannot produce such a
// name (dbSchemaMeta lowercases the declared schema name; the parser
// constrains identifiers), so this is the child's own trust boundary speaking
// — the same refusal text dbproto_test pins, now over a live wire.
func TestTableNameInjectionRefused(t *testing.T) {
	bin := buildBelayDB(t)
	p := startTestDB(t, bin, filepath.Join(t.TempDir(), "app.sqlite"))
	defer p.stop(t)
	if resp := p.send(t, dbproto.Request{ID: 1, Op: dbproto.OpHealth}); !resp.OK {
		t.Fatalf("health = %+v", resp)
	}
	for _, bad := range []string{`notes"`, "notes drop", "notes;drop", "notes'"} {
		if resp := p.send(t, dbproto.Request{ID: 2, Op: dbproto.OpDeclare, Schema: &dbproto.SchemaMeta{
			Table:  bad,
			Fields: []dbproto.FieldMeta{{Name: "body", Type: "String"}},
		}}); resp.OK || !strings.Contains(resp.Error, "is not a legal identifier") {
			t.Fatalf("declare %q = %+v, want the identifier refusal", bad, resp)
		}
		// The refused declare registered NOTHING: the allowlist still starts
		// empty for that name, so a CRUD op on it is undeclared, not resolved.
		if resp := p.send(t, dbproto.Request{ID: 3, Op: dbproto.OpRowsFor, Table: bad, Scope: &dbproto.Scope{Kind: "owner", Owner: "s1"}}); resp.OK {
			t.Fatalf("rows_for %q = %+v, want a refusal", bad, resp)
		} else if !strings.Contains(resp.Error, "is not a legal identifier") {
			t.Fatalf("rows_for %q error = %q, want the identifier refusal", bad, resp.Error)
		}
	}
}

// TestAttestedNoKeyFailsClosed pins the key ladder: an attested tier with no
// configured key refuses to start with E_DEPLOYMENT (attestation required, no
// element), rather than silently running unverified. A configured-but-refused
// source is E_KEY.
func TestAttestedNoKeyFailsClosed(t *testing.T) {
	bin := buildBelayDB(t)
	dbPath := filepath.Join(t.TempDir(), "app.sqlite")
	cmd := exec.Command(bin, "--db", dbPath, "--deployment", "shared", "--key-fd", "-1")
	cmd.Env = plainSealEnv(nil)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	err := cmd.Run()
	if err == nil {
		t.Fatal("attested belay-db with no key exited 0, want a fail-closed refusal")
	}
	if !strings.Contains(stderr.String(), "E_DEPLOYMENT") {
		t.Fatalf("stderr = %q, want E_DEPLOYMENT naming the tier and the missing key", stderr.String())
	}
}

// TestLocalKeylessV1 pins phase-1 compatibility: an undeclared/local tier with
// no key still accepts the v1 plain claim and its caller clock.
func TestLocalKeylessV1(t *testing.T) {
	bin := buildBelayDB(t)
	p := startTestDB(t, bin, filepath.Join(t.TempDir(), "app.sqlite"))
	defer p.stop(t)
	if resp := p.send(t, dbproto.Request{ID: 1, Op: dbproto.OpDeclare, Schema: demoSchemaMeta()}); !resp.OK {
		t.Fatalf("declare %s = %+v, want OK", demoTable, resp)
	}
	// Declare = create-empty (I5, ruling 5): the seed rides insert_for under
	// the same v1 plain claim shape the read below uses.
	p.seedRows(t, demoTable, "s1", 4, func(int) map[string]dbproto.Value {
		return map[string]dbproto.Value{"name": dbproto.NewString("Ada"), "tag": dbproto.NewAtom(".alpha"), "value": dbproto.NewInt(10)}
	})
	v1 := &dbproto.Scope{Version: 1, Kind: "owner", Owner: "s1", ExpiresAt: 2, Now: 1}
	if resp := p.send(t, dbproto.Request{ID: 2, Op: dbproto.OpRowsFor, Table: demoTable, Scope: v1}); !resp.OK || len(resp.Rows) != 4 {
		t.Fatalf("local keyless v1 = %+v, want 4 s1 rows", resp)
	}
}

// twoTableMetas is the multi-table wire's two declare payloads (I1 of the
// indexer-prerequisites arc): `notes` (a String field) and `salaries` (an
// Int) under ONE child — the registry is a map, so both register.
func twoTableMetas() []*dbproto.SchemaMeta {
	return []*dbproto.SchemaMeta{
		{Table: "notes", Fields: []dbproto.FieldMeta{{Name: "title", Type: "String"}}},
		{Table: "salaries", Fields: []dbproto.FieldMeta{{Name: "amount", Type: "Int"}}},
	}
}

// TestTwoTableDeclareAndCRUD pins the child-side face of the multi-table
// wire: N declares of N distinct names all register on one child, CRUD runs
// across BOTH tables through their own selectors, a third UNDECLARED name is
// still the loud allowlist refusal (declare-first holds per table), and a
// re-declare of an already-registered table is refused byte-identically to
// the declare-ONCE text — with the other table's CRUD unaffected.
func TestTwoTableDeclareAndCRUD(t *testing.T) {
	bin := buildBelayDB(t)
	p := startTestDB(t, bin, filepath.Join(t.TempDir(), "app.sqlite"))
	defer p.stop(t)

	if resp := p.send(t, dbproto.Request{ID: 0, Op: dbproto.OpHealth}); !resp.OK {
		t.Fatalf("health = %+v", resp)
	}
	for i, meta := range twoTableMetas() {
		resp := p.send(t, dbproto.Request{ID: int64(1 + i), Op: dbproto.OpDeclare, Schema: meta})
		if !resp.OK {
			t.Fatalf("declare %s = %+v, want OK (different tables register)", meta.Table, resp)
		}
	}

	// CRUD on both tables through the real write path: one insert each, ids
	// stamped per table (independent sequences), then a scoped read of each.
	write := &dbproto.Scope{Kind: "owner", Owner: "s1", Write: true}
	read := &dbproto.Scope{Kind: "owner", Owner: "s1"}
	ins := p.send(t, dbproto.Request{ID: 10, Op: dbproto.OpInsertFor, Table: "notes", Scope: write,
		Row: map[string]dbproto.Value{"title": dbproto.NewString("hello")}})
	if !ins.OK || ins.Denied || ins.Row == nil {
		t.Fatalf("notes insert = %+v, want OK stamped row", ins)
	}
	ins = p.send(t, dbproto.Request{ID: 11, Op: dbproto.OpInsertFor, Table: "salaries", Scope: write,
		Row: map[string]dbproto.Value{"amount": dbproto.NewInt(42)}})
	if !ins.OK || ins.Denied || ins.Row == nil {
		t.Fatalf("salaries insert = %+v, want OK stamped row", ins)
	}
	for _, tc := range []struct {
		table string
		rowID int64
	}{
		{"notes", 1},
		{"salaries", 1},
	} {
		resp := p.send(t, dbproto.Request{ID: 20, Op: dbproto.OpRowFor, Table: tc.table, Scope: read, RowID: tc.rowID})
		if !resp.OK || !resp.Found || resp.Row == nil {
			t.Fatalf("%s row_for(1) = %+v, want the inserted row (the registry serves both tables)", tc.table, resp)
		}
	}

	// The undeclared-table refusal holds per table with two registered: a
	// third name the declares never carried is refused before any SQL.
	resp := p.send(t, dbproto.Request{ID: 30, Op: dbproto.OpRowFor, Table: "employees", Scope: read, RowID: 1})
	if resp.OK || !strings.Contains(resp.Error, dbproto.ErrorUndeclaredTable("employees")) {
		t.Fatalf("undeclared employees = %+v, want the byte-identical allowlist refusal", resp)
	}

	// Declare-PER-TABLE's same-table face: a second declare of `notes` — the
	// same shape or a different one — is refused with the declare-ONCE text,
	// byte-identically (dbproto's shared string).
	redecl := p.send(t, dbproto.Request{ID: 31, Op: dbproto.OpDeclare, Schema: twoTableMetas()[0]})
	if redecl.OK || !strings.Contains(redecl.Error, dbproto.ErrorRedeclaredTable("notes")) {
		t.Fatalf("re-declare notes = %+v, want the byte-identical declare-ONCE refusal", redecl)
	}
	redecl = p.send(t, dbproto.Request{ID: 32, Op: dbproto.OpDeclare, Schema: &dbproto.SchemaMeta{
		Table:  "notes",
		Fields: []dbproto.FieldMeta{{Name: "body", Type: "String"}},
	}})
	if redecl.OK || !strings.Contains(redecl.Error, dbproto.ErrorRedeclaredTable("notes")) {
		t.Fatalf("re-declare notes (different shape) = %+v, want the byte-identical declare-ONCE refusal", redecl)
	}

	// The refusal consumed nothing: both tables still serve CRUD.
	for _, tc := range []struct {
		table string
		rowID int64
	}{
		{"notes", 1},
		{"salaries", 1},
	} {
		resp := p.send(t, dbproto.Request{ID: 40, Op: dbproto.OpRowFor, Table: tc.table, Scope: read, RowID: tc.rowID})
		if !resp.OK || !resp.Found {
			t.Fatalf("post-refusal %s row_for = %+v, want OK (the refusal consumed nothing)", tc.table, resp)
		}
	}
}

// keyedEntryMeta is the declare payload for the keyed-table pins (record-
// surface arc I1, §4.1): the entry surface with its natural key `path` — the
// key fields ride the declare channel exactly as buildSchemaMeta renders
// them, in declaration order.
func keyedEntryMeta() *dbproto.SchemaMeta {
	return &dbproto.SchemaMeta{
		Table: "entry",
		Fields: []dbproto.FieldMeta{
			{Name: "path", Type: "String"},
			{Name: "n", Type: "Int"},
		},
		KeyFields: []string{"path"},
	}
}

// TestKeyedDeclareCreatesUniqueIndex pins the child's DDL derivation
// (record-surface arc I1, §4.2): a keyed declare creates the UNIQUE
// EXPRESSION index over the key extraction — `json_extract(fields, '$.path')`
// — alongside the table, idempotently, and the declare response's SQL
// diagnostic names it. The index is verified in the STORE (sqlite_master),
// not just in the diagnostic string: the derivation the child executed is
// what the file carries.
func TestKeyedDeclareCreatesUniqueIndex(t *testing.T) {
	bin := buildBelayDB(t)
	dbPath := filepath.Join(t.TempDir(), "app.sqlite")
	p := startTestDB(t, bin, dbPath) // plain mode: the keyed declare is legal
	if resp := p.send(t, dbproto.Request{ID: 1, Op: dbproto.OpDeclare, Schema: keyedEntryMeta()}); !resp.OK {
		t.Fatalf("keyed declare = %+v, want OK (stderr %q)", resp, p.stderr.String())
	}
	p.stop(t)

	// The diagnostic names the derivation:
	if !strings.Contains(tableAndIndexDDL("entry", []string{"path"}), `CREATE UNIQUE INDEX IF NOT EXISTS "ukey:entry.path" ON entry (json_extract(fields, '$.path'))`) {
		t.Fatalf("tableAndIndexDDL = %q, want the UNIQUE expression index", tableAndIndexDDL("entry", []string{"path"}))
	}

	// ...and the store carries it: sqlite_master holds the index over the
	// key extraction (opened directly — the file is the evidence).
	db, err := sql.Open("sqlite", "file:"+dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var name, indexSQL string
	if err := db.QueryRow(`SELECT name, sql FROM sqlite_master WHERE type = 'index' AND name = 'ukey:entry.path'`).Scan(&name, &indexSQL); err != nil {
		t.Fatalf("sqlite_master missing the key index: %v", err)
	}
	if !strings.Contains(indexSQL, "json_extract(fields, '$.path')") {
		t.Fatalf("stored index sql = %q, want the key extraction expression", indexSQL)
	}
}

// TestKeyedDeclareDuplicateInsertRefused pins the duplicate-key story
// (record-surface arc I1, §4.5): the second insert of the same key value
// fires the UNIQUE expression index, and the child answers the SHARED dbproto
// text naming the record — never the driver's raw constraint error (the
// parity harness compares `error` byte for byte). The refusal consumed
// nothing: a different key value inserts, and the original row survives.
func TestKeyedDeclareDuplicateInsertRefused(t *testing.T) {
	bin := buildBelayDB(t)
	p := startTestDB(t, bin, filepath.Join(t.TempDir(), "app.sqlite"))
	defer p.stop(t)
	if resp := p.send(t, dbproto.Request{ID: 1, Op: dbproto.OpDeclare, Schema: keyedEntryMeta()}); !resp.OK {
		t.Fatalf("keyed declare = %+v, want OK", resp)
	}
	write := &dbproto.Scope{Kind: "owner", Owner: "s1", Write: true}
	first := p.send(t, dbproto.Request{ID: 2, Op: dbproto.OpInsertFor, Table: "entry", Scope: write,
		Row: map[string]dbproto.Value{"path": dbproto.NewString("/a"), "n": dbproto.NewInt(1)}})
	if !first.OK || first.Denied || first.Row == nil {
		t.Fatalf("first insert = %+v, want OK stamped row", first)
	}
	dup := p.send(t, dbproto.Request{ID: 3, Op: dbproto.OpInsertFor, Table: "entry", Scope: write,
		Row: map[string]dbproto.Value{"path": dbproto.NewString("/a"), "n": dbproto.NewInt(2)}})
	if dup.OK || dup.Error != dbproto.ErrorDuplicateKey("entry", "path", "/a") {
		t.Fatalf("duplicate insert = %+v, want the byte-exact shared duplicate-key refusal %q", dup, dbproto.ErrorDuplicateKey("entry", "path", "/a"))
	}
	// A different key value inserts, and the original row is untouched.
	second := p.send(t, dbproto.Request{ID: 4, Op: dbproto.OpInsertFor, Table: "entry", Scope: write,
		Row: map[string]dbproto.Value{"path": dbproto.NewString("/b"), "n": dbproto.NewInt(3)}})
	if !second.OK || second.Denied || second.Row == nil {
		t.Fatalf("non-duplicate insert = %+v, want OK stamped row", second)
	}
	read := p.send(t, dbproto.Request{ID: 5, Op: dbproto.OpRowFor, Table: "entry", Scope: &dbproto.Scope{Kind: "owner", Owner: "s1"}, RowID: 1})
	n := read.Row.Fields["n"]
	if !read.OK || !read.Found || read.Row == nil || n.I == nil || *n.I != 1 {
		t.Fatalf("original row read-back = %+v, want the first insert's n=1 (the duplicate consumed nothing)", read)
	}
}

// TestKeylessDeclareStaysPreArcShape pins the no-regression face (record-
// surface arc I1): a keyless declare derives NOTHING — the response's SQL
// diagnostic is byte-identically the pre-arc table DDL (no index line), and
// the store carries no ukey:* index. Empty KeyFields is the pre-arc shape,
// byte-identically, on the wire and in the file.
func TestKeylessDeclareStaysPreArcShape(t *testing.T) {
	bin := buildBelayDB(t)
	dbPath := filepath.Join(t.TempDir(), "app.sqlite")
	p := startTestDB(t, bin, dbPath)
	if resp := p.send(t, dbproto.Request{ID: 1, Op: dbproto.OpDeclare, Schema: demoSchemaMeta()}); !resp.OK {
		t.Fatalf("keyless declare = %+v, want OK", resp)
	}
	if resp := p.send(t, dbproto.Request{ID: 2, Op: dbproto.OpClose}); !resp.OK {
		t.Fatalf("close = %+v", resp)
	}
	_ = p.stdin.Close()
	if err := p.cmd.Wait(); err != nil {
		t.Fatalf("wait: %v (stderr %q)", err, p.stderr.String())
	}
	if strings.Contains(createTableSQL(demoTable), "UNIQUE") {
		t.Fatalf("keyless DDL = %q, want byte-identically the pre-arc table DDL (no index)", createTableSQL(demoTable))
	}
	db, err := sql.Open("sqlite", "file:"+dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	rows, err := db.Query(`SELECT name FROM sqlite_master WHERE type = 'index'`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		if strings.HasPrefix(name, "ukey:") {
			t.Fatalf("keyless table carries the index %q — empty KeyFields must derive nothing", name)
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
}

// TestKeyedDeclareSealedBlobRefused pins the fail-closed seal rule (record-
// surface arc I1): a keyed declare into the SEALED mode (the whole fields
// blob is ciphertext per row) is refused with the byte-exact
// ErrorKeyFieldSealedBlob text — every extraction would answer NULL and the
// key would silently stop being a key. The refusal fires BEFORE the registry
// take, so the name stays unconsumed: the keyless re-declare answers OK.
func TestKeyedDeclareSealedBlobRefused(t *testing.T) {
	bin := buildBelayDB(t)
	p := startTestDBEnv(t, bin, filepath.Join(t.TempDir(), "app.sqlite"),
		[]string{"BELAY_DB_SEAL_KEY=" + sealKey(1, 0x11)}) // sealed mode: Blob = true
	defer p.stop(t)
	refused := p.send(t, dbproto.Request{ID: 1, Op: dbproto.OpDeclare, Schema: keyedEntryMeta()})
	if refused.OK || refused.Error != dbproto.ErrorKeyFieldSealedBlob("entry", "path") {
		t.Fatalf("keyed declare under the sealed mode = %+v, want the byte-exact sealed-blob refusal %q", refused, dbproto.ErrorKeyFieldSealedBlob("entry", "path"))
	}
	// The name was never taken: the keyless declare of the same table
	// registers (the refusal consumed nothing).
	keyless := &dbproto.SchemaMeta{
		Table:  "entry",
		Fields: []dbproto.FieldMeta{{Name: "path", Type: "String"}, {Name: "n", Type: "Int"}},
	}
	if resp := p.send(t, dbproto.Request{ID: 2, Op: dbproto.OpDeclare, Schema: keyless}); !resp.OK {
		t.Fatalf("keyless re-declare = %+v, want OK (the refusal consumed nothing)", resp)
	}
}

// TestKeyedUpsertInsertsThenReplaces pins the native-atomic upsert's TWO
// faces (record-surface arc I2, design-record-surface §4.3): a fresh key
// INSERTS (the stamped row reads back), and a second upsert of the same key
// REPLACES ALL FIELDS — the whole fields blob is swapped (`fields =
// excluded.fields`), so a field the source dropped is dropped from the
// record. Replace, never merge: the record is what the source says now, and
// the identity columns (id/owner/org) are the existing row's own, untouched.
// The SQL diagnostic proves the load-bearing shape is ONE statement — the id
// assignment rides the VALUES subquery and the conflict names the declare's
// UNIQUE expression index; no check-then-act SELECT rides this path.
func TestKeyedUpsertInsertsThenReplaces(t *testing.T) {
	bin := buildBelayDB(t)
	p := startTestDB(t, bin, filepath.Join(t.TempDir(), "app.sqlite"))
	defer p.stop(t)
	if resp := p.send(t, dbproto.Request{ID: 1, Op: dbproto.OpDeclare, Schema: keyedEntryMeta()}); !resp.OK {
		t.Fatalf("keyed declare = %+v, want OK", resp)
	}
	write := &dbproto.Scope{Kind: "owner", Owner: "s1", Write: true}
	first := p.send(t, dbproto.Request{ID: 2, Op: dbproto.OpUpsertFor, Table: "entry", Scope: write,
		Row: map[string]dbproto.Value{"path": dbproto.NewString("/a"), "n": dbproto.NewInt(1)}})
	if !first.OK || first.Denied || !first.Found || first.Row == nil {
		t.Fatalf("first upsert = %+v, want OK found row", first)
	}
	if n := first.Row.Fields["n"]; n.I == nil || *n.I != 1 {
		t.Fatalf("first upsert row = %+v, want n=1", first.Row)
	}
	if !strings.Contains(first.SQL, "ON CONFLICT (json_extract(fields, '$.path'))") ||
		!strings.Contains(first.SQL, "DO UPDATE SET fields = excluded.fields") ||
		!strings.Contains(first.SQL, "VALUES ((SELECT COALESCE(MAX(id), 0) + 1 FROM entry)") {
		t.Fatalf("upsert SQL = %q, want the ONE-statement native-atomic shape", first.SQL)
	}
	// The REPLACE face: the same key comes back WITHOUT `n` and WITH `m` —
	// the whole blob is swapped, so the dropped field is dropped (a merge
	// would have left n=1 silently persisting — the stale-fields trap).
	second := p.send(t, dbproto.Request{ID: 3, Op: dbproto.OpUpsertFor, Table: "entry", Scope: write,
		Row: map[string]dbproto.Value{"path": dbproto.NewString("/a"), "m": dbproto.NewInt(5)}})
	if !second.OK || second.Denied || !second.Found || second.Row == nil {
		t.Fatalf("second upsert = %+v, want OK found row", second)
	}
	if _, dropped := second.Row.Fields["n"]; dropped {
		t.Fatalf("second upsert row = %+v, want the dropped field GONE (replace, never merge)", second.Row)
	}
	if m := second.Row.Fields["m"]; m.I == nil || *m.I != 5 {
		t.Fatalf("second upsert row = %+v, want m=5", second.Row)
	}
	// The identity columns are the existing row's own: the id did not move.
	if id := second.Row.Fields["id"]; id.I == nil || *id.I != 1 {
		t.Fatalf("second upsert row id = %+v, want the same row (id 1)", second.Row.Fields["id"])
	}
}

// TestKeyedUpsertScopedBelt pins the scoped-keyed-verbs rule (record-surface
// arc I2, §4.4): the key is a WITHIN-SCOPE selector, never a cross-tenant
// key. s2's upsert of a key that exists only on s1's row finds the
// conflicting row out of scope, leaves it UNTOUCHED, and answers denied —
// the read-back (key predicate AND scope predicate, then the rowVisible
// belt) reads nothing. The scope stays no-existence-oracle: s2's row_for_key
// on s1's key is the same honest miss an absent key is, and s2's
// delete_for_key on it is denied with s1's row surviving.
func TestKeyedUpsertScopedBelt(t *testing.T) {
	bin := buildBelayDB(t)
	p := startTestDB(t, bin, filepath.Join(t.TempDir(), "app.sqlite"))
	defer p.stop(t)
	if resp := p.send(t, dbproto.Request{ID: 1, Op: dbproto.OpDeclare, Schema: keyedEntryMeta()}); !resp.OK {
		t.Fatalf("keyed declare = %+v, want OK", resp)
	}
	s1 := &dbproto.Scope{Kind: "owner", Owner: "s1", Write: true}
	s2 := &dbproto.Scope{Kind: "owner", Owner: "s2", Write: true}
	if r := p.send(t, dbproto.Request{ID: 2, Op: dbproto.OpUpsertFor, Table: "entry", Scope: s1,
		Row: map[string]dbproto.Value{"path": dbproto.NewString("/a"), "n": dbproto.NewInt(1)}}); !r.OK || r.Denied {
		t.Fatalf("s1 upsert = %+v, want OK", r)
	}
	// A foreign owner's upsert of s1's key: denied, the row untouched.
	foreign := p.send(t, dbproto.Request{ID: 3, Op: dbproto.OpUpsertFor, Table: "entry", Scope: s2,
		Row: map[string]dbproto.Value{"path": dbproto.NewString("/a"), "n": dbproto.NewInt(2)}})
	if !foreign.OK || !foreign.Denied || foreign.Found || foreign.Row != nil {
		t.Fatalf("foreign-owner upsert = %+v, want OK denied (the out-of-scope conflict is left untouched)", foreign)
	}
	// s1's row survived un-replaced.
	mine := p.send(t, dbproto.Request{ID: 4, Op: dbproto.OpRowForKey, Table: "entry", Scope: &dbproto.Scope{Kind: "owner", Owner: "s1"},
		Key: map[string]dbproto.Value{"path": dbproto.NewString("/a")}})
	if n := mine.Row.Fields["n"]; !mine.OK || !mine.Found || n.I == nil || *n.I != 1 {
		t.Fatalf("s1 row_for_key after the foreign attempt = %+v, want the original n=1", mine)
	}
	// s2's read of s1's key is the honest miss (no existence oracle).
	theirs := p.send(t, dbproto.Request{ID: 5, Op: dbproto.OpRowForKey, Table: "entry", Scope: &dbproto.Scope{Kind: "owner", Owner: "s2"},
		Key: map[string]dbproto.Value{"path": dbproto.NewString("/a")}})
	if !theirs.OK || theirs.Found || theirs.Row != nil || theirs.Error != "" {
		t.Fatalf("s2 row_for_key on s1's key = %+v, want OK not-found (no oracle)", theirs)
	}
	// s2's delete of s1's key: zero affected rows in scope → denied, and the
	// row survives.
	del := p.send(t, dbproto.Request{ID: 6, Op: dbproto.OpDeleteForKey, Table: "entry", Scope: s2,
		Key: map[string]dbproto.Value{"path": dbproto.NewString("/a")}})
	if !del.OK || !del.Denied {
		t.Fatalf("s2 delete_for_key on s1's key = %+v, want OK denied", del)
	}
	still := p.send(t, dbproto.Request{ID: 7, Op: dbproto.OpRowForKey, Table: "entry", Scope: &dbproto.Scope{Kind: "owner", Owner: "s1"},
		Key: map[string]dbproto.Value{"path": dbproto.NewString("/a")}})
	if !still.OK || !still.Found {
		t.Fatalf("s1 row_for_key after the foreign delete = %+v, want the row surviving", still)
	}
	// s2's own key inserts fine (the belt scoped the refusal, not the table).
	own := p.send(t, dbproto.Request{ID: 8, Op: dbproto.OpUpsertFor, Table: "entry", Scope: s2,
		Row: map[string]dbproto.Value{"path": dbproto.NewString("/b"), "n": dbproto.NewInt(9)}})
	if !own.OK || own.Denied || !own.Found {
		t.Fatalf("s2 own-key upsert = %+v, want OK found", own)
	}
}

// TestRowForKeyAndDeleteForKeyShapes pins the keyed read's and the keyed
// delete's remaining shapes (record-surface arc I2, §4.4): a hit, an absent
// key (the same answer as an out-of-scope key — no oracle), a keyless table
// (the loud protocol refusal the child re-derives — the checker refuses
// first), a missing key field in the request (the byte-exact shared
// refusal), a keyed delete removing exactly its row, and the already-gone
// key answering denied again.
func TestRowForKeyAndDeleteForKeyShapes(t *testing.T) {
	bin := buildBelayDB(t)
	p := startTestDB(t, bin, filepath.Join(t.TempDir(), "app.sqlite"))
	defer p.stop(t)
	if resp := p.send(t, dbproto.Request{ID: 1, Op: dbproto.OpDeclare, Schema: keyedEntryMeta()}); !resp.OK {
		t.Fatalf("keyed declare = %+v, want OK", resp)
	}
	write := &dbproto.Scope{Kind: "owner", Owner: "s1", Write: true}
	read := &dbproto.Scope{Kind: "owner", Owner: "s1"}
	for i, key := range []string{"/a", "/b"} {
		if r := p.send(t, dbproto.Request{ID: 10 + int64(i), Op: dbproto.OpUpsertFor, Table: "entry", Scope: write,
			Row: map[string]dbproto.Value{"path": dbproto.NewString(key), "n": dbproto.NewInt(int64(i + 1))}}); !r.OK || r.Denied {
			t.Fatalf("upsert %s = %+v, want OK", key, r)
		}
	}
	// The keyed read hit.
	hit := p.send(t, dbproto.Request{ID: 20, Op: dbproto.OpRowForKey, Table: "entry", Scope: read,
		Key: map[string]dbproto.Value{"path": dbproto.NewString("/b")}})
	if !hit.OK || !hit.Found || hit.Row == nil {
		t.Fatalf("row_for_key hit = %+v, want OK found", hit)
	}
	// An ABSENT key is the same miss an out-of-scope key is.
	miss := p.send(t, dbproto.Request{ID: 21, Op: dbproto.OpRowForKey, Table: "entry", Scope: read,
		Key: map[string]dbproto.Value{"path": dbproto.NewString("/zzz")}})
	if !miss.OK || miss.Found || miss.Row != nil || miss.Error != "" {
		t.Fatalf("row_for_key absent key = %+v, want OK not-found (no oracle)", miss)
	}
	// The keyed delete removes exactly its row; the sibling survives.
	del := p.send(t, dbproto.Request{ID: 22, Op: dbproto.OpDeleteForKey, Table: "entry", Scope: write,
		Key: map[string]dbproto.Value{"path": dbproto.NewString("/a")}})
	if !del.OK || del.Denied {
		t.Fatalf("delete_for_key = %+v, want OK affected", del)
	}
	gone := p.send(t, dbproto.Request{ID: 23, Op: dbproto.OpRowForKey, Table: "entry", Scope: read,
		Key: map[string]dbproto.Value{"path": dbproto.NewString("/a")}})
	if !gone.OK || gone.Found {
		t.Fatalf("row_for_key after delete = %+v, want the row gone", gone)
	}
	sibling := p.send(t, dbproto.Request{ID: 24, Op: dbproto.OpRowForKey, Table: "entry", Scope: read,
		Key: map[string]dbproto.Value{"path": dbproto.NewString("/b")}})
	if !sibling.OK || !sibling.Found {
		t.Fatalf("sibling row_for_key = %+v, want /b surviving", sibling)
	}
	// The already-gone key deletes nothing again → the same denial shape as
	// delete_for on an absent id.
	again := p.send(t, dbproto.Request{ID: 25, Op: dbproto.OpDeleteForKey, Table: "entry", Scope: write,
		Key: map[string]dbproto.Value{"path": dbproto.NewString("/a")}})
	if !again.OK || !again.Denied {
		t.Fatalf("delete_for_key already-gone = %+v, want OK denied", again)
	}
	// A keyless table is the loud protocol refusal, byte-identical with the
	// shared dbproto text.
	if resp := p.send(t, dbproto.Request{ID: 26, Op: dbproto.OpDeclare, Schema: demoSchemaMeta()}); !resp.OK {
		t.Fatalf("keyless declare = %+v, want OK", resp)
	}
	keyless := p.send(t, dbproto.Request{ID: 27, Op: dbproto.OpRowForKey, Table: demoTable, Scope: read,
		Key: map[string]dbproto.Value{"path": dbproto.NewString("/a")}})
	if keyless.OK || keyless.Error != dbproto.ErrorNoKeyField(demoTable) {
		t.Fatalf("keyless row_for_key = %+v, want the byte-exact keyless refusal %q", keyless, dbproto.ErrorNoKeyField(demoTable))
	}
	// A Key missing a declared key field is the byte-exact shared refusal.
	shorthand := p.send(t, dbproto.Request{ID: 28, Op: dbproto.OpRowForKey, Table: "entry", Scope: read,
		Key: map[string]dbproto.Value{"other": dbproto.NewString("x")}})
	if shorthand.OK || shorthand.Error != dbproto.ErrorUnexpectedKeyField("entry", "other") {
		t.Fatalf("undeclared key field = %+v, want the byte-exact shared refusal", shorthand)
	}
	missing := p.send(t, dbproto.Request{ID: 29, Op: dbproto.OpDeleteForKey, Table: "entry", Scope: write,
		Key: map[string]dbproto.Value{}})
	if missing.OK || missing.Error != dbproto.ErrorMissingKeyField("entry", "path") {
		t.Fatalf("missing key field = %+v, want the byte-exact shared refusal", missing)
	}
}

// ---------------------------------------------------------------------------
// The bulk form's child-level frames (record-surface arc I3, design-record-
// surface §2.3). The parent chunks one `db.insert_for(p, [r1, r2, …])` call
// by MEASURED size into frames that all carry the call's Batch id — the child
// holds ONE transaction per call across frames, commits on the Final frame,
// and ANY failing frame rolls the whole call back, answering the shared
// dbproto refusal that NAMES the record.
// ---------------------------------------------------------------------------

// bulkEntryRow mints one keyed Entry record for the bulk frames.
func bulkEntryRow(path string, n int64) map[string]dbproto.Value {
	return map[string]dbproto.Value{"path": dbproto.NewString(path), "n": dbproto.NewInt(n)}
}

// TestBulkWireValidationsAndBusy pins the child's protocol face: a chunk
// without a Batch id is ErrorBulkNoBatch, an empty chunk is ErrorBulkNoRows,
// and a second call's first frame while another call's transaction is open is
// the byte-exact ErrorBulkBusy — after which the FIRST call's commit face
// still works, and the busy state clears with the commit.
func TestBulkWireValidationsAndBusy(t *testing.T) {
	bin := buildBelayDB(t)
	p := startTestDB(t, bin, filepath.Join(t.TempDir(), "app.sqlite"))
	defer p.stop(t)
	if resp := p.send(t, dbproto.Request{ID: 1, Op: dbproto.OpDeclare, Schema: keyedEntryMeta()}); !resp.OK {
		t.Fatalf("keyed declare = %+v, want OK", resp)
	}
	write := &dbproto.Scope{Kind: "owner", Owner: "s1", Write: true}

	// Rows without a Batch: the chunk belongs to no call.
	noBatch := p.send(t, dbproto.Request{ID: 2, Op: dbproto.OpInsertFor, Table: "entry", Scope: write,
		Rows: []map[string]dbproto.Value{bulkEntryRow("/a", 1)}})
	if noBatch.OK || noBatch.Error != dbproto.ErrorBulkNoBatch() {
		t.Fatalf("no-batch frame = %+v, want the byte-exact %q", noBatch, dbproto.ErrorBulkNoBatch())
	}
	// A Batch without rows: the empty chunk is corruption.
	noRows := p.send(t, dbproto.Request{ID: 3, Op: dbproto.OpInsertFor, Table: "entry", Scope: write,
		Batch: "b1", Rows: []map[string]dbproto.Value{}})
	if noRows.OK || noRows.Error != dbproto.ErrorBulkNoRows() {
		t.Fatalf("no-rows frame = %+v, want the byte-exact %q", noRows, dbproto.ErrorBulkNoRows())
	}

	// Batch b1's first frame opens the call's transaction.
	open1 := p.send(t, dbproto.Request{ID: 4, Op: dbproto.OpInsertFor, Table: "entry", Scope: write, Batch: "b1",
		Rows: []map[string]dbproto.Value{bulkEntryRow("/a", 1), bulkEntryRow("/b", 2)}})
	if !open1.OK || open1.Denied || len(open1.Rows) != 2 {
		t.Fatalf("b1 frame 1 = %+v, want OK with the frame's 2 stamped rows", open1)
	}
	if id := open1.Rows[0].Fields["id"]; id.I == nil || *id.I != 1 {
		t.Fatalf("b1 frame 1 row 0 id = %v, want 1", id)
	}
	// A SECOND call's first frame while b1 is open: the byte-exact busy
	// refusal naming BOTH batch ids.
	busy := p.send(t, dbproto.Request{ID: 5, Op: dbproto.OpInsertFor, Table: "entry", Scope: write, Batch: "b2",
		Rows: []map[string]dbproto.Value{bulkEntryRow("/c", 3)}})
	if busy.OK || busy.Error != dbproto.ErrorBulkBusy("b1", "b2") {
		t.Fatalf("second batch = %+v, want the byte-exact %q", busy, dbproto.ErrorBulkBusy("b1", "b2"))
	}
	// b1's commit face still works, and the busy state clears with it.
	final1 := p.send(t, dbproto.Request{ID: 6, Op: dbproto.OpInsertFor, Table: "entry", Scope: write, Batch: "b1", Final: true,
		Rows: []map[string]dbproto.Value{bulkEntryRow("/d", 4)}})
	if !final1.OK || final1.Denied || len(final1.Rows) != 1 {
		t.Fatalf("b1 final frame = %+v, want OK with the frame's stamped row", final1)
	}
	if id := final1.Rows[0].Fields["id"]; id.I == nil || *id.I != 3 {
		t.Fatalf("b1 final row id = %v, want 3 (the call's contiguous sequence across frames)", id)
	}
	// The busy state cleared with the commit: a new call can begin.
	begin3 := p.send(t, dbproto.Request{ID: 7, Op: dbproto.OpInsertFor, Table: "entry", Scope: write, Batch: "b3", Final: true,
		Rows: []map[string]dbproto.Value{bulkEntryRow("/e", 5)}})
	if !begin3.OK || begin3.Denied {
		t.Fatalf("post-commit batch b3 = %+v, want OK (the busy state cleared)", begin3)
	}
}

// TestBulkSingleFrameRollback pins the all-or-nothing rollback (ruling 2) on
// a single-frame call: a keyed table's dup key on record 2 fails the whole
// frame, the refusal is the byte-exact shared ErrorBulkRecord text naming the
// record (the driver's constraint text goes to stderr, never the wire), and
// the table is UNCHANGED — record 1's insert rolled back with the call.
func TestBulkSingleFrameRollback(t *testing.T) {
	bin := buildBelayDB(t)
	p := startTestDB(t, bin, filepath.Join(t.TempDir(), "app.sqlite"))
	defer p.stop(t)
	if resp := p.send(t, dbproto.Request{ID: 1, Op: dbproto.OpDeclare, Schema: keyedEntryMeta()}); !resp.OK {
		t.Fatalf("keyed declare = %+v, want OK", resp)
	}
	write := &dbproto.Scope{Kind: "owner", Owner: "s1", Write: true}

	failed := p.send(t, dbproto.Request{ID: 2, Op: dbproto.OpInsertFor, Table: "entry", Scope: write, Batch: "b1", Final: true,
		Rows: []map[string]dbproto.Value{
			bulkEntryRow("/a", 1),
			bulkEntryRow("/a", 2), // record 2: the dup key
			bulkEntryRow("/b", 3),
		}})
	want := dbproto.ErrorBulkRecord("entry", "b1", 1, dbproto.RecordText([]string{"path"}, bulkEntryRow("/a", 2)))
	if failed.OK || failed.Error != want {
		t.Fatalf("dup-key bulk frame = %+v, want the byte-exact %q (stderr %q)", failed, want, p.stderr.String())
	}
	// The table is unchanged: all-or-nothing, zero rows survive.
	read := p.send(t, dbproto.Request{ID: 3, Op: dbproto.OpRowsFor, Table: "entry", Scope: &dbproto.Scope{Kind: "owner", Owner: "s1"}})
	if !read.OK || len(read.Rows) != 0 {
		t.Fatalf("rows_for after the rolled-back call = %+v, want 0 rows", read)
	}
	// The aborted call released the busy state: a clean call inserts.
	clean := p.send(t, dbproto.Request{ID: 4, Op: dbproto.OpInsertFor, Table: "entry", Scope: write, Batch: "b2", Final: true,
		Rows: []map[string]dbproto.Value{bulkEntryRow("/clean", 9)}})
	if !clean.OK || clean.Denied || clean.Rows[0].Fields["n"].I == nil || *clean.Rows[0].Fields["n"].I != 9 {
		t.Fatalf("post-rollback bulk = %+v, want OK (the child kept serving)", clean)
	}
}

// TestBulkCrossFrameRollbackAndCommit pins the per-call transaction across
// frames (design-record-surface §2.3): a two-frame call whose SECOND frame
// fails (record 20 dupes record 1's key) rolls the FIRST frame's inserts back
// too — the refusal names record 19 (the batch-relative index) — while the
// clean twin of the same shape commits atomically and every frame's read-back
// carries exactly that frame's contiguous id range.
func TestBulkCrossFrameRollbackAndCommit(t *testing.T) {
	bin := buildBelayDB(t)
	p := startTestDB(t, bin, filepath.Join(t.TempDir(), "app.sqlite"))
	defer p.stop(t)
	if resp := p.send(t, dbproto.Request{ID: 1, Op: dbproto.OpDeclare, Schema: keyedEntryMeta()}); !resp.OK {
		t.Fatalf("keyed declare = %+v, want OK", resp)
	}
	write := &dbproto.Scope{Kind: "owner", Owner: "s1", Write: true}

	// The ROLLBACK face: frame 1 inserts ten records inside the call's tx;
	// frame 2's last record dupes record 1's key — the whole call rolls
	// back, frame 1's ten included.
	frame1 := p.send(t, dbproto.Request{ID: 2, Op: dbproto.OpInsertFor, Table: "entry", Scope: write, Batch: "b1",
		Rows: []map[string]dbproto.Value{
			bulkEntryRow("/k0", 0), bulkEntryRow("/k1", 1), bulkEntryRow("/k2", 2), bulkEntryRow("/k3", 3), bulkEntryRow("/k4", 4),
			bulkEntryRow("/k5", 5), bulkEntryRow("/k6", 6), bulkEntryRow("/k7", 7), bulkEntryRow("/k8", 8), bulkEntryRow("/k9", 9),
		}})
	if !frame1.OK || frame1.Denied || len(frame1.Rows) != 10 {
		t.Fatalf("b1 frame 1 = %+v, want OK with 10 stamped rows", frame1)
	}
	torn := p.send(t, dbproto.Request{ID: 3, Op: dbproto.OpInsertFor, Table: "entry", Scope: write, Batch: "b1", Final: true,
		Rows: []map[string]dbproto.Value{
			bulkEntryRow("/k10", 10), bulkEntryRow("/k11", 11), bulkEntryRow("/k12", 12), bulkEntryRow("/k13", 13), bulkEntryRow("/k14", 14),
			bulkEntryRow("/k15", 15), bulkEntryRow("/k16", 16), bulkEntryRow("/k17", 17), bulkEntryRow("/k18", 18),
			bulkEntryRow("/k0", 19), // record 20: the dup key
		}})
	want := dbproto.ErrorBulkRecord("entry", "b1", 19, dbproto.RecordText([]string{"path"}, bulkEntryRow("/k0", 19)))
	if torn.OK || torn.Error != want {
		t.Fatalf("torn final frame = %+v, want the byte-exact %q (stderr %q)", torn, want, p.stderr.String())
	}
	read := p.send(t, dbproto.Request{ID: 4, Op: dbproto.OpRowsFor, Table: "entry", Scope: &dbproto.Scope{Kind: "owner", Owner: "s1"}})
	if !read.OK || len(read.Rows) != 0 {
		t.Fatalf("rows_for after the torn call = %+v, want 0 rows (frame 1 rolled back with the call)", read)
	}

	// The COMMIT face: the same shape, all keys distinct — frame 1's
	// read-back carries ids 1-10, frame 2's carries ids 11-20, and after the
	// Final frame the commit makes all twenty visible.
	frame1 = p.send(t, dbproto.Request{ID: 5, Op: dbproto.OpInsertFor, Table: "entry", Scope: write, Batch: "b2",
		Rows: []map[string]dbproto.Value{
			bulkEntryRow("/j0", 0), bulkEntryRow("/j1", 1), bulkEntryRow("/j2", 2), bulkEntryRow("/j3", 3), bulkEntryRow("/j4", 4),
			bulkEntryRow("/j5", 5), bulkEntryRow("/j6", 6), bulkEntryRow("/j7", 7), bulkEntryRow("/j8", 8), bulkEntryRow("/j9", 9),
		}})
	if !frame1.OK || frame1.Denied || len(frame1.Rows) != 10 {
		t.Fatalf("b2 frame 1 = %+v, want OK with 10 stamped rows", frame1)
	}
	for i, row := range frame1.Rows {
		if id := row.Fields["id"]; id.I == nil || *id.I != int64(i+1) {
			t.Fatalf("b2 frame 1 row %d id = %v, want %d", i, id, i+1)
		}
	}
	frame2 := p.send(t, dbproto.Request{ID: 6, Op: dbproto.OpInsertFor, Table: "entry", Scope: write, Batch: "b2", Final: true,
		Rows: []map[string]dbproto.Value{
			bulkEntryRow("/j10", 10), bulkEntryRow("/j11", 11), bulkEntryRow("/j12", 12), bulkEntryRow("/j13", 13), bulkEntryRow("/j14", 14),
			bulkEntryRow("/j15", 15), bulkEntryRow("/j16", 16), bulkEntryRow("/j17", 17), bulkEntryRow("/j18", 18), bulkEntryRow("/j19", 19),
		}})
	if !frame2.OK || frame2.Denied || len(frame2.Rows) != 10 {
		t.Fatalf("b2 final frame = %+v, want OK with 10 stamped rows", frame2)
	}
	for i, row := range frame2.Rows {
		if id := row.Fields["id"]; id.I == nil || *id.I != int64(i+11) {
			t.Fatalf("b2 final row %d id = %v, want %d (the call's contiguous sequence)", i, id, i+11)
		}
	}
	read = p.send(t, dbproto.Request{ID: 7, Op: dbproto.OpRowsFor, Table: "entry", Scope: &dbproto.Scope{Kind: "owner", Owner: "s1"}})
	if !read.OK || len(read.Rows) != 20 {
		t.Fatalf("rows_for after the committed call = %+v, want 20 rows", read)
	}
}

// TestBulkDeniedMidCallAborts pins the mid-call denial (ruling 2's second
// face): a frame of an OPEN call whose claim has expired is answered denied —
// and the child ABORTS the call's transaction, so the earlier frames' inserts
// roll back (the parent stops sending frames on the first denial; the child
// makes the same fact structural). A denial for a batch that never began is
// a safe no-op.
func TestBulkDeniedMidCallAborts(t *testing.T) {
	bin := buildBelayDB(t)
	p := startTestDB(t, bin, filepath.Join(t.TempDir(), "app.sqlite"))
	defer p.stop(t)
	if resp := p.send(t, dbproto.Request{ID: 1, Op: dbproto.OpDeclare, Schema: keyedEntryMeta()}); !resp.OK {
		t.Fatalf("keyed declare = %+v, want OK", resp)
	}
	write := &dbproto.Scope{Kind: "owner", Owner: "s1", Write: true}

	// Frame 1 opens the call's tx and inserts three records.
	frame1 := p.send(t, dbproto.Request{ID: 2, Op: dbproto.OpInsertFor, Table: "entry", Scope: write, Batch: "b1",
		Rows: []map[string]dbproto.Value{bulkEntryRow("/a", 1), bulkEntryRow("/b", 2), bulkEntryRow("/c", 3)}})
	if !frame1.OK || frame1.Denied {
		t.Fatalf("b1 frame 1 = %+v, want OK", frame1)
	}
	// Frame 2's claim is expired: denied, and b1's tx rolled back with it.
	expired := &dbproto.Scope{Kind: "owner", Owner: "s1", Write: true, ExpiresAt: 10, Now: 11}
	denied := p.send(t, dbproto.Request{ID: 3, Op: dbproto.OpInsertFor, Table: "entry", Scope: expired, Batch: "b1", Final: true,
		Rows: []map[string]dbproto.Value{bulkEntryRow("/d", 4)}})
	if !denied.OK || !denied.Denied {
		t.Fatalf("expired mid-call frame = %+v, want OK denied", denied)
	}
	read := p.send(t, dbproto.Request{ID: 4, Op: dbproto.OpRowsFor, Table: "entry", Scope: &dbproto.Scope{Kind: "owner", Owner: "s1"}})
	if !read.OK || len(read.Rows) != 0 {
		t.Fatalf("rows_for after the denied mid-call = %+v, want 0 rows (frame 1 rolled back)", read)
	}
	// The busy state cleared with the abort: a clean call inserts.
	clean := p.send(t, dbproto.Request{ID: 5, Op: dbproto.OpInsertFor, Table: "entry", Scope: write, Batch: "b2", Final: true,
		Rows: []map[string]dbproto.Value{bulkEntryRow("/clean", 9)}})
	if !clean.OK || clean.Denied {
		t.Fatalf("post-abort bulk = %+v, want OK (the child kept serving)", clean)
	}
	// A denial for a batch that never began is a safe no-op (no panic, no
	// state change), and the child keeps serving after it.
	unknown := p.send(t, dbproto.Request{ID: 6, Op: dbproto.OpInsertFor, Table: "entry", Scope: expired, Batch: "never",
		Rows: []map[string]dbproto.Value{bulkEntryRow("/x", 1)}})
	if !unknown.OK || !unknown.Denied {
		t.Fatalf("denial before begin = %+v, want OK denied (a safe no-op)", unknown)
	}
	again := p.send(t, dbproto.Request{ID: 7, Op: dbproto.OpRowsFor, Table: "entry", Scope: &dbproto.Scope{Kind: "owner", Owner: "s1"}})
	if !again.OK || len(again.Rows) != 1 {
		t.Fatalf("rows_for after the no-op denial = %+v, want the 1 clean row", again)
	}
}
