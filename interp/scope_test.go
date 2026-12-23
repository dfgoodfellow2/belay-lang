package interp

import (
	"strings"
	"testing"
)

// The M36b IDOR matrix. The seeded ownership map is fixed: s1 owns rows 1-4
// (org sch1), s2 owns 5-8 (sch1) and 9-10 (sch2); an admin sees all rows.
// Every read of another user's row must return LookupError.missing, never a
// denial, because a distinct denial would turn the scope into an existence
// oracle.

func deviceSecretForEmail(email string) string {
	for _, u := range SeededUsers() {
		if u.Email == email {
			return u.DeviceSecret
		}
	}
	return ""
}

func bindPrincipal(t *testing.T, g *Gym, email string) PrincipalValue {
	t.Helper()
	v := g.bind(email, deviceSecretForEmail(email))
	e, ok := v.(EnumValue)
	if !ok || e.Case != "ok" {
		t.Fatalf("bind %s = %v, want ok", email, v)
	}
	p, ok := e.Payload.(PrincipalValue)
	if !ok {
		t.Fatalf("bind payload = %T, want PrincipalValue", e.Payload)
	}
	return p
}

func resultOf(t *testing.T, v Value) (string, Value) {
	t.Helper()
	e, ok := v.(EnumValue)
	if !ok || e.Type != "Result" {
		t.Fatalf("value = %v, want a Result", v)
	}
	return e.Case, e.Payload
}

func errCase(t *testing.T, v Value) string {
	t.Helper()
	_, payload := resultOf(t, v)
	e, ok := payload.(EnumValue)
	if !ok {
		t.Fatalf("error payload = %T, want an enum", payload)
	}
	return e.Case
}

func TestIDORStudentCannotReadAnotherStudent(t *testing.T) {
	g := declaredSandboxGym()
	db := capOf(t, g, "DbCapability")
	s1 := bindPrincipal(t, g, "student@demo.belay")
	s2 := bindPrincipal(t, g, "other@demo.belay")

	// s1 reads its own row.
	v, err := db.Call(nil, "row_for", []Value{s1, IntValue(1)}, 1, 1)
	if err != nil {
		t.Fatalf("s1 row 1: %v", err)
	}
	if caseName, _ := resultOf(t, v); caseName != "ok" {
		t.Fatalf("s1 row 1 = %s, want ok", caseName)
	}

	// s1 reading s2's row is the SAME answer as a missing row.
	v, err = db.Call(nil, "row_for", []Value{s1, IntValue(5)}, 1, 1)
	if err != nil {
		t.Fatalf("s1 row 5: %v", err)
	}
	if caseName, _ := resultOf(t, v); caseName != "err" || errCase(t, v) != "missing" {
		t.Fatalf("s1 row 5 = %v, want LookupError.missing (anti-oracle)", v)
	}

	// s2 sees rows 5-10, not s1's row 1.
	v, _ = db.Call(nil, "count_for", []Value{s2}, 1, 1)
	if got := int64(v.(IntValue)); got != 6 {
		t.Fatalf("s2 scoped count = %d, want 6", got)
	}
}

func TestIDORTeacherOrgScope(t *testing.T) {
	g := declaredSandboxGym()
	db := capOf(t, g, "DbCapability")
	t1 := bindPrincipal(t, g, "teacher@demo.belay")
	t2 := bindPrincipal(t, g, "teacher2@demo.belay")

	// t1 (sch1) sees s2's row 5, because it is in the same org.
	v, err := db.Call(nil, "row_for", []Value{t1, IntValue(5)}, 1, 1)
	if err != nil {
		t.Fatalf("t1 row 5: %v", err)
	}
	if caseName, _ := resultOf(t, v); caseName != "ok" {
		t.Fatalf("t1 row 5 = %v, want ok", v)
	}
	// t1 does not see sch2's row 9.
	v, _ = db.Call(nil, "row_for", []Value{t1, IntValue(9)}, 1, 1)
	if caseName, _ := resultOf(t, v); caseName != "err" || errCase(t, v) != "missing" {
		t.Fatalf("t1 row 9 = %v, want missing", v)
	}
	// t2 (sch2) is the mirror image.
	v, _ = db.Call(nil, "row_for", []Value{t2, IntValue(5)}, 1, 1)
	if caseName, _ := resultOf(t, v); caseName != "err" || errCase(t, v) != "missing" {
		t.Fatalf("t2 row 5 = %v, want missing", v)
	}
	v, _ = db.Call(nil, "row_for", []Value{t2, IntValue(9)}, 1, 1)
	if caseName, _ := resultOf(t, v); caseName != "ok" {
		t.Fatalf("t2 row 9 = %v, want ok", v)
	}
}

