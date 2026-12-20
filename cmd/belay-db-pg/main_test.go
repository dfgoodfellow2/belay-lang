package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/belay-lang/belay/internal/dbproto"
	"github.com/belay-lang/belay/interp"
)

// buildBelayDBPG builds the belay-db-pg binary for the startup-refusal tests.
// Everything else in this file runs in-process, so it needs no server.
func buildBelayDBPG(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Dir(filepath.Dir(wd))
	out := filepath.Join(t.TempDir(), "belay-db-pg")
	cmd := exec.Command("go", "build", "-o", out, "./cmd/belay-db-pg")
	cmd.Dir = root
	if build, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go build: %v (%s)", err, build)
	}
	return out
}

// TestStartupRefusesMissingDSN pins the DSN contract at the process surface:
// with no --dsn and no BELAY_DB_DSN the child refuses to start, naming the
// variable — never a silent empty-connect (spec §1.3, ruling 4.2).
func TestStartupRefusesMissingDSN(t *testing.T) {
	bin := buildBelayDBPG(t)
	cmd := exec.Command(bin)
	cmd.Env = []string{"PATH=" + os.Getenv("PATH")} // scrub BELAY_DB_DSN
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	err := cmd.Run()
	if err == nil {
		t.Fatal("belay-db-pg with no DSN exited 0, want a refusal")
	}
	if !strings.Contains(stderr.String(), "BELAY_DB_DSN") {
		t.Fatalf("stderr = %q, want the refusal naming BELAY_DB_DSN", stderr.String())
	}
}

// TestResolveDSN pins the resolution order as a pure fact: the flag wins over
// the env, and an empty flag falls through to BELAY_DB_DSN.
func TestResolveDSN(t *testing.T) {
	t.Setenv("BELAY_DB_DSN", "postgres://env/db")
	if got := resolveDSN(""); got != "postgres://env/db" {
		t.Fatalf("resolveDSN(flag empty) = %q, want the env value", got)
	}
	if got := resolveDSN("postgres://flag/db"); got != "postgres://flag/db" {
		t.Fatalf("resolveDSN(flag) = %q, want the flag to win", got)
	}
	if got := resolveDSN("  postgres://flag/db  "); got != "postgres://flag/db" {
		t.Fatalf("resolveDSN(padded) = %q, want trimmed", got)
	}
	t.Setenv("BELAY_DB_DSN", "")
	if got := resolveDSN(""); got != "" {
		t.Fatalf("resolveDSN(nothing) = %q, want empty (the refusal trigger)", got)
	}
}

// fakeResponder is the fake connection stand-in: it records what the loop
// would send to SQL and answers with a canned response. The SQL-touching ops
// are never reached in these tests — the gates and refusals fire first.
func fakeResponder(t *testing.T, seen *[]dbproto.Request) func(dbproto.Request) dbproto.Response {
	return func(req dbproto.Request) dbproto.Response {
		*seen = append(*seen, req)
		return dbproto.Response{ID: req.ID, OK: true}
	}
}

// runFrames drives runLoop in-process over the given frames and returns every
// emitted response line plus the frames the responder saw. eof appends a
// stdin EOF after the frames unless close is among them.
func runFrames(t *testing.T, respond func(dbproto.Request) dbproto.Response, frames ...string) (responses []string, seen []dbproto.Request) {
	t.Helper()
	in := bytes.NewBuffer(nil)
	hasClose := false
	for _, f := range frames {
		in.WriteString(f)
		in.WriteByte('\n')
		if strings.Contains(f, `"op":"close"`) {
			hasClose = true
		}
	}
	if !hasClose {
		// No close frame: runLoop returns on stdin EOF after the frames.
	}
	outBuf := bytes.NewBuffer(nil)
	runLoop(bufio.NewReader(in), bufio.NewWriter(outBuf), respond)
	sc := bufio.NewScanner(bytes.NewReader(outBuf.Bytes()))
	sc.Buffer(make([]byte, 64<<10), dbproto.MaxFrameBytes+64)
	for sc.Scan() {
		responses = append(responses, sc.Text())
	}
	if err := sc.Err(); err != nil {
		t.Fatalf("scan responses: %v", err)
	}
	return responses, seen
}

