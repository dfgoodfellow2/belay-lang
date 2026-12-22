package check_test

import (
	"strings"
	"testing"

	belayerr "github.com/belay-lang/belay/errors"
)

// The rows-schema naming refusals (storage-generalization I2): a `rows`
// declaration IS a table, and its name is a namespace for the `Name.scoped(p)`
// mint and the `Name(...)` record constructor. Both dispatch BEFORE ordinary
// call resolution, so a colliding name is refused at check time — never
// silently shadowed.

// TestRowsFieldReservedTenancyColumn pins ruling 3: every table automatically
// carries the tenancy columns (id, owner, org, created_at), so a declared
// field with one of those names is E_ROW_RESERVED — and the diagnostic names
// the whole reserved set, so an agent repairs without reading the source.
func TestRowsFieldReservedTenancyColumn(t *testing.T) {
	for _, field := range []string{"id", "owner", "org", "created_at"} {
		t.Run(field, func(t *testing.T) {
			src := `role Student
scope Student(id: Int) for Student

rows Entry {
  name: String
  ` + field + `: String
}

fn report(p: Principal<Student>, db: DbRead) -> Int
{
  let s = Entry.scoped(p)
  let _ = s.count()
  0
}
`
			res := checkSource(t, src)
			errs := errorsWithCode(res.Errors, belayerr.ERowReserved)
			if len(errs) != 1 {
				t.Fatalf("field `%s` E_ROW_RESERVED = %d, want 1: %v", field, len(errs), res.Errors)
			}
			joined := errs[0].Msg + "\n" + strings.Join(errs[0].Hints, "\n")
			for _, want := range []string{field, "id, owner, org, created_at"} {
				if !strings.Contains(joined, want) {
					t.Errorf("diagnostic missing %q:\n%s", want, joined)
				}
			}
		})
	}
}

// TestRowsSchemaNameReservedHead pins §11.10: a schema whose NAME would shadow
// a reserved call head (`db`, a built-in verb) is E_ROW_RESERVED, because the
// mint `Name.scoped(p)` and the record constructor `Name(...)` dispatch before
// ordinary call resolution.
func TestRowsSchemaNameReservedHead(t *testing.T) {
	cases := []struct {
		name     string
		head     string
		declares string
	}{
		{"db_head", "db", ""},
		{"builtin_head", "len", ""},
		{"fn_head", "report", "fn report() -> Int\n{\n  0\n}\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			src := tc.declares + `role Student
scope Student(id: Int) for Student

rows ` + tc.head + ` {
  name: String
}

fn work(p: Principal<Student>, db: DbRead) -> Int
{
  0
}
`
			res := checkSource(t, src)
			errs := errorsWithCode(res.Errors, belayerr.ERowReserved)
			if len(errs) != 1 {
				t.Fatalf("`rows %s` E_ROW_RESERVED = %d, want 1: %v", tc.head, len(errs), res.Errors)
			}
			joined := errs[0].Msg + "\n" + strings.Join(errs[0].Hints, "\n")
			for _, want := range []string{tc.head, "rename the schema"} {
				if !strings.Contains(joined, want) {
					t.Errorf("diagnostic missing %q:\n%s", want, joined)
				}
			}
		})
	}
}

// TestRowsSchemaNameCollidesWithDeclarations pins the same §11.10 rule against
// the program's own declaration namespaces: a schema named like a declared fn,
// a declared foreign, or a declared type is E_ROW_RESERVED — the record
// constructor `Name(...)` would dispatch before the ordinary resolution of
// that declaration's call shape.
func TestRowsSchemaNameCollidesWithDeclarations(t *testing.T) {
	cases := []struct {
		name     string
		declares string
		where    string
	}{
		{"fn", "fn tally() -> Int\n{\n  0\n}\n", "a declared fn"},
		{"foreign", "foreign ping (url: String) -> Int\n", "a declared foreign"},
		{"type", "type Ledger { bal: Int }\n", "a declared type"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			src := tc.declares + `role Student
scope Student(id: Int) for Student

rows tally {
  name: String
}

fn work(p: Principal<Student>, db: DbRead) -> Int
{
  0
}
`
			// The schema name must equal the colliding declaration's name.
			src = strings.Replace(src, "rows tally {", "rows "+declName(tc.name)+" {", 1)
			res := checkSource(t, src)
			errs := errorsWithCode(res.Errors, belayerr.ERowReserved)
			if len(errs) != 1 {
				t.Fatalf("`rows %s` E_ROW_RESERVED = %d, want 1: %v", declName(tc.name), len(errs), res.Errors)
			}
			joined := errs[0].Msg + "\n" + strings.Join(errs[0].Hints, "\n")
			if !strings.Contains(joined, tc.where) {
				t.Errorf("diagnostic should name the collision (%q):\n%s", tc.where, joined)
			}
		})
	}
}

// declName maps the case label to the schema name the collision test uses.
func declName(kind string) string {
	switch kind {
	case "fn":
		return "tally"
	case "foreign":
		return "ping"
	default:
		return "Ledger"
	}
}

// TestRowsDuplicateSchemaInFileIsCollision pins the same-file duplicate: two
// `rows` declarations of one name in one file are E_COLLISION (the construct
// keeps the first declaration across files — the house rule — so the
// duplicate is only a same-file defect).
func TestRowsDuplicateSchemaInFileIsCollision(t *testing.T) {
	src := `role Student
scope Student(id: Int) for Student

rows Entry {
  name: String
}

rows Entry {
  unit: Atom
}

fn work(p: Principal<Student>, db: DbRead) -> Int
{
  0
}
`
	res := checkSource(t, src)
	errs := errorsWithCode(res.Errors, belayerr.ECollision)
	if len(errs) != 1 {
		t.Fatalf("duplicate schema E_COLLISION = %d, want 1: %v", len(errs), res.Errors)
	}
	joined := errs[0].Msg + "\n" + strings.Join(errs[0].Hints, "\n")
	if !strings.Contains(joined, "Entry") {
		t.Errorf("diagnostic should name the colliding schema `Entry`:\n%s", joined)
	}
}
