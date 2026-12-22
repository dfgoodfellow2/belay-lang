package check_test

import (
	"strings"
	"testing"

	belayerr "github.com/belay-lang/belay/errors"
)

// The table-scoped handle's typing rules (storage-generalization I2):
// `Notes.scoped(p)` mints `DbTable<T, S>` — a handle DISTINCT from the
// table-unbound `DbScope<S>` — and the write view spells `DbTable<T, S,
// Write>`. The handle is request-scoped like every sealed db authority, so it
// cannot be a return type.

// TestTableScopedMintTypesDbTable pins the mint's result shape: the read
// principal mints `DbTable<Entry, Student>` and the write principal mints the
// write view `DbTable<Entry, Student, Write>`.
func TestTableScopedMintTypesDbTable(t *testing.T) {
	t.Run("read_view", func(t *testing.T) {
		src := rowsSchema + `role Student
scope Student(id: Int) for Student

fn report(p: Principal<Student>, db: DbRead) -> Int
{
  let s: DbTable<Entry, Student> = Entry.scoped(p)
  let _ = s.count()
  0
}
`
		if res := checkSource(t, src); len(res.Errors) != 0 {
			t.Fatalf("`Entry.scoped(p)` should mint `DbTable<Entry, Student>`; errors = %v", res.Errors)
		}
	})
	t.Run("write_view", func(t *testing.T) {
		src := rowsSchema + `role Student
scope Student(id: Int) for Student

fn edit(p: Principal<Student, Write>, db: DbRead) -> Int
{
  let s: DbTable<Entry, Student, Write> = Entry.scoped(p)
  let _ = s.count()
  0
}
`
		if res := checkSource(t, src); len(res.Errors) != 0 {
			t.Fatalf("a write principal should mint `DbTable<Entry, Student, Write>`; errors = %v", res.Errors)
		}
	})
}

// TestTableWriteViewMessageSpellsDbTable pins the read-only handle's refusal
// spelling: a mutating verb on a `DbTable<T, S>` names the write view it needs
// as `DbTable<T, S, Write>` — never the table-unbound `DbScope<S, Write>`.
func TestTableWriteViewMessageSpellsDbTable(t *testing.T) {
	for _, call := range []string{`s.update(1, Notes(name: "x", value: 0, unit: .u))`, `s.insert(Notes(name: "x", value: 0, unit: .u))`, `s.delete(1)`} {
		t.Run(strings.Split(call, "(")[0], func(t *testing.T) {
			src := rowsSchema + `role Student
scope Student(id: Int) for Student

fn edit(p: Principal<Student>, db: DbRead) -> Int
{
  let s = Entry.scoped(p)
  let _ = ` + call + `
  0
}
`
			res := checkSource(t, src)
			errs := errorsWithCode(res.Errors, belayerr.EScope)
			if len(errs) == 0 {
				t.Fatalf("read-only handle %s should refuse; errors = %v", call, res.Errors)
			}
			joined := errs[0].Msg + "\n" + strings.Join(errs[0].Hints, "\n")
			if !strings.Contains(joined, "DbTable<Entry, Student, Write>") {
				t.Errorf("diagnostic should spell the write view `DbTable<Entry, Student, Write>`:\n%s", joined)
			}
		})
	}
}

// TestTableNarrowDropsOnlyTheWriteBit pins R6 rule 3 on the handle: `narrow`
// returns the same handle with the table and the scope unchanged, only the
// Write bit dropped — `DbTable<Entry, Student, Write>` narrows to
// `DbTable<Entry, Student>`.
func TestTableNarrowDropsOnlyTheWriteBit(t *testing.T) {
	src := rowsSchema + `role Student
scope Student(id: Int) for Student

fn edit(p: Principal<Student, Write>, db: DbRead) -> Int
{
  let w: DbTable<Entry, Student, Write> = Entry.scoped(p)
  let r: DbTable<Entry, Student> = w.narrow()
  let _ = r.count()
  0
}
`
	if res := checkSource(t, src); len(res.Errors) != 0 {
		t.Fatalf("`narrow` on the write handle should type as `DbTable<Entry, Student>`; errors = %v", res.Errors)
	}
}

// TestDbTableReturnIsRefused pins the checkScopeEscape rule for the handle: a
// `DbTable` in return position is E_SCOPE (R6 rule 5) — the handle is
// request-scoped and would outlive the request that derived it.
func TestDbTableReturnIsRefused(t *testing.T) {
	src := rowsSchema + `role Student
scope Student(id: Int) for Student

fn leak(p: Principal<Student>, db: DbRead) -> DbTable<Entry, Student>
{
  Entry.scoped(p)
}
`
	res := checkSource(t, src)
	errs := errorsWithCode(res.Errors, belayerr.EScope)
	found := false
	for _, e := range errs {
		if strings.Contains(e.Msg, "DbTable") && strings.Contains(e.Msg, "return type") {
			found = true
		}
	}
	if !found {
		t.Fatalf("DbTable return should be refused with the R6-rule-5 escape message; errors = %v", res.Errors)
	}
}