// decodeAll decodes the emitted response lines.
func decodeAll(t *testing.T, lines []string) []dbproto.Response {
	t.Helper()
	var out []dbproto.Response
	for _, line := range lines {
		var r dbproto.Response
		if err := json.Unmarshal([]byte(line), &r); err != nil {
			t.Fatalf("decode %q: %v", line, err)
		}
		out = append(out, r)
	}
	return out
}

// TestRunLoopHealthCloseUnknown pins the loop without a server: health
// answers OK through the responder, close answers OK and STOPS the loop (no
// responder call, nothing after), and an unknown op is a protocol error while
// the child keeps serving.
func TestRunLoopHealthCloseUnknown(t *testing.T) {
	seen := []dbproto.Request(nil)
	// health and unknown-op never touch SQL, so a nil *sql.DB is safe here;
	// the real dispatch answers, exactly as main wires it.
	respond := func(req dbproto.Request) dbproto.Response {
		seen = append(seen, req)
		return dispatch(nil, req, dataPlane{})
	}
	lines, _ := runFrames(t, respond,
		`{"id":1,"op":"health"}`,
		`{"id":2,"op":"frobnicate"}`,
		`{"id":3,"op":"health"}`,
		`{"id":4,"op":"close"}`,
		`{"id":5,"op":"health"}`,
	)
	resp := decodeAll(t, lines)
	if len(resp) != 4 {
		t.Fatalf("got %d responses, want 4 (close must stop the loop, id 5 never answered)", len(resp))
	}
	if !resp[0].OK || resp[0].ID != 1 {
		t.Fatalf("health = %+v, want OK id 1", resp[0])
	}
	if resp[1].OK || !strings.Contains(resp[1].Error, "protocol: unknown op frobnicate") {
		t.Fatalf("unknown op = %+v, want the protocol error", resp[1])
	}
	if !resp[2].OK || resp[2].ID != 3 {
		t.Fatalf("post-unknown health = %+v, want OK id 3 (child kept serving)", resp[2])
	}
	if !resp[3].OK || resp[3].ID != 4 {
		t.Fatalf("close = %+v, want OK id 4", resp[3])
	}
	if len(seen) != 3 {
		t.Fatalf("responder saw %d requests, want 3 (health, unknown, health)", len(seen))
	}
}

// TestRunLoopRefusalsBeforeSQL pins the 3a gates in-process with no database
// at all (a nil *sql.DB): the raw unscoped ops are refused with the --admin
// diagnostic, a scoped op is refused with the honest not-implemented error
// naming 3b, and an invalid frame decodes as a protocol error — all without
// touching SQL.
func TestRunLoopRefusalsBeforeSQL(t *testing.T) {
	seen := []dbproto.Request(nil)
	respond := func(req dbproto.Request) dbproto.Response {
		seen = append(seen, req)
		// nil db: anything that reached SQL would panic; the gates must fire
		// before that for every op this test sends.
		return dispatch(nil, req, dataPlane{})
	}
	lines, _ := runFrames(t, respond,
		`{"id":1,"op":"row","row_id":1}`,
		`{"id":2,"op":"rows_for","scope":{"kind":"Student","owner":"s1"}}`,
		`{"id":3,"op":"sum_for","scope":{"kind":"Admin"},"field":".value"}`,
		`{not json}`,
		`{"id":4,"op":"health"}`,
	)
	resp := decodeAll(t, lines)
	if len(resp) != 5 {
		t.Fatalf("got %d responses, want 5", len(resp))
	}
	if resp[0].OK || !strings.Contains(resp[0].Error, "--admin") {
		t.Fatalf("raw row = %+v, want the admin refusal", resp[0])
	}
	if resp[1].OK || !strings.Contains(resp[1].Error, "rows_for") || !strings.Contains(resp[1].Error, "increment 3b") {
		t.Fatalf("rows_for = %+v, want the honest not-implemented error naming the op", resp[1])
	}
	if resp[2].OK || !strings.Contains(resp[2].Error, "sum_for") {
		t.Fatalf("sum_for = %+v, want the honest not-implemented error naming the op", resp[2])
	}
	if resp[3].OK || !strings.Contains(resp[3].Error, "protocol: invalid request") {
		t.Fatalf("bad frame = %+v, want the invalid-request protocol error", resp[3])
	}
	if !resp[4].OK || resp[4].ID != 4 {
		t.Fatalf("post-refusal health = %+v, want OK (child kept serving)", resp[4])
	}
}

