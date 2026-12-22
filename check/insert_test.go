package check_test

import (
	"strings"
	"testing"

	belayerr "github.com/belay-lang/belay/errors"
)

// The checked insert path (the onboarding db-insert gap closed): a row record
// literal is validated against the declared `rows` schema, a read scope is
// refused at check time, and the Principal parity of the `_for` spelling is
// held to the same rule as every other scoped verb.

// insertSchema is the minimal schema every positive/negative insert test uses.
const insertSchema = `rows Notes {
  title: String
  body: String
}
`

// TestInsertRowRecordChecksClean is the positive control: a write principal's
// scoped insert of a schema-valid record literal is green, on both the
// `_for` one-shot and the table-scoped handle receiver (`Notes.scoped(p)`
// mints the write view `DbTable<Notes, Student, Write>`).
func TestInsertRowRecordChecksClean(t *testing.T) {
	src := insertSchema + `role Student
scope Student(id: Int) for Student

fn edit(p: Principal<Student, Write>, db: DbRead) -> Result<Row, DbError>
{
  let s = Notes.scoped(p)
  let a: Result<Row, DbError> = db.insert_for(p, Notes(title: "hi", body: "there"))
  let b: Result<Row, DbError> = s.insert(Notes(title: "yo", body: "again"))
  let _ = a
  b
}
`
	if res := checkSource(t, src); len(res.Errors) != 0 {
		t.Fatalf("insert surface errors = %v, want none", res.Errors)
	}
}

// TestInsertRowRecordUnknownFieldIsAggField pins the schema mismatch: a field
// the `rows` schema does not declare is E_AGG_FIELD (the checkAggSchema
// diagnostic reused for the row record), naming the misspelled field.
func TestInsertRowRecordUnknownFieldIsAggField(t *testing.T) {
	src := insertSchema + `role Student
scope Student(id: Int) for Student

fn edit(p: Principal<Student, Write>, db: DbRead) -> Result<Row, DbError>
{
  db.insert_for(p, Notes(titel: "hi", body: "there"))
}
`
	res := checkSource(t, src)
	errs := errorsWithCode(res.Errors, belayerr.EAggField)
	if len(errs) != 1 {
		t.Fatalf("E_AGG_FIELD = %d, want 1: %v", len(errs), res.Errors)
	}
	if !strings.Contains(errs[0].Msg, "titel") {
		t.Errorf("diagnostic should name the field `titel`: %s", errs[0].Msg)
	}
}

// TestInsertRowRecordMissingFieldIsConstruction pins the memberwise rule: a
// record that omits a declared field is E_CONSTRUCTION, exactly like a struct.
func TestInsertRowRecordMissingFieldIsConstruction(t *testing.T) {
	src := insertSchema + `role Student
scope Student(id: Int) for Student

fn edit(p: Principal<Student, Write>, db: DbRead) -> Result<Row, DbError>
{
  db.insert_for(p, Notes(title: "hi"))
}
`
	res := checkSource(t, src)
	errs := errorsWithCode(res.Errors, belayerr.EType)
	if len(errs) != 1 {
		t.Fatalf("missing-field E_TYPE = %d, want 1: %v", len(errs), res.Errors)
	}
	if !strings.Contains(errs[0].Msg, "body") {
		t.Errorf("diagnostic should name the missing field `body`: %s", errs[0].Msg)
	}
}

// TestInsertForReadScopeRefused pins the R6 write bit: a read-only principal's
// `insert_for` is E_SCOPE naming the write authority.
func TestInsertForReadScopeRefused(t *testing.T) {
	src := insertSchema + `role Student
scope Student(id: Int) for Student

fn edit(p: Principal<Student>, db: DbRead) -> Int
{
  let _ = db.insert_for(p, Notes(title: "hi", body: "there"))
  0
}
`
	res := checkSource(t, src)
	errs := errorsWithCode(res.Errors, belayerr.EScope)
	found := false
	for _, e := range errs {
		if strings.Contains(e.Msg, "needs write authority") {
			found = true
		}
	}
	if !found {
		t.Fatalf("read-scope insert_for should refuse with the R6 write-bit message; errors = %v", res.Errors)
	}
}

// TestInsertWithoutRowsSchemaRefused pins the check-time refusal when no `rows`
// declaration exists: the record cannot be validated, so the call is refused
// rather than left dynamic.
func TestInsertWithoutRowsSchemaRefused(t *testing.T) {
	src := `role Student
scope Student(id: Int) for Student

fn edit(p: Principal<Student, Write>, db: DbRead) -> Int
{
  let _ = db.insert_for(p, Notes(title: "hi"))
  0
}
`
	res := checkSource(t, src)
	errs := errorsWithCode(res.Errors, belayerr.EScope)
	found := false
	for _, e := range errs {
		if strings.Contains(e.Msg, "no rows schema") {
			found = true
		}
	}
	if !found {
		t.Fatalf("insert without a rows schema should be refused at check time; errors = %v", res.Errors)
	}
}

// TestInsertForRequiresPrincipal pins the Principal parity: a non-Principal
// first argument is the same E_SCOPE refusal every other `_for` verb emits.
func TestInsertForRequiresPrincipal(t *testing.T) {
	src := insertSchema + `role Student
scope Student(id: Int) for Student

fn edit(p: Principal<Student, Write>, db: DbRead) -> Int
{
  let _ = db.insert_for(1, Notes(title: "hi", body: "there"))
  0
}
`
	res := checkSource(t, src)
	errs := errorsWithCode(res.Errors, belayerr.EScope)
	found := false
	for _, e := range errs {
		if strings.Contains(e.Msg, "requires a Principal") {
			found = true
		}
	}
	if !found {
		t.Fatalf("insert_for with a non-Principal first arg should refuse; errors = %v", res.Errors)
	}
}
