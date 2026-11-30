package check_test

import (
	"strings"
	"testing"

	belayerr "github.com/belay-lang/belay/errors"
)

// This file is M40 batch 4: the declared-position escape and the recursive
// "clean input" walk. Before this batch a `DbScope` could be named in a record
// field (directly or inside `List<...>`) or carried as an enum payload: a
// declared type is storage, so the value could outlive the request that derived
// it. The record-field and enum doors are closed here, matching the return and
// spawn doors from batch 1. The same batch makes `public_write` clean-input
// recursive, so a `List<String>` or a record with an untainted String field is
// as untrusted as a bare `String`.

// m40ScopePreamble is the role/scope prefix every declared-position case shares.
const m40ScopePreamble = `role Student
scope Student(id: Int) for Student

`

// TestM40ScopeDeclaredPositionsAreRejected pins the three storage positions a
// scope may not occupy: a record field, the same field nested in a generic
// (`List<DbScope<Student>>`), and an enum payload. Each is E_SCOPE, and the
// diagnostic names the derivation-inside-use repair.
func TestM40ScopeDeclaredPositionsAreRejected(t *testing.T) {
	cases := []struct {
		name string
		decl string
		want string
	}{
		{
			name: "record field",
			decl: `type Holder {
  name: String
  s: DbScope<Student>
}

`,
			want: "a record is storage",
		},
		{
			name: "nested generic field",
			decl: `type Nest {
  scopes: List<DbScope<Student>>
}

`,
			want: "a record is storage",
		},
		{
			name: "enum payload",
			decl: `enum Carried {
  none
  held(s: DbScope<Student>)
}

`,
			want: "enum payload",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			src := m40ScopePreamble + tc.decl + `fn main(p: Principal<Student>, db: DbRead) -> Int
{
  let s = db.scoped(p)
  s.count()
}
`
			res := checkSource(t, src)
			errs := errorsWithCode(res.Errors, belayerr.EScope)
			if len(errs) != 1 {
				t.Fatalf("%s E_SCOPE = %d, want 1: %v", tc.name, len(errs), res.Errors)
			}
			joined := errs[0].Msg + "\n" + strings.Join(errs[0].Hints, "\n")
			for _, want := range []string{tc.want, "DbScope", "db.scoped(p)"} {
				if !strings.Contains(joined, want) {
					t.Errorf("%s diagnostic missing %q:\n%s", tc.name, want, joined)
				}
			}
		})
	}
}

// TestM40ScopeCleanNestedRecord is the positive control for storage: a record
// that nests another declared record is legal as long as neither carries a
// scope. The walk follows named fields without over-rejecting ordinary data.
func TestM40ScopeCleanNestedRecord(t *testing.T) {
	src := `type Inner {
  n: Int
  label: String
}

type Outer {
  inner: Inner
  extra: String
}

fn sum(o: Outer) -> Int
{
  o.inner.n
}
`
	if res := checkSource(t, src); len(res.Errors) != 0 {
		t.Fatalf("clean nested record errors = %v, want none", res.Errors)
	}
}

// TestM40PublicWriteCompositeIsRecursive pins the recursive clean-input walk:
// a route that accepts `List<String>`, or a declared record whose field is an
// untainted `String`, is E_SESSION just like a bare `String`. The recovery is to
// mark the leaves `Tainted<String>`.
func TestM40PublicWriteCompositeIsRecursive(t *testing.T) {
	rejects := []struct {
		name string
		src  string
	}{
		{
			name: "clean list",
			src: `route POST /signup public_write
  (emails: List<String>, identity: IdentityCapability, id: Int) -> Int
  requires at_most(10, id)
{
  0
}
`,
		},
		{
			name: "clean record field",
			src: `type Signup {
  email: String
  nick: String
}

route POST /signup public_write
  (signup: Signup, identity: IdentityCapability, id: Int) -> Int
  requires at_most(10, id)
{
  0
}
`,
		},
	}
	for _, tc := range rejects {
		t.Run(tc.name, func(t *testing.T) {
			res := checkSource(t, tc.src)
			if errs := errorsWithCode(res.Errors, belayerr.ESession); len(errs) != 1 {
				t.Fatalf("%s E_SESSION = %d, want 1: %v", tc.name, len(errs), res.Errors)
			}
		})
	}

	// Positive control: the composite over `Tainted<String>` leaves is honest.
	clean := checkSource(t, `type Signup {
  email: Tainted<String>
  nick: Tainted<String>
}

route POST /signup public_write
  (emails: List<Tainted<String>>, signup: Signup, identity: IdentityCapability, id: Int) -> Int
  requires at_most(10, id)
{
  0
}
`)
	if len(clean.Errors) != 0 {
		t.Fatalf("tainted composite errors = %v, want none", clean.Errors)
	}
}

// TestM40ScopeRowKeyMatchesDeclaredType pins the key check: `s.row(1)` is clean
// when the scope declares `id: Int`, and the binding is a proper
// `Result<Row, LookupError>` (returned, not coerced). A mismatch names the
// declared key type in E_SCOPE.
func TestM40ScopeRowKeyMatchesDeclaredType(t *testing.T) {
	clean := checkSource(t, m40ScopePreamble+`fn first(p: Principal<Student>, db: DbRead) -> Result<Row, LookupError>
{
  let s = db.scoped(p)
  s.row(1)
}
`)
	if len(clean.Errors) != 0 {
		t.Fatalf("s.row(1) errors = %v, want none", clean.Errors)
	}

	mismatch := checkSource(t, m40ScopePreamble+`fn first(p: Principal<Student>, db: DbRead) -> Result<Row, LookupError>
{
  let s = db.scoped(p)
  s.row("x")
}
`)
	errs := errorsWithCode(mismatch.Errors, belayerr.EScope)
	if len(errs) != 1 {
		t.Fatalf("key mismatch E_SCOPE = %d, want 1: %v", len(errs), mismatch.Errors)
	}
	if !strings.Contains(errs[0].Msg, "Int") {
		t.Errorf("message should name the declared key type `Int`: %q", errs[0].Msg)
	}
	if !strings.Contains(errs[0].Msg, "String") {
		t.Errorf("message should name the offending argument type: %q", errs[0].Msg)
	}
}
