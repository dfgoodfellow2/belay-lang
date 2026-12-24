package interp

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/belay-lang/belay/construct"
	"github.com/belay-lang/belay/internal/dbproto"
	"github.com/belay-lang/belay/syntax"
)

// db_bulk_test.go pins the collections form of insert_for (record-surface arc
// I3, design-record-surface §2): `db.insert_for(p, [r1, r2, …])` — the
// sandbox's trivially-atomic bulk, the measured chunking, the real SQLite
// foreign's round-trip through the chunked frames, the all-or-nothing rollback
// (the refusal names the record; the table is unchanged), the cross-frame
// transaction (a call wider than one 1 MiB frame holds its tx across frames —
// both the commit face and the rollback face), and the byte-identical
// single-row wire regression (a bare Row argument carries NO rows/batch/final
// keys — the pre-arc bytes are untouched).

// bulkRowsSchemas is the keyed declared schema the bulk round-trip pins
// materialize: `rows Entry { path: String key, blob: String }` — the natural
// key on `path` (the UNIQUE expression index fires the dup-key rollback) and
// a wide String field that pads each record past 4 KiB so a 300-record call
// cannot fit one 1 MiB frame.
func bulkRowsSchemas() map[string]*construct.RowsSchema {
	return map[string]*construct.RowsSchema{
		"Entry": {
			Name:  "Entry",
			Table: "entry",
			Fields: map[string]construct.Type{
				"path": {Text: "String"},
				"blob": {Text: "String"},
			},
			Order:     []string{"path", "blob"},
			KeyFields: []string{"path"},
		},
	}
}

// entryKeyedTable is the table the declared Entry schema materializes.
const entryKeyedTable = "entry"

// keyedPlainSQLiteGym installs the persistent SQLite foreign over a fresh
// temp file in the FIELDS-ONLY mode (`plain` — the declared opt-out): a keyed
// table is REQUIRED to be fields-only (ErrorKeyFieldSealedBlob — the UNIQUE
// expression index must extract plaintext JSON), so the dup-key rollback pins
// run plain, exactly as the parity harness's keyed_upsert cell does.
func keyedPlainSQLiteGym(t *testing.T, dbPath string) *Gym {
	t.Helper()
	g := NewGym(1, nil)
	g.SetProgram(&Program{RowsSchemas: bulkRowsSchemas()})
	h := &Harness{
		Binaries: map[string]string{"go.sqlite": belayDBBinary(t)},
		Timeout:  10 * time.Second,
	}
	g.SetForeignHarness(h)
	decl := &syntax.ForeignDecl{Name: "go.sqlite", Trusted: true, Plain: true}
	if err := g.SetDBForeign(decl, dbPath, "", DBSeal{}); err != nil {
		t.Fatalf("SetDBForeign: %v", err)
	}
	return g
}

// bulkWriteScope is the live write scope the bulk pins insert through.
func bulkWriteScope() ScopeValue {
	return ScopeValue{Scope: "owner", User: "s1", Org: "sch1", Write: true}
}