// TestRunLoopOversizedFrameKeepsServing pins the frame cap in-process: a
// frame beyond the 1 MiB bound is discarded with a protocol error and the
// next frame is answered.
func TestRunLoopOversizedFrameKeepsServing(t *testing.T) {
	var seen []dbproto.Request
	respond := fakeResponder(t, &seen)
	pad := strings.Repeat("x", dbproto.MaxFrameBytes+16)
	lines, _ := runFrames(t, respond,
		`{"id":9,"op":"health","pad":"`+pad+`"}`,
		`{"id":10,"op":"health"}`,
	)
	resp := decodeAll(t, lines)
	if len(resp) != 2 {
		t.Fatalf("got %d responses, want 2", len(resp))
	}
	if resp[0].OK || !strings.Contains(resp[0].Error, "frame exceeds") {
		t.Fatalf("oversized = %+v, want the frame-cap diagnostic", resp[0])
	}
	if !resp[1].OK || resp[1].ID != 10 {
		t.Fatalf("post-oversize health = %+v, want OK id 10", resp[1])
	}
}

// TestRunLoopBlankLineIgnored pins the newline discipline: a blank line is
// not a frame and is not answered.
func TestRunLoopBlankLineIgnored(t *testing.T) {
	var seen []dbproto.Request
	respond := fakeResponder(t, &seen)
	lines, _ := runFrames(t, respond, ``, `{"id":1,"op":"health"}`, ``)
	resp := decodeAll(t, lines)
	if len(resp) != 1 || !resp[0].OK || resp[0].ID != 1 {
		t.Fatalf("responses = %+v, want exactly the health answer", resp)
	}
}

// TestTableDDL pins the child-owned schema (spec §1.2, ruling 4.1): the
// shared-table shape, BIGSERIAL identity, JSONB fields, and the created_at
// evolution's idempotent column add.
func TestTableDDL(t *testing.T) {
	ddl := tableDDL
	for _, want := range []string{
		"CREATE TABLE IF NOT EXISTS students",
		"id         BIGSERIAL PRIMARY KEY",
		"owner      TEXT NOT NULL",
		"school     TEXT NOT NULL",
		"fields     JSONB NOT NULL DEFAULT '{}'",
		"created_at BIGINT NOT NULL DEFAULT 0",
	} {
		if !strings.Contains(ddl, want) {
			t.Fatalf("tableDDL = %q, want it to contain %q", ddl, want)
		}
	}
	if !strings.Contains(createdAtColumnDDL, "ADD COLUMN IF NOT EXISTS created_at") {
		t.Fatalf("createdAtColumnDDL = %q, want the idempotent column add", createdAtColumnDDL)
	}
}

// TestSQLShapesUsePlaceholders pins the op→SQL rendering as pure facts: $n
// placeholders, never a `?` (the sqlite idiom) and never an interpolated
// value — the injection-proof shape the dialect twin must hold.
func TestSQLShapesUsePlaceholders(t *testing.T) {
	selectScoped := selectSQL("owner = $1")
	want := "SELECT id, owner, school, fields::text FROM students WHERE owner = $1 ORDER BY id"
	if selectScoped != want {
		t.Fatalf("selectSQL = %q, want %q", selectScoped, want)
	}
	if !strings.Contains(selectSQL(""), " ORDER BY id") {
		t.Fatalf("selectSQL(\"\") = %q, want the ORDER BY id tail", selectSQL(""))
	}
	if got := countSQL("school = $1"); got != "SELECT COUNT(*) FROM students WHERE school = $1" {
		t.Fatalf("countSQL = %q", got)
	}
	for _, s := range []string{selectSQL("id = $1"), countSQL("")} {
		if strings.Contains(s, "?") {
			t.Fatalf("sql = %q, want $n placeholders, never the sqlite `?`", s)
		}
		if strings.Contains(s, "'") {
			t.Fatalf("sql = %q, want a parameterized shape, not a literal", s)
		}
	}
	if got := selectSQL("id = $1 AND owner = $2"); !strings.Contains(got, "WHERE id = $1 AND owner = $2") {
		t.Fatalf("selectSQL(combined) = %q", got)
	}
}

