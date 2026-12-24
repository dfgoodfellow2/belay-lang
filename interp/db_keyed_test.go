package interp

import (
	"testing"

	"github.com/belay-lang/belay/construct"
)

// db_keyed_test.go pins the keyed family on the deterministic backend and
// through the source-program path (record-surface arc I2, design-record-
// surface §4.3/§4.4): native-atomic upsert (insert-or-REPLACE-ALL — a field
// the source drops is dropped), the keyed read, the keyed delete, and the
// scoped belt on all three (the key is a within-scope selector, never a
// cross-tenant key; the scope stays no-existence-oracle).

// keyedRowsSchemas is the keyed declared schema the keyed pins materialize:
// `rows Entry { path: String key, n: Int }` — the natural key on exactly one
// field, KeyFields composite-ready (single = length 1 today).
func keyedRowsSchemas() map[string]*construct.RowsSchema {
	return map[string]*construct.RowsSchema{
		"Entry": {
			Name:  "Entry",
			Table: "entry",
			Fields: map[string]construct.Type{
				"path": {Text: "String"},
				"n":    {Text: "Int"},
			},
			Order:     []string{"path", "n"},
			KeyFields: []string{"path"},
		},
	}
}

// entryTable is the table the declared Entry schema materializes.
const entryTable = "entry"

// TestScratchDBUpsertInsertsThenReplaces pins the sandbox upsert's TWO faces
// on the store seam: a fresh key INSERTS (stamped with the scope's identity
// and a fresh id exactly as InsertFor stamps), and a second upsert of the
// same key REPLACES ALL FIELDS — the stored fields are swapped wholesale, so
// the dropped field is gone and the identity columns stay the row's own.
// REPLACE, never merge: the record is what the source says now.
func TestScratchDBUpsertInsertsThenReplaces(t *testing.T) {
	d := NewScratchDB(1)
	d.Materialize(keyedRowsSchemas())
	sv := ScopeValue{Scope: "owner", User: "s1", Org: "sch1", Write: true}

	first, ok := d.UpsertFor(entryTable, sv, 0, &RowValue{Fields: map[string]Value{
		"path": StringValue("/a"),
		"n":    IntValue(1),
	}})
	if !ok || first == nil {
		t.Fatalf("first upsert = (%v, %v), want ok row", first, ok)
	}
	if id, _ := first.Fields["id"].(IntValue); int64(id) != ScratchRows+1 {
		t.Fatalf("first upsert id = %v, want a fresh id %d", first.Fields["id"], ScratchRows+1)
	}
	if got := first.Fields["owner"]; got != AtomValue(".s1") {
		t.Fatalf("first upsert owner = %v, want .s1 (the scope's own)", got)
	}

	// The REPLACE face: the same key WITHOUT n, WITH m — the dropped field
	// disappears; a merge would have left n silently persisting.
	second, ok := d.UpsertFor(entryTable, sv, 0, &RowValue{Fields: map[string]Value{
		"path": StringValue("/a"),
		"m":    IntValue(5),
	}})
	if !ok || second == nil {
		t.Fatalf("second upsert = (%v, %v), want ok row", second, ok)
	}
	if id, _ := second.Fields["id"].(IntValue); int64(id) != ScratchRows+1 {
		t.Fatalf("second upsert id = %v, want the SAME row (%d)", second.Fields["id"], ScratchRows+1)
	}
	if _, dropped := second.Fields["n"]; dropped {
		t.Fatalf("second upsert fields = %v, want n GONE (replace, never merge)", second.Fields)
	}
	if got := second.Fields["m"]; got != IntValue(5) {
		t.Fatalf("second upsert m = %v, want 5", got)
	}
	// Count confirms replace did not add a row (10 seeded + 1 inserted).
	if got := d.Count(entryTable); got != ScratchRows+1 {
		t.Fatalf("count after replace = %d, want %d", got, ScratchRows+1)
	}
}

