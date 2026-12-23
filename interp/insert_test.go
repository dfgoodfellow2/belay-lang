package interp

import (
	"testing"
)

// The checked insert path's runtime half: `db.insert_for` (and the scope's
// `insert`) stamp the identity columns from the scope — owner, org, and a
// fresh id — never from the request, so an inserted row is always the scope's
// own. A read scope is denied at the store seam.

// TestScopedInsertStampsIdentityAndRowsForSeesIt pins the store seam directly:
// a read principal is denied, a write principal's insert returns the stamped
// row with a fresh id, and rows_for sees it.
func TestScopedInsertStampsIdentityAndRowsForSeesIt(t *testing.T) {
	g := declaredSandboxGym()
	db := capOf(t, g, "DbCapability")
	s1 := bindPrincipal(t, g, "student@demo.belay")

	row := &RowValue{Fields: map[string]Value{
		"name":  StringValue("new"),
		"value": IntValue(42),
	}}

	// A read principal cannot insert.
	v, err := db.Call(nil, "insert_for", []Value{s1, row}, 1, 1)
	if err != nil {
		t.Fatalf("read-scope insert: %v", err)
	}
	if caseName, _ := resultOf(t, v); caseName != "err" || errCase(t, v) != "denied" {
		t.Fatalf("read-scope insert = %v, want DbError.denied", v)
	}

	// The write bit permits the insert; the returned row is the stamped copy.
	write := s1
	write.Write = true
	sv := g.scopeFromPrincipal(write)
	v, err = db.Call(nil, "insert_for", []Value{write, row}, 1, 1)
	if err != nil {
		t.Fatalf("write-scope insert: %v", err)
	}
	caseName, payload := resultOf(t, v)
	if caseName != "ok" {
		t.Fatalf("write-scope insert = %v, want ok", v)
	}
	inserted := payload.(*RowValue)
	if got := inserted.Fields["owner"]; got != AtomValue("."+sv.User) {
		t.Fatalf("inserted owner = %v, want .%s", got, sv.User)
	}
	if got := inserted.Fields["org"]; got != AtomValue("."+sv.Org) {
		t.Fatalf("inserted org = %v, want .%s", got, sv.Org)
	}
	if id, ok := inserted.Fields["id"].(IntValue); !ok || int64(id) != ScratchRows+1 {
		t.Fatalf("inserted id = %v, want %d", inserted.Fields["id"], ScratchRows+1)
	}
	if got := inserted.Fields["name"]; got != StringValue("new") {
		t.Fatalf("inserted name = %v, want new", got)
	}

	// rows_for sees the inserted row (the fresh id is the scope's own).
	v, err = db.Call(nil, "rows_for", []Value{s1}, 1, 1)
	if err != nil {
		t.Fatalf("rows_for: %v", err)
	}
	rows := v.(ListValue)
	if len(rows) != 5 {
		t.Fatalf("s1 rows_for after insert = %d rows, want 5 (4 seeded + 1 inserted)", len(rows))
	}
	last := rows[len(rows)-1].(*RowValue)
	if id, ok := last.Fields["id"].(IntValue); !ok || int64(id) != ScratchRows+1 {
		t.Fatalf("last row id = %v, want %d", last.Fields["id"], ScratchRows+1)
	}
}

// TestInsertViaSourceProgram pins the end-to-end path: a declared `rows`
// schema, a Row literal through evalRowsConstruction, and a scoped insert that
// count_for then sees (4 seeded + 1 inserted).
func TestInsertViaSourceProgram(t *testing.T) {
	src := `rows Notes {
  title: String
}

role Student
scope Student(id: Int) for Student

fn main(p: Principal<Student, Write>, db: DbRead) -> Int
{
  let _ = db.insert_for(p, Notes(title: "hi"))
  db.count_for(p)
}
`
	res := runSource(t, src, 1, Options{})
	if res.err != nil {
		t.Fatalf("run: %v", res.err)
	}
	if res.val != IntValue(5) {
		t.Fatalf("count_for after insert = %v, want 5 (4 seeded + 1 inserted)", res.val)
	}
}

// TestInsertReadScopeViaSourceProgram pins the read-scope denial through the
// program path: the store refuses a read principal's insert as DbError.denied.
func TestInsertReadScopeViaSourceProgram(t *testing.T) {
	src := `rows Notes {
  title: String
}

role Student
scope Student(id: Int) for Student

fn main(p: Principal<Student>, db: DbRead) -> Result<Row, DbError>
{
  db.insert_for(p, Notes(title: "hi"))
}
`
	res := runSource(t, src, 1, Options{})
	if res.err != nil {
		t.Fatalf("run: %v", res.err)
	}
	if caseName, _ := resultOf(t, res.val); caseName != "err" || errCase(t, res.val) != "denied" {
		t.Fatalf("read-scope insert = %v, want DbError.denied", res.val)
	}
}