// TestScratchDBBulkInsertForStampsAndOrders pins the sandbox bulk on the
// store seam (record-surface arc I3, §2.1): a list of N records inserts as
// ONE call — the stamps are insertLocked's exactly (identity columns from the
// scope, fresh ids in order, COPY-ON-BOUNDARY), the returned rows are in the
// CALLER'S order, and the empty collection is the legal degenerate call. A
// read scope, an expired scope, and a nil record in the list return false.
func TestScratchDBBulkInsertForStampsAndOrders(t *testing.T) {
	d := NewScratchDB(1)
	d.Materialize(keyedRowsSchemas())
	s1 := bulkWriteScope()
	before := d.CountFor(entryTable, s1, 0)

	rows := make([]*RowValue, 0, 3)
	for i, path := range []string{"/c", "/a", "/b"} {
		rows = append(rows, &RowValue{Fields: map[string]Value{
			"path": StringValue(path),
			"n":    IntValue(int64(i)),
		}})
	}
	inserted, ok := d.BulkInsertFor(entryTable, s1, 0, rows)
	if !ok || len(inserted) != 3 {
		t.Fatalf("bulk insert = (%v, %v), want 3 ok rows", inserted, ok)
	}
	for i, row := range inserted {
		if id, _ := row.Fields["id"].(IntValue); int64(id) != ScratchRows+int64(i)+1 {
			t.Fatalf("row %d id = %v, want a fresh id %d", i, row.Fields["id"], ScratchRows+int64(i)+1)
		}
		if got := row.Fields["owner"]; got != AtomValue(".s1") {
			t.Fatalf("row %d owner = %v, want .s1 (the scope's own)", i, got)
		}
		if got := row.Fields["org"]; got != AtomValue(".sch1") {
			t.Fatalf("row %d org = %v, want .sch1", i, got)
		}
		// The caller's order survives: row 0 is /c, row 1 is /a.
		want := []string{"/c", "/a", "/b"}[i]
		if got := row.Fields["path"]; got != StringValue(want) {
			t.Fatalf("row %d path = %v, want %s (caller's order)", i, got, want)
		}
	}
	// rows_for sees all three (the seeded permutation's s1 count + 3).
	if got := d.CountFor(entryTable, s1, 0); got != before+3 {
		t.Fatalf("count_for after bulk = %d, want %d", got, before+3)
	}

	// The empty collection is the legal degenerate call: an empty list, ok.
	empty, ok := d.BulkInsertFor(entryTable, s1, 0, nil)
	if !ok || len(empty) != 0 {
		t.Fatalf("empty bulk = (%v, %v), want ([], true)", empty, ok)
	}

	// A read scope inserts nothing.
	if _, ok := d.BulkInsertFor(entryTable, ScopeValue{Scope: "owner", User: "s1", Org: "sch1"}, 0, rows); ok {
		t.Fatal("read-scope bulk insert = ok, want false")
	}
	// An expired scope inserts nothing.
	expired := bulkWriteScope()
	expired.ExpiresAt = 10
	if _, ok := d.BulkInsertFor(entryTable, expired, 100, rows); ok {
		t.Fatal("expired-scope bulk insert = ok, want false")
	}
	// A nil record in the list fails the call before any insert.
	if _, ok := d.BulkInsertFor(entryTable, s1, 0, []*RowValue{rows[0], nil}); ok {
		t.Fatal("nil-record bulk insert = ok, want false")
	}
}

// TestBulkInsertForViaSourceProgram pins the collections form end to end
// through the source-program path: the checker admits a list literal where it
// admits a record, the gym dispatches ListValue to BulkInsertFor, and the
// verb returns the stamped rows as a List<Row> in the caller's order —
// `Result<List<Row>, DbError>`, the bulk answer's type.
func TestBulkInsertForViaSourceProgram(t *testing.T) {
	src := `rows Note {
  title: String
}

role Student
scope Student(id: Int) for Student

fn main(p: Principal<Student, Write>, db: DbRead) -> Result<List<Row>, DbError>
{
  db.insert_for(p, [Note(title: "first"), Note(title: "second")])
}
`
	res := runSource(t, src, 1, Options{})
	if res.err != nil {
		t.Fatalf("run: %v", res.err)
	}
	caseName, payload := resultOf(t, res.val)
	if caseName != "ok" {
		t.Fatalf("bulk insert_for = %v, want ok", res.val)
	}
	rows, ok := payload.(ListValue)
	if !ok || len(rows) != 2 {
		t.Fatalf("bulk payload = %v, want a 2-row list", payload)
	}
	for i, want := range []string{"first", "second"} {
		row, ok := rows[i].(*RowValue)
		if !ok {
			t.Fatalf("row %d = %T, want a RowValue", i, rows[i])
		}
		if got := row.Fields["title"]; got != StringValue(want) {
			t.Fatalf("row %d title = %v, want %s (caller's order)", i, got, want)
		}
		if id, ok := row.Fields["id"].(IntValue); !ok || int64(id) != ScratchRows+int64(i)+1 {
			t.Fatalf("row %d id = %v, want the fresh id %d", i, row.Fields["id"], ScratchRows+int64(i)+1)
		}
	}
	// The read scope's face: a list from a read principal is DbError.denied.
	denied := runSource(t, `rows Note {
  title: String
}

role Student
scope Student(id: Int) for Student

fn main(p: Principal<Student>, db: DbRead) -> Result<List<Row>, DbError>
{
  db.insert_for(p, [Note(title: "nope")])
}
`, 1, Options{})
	if denied.err != nil {
		t.Fatalf("run: %v", denied.err)
	}
	if caseName, _ := resultOf(t, denied.val); caseName != "err" || errCase(t, denied.val) != "denied" {
		t.Fatalf("read-scope bulk insert = %v, want DbError.denied", denied.val)
	}
}

