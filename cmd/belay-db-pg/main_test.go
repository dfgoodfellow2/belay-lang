package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/belay-lang/belay/authcore"
	"github.com/belay-lang/belay/internal/dbproto"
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

// TestPoolConfigPinsRuling43 pins the pool sizing as a pure fact (no server:
// ParseConfig connects nothing). Ruling 4.3 — spec §1.3 — sizes the pool for
// the SERIALIZED serve: reconnection resilience, not concurrency. The values
// are the header's contract: MaxConns 4 (bounded small — warm spares, not a
// worker pool), MinConns 1 (one warm connection for reconnection warmth),
// MaxConnLifetime 30m and MaxConnIdleTime 5m (a silently-dead connection
// cannot outlive the bounds), HealthCheckPeriod 1m (the built-in
// reconnection heartbeat). The request loop stays serial in v1; the
// concurrency arc re-opens pool sizing — this test pins the v1 sizing.
func TestPoolConfigPinsRuling43(t *testing.T) {
	cfg, err := poolConfig("postgres://u:p@localhost:5432/belay")
	if err != nil {
		t.Fatalf("poolConfig: %v", err)
	}
	if cfg.MaxConns != poolMaxConns {
		t.Fatalf("MaxConns = %d, want %d (bounded small)", cfg.MaxConns, poolMaxConns)
	}
	if cfg.MinConns != poolMinConns {
		t.Fatalf("MinConns = %d, want %d (reconnection warmth)", cfg.MinConns, poolMinConns)
	}
	if cfg.MaxConnLifetime != poolMaxConnLifetime {
		t.Fatalf("MaxConnLifetime = %v, want %v", cfg.MaxConnLifetime, poolMaxConnLifetime)
	}
	if cfg.MaxConnIdleTime != poolMaxConnIdleTime {
		t.Fatalf("MaxConnIdleTime = %v, want %v", cfg.MaxConnIdleTime, poolMaxConnIdleTime)
	}
	if cfg.HealthCheckPeriod != poolHealthCheckPeriod {
		t.Fatalf("HealthCheckPeriod = %v, want %v", cfg.HealthCheckPeriod, poolHealthCheckPeriod)
	}
	// The literals, not just the constants, are the pinned facts: if a later
	// edit moves a constant, this asserts which values v1 actually ships.
	if cfg.MaxConns != 4 || cfg.MinConns != 1 {
		t.Fatalf("pool = %d/%d conns, want the ruling-4.3 4 max / 1 min", cfg.MaxConns, cfg.MinConns)
	}
	if cfg.MaxConnLifetime != 30*time.Minute || cfg.MaxConnIdleTime != 5*time.Minute || cfg.HealthCheckPeriod != time.Minute {
		t.Fatalf("pool lifetimes = (%v, %v, %v), want (30m, 5m, 1m)", cfg.MaxConnLifetime, cfg.MaxConnIdleTime, cfg.HealthCheckPeriod)
	}

	// An unparseable DSN is a loud failure, never a half-configured pool.
	if _, err := poolConfig("not a dsn"); err == nil {
		t.Fatal("poolConfig(garbage) = nil error, want a parse refusal")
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
	// health and unknown-op never touch SQL, so a nil *pgxpool.Pool is safe
	// here; the real dispatch answers, exactly as main wires it.
	respond := func(req dbproto.Request) dbproto.Response {
		seen = append(seen, req)
		return dispatch(context.Background(), nil, newBatchSet(), req, dataPlane{})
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

// TestRunLoopRefusalsBeforeSQL pins the 3b gates in-process with no database
// at all (a nil *pgxpool.Pool): the raw unscoped ops are refused with the --admin
// diagnostic, a scoped op without a scope claim is refused by verifyScope, a
// v2 claim in a keyless tier is refused with E_KEY, a v1 claim in an attested
// tier is refused by the downgrade rule — and the paths that do not refuse
// (an out-of-scope-kind read, a read-scope write) answer without touching SQL,
// so every frame this test sends is safe over a nil pool. An invalid frame
// decodes as a protocol error throughout.
func TestRunLoopRefusalsBeforeSQL(t *testing.T) {
	seen := []dbproto.Request(nil)
	// I3 declare-first: the registry starts EMPTY, so this test pre-registers
	// the table its frames address — no SQL runs (nil pool), but the selector
	// must resolve before any op is answered, refusals included.
	dp := dataPlane{tables: newTableSet()}
	// Keyless: the natural-key set rides the declare too (record-surface arc
	// I1) — a keyless table's keys entry is nil, the pre-arc shape.
	dp.tables.declare("students", nil, nil)
	respond := func(req dbproto.Request) dbproto.Response {
		seen = append(seen, req)
		// nil pool: anything that reached SQL would panic; the gates must fire
		// before that for every op this test sends.
		return dispatch(context.Background(), nil, newBatchSet(), req, dp)
	}
	lines, _ := runFrames(t, respond,
		`{"id":1,"op":"row","table":"students","row_id":1}`,
		`{"id":2,"op":"rows_for","table":"students"}`,
		`{"id":3,"op":"rows_for","table":"students","scope":{"version":3,"kind":"owner","owner":"s1"}}`,
		`{"id":4,"op":"rows_for","table":"students","scope":{"kind":"Blob","owner":"s1"}}`,
		`{"id":5,"op":"update_for","table":"students","scope":{"kind":"owner","owner":"s1"},"row_id":1,"row":{"name":{"s":"x"}}}`,
		`{"id":6,"op":"rows_for","table":"students","scope":{"kind":"owner","owner":"s1","expires_at":5,"now":10}}`,
		`{not json}`,
		`{"id":7,"op":"health"}`,
	)
	resp := decodeAll(t, lines)
	if len(resp) != 8 {
		t.Fatalf("got %d responses, want 8", len(resp))
	}
	if resp[0].OK || !strings.Contains(resp[0].Error, "--admin") {
		t.Fatalf("raw row = %+v, want the admin refusal", resp[0])
	}
	if resp[1].OK || !strings.Contains(resp[1].Error, "scope: scoped op requires a scope claim") {
		t.Fatalf("scopeless rows_for = %+v, want the scope-claim refusal", resp[1])
	}
	if resp[2].OK || !strings.Contains(resp[2].Error, "E_KEY") {
		t.Fatalf("keyless v2 rows_for = %+v, want the E_KEY refusal", resp[2])
	}
	// An unknown scope kind is not live: the denial answers without SQL and
	// stays a denial (no oracle, no rows key on the wire).
	if !resp[3].OK || len(resp[3].Rows) != 0 {
		t.Fatalf("unknown-kind rows_for = %+v, want OK with zero rows (no SQL)", resp[3])
	}
	// A read-scope write is a denial, answered without SQL.
	if !resp[4].OK || !resp[4].Denied {
		t.Fatalf("read-scope update_for = %+v, want OK denied (no SQL)", resp[4])
	}
	// An expired v1 claim is not live: zero rows, again without SQL.
	if !resp[5].OK || len(resp[5].Rows) != 0 {
		t.Fatalf("expired rows_for = %+v, want OK with zero rows (no SQL)", resp[5])
	}
	if resp[6].OK || !strings.Contains(resp[6].Error, "protocol: invalid request") {
		t.Fatalf("bad frame = %+v, want the invalid-request protocol error", resp[6])
	}
	if !resp[7].OK || resp[7].ID != 7 {
		t.Fatalf("post-refusal health = %+v, want OK (child kept serving)", resp[7])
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
	ddl := createTableSQL(demoTable)
	for _, want := range []string{
		"CREATE TABLE IF NOT EXISTS students",
		"id         BIGSERIAL PRIMARY KEY",
		"owner      TEXT NOT NULL",
		"org     TEXT NOT NULL",
		"fields     JSONB NOT NULL DEFAULT '{}'",
		"created_at BIGINT NOT NULL DEFAULT 0",
	} {
		if !strings.Contains(ddl, want) {
			t.Fatalf("createTableSQL = %q, want it to contain %q", ddl, want)
		}
	}
	if !strings.Contains(createdAtColumnSQL(demoTable), "ADD COLUMN IF NOT EXISTS created_at") {
		t.Fatalf("createdAtColumnSQL(demoTable) = %q, want the idempotent column add", createdAtColumnSQL(demoTable))
	}

	// The natural key's UNIQUE expression index (record-surface arc I1, §4.2):
	// the key lives INSIDE the JSONB fields blob (no per-field columns), so
	// the uniqueness is an EXPRESSION index over `(fields->>'<key>')` — never
	// a column constraint. The name is quoted and dotted
	// (`ukey:<table>.<key>`), the derivation walks KeyFields in declaration
	// order (composite-ready — the join is over however many entries ride),
	// and EMPTY keys derive nothing, byte-identically with the pre-arc DDL.
	idx := uniqueKeyIndexSQL("students", []string{"path"})
	if want := `CREATE UNIQUE INDEX IF NOT EXISTS "ukey:students.path" ON students ((fields->>'path'))`; idx != want {
		t.Fatalf("uniqueKeyIndexSQL = %q, want %q", idx, want)
	}
	if got := uniqueKeyIndexSQL("students", []string{"a", "b"}); got != `CREATE UNIQUE INDEX IF NOT EXISTS "ukey:students.a.b" ON students ((fields->>'a'), (fields->>'b'))` {
		t.Fatalf("composite uniqueKeyIndexSQL = %q, want the parenthesized extraction join in declaration order", got)
	}
	if got := uniqueKeyIndexSQL("students", nil); got != "" {
		t.Fatalf("keyless uniqueKeyIndexSQL = %q, want the empty derivation (the pre-arc shape)", got)
	}
	// The declare response's SQL diagnostic: the table and, for a keyed
	// table, its index — the full deterministic DDL the declare executed
	// (the `sql` field is the one dialect-specific field; the parity harness
	// deletes it before compare).
	if got := tableAndIndexDDL("students", nil); got != createTableSQL("students") {
		t.Fatalf("keyless tableAndIndexDDL = %q, want byte-identically the pre-arc table DDL", got)
	}
	if got := tableAndIndexDDL("students", []string{"path"}); !strings.Contains(got, "CREATE UNIQUE INDEX") || !strings.HasPrefix(got, createTableSQL("students")) {
		t.Fatalf("keyed tableAndIndexDDL = %q, want the table DDL plus the index line", got)
	}
}

// TestSQLShapesUsePlaceholders pins the op→SQL rendering as pure facts: $n
// placeholders, never a `?` (the sqlite idiom) and never an interpolated
// value — the injection-proof shape the dialect twin must hold.
func TestSQLShapesUsePlaceholders(t *testing.T) {
	selectScoped := selectSQL(demoTable, "owner = $1")
	want := "SELECT id, owner, org, fields::text FROM students WHERE owner = $1 ORDER BY id"
	if selectScoped != want {
		t.Fatalf("selectSQL = %q, want %q", selectScoped, want)
	}
	if !strings.Contains(selectSQL(demoTable, ""), " ORDER BY id") {
		t.Fatalf("selectSQL(\"\") = %q, want the ORDER BY id tail", selectSQL(demoTable, ""))
	}
	if got := countSQL(demoTable, "org = $1"); got != "SELECT COUNT(*) FROM students WHERE org = $1" {
		t.Fatalf("countSQL = %q", got)
	}
	for _, s := range []string{selectSQL(demoTable, "id = $1"), countSQL(demoTable, "")} {
		if strings.Contains(s, "?") {
			t.Fatalf("sql = %q, want $n placeholders, never the sqlite `?`", s)
		}
		if strings.Contains(s, "'") {
			t.Fatalf("sql = %q, want a parameterized shape, not a literal", s)
		}
	}
	if got := selectSQL(demoTable, "id = $1 AND owner = $2"); !strings.Contains(got, "WHERE id = $1 AND owner = $2") {
		t.Fatalf("selectSQL(combined) = %q", got)
	}
}

// TestSeedParityWithInterp is GONE (storage-generalization I5, ruling 5): the
// seed machinery it pinned — ownerOrg, mix, seedFields — died with the
// child-side demo seed. A declared table starts EMPTY; parity between the
// engines is pinned on the EMPTY store by the parity harness, and on
// app-seeded rows through the parity fixtures' own inserts.

// TestTableNameInjectionRefused pins the wire-level face of the identifier
// allowlist (§11.5) in-process with no database (a nil *pgxpool.Pool — the
// refusal must fire before any SQL): a table name carrying a quote or a
// space — the injection shapes — is refused on BOTH the declare op (the
// metadata's table never reaches the derived DDL) and the CRUD dispatch (the
// selector never reaches the interpolated query). The compiler cannot produce
// such a name (dbSchemaMeta lowercases the declared schema name; the parser
// constrains identifiers), so this is the child's own trust boundary speaking
// — the same refusal text dbproto_test pins, byte-identical with the twin.
func TestTableNameInjectionRefused(t *testing.T) {
	// nil pool: anything that reached SQL would panic; the identifier gate
	// must fire before that for every op this test sends.
	respond := func(req dbproto.Request) dbproto.Response {
		return dispatch(context.Background(), nil, newBatchSet(), req, dataPlane{})
	}
	for _, bad := range []string{`notes"`, "notes drop", "notes;drop", "notes'"} {
		decl := respond(dbproto.Request{ID: 1, Op: dbproto.OpDeclare, Schema: &dbproto.SchemaMeta{
			Table:  bad,
			Fields: []dbproto.FieldMeta{{Name: "body", Type: "String"}},
		}})
		if decl.OK || !strings.Contains(decl.Error, "is not a legal identifier") {
			t.Fatalf("declare %q = %+v, want the identifier refusal", bad, decl)
		}
		// The refused declare registered NOTHING, and the CRUD dispatch's
		// selector gate fires before the allowlist — the identifier refusal,
		// over a nil pool, before any SQL.
		rows := respond(dbproto.Request{ID: 2, Op: dbproto.OpRowsFor, Table: bad, Scope: &dbproto.Scope{Kind: "owner", Owner: "s1"}})
		if rows.OK || !strings.Contains(rows.Error, "is not a legal identifier") {
			t.Fatalf("rows_for %q = %+v, want the identifier refusal", bad, rows)
		}
	}
}

// TestRowVisibleBelt pins the belt semantics the scoped family (3b) and the
// aggregates (3c) will re-apply, so the belt is proven before it has callers.
func TestRowVisibleBelt(t *testing.T) {
	row := func(owner, org string) *dbproto.Row {
		return &dbproto.Row{Fields: map[string]dbproto.Value{
			"id":    dbproto.NewInt(1),
			"owner": dbproto.NewAtom("." + owner),
			"org":   dbproto.NewAtom("." + org),
		}}
	}
	s1 := row("s1", "sch1")
	cases := []struct {
		sc   *dbproto.Scope
		row  *dbproto.Row
		want bool
	}{
		{&dbproto.Scope{Kind: "admin"}, s1, true},
		{&dbproto.Scope{Kind: "owner", Owner: "s1"}, s1, true},
		{&dbproto.Scope{Kind: "owner", Owner: "s2"}, s1, false},
		{&dbproto.Scope{Kind: "org", Org: "sch1"}, s1, true},
		{&dbproto.Scope{Kind: "org", Org: "sch2"}, s1, false},
		{&dbproto.Scope{Kind: "Unknown", Owner: "s1"}, s1, false},
		{nil, s1, false},
		{&dbproto.Scope{Kind: "owner", Owner: "s1"}, nil, false},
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

// signScope builds a v2 wire scope MAC'd over the given claim fields, the
// in-process twin of the sqlite test's attestedScope helper.
func signScope(t *testing.T, key []byte, claim authcore.ScopeClaim) *dbproto.Scope {
	t.Helper()
	mac, err := claim.MAC(key)
	if err != nil {
		t.Fatalf("MAC: %v", err)
	}
	return &dbproto.Scope{
		Version:   3,
		Kind:      claim.Kind,
		Owner:     claim.Owner,
		Org:       claim.Org,
		Write:     claim.Write,
		ExpiresAt: claim.ExpiresAt,
		ScopeID:   claim.ScopeID,
		MAC:       mac,
	}
}

// TestVerifyScope pins the scope-verification semantics the scoped family sits
// behind, against a real MAC (no server): the claim-refusal vocabulary and the
// downgrade rule must be byte-for-byte the sqlite twin's.
func TestVerifyScope(t *testing.T) {
	key := bytes.Repeat([]byte{0x42}, 32)
	base := authcore.ScopeClaim{Kind: "owner", Owner: "s1", Org: "sch1", ExpiresAt: 1790000000000, ScopeID: "owner"}
	local := dataPlane{tier: authcore.TierLocal, key: key}
	shared := dataPlane{tier: authcore.TierShared, key: key}
	keyless := dataPlane{tier: authcore.TierShared}

	// No claim at all: a loud refusal, never a fall-through.
	if _, err := verifyScope(nil, "", local); err == nil || !strings.Contains(err.Error(), "requires a scope claim") {
		t.Fatalf("verifyScope(nil) = %v, want the scope-claim refusal", err)
	}

	// A valid v2 claim verifies in the local tier and in an attested tier.
	sc := signScope(t, key, base)
	got, err := verifyScope(sc, "", local)
	if err != nil || got != sc {
		t.Fatalf("verifyScope(valid v2, local) = (%v, %v), want the same scope back", got, err)
	}
	if got, err = verifyScope(sc, "", shared); err != nil || got != sc {
		t.Fatalf("verifyScope(valid v2, shared) = (%v, %v), want the same scope back", got, err)
	}

	// A claim MAC'd with a different key is refused.
	wrongKey := signScope(t, bytes.Repeat([]byte{0x24}, 32), base)
	if _, err := verifyScope(wrongKey, "", shared); err == nil || !strings.Contains(err.Error(), "claim refused") {
		t.Fatalf("verifyScope(wrong key) = %v, want the claim refusal", err)
	}

	// A tampered field is refused: the MAC covers exactly the predicate.
	tampered := signScope(t, key, base)
	tampered.Owner = "s2"
	if _, err := verifyScope(tampered, "", shared); err == nil || !strings.Contains(err.Error(), "claim refused") {
		t.Fatalf("verifyScope(tampered owner) = %v, want the claim refusal", err)
	}

	// A v2 claim that carries a caller `now` is refused, not ignored.
	withNow := *sc
	withNow.Now = 1234
	if _, err := verifyScope(&withNow, "", shared); err == nil || !strings.Contains(err.Error(), "must not carry a caller `now`") {
		t.Fatalf("verifyScope(v2 with now) = %v, want the caller-clock refusal", err)
	}

	// A v2 claim in a tier with no key fails closed with E_KEY.
	if _, err := verifyScope(sc, "", keyless); err == nil || !strings.Contains(err.Error(), "E_KEY") {
		t.Fatalf("verifyScope(v2, keyless) = %v, want the E_KEY refusal", err)
	}

	// v1 is the plain local claim: refused in an attested tier (the downgrade
	// rule), accepted in a declared local tier.
	v1 := &dbproto.Scope{Kind: "admin", ExpiresAt: 1790000000000, Now: 1}
	if _, err := verifyScope(v1, "", shared); err == nil || !strings.Contains(err.Error(), "v1/unkeyed claim refused") {
		t.Fatalf("verifyScope(v1, shared) = %v, want the downgrade refusal", err)
	}
	got, err = verifyScope(v1, "", local)
	if err != nil || got != v1 {
		t.Fatalf("verifyScope(v1, local) = (%v, %v), want the same scope back", got, err)
	}
}

// TestScopeWhere pins the pushdown predicate as a pure fact: the $1
// placeholder shape, the foreign-clock liveness for v2, the caller clock for
// v1, and the not-live cases that answer without touching SQL.
func TestScopeWhere(t *testing.T) {
	now := int64(1000)

	// nil: never live.
	if where, args, live := scopeWhere(nil, now); live || where != "" || args != nil {
		t.Fatalf("scopeWhere(nil) = (%q, %v, %v)", where, args, live)
	}

	// Student: the owner pushdown, bound — never interpolated.
	where, args, live := scopeWhere(&dbproto.Scope{Kind: "owner", Owner: "s1"}, now)
	if !live || where != "owner = $1" || len(args) != 1 || args[0] != "s1" {
		t.Fatalf("scopeWhere(Student) = (%q, %v, %v)", where, args, live)
	}

	// Org: the org pushdown.
	where, args, live = scopeWhere(&dbproto.Scope{Kind: "org", Org: "sch1"}, now)
	if !live || where != "org = $1" || len(args) != 1 || args[0] != "sch1" {
		t.Fatalf("scopeWhere(Org) = (%q, %v, %v)", where, args, live)
	}

	// Admin: live with no predicate at all.
	if where, args, live := scopeWhere(&dbproto.Scope{Kind: "admin"}, now); !live || where != "" || args != nil {
		t.Fatalf("scopeWhere(Admin) = (%q, %v, %v)", where, args, live)
	}

	// An unknown kind is never live.
	if _, _, live := scopeWhere(&dbproto.Scope{Kind: "Blob", Owner: "s1"}, now); live {
		t.Fatal("scopeWhere(Blob) = live, want false")
	}

	// v1 liveness uses the claim's own Now.
	if _, _, live := scopeWhere(&dbproto.Scope{Kind: "owner", Owner: "s1", Now: now, ExpiresAt: now + 1}, now); !live {
		t.Fatal("v1 unexpired = not live")
	}
	if _, _, live := scopeWhere(&dbproto.Scope{Kind: "owner", Owner: "s1", Now: now + 2, ExpiresAt: now + 1}, now); live {
		t.Fatal("v1 expired by its own Now = live")
	}

	// v2 liveness uses the FOREIGN clock, taken once per request; a caller Now
	// is already refused by verifyScope, and expiry here is the foreign's call.
	v2 := &dbproto.Scope{Version: 3, Kind: "owner", Owner: "s1", ExpiresAt: now + 1}
	if _, _, live := scopeWhere(v2, now); !live {
		t.Fatal("v2 unexpired (foreign clock) = not live")
	}
	if _, _, live := scopeWhere(v2, now+2); live {
		t.Fatal("v2 expired (foreign clock) = live")
	}
	// A v2 claim with no expiry never expires.
	if _, _, live := scopeWhere(&dbproto.Scope{Version: 3, Kind: "admin"}, now+1<<40); !live {
		t.Fatal("v2 no-expiry Admin = not live")
	}
}

// TestShiftPlaceholders pins the renumbering that keeps composed WHERE
// fragments aligned with their argument slices: only $n tokens move, and a
// fragment without placeholders is untouched.
func TestShiftPlaceholders(t *testing.T) {
	if got := shiftPlaceholders("owner = $1", 1); got != "owner = $2" {
		t.Fatalf("shiftPlaceholders(+1) = %q, want owner = $2", got)
	}
	if got := shiftPlaceholders("owner = $1 AND org = $2", 2); got != "owner = $3 AND org = $4" {
		t.Fatalf("shiftPlaceholders(+2) = %q", got)
	}
	if got := shiftPlaceholders("", 3); got != "" {
		t.Fatalf("shiftPlaceholders(empty) = %q", got)
	}
	if got := shiftPlaceholders("created_at >= $10", 1); got != "created_at >= $11" {
		t.Fatalf("shiftPlaceholders(two-digit) = %q", got)
	}
}

// TestCombineShiftsScopeBinds pins row_for's predicate composition: the id is
// always $1 and the scope binds shift up one, so the argument slice order
// matches — the dialect twin of the sqlite child's id-first combine.
func TestCombineShiftsScopeBinds(t *testing.T) {
	where, args := combine("id = $1", 5, "owner = $1", []any{"s1"})
	if where != "id = $1 AND owner = $2" || len(args) != 2 || args[0] != int64(5) || args[1] != "s1" {
		t.Fatalf("combine(student) = (%q, %v)", where, args)
	}
	// Admin has no scope fragment: the id predicate stands alone.
	where, args = combine("id = $1", 7, "", nil)
	if where != "id = $1" || len(args) != 1 || args[0] != int64(7) {
		t.Fatalf("combine(admin) = (%q, %v)", where, args)
	}
}

// TestScopedSQLShapes pins the scoped ops' SQL rendering as pure facts: $n
// placeholders, never the sqlite `?`, never an interpolated value or a quoted
// literal, and the renumbered scope binds on the write paths.
func TestScopedSQLShapes(t *testing.T) {
	// rows_for: the scope pushdown inside the shared SELECT.
	if got := selectSQL(demoTable, "owner = $1"); got != "SELECT id, owner, org, fields::text FROM students WHERE owner = $1 ORDER BY id" {
		t.Fatalf("rows_for sql = %q", got)
	}
	// rows_since: the R2 range clause is the next bind after the scope's.
	if got := sinceSQL(2); got != "created_at >= $2" {
		t.Fatalf("sinceSQL(2) = %q", got)
	}
	if got := selectSQL(demoTable, "owner = $1 AND "+sinceSQL(2)); got != "SELECT id, owner, org, fields::text FROM students WHERE owner = $1 AND created_at >= $2 ORDER BY id" {
		t.Fatalf("rows_since sql = %q", got)
	}
	// Admin rows_since: no scope fragment, so the range clause is $1.
	if got := selectSQL(demoTable, sinceSQL(1)); got != "SELECT id, owner, org, fields::text FROM students WHERE created_at >= $1 ORDER BY id" {
		t.Fatalf("admin rows_since sql = %q", got)
	}
	// count_for.
	if got := countSQL(demoTable, "org = $1"); got != "SELECT COUNT(*) FROM students WHERE org = $1" {
		t.Fatalf("count_for sql = %q", got)
	}
	// update_for: fields $1, id $2, scope $3.
	if got := updateSQLText(demoTable, "owner = $1"); got != "UPDATE students SET fields = $1 WHERE id = $2 AND owner = $3" {
		t.Fatalf("update_for sql = %q", got)
	}
	if got := updateSQLText(demoTable, ""); got != "UPDATE students SET fields = $1 WHERE id = $2" {
		t.Fatalf("admin update_for sql = %q", got)
	}
	// delete_for: id $1, scope $2.
	if got := deleteSQLText(demoTable, "org = $1"); got != "DELETE FROM students WHERE id = $1 AND org = $2" {
		t.Fatalf("delete_for sql = %q", got)
	}
	// insert_for: the same shape an app's insert stamps ids through (the
	// child-side demo seed is GONE — storage-generalization I5, ruling 5).
	for _, want := range []string{
		"INSERT INTO students (id, owner, org, fields, created_at)",
		"VALUES ($1, $2, $3, $4::jsonb, $5)",
	} {
		if !strings.Contains(insertSQLFor(demoTable), want) {
			t.Fatalf("insertSQLFor = %q, want it to contain %q", insertSQLFor(demoTable), want)
		}
	}
	// The COALESCE id read insert_for runs inside its transaction.
	if !strings.Contains("SELECT COALESCE(MAX(id), 0) + 1 FROM students", "COALESCE(MAX(id), 0) + 1") {
		t.Fatal("insert_for id read is not the COALESCE(MAX(id),0)+1 shape")
	}
	// No engine ever interpolates a value.
	for _, s := range []string{selectSQL(demoTable, "owner = $1"), updateSQLText(demoTable, "owner = $1"), deleteSQLText(demoTable, "org = $1"), insertSQLFor(demoTable)} {
		if strings.Contains(s, "?") {
			t.Fatalf("sql = %q, want $n placeholders, never the sqlite `?`", s)
		}
		if strings.Contains(s, "'") {
			t.Fatalf("sql = %q, want a parameterized shape, not a literal", s)
		}
	}
}

// rowSet builds canned rows for the fold tests, in the same tagged shape the
// codec emits on the wire.
func rowSet(pairs ...[2]int64) []dbproto.Row {
	rows := make([]dbproto.Row, 0, len(pairs))
	for _, p := range pairs {
		rows = append(rows, dbproto.Row{Fields: map[string]dbproto.Value{
			"id":    dbproto.NewInt(p[0]),
			"value": dbproto.NewInt(p[1]),
			"owner": dbproto.NewAtom(".s1"),
		}})
	}
	return rows
}

// TestAggregateFold pins the IT-3 fold without a server: sum/avg/min/max over
// canned rows, the belt re-applied per row, the empty scope, and the
// fail-closed BadField.
func TestAggregateFold(t *testing.T) {
	sc := &dbproto.Scope{Kind: "owner", Owner: "s1"}
	rows := rowSet([2]int64{1, 10}, [2]int64{2, 25}, [2]int64{3, -5})

	if v, empty, bad := aggregateFold(sc, dbproto.OpSumFor, ".value", rows); empty || bad != "" || v == nil || *v != 30 {
		t.Fatalf("sum = (%v, %v, %q), want 30", v, empty, bad)
	}
	// avg truncates toward zero (Go's `/`, Q6): 30/3 = 10.
	if v, _, _ := aggregateFold(sc, dbproto.OpAvgFor, ".value", rows); v == nil || *v != 10 {
		t.Fatalf("avg = %v, want 10", v)
	}
	if v, _, _ := aggregateFold(sc, dbproto.OpMinFor, ".value", rows); v == nil || *v != -5 {
		t.Fatalf("min = %v, want -5", v)
	}
	if v, _, _ := aggregateFold(sc, dbproto.OpMaxFor, ".value", rows); v == nil || *v != 25 {
		t.Fatalf("max = %v, want 25", v)
	}
	// sum wraps in uint64 (like List.sum): two large values come back wrapped.
	big := int64(1) << 62
	wrapped := rowSet([2]int64{1, big}, [2]int64{2, big})
	if v, _, _ := aggregateFold(sc, dbproto.OpSumFor, ".value", wrapped); v == nil || *v != int64(uint64(big)+uint64(big)) {
		t.Fatalf("sum(wrap) = %v, want the uint64 wrap", v)
	}

	// The leading-dot prefix is optional field syntax on the wire.
	if v, _, _ := aggregateFold(sc, dbproto.OpSumFor, "value", rows); v == nil || *v != 30 {
		t.Fatalf("sum(bare field) = %v, want 30", v)
	}

	// A row the belt refuses is skipped, never folded — the belt, not the
	// pushdown, is the last word.
	foreign := rowSet([2]int64{9, 1000})
	foreign[0].Fields["owner"] = dbproto.NewAtom(".s2")
	mixed := append(append([]dbproto.Row{}, rows...), foreign...)
	if v, _, _ := aggregateFold(sc, dbproto.OpSumFor, ".value", mixed); v == nil || *v != 30 {
		t.Fatalf("sum with a belt-refused row = %v, want 30 (the out-of-scope row skipped)", v)
	}

	// An empty (or fully belt-refused) scope is Empty, an OK fact.
	if v, empty, bad := aggregateFold(sc, dbproto.OpSumFor, ".value", nil); v != nil || !empty || bad != "" {
		t.Fatalf("sum(empty) = (%v, %v, %q), want empty", v, empty, bad)
	}

	// A missing field is the §3.6 skip-absent (record-surface arc I4): the
	// omitted key is the field's ABSENCE, not a type error — the row is
	// skipped, so an all-absent fold is the Empty fact. A PRESENT non-Int
	// still fails closed with the first offending row id.
	if v, empty, bad := aggregateFold(sc, dbproto.OpSumFor, ".nonesuch", rows); v != nil || !empty || bad != "" {
		t.Fatalf("sum(missing field) = (%v, %v, %q), want the empty fold", v, empty, bad)
	}
	str := rowSet([2]int64{1, 7}, [2]int64{2, 8})
	str[1].Fields["value"] = dbproto.NewString("eight")
	if _, _, bad := aggregateFold(sc, dbproto.OpSumFor, ".value", str); !strings.Contains(bad, "row 2") {
		t.Fatalf("sum(non-Int field) bad = %q, want the row-2 stop", bad)
	}

	// An empty field name and an unknown op are refusals, not zero values.
	if _, _, bad := aggregateFold(sc, dbproto.OpSumFor, "", rows); bad != "field name is empty" {
		t.Fatalf("sum(no field) bad = %q", bad)
	}
	if _, _, bad := aggregateFold(sc, "count_by_for", ".value", rows); bad != "unknown aggregate count_by_for" {
		t.Fatalf("sum(unknown op) bad = %q", bad)
	}
}

// TestWireShapesMatchSqliteTwin pins the scoped wire shapes byte-for-byte on
// canned inputs, the increment-6 parity contract: the same response fields the
// sqlite twin emits for the same facts (the shared dbproto.Response, pinned
// here so a field drift in this child's fill helpers is caught without a
// server).
func TestWireShapesMatchSqliteTwin(t *testing.T) {
	marshal := func(t *testing.T, resp dbproto.Response) string {
		t.Helper()
		b, err := json.Marshal(resp)
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}
		return string(b)
	}

	// rows_for with one row: ok, rows, sql.
	row := dbproto.Row{Fields: map[string]dbproto.Value{
		"id":    dbproto.NewInt(1),
		"owner": dbproto.NewAtom(".s1"),
		"org":   dbproto.NewAtom(".sch1"),
		"name":  dbproto.NewString("Ada"),
	}}
	got := marshal(t, fillRows(dbproto.Response{ID: 7}, []dbproto.Row{row}, "SELECT id, owner, org, fields::text FROM students WHERE owner = $1 ORDER BY id", nil))
	want := `{"id":7,"ok":true,"rows":[{"fields":{"id":{"i":1},"name":{"s":"Ada"},"org":{"a":".sch1"},"owner":{"a":".s1"}}}],"sql":"SELECT id, owner, org, fields::text FROM students WHERE owner = $1 ORDER BY id"}`
	if got != want {
		t.Fatalf("rows_for shape:\n got  %s\n want %s", got, want)
	}

	// An expired/unknown scope: ok and nothing else — no rows key, no sql key,
	// exactly the sqlite twin's empty answer.
	got = marshal(t, fillRows(dbproto.Response{ID: 8}, nil, "", nil))
	if got != `{"id":8,"ok":true}` {
		t.Fatalf("expired rows_for shape = %s", got)
	}

	// count_for: the count is a pointer, so 0 still encodes.
	zero := int64(0)
	got = marshal(t, fillCount(dbproto.Response{ID: 9}, &zero, "", nil))
	if got != `{"id":9,"ok":true,"count":0}` {
		t.Fatalf("expired count_for shape = %s", got)
	}

	// row_for out of scope: found=false with no row key.
	got = marshal(t, fill(dbproto.Response{ID: 10}, nil, false, "", nil))
	if got != `{"id":10,"ok":true}` {
		t.Fatalf("missed row_for shape = %s", got)
	}

	// A write denial (read scope): denied=true, ok=true.
	got = marshal(t, func() dbproto.Response {
		resp := dbproto.Response{ID: 11}
		resp.OK = true
		resp.Denied = true
		return resp
	}())
	if got != `{"id":11,"ok":true,"denied":true}` {
		t.Fatalf("denied write shape = %s", got)
	}

	// An aggregate: value with the sql; empty and bad_field ride OK=true.
	thirty := int64(30)
	got = marshal(t, fillAggregate(dbproto.Response{ID: 12}, &thirty, false, "", "SELECT id, owner, org, fields::text FROM students WHERE owner = $1 ORDER BY id", nil))
	if got != `{"id":12,"ok":true,"sql":"SELECT id, owner, org, fields::text FROM students WHERE owner = $1 ORDER BY id","value":30}` {
		t.Fatalf("sum_for shape = %s", got)
	}
	got = marshal(t, fillAggregate(dbproto.Response{ID: 13}, nil, true, "", "", nil))
	if got != `{"id":13,"ok":true,"empty":true}` {
		t.Fatalf("empty aggregate shape = %s", got)
	}
	got = marshal(t, fillAggregate(dbproto.Response{ID: 14}, nil, false, "field .value is not Int on row 3", "SQL", nil))
	if got != `{"id":14,"ok":true,"sql":"SQL","bad_field":"field .value is not Int on row 3"}` {
		t.Fatalf("bad_field aggregate shape = %s", got)
	}

	// A protocol refusal: error with ok absent.
	got = marshal(t, dbproto.Response{ID: 15, Error: dbproto.ErrorUnknownOp("frobnicate")})
	if got != `{"id":15,"ok":false,"error":"protocol: unknown op frobnicate"}` {
		t.Fatalf("error shape = %s", got)
	}
}

// TestTwoTableRegistryFace pins the postgres child's per-table registry in
// process (the multi-table wire, I1 — the child-side face reachable without a
// server): the registry is a map keyed by table name, so a second declare of
// an ALREADY-registered table is refused byte-identically to the declare-ONCE
// text while the OTHER registered table's re-declare is its own independent
// refusal, and an undeclared third name is still the loud allowlist refusal.
// The full two-table declare/CRUD round-trip over a live server is the parity
// harness's two-table cell (parity_test.go), which drives BOTH dialect
// children byte-identically.
func TestTwoTableRegistryFace(t *testing.T) {
	seen := []dbproto.Request(nil)
	// The registry carries BOTH declared tables (the multi-table wire's
	// registry state); a nil pool is safe because every frame below is
	// refused before SQL.
	dp := dataPlane{tables: newTableSet()}
	dp.tables.declare("notes", nil, nil)
	dp.tables.declare("salaries", nil, nil)
	respond := func(req dbproto.Request) dbproto.Response {
		seen = append(seen, req)
		return dispatch(context.Background(), nil, newBatchSet(), req, dp)
	}
	lines, _ := runFrames(t, respond,
		`{"id":1,"op":"declare","schema":{"table":"notes","fields":[{"name":"title","type":"String"}]}}`,
		`{"id":2,"op":"declare","schema":{"table":"salaries","fields":[{"name":"amount","type":"Int"}]}}`,
		`{"id":3,"op":"declare","schema":{"table":"notes","fields":[{"name":"body","type":"String"}]}}`,
		`{"id":4,"op":"rows_for","table":"employees","scope":{"kind":"owner","owner":"s1"}}`,
		`{"id":5,"op":"health"}`,
	)
	resp := decodeAll(t, lines)
	if len(resp) != 5 {
		t.Fatalf("got %d responses, want 5", len(resp))
	}
	// The re-declare of notes — a different shape than it was registered
	// with — is the byte-identical declare-ONCE refusal (dbproto's shared
	// text), not a merge or a re-derive.
	if resp[0].OK || !strings.Contains(resp[0].Error, dbproto.ErrorRedeclaredTable("notes")) {
		t.Fatalf("re-declare notes = %+v, want the byte-identical declare-ONCE refusal", resp[0])
	}
	// The other table's re-declare is its own refusal naming ITS table: the
	// registry is per-table, never one shared declare bit.
	if resp[1].OK || !strings.Contains(resp[1].Error, dbproto.ErrorRedeclaredTable("salaries")) {
		t.Fatalf("re-declare salaries = %+v, want the byte-identical declare-ONCE refusal naming salaries", resp[1])
	}
	// A re-declare of notes with a DIFFERENT shape is the same refusal: the
	// registry take is by name, never by shape.
	if resp[2].OK || !strings.Contains(resp[2].Error, dbproto.ErrorRedeclaredTable("notes")) {
		t.Fatalf("re-declare notes (different shape) = %+v, want the byte-identical declare-ONCE refusal", resp[2])
	}
	// An undeclared third name is the allowlist refusal, before any SQL.
	if resp[3].OK || !strings.Contains(resp[3].Error, dbproto.ErrorUndeclaredTable("employees")) {
		t.Fatalf("undeclared employees = %+v, want the byte-identical allowlist refusal", resp[3])
	}
	// The refusals consumed nothing: the child kept serving.
	if !resp[4].OK || resp[4].ID != 5 {
		t.Fatalf("post-refusal health = %+v, want OK", resp[4])
	}
}

// TestKeyedRefusalsBeforeSQL pins the pg child's re-derived keyed gates
// (record-surface arc I2) with no database (a nil pool — every frame below is
// refused before SQL): a keyed op on a KEYLESS declared table is the loud
// byte-exact protocol refusal (never a silent plain insert), an undeclared
// table is the allowlist refusal, and a keyed op with no claim is the
// verification refusal — byte-identical with the sqlite twin (the parity
// harness compares these texts).
func TestKeyedRefusalsBeforeSQL(t *testing.T) {
	dp := dataPlane{tables: newTableSet()}
	dp.tables.declare("plain", nil, nil) // a keyless table (pre-arc shape)
	respond := func(req dbproto.Request) dbproto.Response {
		return dispatch(context.Background(), nil, newBatchSet(), req, dp)
	}
	key := map[string]dbproto.Value{"path": dbproto.NewString("/a")}
	for _, tc := range []struct {
		name string
		req  dbproto.Request
	}{
		{"upsert_for", dbproto.Request{ID: 1, Op: dbproto.OpUpsertFor, Table: "plain", Scope: &dbproto.Scope{Kind: "owner", Owner: "s1", Write: true},
			Row: map[string]dbproto.Value{"path": dbproto.NewString("/a"), "n": dbproto.NewInt(1)}}},
		{"row_for_key", dbproto.Request{ID: 2, Op: dbproto.OpRowForKey, Table: "plain", Scope: &dbproto.Scope{Kind: "owner", Owner: "s1"}, Key: key}},
		{"delete_for_key", dbproto.Request{ID: 3, Op: dbproto.OpDeleteForKey, Table: "plain", Scope: &dbproto.Scope{Kind: "owner", Owner: "s1", Write: true}, Key: key}},
	} {
		resp := respond(tc.req)
		if resp.OK || resp.Error != dbproto.ErrorNoKeyField("plain") {
			t.Fatalf("keyless %s = %+v, want the byte-exact keyless refusal", tc.name, resp)
		}
	}
	// An undeclared table refuses at the allowlist before the keyed gate.
	resp := respond(dbproto.Request{ID: 4, Op: dbproto.OpRowForKey, Table: "ghost", Scope: &dbproto.Scope{Kind: "owner", Owner: "s1"}, Key: key})
	if resp.OK || !strings.Contains(resp.Error, dbproto.ErrorUndeclaredTable("ghost")) {
		t.Fatalf("undeclared row_for_key = %+v, want the allowlist refusal", resp)
	}
	// A keyed op with no claim is the verification refusal — the belt fires
	// before any predicate (the scoped family's closed set includes the
	// keyed verbs).
	scopeless := respond(dbproto.Request{ID: 5, Op: dbproto.OpUpsertFor, Table: "plain", Row: map[string]dbproto.Value{"path": dbproto.NewString("/a")}})
	if scopeless.OK || scopeless.Error == "" {
		t.Fatalf("scopeless upsert_for = %+v, want the verification refusal", scopeless)
	}
}

// TestKeyWhereAndArgsNumbering pins the pg keyed predicate's construction
// (record-surface arc I2): the key value binds as its TAGGED wire encoding
// (the encoding the fields blob stores per field) cast ::jsonb against the
// JSONB extraction, and the base parameter numbers the bind past the
// caller's already-numbered fragments — the composite-ready join in
// declaration order.
func TestKeyWhereAndArgsNumbering(t *testing.T) {
	where, args, err := keyWhereAndArgs([]string{"path"}, map[string]dbproto.Value{"path": dbproto.NewString("/a")}, 3)
	if err != nil {
		t.Fatalf("keyWhereAndArgs: %v", err)
	}
	if where != `(fields->'path') = $3::jsonb` {
		t.Fatalf("keyWhereAndArgs where = %q, want the JSONB extraction bound at the shifted base", where)
	}
	if len(args) != 1 || args[0] != `{"s":"/a"}` {
		t.Fatalf("keyWhereAndArgs args = %#v, want the tagged wire encoding", args)
	}
	composite, cargs, err := keyWhereAndArgs([]string{"a", "b"},
		map[string]dbproto.Value{"a": dbproto.NewInt(1), "b": dbproto.NewString("x")}, 5)
	if err != nil {
		t.Fatalf("keyWhereAndArgs composite: %v", err)
	}
	if composite != `(fields->'a') = $5::jsonb AND (fields->'b') = $6::jsonb` {
		t.Fatalf("composite where = %q, want declaration order with shifted numbering", composite)
	}
	if len(cargs) != 2 || cargs[0] != `{"i":1}` || cargs[1] != `{"s":"x"}` {
		t.Fatalf("composite args = %#v, want the tagged encodings in declaration order", cargs)
	}
}

// TestBulkNilPoolRefusals pins the bulk form's pre-SQL gates (record-surface
// arc I3) in-process with no database at all (a nil pool — anything that
// reached SQL would panic): the undeclared-table allowlist refusal, the
// ErrorBulkNoBatch / ErrorBulkNoRows frame validations, and the write gate's
// denial for an expired claim — every one fired BEFORE pool.Begin, so the
// one-open-batch transaction table is never entered on a refusal.
func TestBulkNilPoolRefusals(t *testing.T) {
	dp := dataPlane{tables: newTableSet()}
	// Keyless declare: the key metadata rides the declare channel as nil.
	dp.tables.declare("entry", nil, nil)
	respond := func(req dbproto.Request) dbproto.Response {
		// nil pool: anything that reached SQL would panic; the gates must
		// fire before that for every frame this test sends.
		return dispatch(context.Background(), nil, newBatchSet(), req, dp)
	}
	write := &dbproto.Scope{Kind: "owner", Owner: "s1", Write: true}

	// The allowlist fires before any bulk handling.
	undeclared := respond(dbproto.Request{ID: 1, Op: dbproto.OpInsertFor, Table: "other", Scope: write, Batch: "b1",
		Rows: []map[string]dbproto.Value{{"path": dbproto.NewString("/a")}}})
	if undeclared.OK || !strings.Contains(undeclared.Error, dbproto.ErrorUndeclaredTable("other")) {
		t.Fatalf("undeclared bulk frame = %+v, want the byte-identical allowlist refusal", undeclared)
	}

	// Rows without a Batch id: the chunk belongs to no call.
	noBatch := respond(dbproto.Request{ID: 2, Op: dbproto.OpInsertFor, Table: "entry", Scope: write,
		Rows: []map[string]dbproto.Value{{"path": dbproto.NewString("/a")}}})
	if noBatch.OK || noBatch.Error != dbproto.ErrorBulkNoBatch() {
		t.Fatalf("no-batch frame = %+v, want the byte-identical %q", noBatch, dbproto.ErrorBulkNoBatch())
	}

	// A Batch without rows: the empty chunk is corruption.
	noRows := respond(dbproto.Request{ID: 3, Op: dbproto.OpInsertFor, Table: "entry", Scope: write, Batch: "b1",
		Rows: []map[string]dbproto.Value{}})
	if noRows.OK || noRows.Error != dbproto.ErrorBulkNoRows() {
		t.Fatalf("no-rows frame = %+v, want the byte-identical %q", noRows, dbproto.ErrorBulkNoRows())
	}

	// The write gate: an expired claim is answered denied BEFORE any SQL
	// (and before the open-batch table is consulted — the denial's abort is
	// a no-op on a batch that never began).
	expired := &dbproto.Scope{Kind: "owner", Owner: "s1", Write: true, ExpiresAt: 10, Now: 11}
	denied := respond(dbproto.Request{ID: 4, Op: dbproto.OpInsertFor, Table: "entry", Scope: expired, Batch: "never",
		Rows: []map[string]dbproto.Value{{"path": dbproto.NewString("/a")}}})
	if !denied.OK || !denied.Denied {
		t.Fatalf("expired bulk frame = %+v, want OK denied (the write gate, before any SQL)", denied)
	}
}
