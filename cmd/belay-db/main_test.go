package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/belay-lang/belay/authcore"
	"github.com/belay-lang/belay/internal/dbproto"
)

// TestRowsForPushdownSQL spawns the real binary, sends a scoped rows_for over
// the persistent stdio protocol, and asserts the generated SQL pushes the
// scope into a parameterized WHERE clause. The trace field is the test hook;
// the interpreter never receives SQL.
func TestRowsForPushdownSQL(t *testing.T) {
	bin := buildBelayDB(t)
	dbPath := filepath.Join(t.TempDir(), "app.sqlite")

	cmd := exec.Command(bin, "--db", dbPath, "--seed", "1")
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

	resp := send(dbproto.Request{
		ID:    2,
		Op:    dbproto.OpRowsFor,
		Scope: &dbproto.Scope{Kind: "Student", Owner: "s1"},
		Trace: true,
	})
	if !resp.OK {
		t.Fatalf("rows_for = %+v", resp)
	}
	wantSQL := "SELECT id, owner, school, fields FROM students WHERE owner = ? ORDER BY id"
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
		ID:    3,
		Op:    dbproto.OpRowFor,
		Scope: &dbproto.Scope{Kind: "Student", Owner: "s1"},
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
		ID:    4,
		Op:    dbproto.OpUpdateFor,
		Scope: &dbproto.Scope{Kind: "Student", Owner: "s1", Write: false},
		RowID: 1,
		Row:   map[string]dbproto.Value{"name": dbproto.NewString("x")},
	})
	if !denied.OK || !denied.Denied {
		t.Fatalf("read-scope update_for = %+v, want denied", denied)
	}

	if resp := send(dbproto.Request{ID: 5, Op: dbproto.OpClose}); !resp.OK {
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
	cmd := exec.Command(bin, "--db", dbPath, "--seed", "1")
	stdin, _ := cmd.StdinPipe()
	stdout, _ := cmd.StdoutPipe()
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatalf("start: %v", err)
	}
	enc := json.NewEncoder(stdin)
	dec := json.NewDecoder(bufio.NewReader(stdout))

	if err := enc.Encode(dbproto.Request{
		ID:    1,
		Op:    dbproto.OpUpdateFor,
		Scope: &dbproto.Scope{Kind: "Student", Owner: "s1", Write: true},
		RowID: 1,
		Row: map[string]dbproto.Value{
			"id":     dbproto.NewInt(1),
			"owner":  dbproto.NewAtom(".s1"),
			"school": dbproto.NewAtom(".sch1"),
			"name":   dbproto.NewString("Renamed"),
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

// startTestDBEnv is startTestDB with a caller-supplied environment. A nil env
// inherits the parent's; the admin test uses it to set BELAY_DB_ADMIN without
// passing the flag, which is exactly how the interpreter opts in.
func startTestDBEnv(t *testing.T, bin, dbPath string, env []string, extra ...string) *dbProc {
	t.Helper()
	args := append([]string{"--db", dbPath, "--seed", "1"}, extra...)
	cmd := exec.Command(bin, args...)
	cmd.Env = env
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
	for _, op := range []string{"row", "rows", "count"} {
		resp := plain.send(t, dbproto.Request{ID: 2, Op: op, RowID: 1})
		if resp.OK || !strings.Contains(resp.Error, "--admin") {
			t.Fatalf("raw %s without --admin = %+v, want the admin refusal", op, resp)
		}
	}
	// Scoped reads still work, and the child is alive.
	if resp := plain.send(t, dbproto.Request{ID: 3, Op: dbproto.OpRowsFor, Scope: &dbproto.Scope{Kind: "Student", Owner: "s1"}}); !resp.OK || len(resp.Rows) != 4 {
		t.Fatalf("scoped rows_for without --admin = %+v, want 4 s1 rows", resp)
	}
	plain.stop(t)

	admin := startTestDB(t, bin, dbPath, "--admin")
	defer admin.stop(t)
	if resp := admin.send(t, dbproto.Request{ID: 1, Op: dbproto.OpRow, RowID: 1}); !resp.OK || !resp.Found {
		t.Fatalf("admin row = %+v, want found", resp)
	}
	if resp := admin.send(t, dbproto.Request{ID: 2, Op: dbproto.OpRows}); !resp.OK || len(resp.Rows) != 10 {
		t.Fatalf("admin rows = %+v, want 10 rows", resp)
	}
	if resp := admin.send(t, dbproto.Request{ID: 3, Op: dbproto.OpCount}); !resp.OK || resp.Count == nil || *resp.Count != 10 {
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
	if resp := on.send(t, dbproto.Request{ID: 1, Op: dbproto.OpRows}); !resp.OK || len(resp.Rows) != 10 {
		t.Fatalf("BELAY_DB_ADMIN=1 rows = %+v, want 10 rows", resp)
	}
	on.stop(t)

	off := startTestDBEnv(t, bin, dbPath, append(os.Environ(), "BELAY_DB_ADMIN=0"))
	defer off.stop(t)
	for _, op := range []string{"row", "rows", "count"} {
		resp := off.send(t, dbproto.Request{ID: 2, Op: op, RowID: 1})
		if resp.OK || !strings.Contains(resp.Error, "--admin") {
			t.Fatalf("raw %s with BELAY_DB_ADMIN=0 = %+v, want the admin refusal", op, resp)
		}
	}
	// The scoped surface still answers: the gate is on the unscoped ops only.
	if resp := off.send(t, dbproto.Request{ID: 3, Op: dbproto.OpCountFor, Scope: &dbproto.Scope{Kind: "Student", Owner: "s1"}}); !resp.OK || resp.Count == nil || *resp.Count != 4 {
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
		Scope: &dbproto.Scope{Kind: "Student", Owner: "s1", Write: true},
		RowID: 1,
		Row:   map[string]dbproto.Value{"name": {I: &n, S: &s}},
	})
	if multi.OK || !strings.Contains(multi.Error, "exactly one") {
		t.Fatalf("multi-pointer value = %+v, want the exact-one protocol error", multi)
	}
	zero := p.send(t, dbproto.Request{
		ID:    2,
		Op:    dbproto.OpUpdateFor,
		Scope: &dbproto.Scope{Kind: "Student", Owner: "s1", Write: true},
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

	scope := &dbproto.Scope{Kind: "Student", Owner: "s1", Write: true}
	before := p.send(t, dbproto.Request{ID: 1, Op: dbproto.OpRowFor, Scope: scope, RowID: 1})
	if !before.OK || !before.Found || before.Row == nil {
		t.Fatalf("row_for before = %+v", before)
	}
	tag := before.Row.Fields["tag"]
	value := before.Row.Fields["value"]

	updated := p.send(t, dbproto.Request{
		ID:    2,
		Op:    dbproto.OpUpdateFor,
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

	after := p.send(t, dbproto.Request{ID: 3, Op: dbproto.OpRowFor, Scope: scope, RowID: 1})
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
	args := append([]string{"--db", dbPath, "--seed", "1"}, extra...)
	cmd := exec.Command(bin, args...)
	pr, pw, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	cmd.ExtraFiles = []*os.File{pr}
	cmd.Env = append(os.Environ(), "BELAY_DB_TIER=shared")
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

// attestedScope builds a v2 claim for the wire, signing it with key. expires is
// absolute millis; the fixed test clock is passed to the child, never on the
// wire.
func attestedScope(t *testing.T, key []byte, kind, owner, school string, write bool, expires int64) (*dbproto.Scope, error) {
	t.Helper()
	claim := authcore.ScopeClaim{
		Kind:      kind,
		Owner:     owner,
		School:    school,
		Write:     write,
		ExpiresAt: expires,
		ScopeID:   kind,
	}
	mac, err := claim.MAC(key)
	if err != nil {
		return nil, err
	}
	return &dbproto.Scope{
		Version:   2,
		Kind:      kind,
		Owner:     owner,
		School:    school,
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

	// A valid v2 claim: s1 sees its four rows over a verified MAC.
	good, err := attestedScope(t, key, "Student", "s1", "", false, expires)
	if err != nil {
		t.Fatalf("sign valid scope: %v", err)
	}
	if resp := p.send(t, dbproto.Request{ID: 2, Op: dbproto.OpRowsFor, Scope: good}); !resp.OK || len(resp.Rows) != 4 {
		t.Fatalf("valid v2 rows_for = %+v, want 4 s1 rows", resp)
	}

	// Asserted Admin with no valid MAC is refused (P6-001: the second consumer
	// can no longer assert).
	admin := *good
	admin.Kind, admin.ScopeID, admin.Owner = "Admin", "Admin", ""
	admin.MAC = "not-a-real-mac"
	if resp := p.send(t, dbproto.Request{ID: 3, Op: dbproto.OpRowsFor, Scope: &admin}); resp.OK {
		t.Fatalf("asserted Admin = %+v, want a refusal", resp)
	}

	// A claim signed with a different key is refused.
	wrongKey := bytes.Repeat([]byte{0x24}, 32)
	forged, err := attestedScope(t, wrongKey, "Admin", "", "", false, expires)
	if err != nil {
		t.Fatalf("sign forged scope: %v", err)
	}
	if resp := p.send(t, dbproto.Request{ID: 4, Op: dbproto.OpRowsFor, Scope: forged}); resp.OK {
		t.Fatalf("wrong-key Admin = %+v, want a refusal", resp)
	}

	// v2 must not carry a caller clock (`now` is structurally gone). A
	// non-zero `now` is refused rather than silently ignored.
	withNow := *good
	withNow.Now = clock
	if resp := p.send(t, dbproto.Request{ID: 5, Op: dbproto.OpRowsFor, Scope: &withNow}); resp.OK {
		t.Fatalf("v2 with a caller now = %+v, want a refusal", resp)
	}

	// v1 is refused outside a declared local tier (the downgrade rule).
	v1 := &dbproto.Scope{Kind: "Admin", ExpiresAt: expires, Now: clock}
	if resp := p.send(t, dbproto.Request{ID: 6, Op: dbproto.OpRowsFor, Scope: v1}); resp.OK ||
		!strings.Contains(resp.Error, "v1/unkeyed claim refused") {
		t.Fatalf("v1 in shared = %+v, want the downgrade refusal", resp)
	}

	// An expired v2 claim sees nothing: the FOREIGN clock is authoritative.
	expired, err := attestedScope(t, key, "Student", "s1", "", false, clock-1000)
	if err != nil {
		t.Fatalf("sign expired scope: %v", err)
	}
	if resp := p.send(t, dbproto.Request{ID: 7, Op: dbproto.OpRowsFor, Scope: expired}); !resp.OK || len(resp.Rows) != 0 {
		t.Fatalf("expired v2 rows_for = %+v, want zero rows (foreign clock)", resp)
	}

	// Raw ops are ABSENT from the attested wire even with --admin (Q16).
	for _, op := range []string{"row", "rows", "count"} {
		resp := p.send(t, dbproto.Request{ID: 8, Op: op, RowID: 1})
		if resp.OK || !strings.Contains(resp.Error, "absent from the attested wire") {
			t.Fatalf("attested raw %s = %+v, want the absent-surface refusal", op, resp)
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
	v1 := &dbproto.Scope{Version: 1, Kind: "Student", Owner: "s1", ExpiresAt: 2, Now: 1}
	if resp := p.send(t, dbproto.Request{ID: 1, Op: dbproto.OpRowsFor, Scope: v1}); !resp.OK || len(resp.Rows) != 4 {
		t.Fatalf("local keyless v1 = %+v, want 4 s1 rows", resp)
	}
}