// TestBulkChunkingFrameCap pins chunkBulkRows' MEASUREMENT (design-record-
// surface §2.4/§2.5): the boundary is computed by rendering candidate frames
// against dbproto.MaxFrameBytes — never a fixed row count — so wide records
// split early and narrow ones pack; every emitted frame fits the cap (the
// measurement assumes the Final=true envelope, the largest shape); the rows
// stay in the caller's order across the chunks; a single record wider than
// the cap fails the call NAMING the record; and a one-record call is one
// chunk.
func TestBulkChunkingFrameCap(t *testing.T) {
	table := "entry"
	batch := "b7"
	scope := &dbproto.Scope{Kind: "owner", Owner: "s1", Write: true}
	wideRow := func(i int) map[string]dbproto.Value {
		return map[string]dbproto.Value{
			"path": dbproto.NewString("/k" + itoa(i)),
			"blob": dbproto.NewString(strings.Repeat("x", 4000)),
		}
	}
	fields := make([]map[string]dbproto.Value, 0, 300)
	for i := 0; i < 300; i++ {
		fields = append(fields, wideRow(i))
	}

	chunks, err := chunkBulkRows(table, batch, scope, fields)
	if err != nil {
		t.Fatalf("chunkBulkRows: %v", err)
	}
	if len(chunks) < 2 {
		t.Fatalf("300 4KiB records chunked into %d frame(s), want at least 2 (measured, never one frame)", len(chunks))
	}
	// Every frame fits the cap (rendered with the Final=true envelope) and
	// the caller's order and count survive the split.
	total := 0
	for i, chunk := range chunks {
		req := dbproto.Request{Op: dbproto.OpInsertFor, Table: table, Scope: scope, Batch: batch, Final: true, Rows: chunk}
		frame, ferr := dbproto.FrameRequest(req)
		if ferr != nil {
			t.Fatalf("frame %d: %v", i, ferr)
		}
		if len(frame) > dbproto.MaxFrameBytes {
			t.Fatalf("frame %d is %d bytes, over the %d cap", i, len(frame), dbproto.MaxFrameBytes)
		}
		if len(chunk) == 0 {
			t.Fatalf("chunk %d is empty (the measured chunking never emits one)", i)
		}
		total += len(chunk)
	}
	if total != len(fields) {
		t.Fatalf("chunks carry %d rows, want %d", total, len(fields))
	}
	first := chunks[0][0]["path"]
	if first.S == nil || *first.S != "/k0" {
		t.Fatalf("first chunk's first row path = %v, want /k0", first)
	}
	last := chunks[len(chunks)-1][len(chunks[len(chunks)-1])-1]["path"]
	if last.S == nil || *last.S != "/k299" {
		t.Fatalf("last chunk's last row path = %v, want /k299", last)
	}

	// A single record wider than the cap cannot cross one frame — the
	// failure names the record, never a silent drop.
	huge := map[string]dbproto.Value{
		"path": dbproto.NewString("/huge"),
		"blob": dbproto.NewString(strings.Repeat("x", dbproto.MaxFrameBytes+16)),
	}
	if _, err := chunkBulkRows(table, batch, scope, []map[string]dbproto.Value{fields[0], huge}); err == nil {
		t.Fatal("oversized record chunked ok, want a refusal")
	} else if !strings.Contains(err.Error(), "record 1") {
		t.Fatalf("oversized-record refusal = %v, want it to name record 1", err)
	}

	// The degenerate one-record call is one chunk.
	one, err := chunkBulkRows(table, batch, scope, []map[string]dbproto.Value{wideRow(0)})
	if err != nil || len(one) != 1 || len(one[0]) != 1 {
		t.Fatalf("one-record chunking = (%v, %v), want one 1-row chunk", one, err)
	}
}