func TestIDORAdminSeesAllRows(t *testing.T) {
	g := declaredSandboxGym()
	db := capOf(t, g, "DbCapability")
	admin := bindPrincipal(t, g, "admin@demo.belay")

	v, err := db.Call(nil, "count_for", []Value{admin}, 1, 1)
	if err != nil {
		t.Fatalf("admin count: %v", err)
	}
	if got := int64(v.(IntValue)); got != ScratchRows {
		t.Fatalf("admin scoped count = %d, want %d", got, ScratchRows)
	}
	for _, id := range []int64{1, 5, 10} {
		v, _ = db.Call(nil, "row_for", []Value{admin, IntValue(id)}, 1, 1)
		if caseName, _ := resultOf(t, v); caseName != "ok" {
			t.Fatalf("admin row %d = %v, want ok", id, v)
		}
	}
}

func TestScopedWriteRequiresTheWriteBit(t *testing.T) {
	g := declaredSandboxGym()
	db := capOf(t, g, "DbCapability")
	s1 := bindPrincipal(t, g, "student@demo.belay")

	// A read principal cannot update or delete.
	v, err := db.Call(nil, "delete_for", []Value{s1, IntValue(1)}, 1, 1)
	if err != nil {
		t.Fatalf("read-scope delete: %v", err)
	}
	if caseName, _ := resultOf(t, v); caseName != "err" || errCase(t, v) != "denied" {
		t.Fatalf("read-scope delete = %v, want DbError.denied", v)
	}

	// The write bit is the CSRF-relevant authority; a write scope may edit its
	// own rows and not another user's.
	write := s1
	write.Write = true
	row, _ := g.db.Row(studentsTable, 1)
	v, err = db.Call(nil, "update_for", []Value{write, IntValue(1), row}, 1, 1)
	if err != nil {
		t.Fatalf("write-scope update: %v", err)
	}
	if caseName, _ := resultOf(t, v); caseName != "ok" {
		t.Fatalf("write-scope update = %v, want ok", v)
	}
	v, _ = db.Call(nil, "update_for", []Value{write, IntValue(5), row}, 1, 1)
	if caseName, _ := resultOf(t, v); caseName != "err" || errCase(t, v) != "denied" {
		t.Fatalf("write-scope cross-user update = %v, want denied", v)
	}
	v, _ = db.Call(nil, "delete_for", []Value{write, IntValue(2)}, 1, 1)
	if caseName, _ := resultOf(t, v); caseName != "ok" {
		t.Fatalf("write-scope delete = %v, want ok", v)
	}
}

func TestScopeNarrowDropsWrite(t *testing.T) {
	g := declaredSandboxGym()
	write := PrincipalValue{Role: "Student", User: "s1", Write: true}
	sv := g.scopeFromPrincipal(write)
	in := &Interp{gym: g}
	v, err := in.dispatchScope(sv, "narrow", nil, 1, 1)
	if err != nil {
		t.Fatalf("narrow: %v", err)
	}
	narrowed, ok := v.(ScopeValue)
	if !ok {
		t.Fatalf("narrow = %T, want ScopeValue", v)
	}
	if narrowed.Write {
		t.Fatal("narrow did not drop the Write bit")
	}
	// A narrowed scope's write verb is denied at the runtime.
	v, _ = in.dispatchScope(narrowed, "delete", []Value{IntValue(1)}, 1, 1)
	if caseName, _ := resultOf(t, v); caseName != "err" || errCase(t, v) != "denied" {
		t.Fatalf("narrowed delete = %v, want denied", v)
	}
}

// TestScopedProgramExercisesTheDerivation is the end-to-end positive: a
// handler derives the scope once and reads only through it. Row 5 is s2's, so
// the second read is the anti-oracle miss.
func TestScopedProgramExercisesTheDerivation(t *testing.T) {
	// The table is declared first (I3): the materialized shape is the declared
	// schema's table; there is no built-in seeded table to lean on.
	src := `rows Students {
  name: String
  value: Int
}

role Student
scope Student(id: Int) for Student

fn main(p: Principal<Student>, db: DbCapability, out: PrintCapability) -> Int
{
  let s = db.scoped(p)
  let _ = out.print(s.count())
  let r = s.row(1)
  let _ = out.print(r)
  let miss = s.row(5)
  let _ = out.print(miss)
  0
}
`
	res := runSource(t, src, 1, Options{})
	if res.err != nil {
		t.Fatalf("scoped program crashed: %v", res.err)
	}
	for _, want := range []string{"4", "Result.ok(Row{", "Result.err(LookupError.missing)"} {
		if !strings.Contains(res.out, want) {
			t.Errorf("output missing %q:\n%s", want, res.out)
		}
	}
}