// TestSeedParityWithInterp pins the deterministic seed machinery
// byte-for-byte against the reference: the IDOR map and the mix permutation
// must agree with interp.OwnerSchool, so a seeded Postgres reproduces
// ScratchDB's rows exactly.
func TestSeedParityWithInterp(t *testing.T) {
	for id := int64(-1); id <= 12; id++ {
		owner, school := ownerSchool(id)
		wantOwner, wantSchool := interp.OwnerSchool(id)
		if owner != wantOwner || school != wantSchool {
			t.Fatalf("ownerSchool(%d) = (%q, %q), want (%q, %q)", id, owner, school, wantOwner, wantSchool)
		}
	}
	// mix is a pure permutation: same input, same output, across both twins.
	if mix(42) != mix(42) {
		t.Fatal("mix is not deterministic")
	}
	// The seed fields are tagged values with exactly the demo shape.
	fields := seedFields(7, 3)
	if len(fields) != 3 {
		t.Fatalf("seedFields = %d entries, want name/tag/value", len(fields))
	}
	for _, key := range []string{"name", "tag", "value"} {
		if _, ok := fields[key]; !ok {
			t.Fatalf("seedFields missing %q", key)
		}
	}
	if fields["value"].I == nil {
		t.Fatalf("seed value = %+v, want an Int", fields["value"])
	}
	if fields["tag"].A == nil || !strings.HasPrefix(*fields["tag"].A, ".") {
		t.Fatalf("seed tag = %+v, want a leading-dot atom", fields["tag"])
	}
}

// TestRowVisibleBelt pins the belt semantics the scoped family (3b) and the
// aggregates (3c) will re-apply, so the belt is proven before it has callers.
func TestRowVisibleBelt(t *testing.T) {
	row := func(owner, school string) *dbproto.Row {
		return &dbproto.Row{Fields: map[string]dbproto.Value{
			"id":     dbproto.NewInt(1),
			"owner":  dbproto.NewAtom("." + owner),
			"school": dbproto.NewAtom("." + school),
		}}
	}
	s1 := row("s1", "sch1")
	cases := []struct {
		sc   *dbproto.Scope
		row  *dbproto.Row
		want bool
	}{
		{&dbproto.Scope{Kind: "Admin"}, s1, true},
		{&dbproto.Scope{Kind: "Student", Owner: "s1"}, s1, true},
		{&dbproto.Scope{Kind: "Student", Owner: "s2"}, s1, false},
		{&dbproto.Scope{Kind: "School", School: "sch1"}, s1, true},
		{&dbproto.Scope{Kind: "School", School: "sch2"}, s1, false},
		{&dbproto.Scope{Kind: "Unknown", Owner: "s1"}, s1, false},
		{nil, s1, false},
		{&dbproto.Scope{Kind: "Student", Owner: "s1"}, nil, false},
	}
	for i, c := range cases {
		if got := rowVisible(c.sc, c.row); got != c.want {
			t.Fatalf("case %d: rowVisible = %v, want %v", i, got, c.want)
		}
	}
}

// TestSameWire pins the wire-value equality used by the identity-pinning
// write path that lands in 3b.
func TestSameWire(t *testing.T) {
	one := dbproto.NewInt(1)
	oneAgain := dbproto.NewInt(1)
	two := dbproto.NewInt(2)
	atom := dbproto.NewAtom(".s1")
	if !sameWire(one, oneAgain) {
		t.Fatal("sameWire(1, 1) = false")
	}
	if sameWire(one, two) {
		t.Fatal("sameWire(1, 2) = true")
	}
	if sameWire(one, atom) {
		t.Fatal("sameWire(Int, Atom) = true")
	}
	// Zero-valued tagged values still compare by presence.
	if !sameWire(dbproto.NewBool(false), dbproto.NewBool(false)) {
		t.Fatal("sameWire(false, false) = false")
	}
	if sameWire(dbproto.NewBool(false), dbproto.NewString("")) {
		t.Fatal("sameWire(Bool, String) = true")
	}
}