// itoa is a tiny helper the chunking pins use to mint distinct paths.
func itoa(i int) string {
	if i == 0 {
		return "0"
	}
	digits := ""
	for i > 0 {
		digits = string(rune('0'+i%10)) + digits
		i /= 10
	}
	return digits
}

// bulkForeignRows builds n wide Entry records: distinct keys, a 4000-char
// blob each (a record's wire JSON is ~4.1 KiB, so ~250 fit a 1 MiB frame and
// a 300-record call crosses TWO frames).
func bulkForeignRows(n int) []*RowValue {
	rows := make([]*RowValue, 0, n)
	for i := 0; i < n; i++ {
		rows = append(rows, &RowValue{Fields: map[string]Value{
			"path": StringValue("/k" + itoa(i)),
			"blob": StringValue(strings.Repeat("x", 4000)),
		}})
	}
	return rows
}

// TestSQLiteForeignBulkRoundTrip pins the collections form against the real
// SQLite child: a 5-record call answers the stamped rows in the caller's
// order (fresh ids dense from 1 — the declared table starts EMPTY), decoded
// through the no-echo secrecy layer and re-checked against the scope belt,
// and count_for then sees all five. The single-frame face of the chunking.
func TestSQLiteForeignBulkRoundTrip(t *testing.T) {
	dbPath := t.TempDir() + "/app.sqlite"
	g := keyedPlainSQLiteGym(t, dbPath)
	defer g.Close()
	p := bindPrincipal(t, g, "student@demo.belay")
	p.Write = true
	p.ExpiresAt = time.Now().Add(time.Minute).UnixMilli()
	sv := g.scopeFromPrincipal(p)

	rows := make([]*RowValue, 0, 5)
	for i := 0; i < 5; i++ {
		rows = append(rows, &RowValue{Fields: map[string]Value{
			"path": StringValue("/k" + itoa(i)),
			"blob": StringValue(strings.Repeat("x", 100)),
		}})
	}
	inserted, ok := g.db.BulkInsertFor(entryKeyedTable, sv, g.nowMillis(), rows)
	if !ok || len(inserted) != 5 {
		t.Fatalf("bulk round-trip = (%v, %v), want 5 ok rows", inserted, ok)
	}
	for i, row := range inserted {
		if id, _ := row.Fields["id"].(IntValue); int64(id) != int64(i)+1 {
			t.Fatalf("row %d id = %v, want %d (fresh ids dense from 1)", i, row.Fields["id"], i+1)
		}
		if got := row.Fields["owner"]; got != AtomValue("."+sv.User) {
			t.Fatalf("row %d owner = %v, want .%s", i, got, sv.User)
		}
		if got := row.Fields["path"]; got != StringValue("/k"+itoa(i)) {
			t.Fatalf("row %d path = %v, want /k%s (caller's order)", i, got, itoa(i))
		}
	}
	if got := g.db.CountFor(entryKeyedTable, sv, g.nowMillis()); got != 5 {
		t.Fatalf("count_for after bulk = %d, want 5", got)
	}
	if msg := g.db.(interface{ TakeBackendError() string }).TakeBackendError(); msg != "" {
		t.Fatalf("the round-trip parked a backend error: %s", msg)
	}
}

