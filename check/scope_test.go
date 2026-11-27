package check_test

import (
	"strings"
	"testing"

	"github.com/belay-lang/belay/check"
	belayerr "github.com/belay-lang/belay/errors"
)

// TestR5UnscopedQueryIsRejected pins the IDOR closure at the type level: a
// declaration with a Principal may not call the raw row verbs. The repair is
// the scoped surface, and the diagnostic carries both shapes.
func TestR5UnscopedQueryIsRejected(t *testing.T) {
	src := `role Student
scope Student(id: Int) for Student

fn peek(p: Principal<Student>, db: DbRead) -> Int
{
  db.count()
}
`
	res := checkSource(t, src)
	errs := errorsWithCode(res.Errors, belayerr.EScope)
	if len(errs) != 1 {
		t.Fatalf("E_SCOPE = %d, want 1: %v", len(errs), res.Errors)
	}
	joined := errs[0].Msg + "\n" + strings.Join(errs[0].Hints, "\n")
	for _, want := range []string{"scoped(p)", "count_for", "scope: Student", "R5"} {
		if !strings.Contains(joined, want) {
			t.Errorf("diagnostic missing %q:\n%s", want, joined)
		}
	}
}

// TestScopedSurfaceChecksClean is the positive control: deriving a scope and
// using only its verbs is the legal shape.
func TestScopedSurfaceChecksClean(t *testing.T) {
	src := `role Student
scope Student(id: Int) for Student

fn peek(p: Principal<Student>, db: DbRead) -> Int
{
  let s = db.scoped(p)
  s.count()
}

fn one(p: Principal<Student>, db: DbRead) -> Int
{
  db.count_for(p)
}
`
	if res := checkSource(t, src); len(res.Errors) != 0 {
		t.Fatalf("scoped surface errors = %v, want none", res.Errors)
	}
}

// TestR6ScopeWideningIsRejected pins rule 2: a DbScope never widens into a raw
// authority through a let annotation, a return, or a call argument.
func TestR6ScopeWideningIsRejected(t *testing.T) {
	src := `role Student
scope Student(id: Int) for Student

fn leak(p: Principal<Student>, db: DbRead) -> Int
{
  let s: DbRead = db.scoped(p)
  0
}
`
	res := checkSource(t, src)
	if errs := errorsWithCode(res.Errors, belayerr.EScope); len(errs) != 1 {
		t.Fatalf("widening E_SCOPE = %d, want 1: %v", len(errs), res.Errors)
	}
}

// TestR6ScopeReturnIsRejected pins rule 5: a scope is request-scoped and may
// not outlive the handler as a return value.
func TestR6ScopeReturnIsRejected(t *testing.T) {
	src := `role Student
scope Student(id: Int) for Student

fn leak(p: Principal<Student>, db: DbRead) -> DbScope<Student>
{
  db.scoped(p)
}
`
	res := checkSource(t, src)
	if errs := errorsWithCode(res.Errors, belayerr.EScope); len(errs) != 1 {
		t.Fatalf("scope return E_SCOPE = %d, want 1: %v", len(errs), res.Errors)
	}
}

// TestR6ReadScopeRefusesWrite pins the write bit: an update on a read scope is
// E_SCOPE; the repair is a `Principal<R, Write>`.
func TestR6ReadScopeRefusesWrite(t *testing.T) {
	src := `role Student
scope Student(id: Int) for Student

fn edit(p: Principal<Student>, db: DbRead) -> Int
{
  let s = db.scoped(p)
  let _ = s.delete(1)
  0
}
`
	res := checkSource(t, src)
	errs := errorsWithCode(res.Errors, belayerr.EScope)
	if len(errs) != 1 {
		t.Fatalf("read-scope write E_SCOPE = %d, want 1: %v", len(errs), res.Errors)
	}
	if !strings.Contains(strings.Join(errs[0].Hints, "\n"), "Write") {
		t.Errorf("hints should name the write bit: %v", errs[0].Hints)
	}
}

// TestScopeDeclarationsAreValidated pins the M36b declaration checks M36a
// deferred: the `for` role must exist and a role has one scope.
func TestScopeDeclarationsAreValidated(t *testing.T) {
	undeclared := checkSource(t, `scope Student(id: Int) for Ghost
`)
	if errs := errorsWithCode(undeclared.Errors, belayerr.EType); len(errs) != 1 {
		t.Fatalf("undeclared scope role = %v, want one E_TYPE", undeclared.Errors)
	}

	duplicate := checkSource(t, `role Student
scope One(id: Int) for Student
scope Two(id: Int) for Student
`)
	if errs := errorsWithCode(duplicate.Errors, belayerr.EType); len(errs) != 1 {
		t.Fatalf("duplicate role scope = %v, want one E_TYPE", duplicate.Errors)
	}

	unknown := checkSource(t, `role Student
fn f(s: DbScope<Ghost>) -> Int
{
  0
}
`)
	if errs := errorsWithCode(unknown.Errors, belayerr.EType); len(errs) != 1 {
		t.Fatalf("undeclared scope argument = %v, want one E_TYPE", unknown.Errors)
	}
}

// TestSealedArgumentsAreValidated pins the M36b sealed heads: bare DbScope, a
// bad Session state, a bad Principal marker, and bare Read/Write are E_TYPE.
func TestSealedArgumentsAreValidated(t *testing.T) {
	cases := []string{
		`fn f(s: DbScope) -> Int
{
  0
}
`,
		`role Student
fn f(s: Session<Ghost>) -> Int
{
  0
}
`,
		`role Student
fn f(p: Principal<Student, Bogus>) -> Int
{
  0
}
`,
		`role Student
fn f(p: Read) -> Int
{
  0
}
`,
	}
	for _, src := range cases {
		res := checkSource(t, src)
		if errs := errorsWithCode(res.Errors, belayerr.EType); len(errs) != 1 {
			t.Fatalf("sealed arg case %q = %v, want one E_TYPE", src, res.Errors)
		}
	}
}

// TestWritePrincipalAndScopeCheckClean is the positive control for the write
// half: `Principal<R, Write>` derives a write scope.
func TestWritePrincipalAndScopeCheckClean(t *testing.T) {
	src := `role Student
scope Student(id: Int) for Student

fn edit(p: Principal<Student, Write>, db: DbRead) -> Int
{
  let s = db.scoped(p)
  let _ = s.delete(1)
  0
}
`
	if res := checkSource(t, src); len(res.Errors) != 0 {
		t.Fatalf("write scope errors = %v, want none", res.Errors)
	}
}

// TestCheckScopeWidenDirect pins the exported check helper's rule numbers for
// a call-argument flow that the annotation path does not exercise.
func TestCheckScopeWidenDirect(t *testing.T) {
	// A scope passed where a raw capability is required: the project pass
	// reports E_SCOPE (R6 rule 2). This is the cross-declaration shape.
	sources := []check.Source{
		{Name: "a.belay", Src: []byte(`role Student
scope Student(id: Int) for Student

fn needs(db: DbRead) -> Int
{
  db.count()
}
`)},
		{Name: "b.belay", Src: []byte(`role Student
scope Student(id: Int) for Student

fn leak(p: Principal<Student>, db: DbRead) -> Int
{
  let s: DbScope<Student> = db.scoped(p)
  needs(s)
}
`)},
	}
	p := check.LoadProject(sources)
	if errs := errorsWithCode(p.AllErrors(), belayerr.EScope); len(errs) == 0 {
		t.Fatalf("scope-to-authority call = %v, want E_SCOPE", p.AllErrors())
	}
}