// TestScratchDBUpsertScopedBelt pins the scoped-keyed-verbs rule on the
// sandbox: s2's upsert of a key that exists only on s1's row returns false —
// the key is a within-scope selector, so a foreign-org key can never be
// replaced or duplicated beside — and s1's row is untouched. s2's own key
// inserts fine.
func TestScratchDBUpsertScopedBelt(t *testing.T) {
	d := NewScratchDB(1)
	d.Materialize(keyedRowsSchemas())
	s1 := ScopeValue{Scope: "owner", User: "s1", Org: "sch1", Write: true}
	s2 := ScopeValue{Scope: "owner", User: "s2", Org: "sch1", Write: true}

	if _, ok := d.UpsertFor(entryTable, s1, 0, &RowValue{Fields: map[string]Value{
		"path": StringValue("/a"),
		"n":    IntValue(1),
	}}); !ok {
		t.Fatal("s1 upsert denied")
	}
	// The foreign owner's upsert of s1's key: denied, the row untouched.
	got, ok := d.UpsertFor(entryTable, s2, 0, &RowValue{Fields: map[string]Value{
		"path": StringValue("/a"),
		"n":    IntValue(2),
	}})
	if ok || got != nil {
		t.Fatalf("s2 upsert of s1's key = (%v, %v), want denied", got, ok)
	}
	mine, ok := d.RowForKey(entryTable, s1, 0, &RowValue{Fields: map[string]Value{
		"path": StringValue("/a"),
	}})
	if !ok || mine == nil {
		t.Fatalf("s1 row_for_key after the foreign attempt = (%v, %v), want the row surviving", mine, ok)
	}
	if got := mine.Fields["n"]; got != IntValue(1) {
		t.Fatalf("s1 row n = %v, want the original 1 (un-replaced)", got)
	}
	// s2's own key inserts fine (the belt scoped the refusal, not the table).
	if _, ok := d.UpsertFor(entryTable, s2, 0, &RowValue{Fields: map[string]Value{
		"path": StringValue("/b"),
		"n":    IntValue(9),
	}}); !ok {
		t.Fatal("s2 own-key upsert denied")
	}
}

// TestScratchDBRowForKeyAndDeleteForKeyShapes pins the keyed read's and the
// keyed delete's remaining shapes on the sandbox: a hit, an absent key (the
// same answer as an out-of-scope key — no existence oracle), a keyless table
// (the honest miss — the checker refuses the verb first; the store answers
// false, never a guessed key), a keyed delete removing exactly its row, and
// the already-gone key answering false again.
func TestScratchDBRowForKeyAndDeleteForKeyShapes(t *testing.T) {
	d := NewScratchDB(1)
	d.Materialize(keyedRowsSchemas())
	s1 := ScopeValue{Scope: "owner", User: "s1", Org: "sch1", Write: true}
	keyOf := func(path string) *RowValue {
		return &RowValue{Fields: map[string]Value{"path": StringValue(path)}}
	}
	for _, path := range []string{"/a", "/b"} {
		if _, ok := d.UpsertFor(entryTable, s1, 0, &RowValue{Fields: map[string]Value{
			"path": StringValue(path),
			"n":    IntValue(1),
		}}); !ok {
			t.Fatalf("upsert %s denied", path)
		}
	}
	// The keyed read hit.
	hit, ok := d.RowForKey(entryTable, s1, 0, keyOf("/b"))
	if !ok || hit == nil {
		t.Fatalf("row_for_key hit = (%v, %v), want the row", hit, ok)
	}
	if _, present := hit.Fields["path"]; !present {
		t.Fatalf("row_for_key fields = %v, want the record's own fields", hit.Fields)
	}
	// An ABSENT key is the same miss an out-of-scope key is.
	miss, ok := d.RowForKey(entryTable, s1, 0, keyOf("/zzz"))
	if ok || miss != nil {
		t.Fatalf("row_for_key absent key = (%v, %v), want the honest miss", miss, ok)
	}
	// A keyless table answers the honest miss (the DemoTable fixtures
	// register no key; the checker refuses the verb before the store).
	if _, ok := d.RowForKey(studentsTable, s1, 0, keyOf("/a")); ok {
		t.Fatal("keyless row_for_key answered a row, want the honest miss")
	}
	// The keyed delete removes exactly its row; the sibling survives.
	if !d.DeleteForKey(entryTable, s1, 0, keyOf("/a")) {
		t.Fatal("delete_for_key denied an in-scope key")
	}
	if _, ok := d.RowForKey(entryTable, s1, 0, keyOf("/a")); ok {
		t.Fatal("row_for_key after delete found the row, want it gone")
	}
	if _, ok := d.RowForKey(entryTable, s1, 0, keyOf("/b")); !ok {
		t.Fatal("sibling row_for_key missed, want /b surviving")
	}
	// The already-gone key deletes nothing again — the same false an
	// out-of-scope key is.
	if d.DeleteForKey(entryTable, s1, 0, keyOf("/a")) {
		t.Fatal("delete_for_key on an already-gone key answered true, want false")
	}
}