// TestSQLiteForeignBulkRollbackNamesRecord pins the all-or-nothing rollback
// (ruling 2) against the real child: a keyed table's dup key on RECORD 2 (the
// caller's index 1) fails the whole call, the parked refusal NAMES the record
// (the batch-relative index plus the record's rendered fields), and the table
// is UNCHANGED — the first record's insert rolled back with the call, so the
// caller never sees a partial batch.
func TestSQLiteForeignBulkRollbackNamesRecord(t *testing.T) {
	dbPath := t.TempDir() + "/app.sqlite"
	g := keyedPlainSQLiteGym(t, dbPath)
	defer g.Close()
	p := bindPrincipal(t, g, "student@demo.belay")
	p.Write = true
	p.ExpiresAt = time.Now().Add(time.Minute).UnixMilli()
	sv := g.scopeFromPrincipal(p)

	rows := []*RowValue{
		{Fields: map[string]Value{"path": StringValue("/a"), "blob": StringValue("one")}},
		{Fields: map[string]Value{"path": StringValue("/a"), "blob": StringValue("dup of record 1's key")}},
	}
	inserted, ok := g.db.BulkInsertFor(entryKeyedTable, sv, g.nowMillis(), rows)
	if ok || inserted != nil {
		t.Fatalf("dup-key bulk = (%v, %v), want the call failed", inserted, ok)
	}
	msg := g.db.(interface{ TakeBackendError() string }).TakeBackendError()
	if !strings.Contains(msg, "record 1") {
		t.Fatalf("rollback refusal %q, want it to name record 1 (the caller's index)", msg)
	}
	// The refusal names the record's fields deterministically: the key first.
	if !strings.Contains(msg, `path="/a"`) {
		t.Fatalf("rollback refusal %q, want the record's rendered fields (path=\"/a\")", msg)
	}
	// The table is UNCHANGED: the whole call rolled back (0 rows on the
	// fresh, empty declared table).
	if got := g.db.CountFor(entryKeyedTable, sv, g.nowMillis()); got != 0 {
		t.Fatalf("count_for after the rolled-back call = %d, want 0 (all-or-nothing)", got)
	}
	// The child still serves: a clean call after the rollback inserts fine.
	fresh := []*RowValue{{Fields: map[string]Value{"path": StringValue("/b"), "blob": StringValue("clean")}}}
	if inserted, ok := g.db.BulkInsertFor(entryKeyedTable, sv, g.nowMillis(), fresh); !ok || len(inserted) != 1 {
		t.Fatalf("post-rollback bulk = (%v, %v), want ok (the child kept serving)", inserted, ok)
	}
}

// TestSQLiteForeignBulkCrossFrame pins the cross-frame transaction
// (design-record-surface §2.3, risk register (a)): a 300-record call of
// 4 KiB rows cannot fit one 1 MiB frame, so the parent chunks it into TWO
// frames under the round-trip lock and the child holds ONE transaction across
// both. The COMMIT face: every record lands (ids dense 1..300). The ROLLBACK
// face: the same-shaped call whose LAST record dupes the FIRST record's key
// fails in the second frame — and the FIRST frame's inserts roll back with
// the call (the table is unchanged; the refusal names record 299).
func TestSQLiteForeignBulkCrossFrame(t *testing.T) {
	// The commit face: 300 records across >=2 frames, all present after.
	dbPath := t.TempDir() + "/commit.sqlite"
	g := keyedPlainSQLiteGym(t, dbPath)
	p := bindPrincipal(t, g, "student@demo.belay")
	p.Write = true
	p.ExpiresAt = time.Now().Add(time.Minute).UnixMilli()
	sv := g.scopeFromPrincipal(p)

	inserted, ok := g.db.BulkInsertFor(entryKeyedTable, sv, g.nowMillis(), bulkForeignRows(300))
	if !ok || len(inserted) != 300 {
		t.Fatalf("cross-frame bulk commit = (%d rows, %v), want 300 ok rows", len(inserted), ok)
	}
	for i, row := range inserted {
		if id, _ := row.Fields["id"].(IntValue); int64(id) != int64(i)+1 {
			t.Fatalf("row %d id = %v, want %d", i, row.Fields["id"], i+1)
		}
	}
	if got := g.db.CountFor(entryKeyedTable, sv, g.nowMillis()); got != 300 {
		t.Fatalf("count_for after the cross-frame commit = %d, want 300", got)
	}
	g.Close()

	// The rollback face: the last record dupes the first record's key, so
	// the failure fires in the SECOND frame (the first frame's ~250 inserts
	// already sit inside the open tx) — and the WHOLE call rolls back.
	dbPath = t.TempDir() + "/rollback.sqlite"
	g = keyedPlainSQLiteGym(t, dbPath)
	defer g.Close()
	p = bindPrincipal(t, g, "student@demo.belay")
	p.Write = true
	p.ExpiresAt = time.Now().Add(time.Minute).UnixMilli()
	sv = g.scopeFromPrincipal(p)

	rows := bulkForeignRows(300)
	rows[299] = &RowValue{Fields: map[string]Value{
		"path": StringValue("/k0"), // the FIRST record's key
		"blob": StringValue(strings.Repeat("y", 4000)),
	}}
	inserted, ok = g.db.BulkInsertFor(entryKeyedTable, sv, g.nowMillis(), rows)
	if ok || inserted != nil {
		t.Fatalf("cross-frame dup bulk = (%v, %v), want the call failed", inserted, ok)
	}
	msg := g.db.(interface{ TakeBackendError() string }).TakeBackendError()
	if !strings.Contains(msg, "record 299") {
		t.Fatalf("cross-frame rollback refusal %q, want it to name record 299", msg)
	}
	if got := g.db.CountFor(entryKeyedTable, sv, g.nowMillis()); got != 0 {
		t.Fatalf("count_for after the cross-frame rollback = %d, want 0 (frame 1's inserts rolled back too)", got)
	}
	// The child kept serving after the torn call: a clean single-frame call.
	fresh := []*RowValue{{Fields: map[string]Value{"path": StringValue("/clean"), "blob": StringValue("after")}}}
	if inserted, ok := g.db.BulkInsertFor(entryKeyedTable, sv, g.nowMillis(), fresh); !ok || len(inserted) != 1 {
		t.Fatalf("post-rollback bulk = (%v, %v), want ok (the child kept serving)", inserted, ok)
	}
}

// TestBulkSingleRowWireRegression pins the single-row path's byte-identity
// (risk register (c)): a marshaled single-row insert_for Request — the
// pre-arc wire — carries NO `rows`, `batch`, or `final` keys (the child
// branches on Rows == nil; the corpus's db_insert_readback.belay is the
// behavioral half of this pin), while the bulk form's Request carries all
// three. The 4-tag value codec and the framing are unchanged.
func TestBulkSingleRowWireRegression(t *testing.T) {
	scope := &dbproto.Scope{Kind: "owner", Owner: "s1", Write: true}
	single := dbproto.Request{
		Op:    dbproto.OpInsertFor,
		Table: "entry",
		Scope: scope,
		Row:   map[string]dbproto.Value{"path": dbproto.NewString("/a")},
	}
	line, err := dbproto.FrameRequest(single)
	if err != nil {
		t.Fatalf("frame single-row request: %v", err)
	}
	var m map[string]any
	if err := json.Unmarshal(line, &m); err != nil {
		t.Fatalf("decode single-row frame: %v", err)
	}
	for _, key := range []string{"rows", "batch", "final"} {
		if _, present := m[key]; present {
			t.Fatalf("single-row frame carries %q: %s (the pre-arc wire must stay byte-identical)", key, line)
		}
	}
	if _, present := m["row"]; !present {
		t.Fatalf("single-row frame lost its row: %s", line)
	}

	// The bulk form's frame carries the three keys the child dispatches on.
	bulk := dbproto.Request{
		Op:    dbproto.OpInsertFor,
		Table: "entry",
		Scope: scope,
		Batch: "b1",
		Final: true,
		Rows:  []map[string]dbproto.Value{{"path": dbproto.NewString("/a")}},
	}
	line, err = dbproto.FrameRequest(bulk)
	if err != nil {
		t.Fatalf("frame bulk request: %v", err)
	}
	m = map[string]any{}
	if err := json.Unmarshal(line, &m); err != nil {
		t.Fatalf("decode bulk frame: %v", err)
	}
	for _, key := range []string{"rows", "batch", "final"} {
		if _, present := m[key]; !present {
			t.Fatalf("bulk frame lost %q: %s", key, line)
		}
	}
}