// TestUpsertForKeyViaSourceProgram pins the end-to-end keyed write through
// the sandbox tier: the keyed record constructor carries the key field, the
// upsert inserts the stamped row (fresh id, the scope's own identity), and a
// second upsert of the same key REPLACES the record IN PLACE — the id does
// not move and the count does not grow (a second insert would have been the
// duplicate-key refusal; a silent second row would have moved the id).
// (The record constructor is memberwise-strict today — all fields are
// non-nullable until the nullable flag lands — so the source-level pin shows
// replacement by the unchanged id; the dropped-field-disappears face is
// pinned where the wire row is free-form: the ScratchDB seam test above and
// both children's upsert-replace pins.)
func TestUpsertForKeyViaSourceProgram(t *testing.T) {
	src := `rows Entry {
  path: String key
  n: Int
}

role Student
scope Student(id: Int) for Student

fn main(p: Principal<Student, Write>, db: DbRead) -> Result<Row, DbError>
{
  let _ = db.upsert_for(p, Entry(path: "/a", n: 1))
  db.upsert_for(p, Entry(path: "/a", n: 5))
}
`
	res := runSource(t, src, 1, Options{})
	if res.err != nil {
		t.Fatalf("run: %v", res.err)
	}
	caseName, payload := resultOf(t, res.val)
	if caseName != "ok" {
		t.Fatalf("upsert_for = %v, want ok", res.val)
	}
	row := payload.(*RowValue)
	if got := row.Fields["n"]; got != IntValue(5) {
		t.Fatalf("replaced row n = %v, want 5 (the record is what the source says now)", got)
	}
	if got := row.Fields["owner"]; got != AtomValue(".s1") {
		t.Fatalf("replaced row owner = %v, want .s1 (the scope's own)", got)
	}
	if id, _ := row.Fields["id"].(IntValue); int64(id) != ScratchRows+1 {
		t.Fatalf("replaced row id = %v, want the SAME row (%d)", row.Fields["id"], ScratchRows+1)
	}
}

// TestUpsertForKeyReadScopeViaSourceProgram pins the read-scope denial
// through the program path: a read principal's upsert is DbError.denied, and
// nothing was written (the count stays the sandbox's seeded 10).
func TestUpsertForKeyReadScopeViaSourceProgram(t *testing.T) {
	src := `rows Entry {
  path: String key
  n: Int
}

role Student
scope Student(id: Int) for Student

fn main(p: Principal<Student>, db: DbRead) -> Result<Row, DbError>
{
  db.upsert_for(p, Entry(path: "/a", n: 1))
}
`
	res := runSource(t, src, 1, Options{})
	if res.err != nil {
		t.Fatalf("run: %v", res.err)
	}
	if caseName, _ := resultOf(t, res.val); caseName != "err" || errCase(t, res.val) != "denied" {
		t.Fatalf("read-scope upsert = %v, want DbError.denied", res.val)
	}
}

// TestRowForKeyViaSourceProgram pins the keyed READ end to end: a hit returns
// the row; a foreign-org key (another owner's row) and an absent key are the
// same DbError.denied — the scope is never an existence oracle.
func TestRowForKeyViaSourceProgram(t *testing.T) {
	src := `rows Entry {
  path: String key
  n: Int
}

role Student
scope Student(id: Int) for Student

fn main(p: Principal<Student, Write>, db: DbRead) -> Result<Row, DbError>
{
  let _ = db.upsert_for(p, Entry(path: "/a", n: 7))
  db.row_for_key(p, "/a")
}
`
	res := runSource(t, src, 1, Options{})
	if res.err != nil {
		t.Fatalf("run: %v", res.err)
	}
	caseName, payload := resultOf(t, res.val)
	if caseName != "ok" {
		t.Fatalf("row_for_key hit = %v, want ok", res.val)
	}
	row := payload.(*RowValue)
	if got := row.Fields["n"]; got != IntValue(7) {
		t.Fatalf("row_for_key n = %v, want 7", got)
	}
	if got := row.Fields["path"]; got != StringValue("/a") {
		t.Fatalf("row_for_key path = %v, want /a", got)
	}

	miss := runSource(t, `rows Entry {
  path: String key
  n: Int
}

role Student
scope Student(id: Int) for Student

fn main(p: Principal<Student>, db: DbRead) -> Result<Row, DbError>
{
  db.row_for_key(p, "/never-inserted")
}
`, 1, Options{})
	if miss.err != nil {
		t.Fatalf("run: %v", miss.err)
	}
	if caseName, _ := resultOf(t, miss.val); caseName != "err" || errCase(t, miss.val) != "denied" {
		t.Fatalf("row_for_key miss = %v, want DbError.denied (no oracle)", miss.val)
	}
}

// TestDeleteForKeyViaSourceProgram pins the keyed delete end to end: the
// keyed row is removed (exactly one row leaves the table), and the
// already-gone key answers DbError.denied — the same shape as delete_for on
// an absent id.
func TestDeleteForKeyViaSourceProgram(t *testing.T) {
	src := `rows Entry {
  path: String key
  n: Int
}

role Student
scope Student(id: Int) for Student

fn main(p: Principal<Student, Write>, db: DbRead) -> Int
{
  let _ = db.upsert_for(p, Entry(path: "/a", n: 1))
  let del = db.delete_for_key(p, "/a")
  let _ = del
  db.count_for(p)
}
`
	res := runSource(t, src, 1, Options{})
	if res.err != nil {
		t.Fatalf("run: %v", res.err)
	}
	// s1's visible rows: 4 seeded (ids 1–4) + 1 upserted − 1 deleted = 4.
	if res.val != IntValue(4) {
		t.Fatalf("count after keyed delete = %v, want 4", res.val)
	}

	// The already-gone key answers denied again.
	again := runSource(t, `rows Entry {
  path: String key
  n: Int
}

role Student
scope Student(id: Int) for Student

fn main(p: Principal<Student, Write>, db: DbRead) -> Result<Unit, DbError>
{
  let _ = db.upsert_for(p, Entry(path: "/a", n: 1))
  let _ = db.delete_for_key(p, "/a")
  db.delete_for_key(p, "/a")
}
`, 1, Options{})
	if again.err != nil {
		t.Fatalf("run: %v", again.err)
	}
	if caseName, _ := resultOf(t, again.val); caseName != "err" || errCase(t, again.val) != "denied" {
		t.Fatalf("second keyed delete = %v, want DbError.denied", again.val)
	}
}
