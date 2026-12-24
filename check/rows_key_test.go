package check_test

import (
	"strings"
	"testing"

	belayerr "github.com/belay-lang/belay/errors"
)

// The natural-key marker's checker face (record-surface arc I1,
// design-record-surface §4.1): `field: Type key` on a rows schema declares
// the table's natural key. The checker is the marker's authority — at most
// one key per schema, never on a Secret field (the key is the record's PUBLIC
// identity), and never outside a rows schema (on a `type` or `body` field it
// has no meaning). The metadata carries `KeyFields` composite-ready from day
// one, so a later composite key is a validation relaxation, never a plumbing
// change.

// keyedEntrySrc renders a minimal keyed-schema program around one schema
// body, so every case in this file checks the SAME shape: a rows schema, a
// role/scope pair, and one route-surface fn that exercises the schema's
// record constructor.
func keyedEntrySrc(schemaBody string) string {
	return schemaBody + `
role Student
scope Student(id: Int) for Student

fn work(p: Principal<Student>, db: DbRead) -> Int
{
  let s = Entry.scoped(p)
  let _ = s.count()
  0
}
`
}

// TestRowsKeySingleAccepted pins the positive face: exactly one `key` field
// on a rows schema checks clean — the marker changes no admission rule for
// the record constructor, and the checker emits no error for it.
func TestRowsKeySingleAccepted(t *testing.T) {
	res := checkSource(t, keyedEntrySrc(`rows Entry {
  path: String key
  title: String
}
`))
	if len(res.Errors) != 0 {
		t.Fatalf("single-key schema errors = %v, want none", res.Errors)
	}
}

// TestRowsKeyTwoKeysRefused pins the one-key rule: a second `key` field in
// one rows schema is E_ROW_KEY — a table's natural key is exactly one field
// today; the metadata is composite-ready, so a later composite key is a
// relaxation of THIS refusal, not a second marker. The diagnostic names the
// already-declared key, so an agent repairs without reading the source.
func TestRowsKeyTwoKeysRefused(t *testing.T) {
	res := checkSource(t, keyedEntrySrc(`rows Entry {
  path: String key
  title: String
  n: Int key
}
`))
	errs := errorsWithCode(res.Errors, belayerr.ERowKey)
	if len(errs) != 1 {
		t.Fatalf("E_ROW_KEY count = %d, want 1; errors: %v", len(errs), res.Errors)
	}
	joined := errs[0].Msg + "\n" + strings.Join(errs[0].Hints, "\n")
	for _, want := range []string{"`path`", "exactly one", "n"} {
		if !strings.Contains(joined, want) {
			t.Errorf("E_ROW_KEY diagnostic missing %q:\n%s", want, joined)
		}
	}
}

// TestRowsKeyOnSecretRefused pins the secrecy face: a `key` marker on a
// Secret<String> field is E_ROW_KEY — a secret key is a contradiction, the
// key is the record's public identity the belt reads. The hint names the
// repair (plain scalar key, the secret in its own Secret field).
func TestRowsKeyOnSecretRefused(t *testing.T) {
	res := checkSource(t, keyedEntrySrc(`rows Credentials {
  label: String
  password: Secret<String> key
}
`))
	errs := errorsWithCode(res.Errors, belayerr.ERowKey)
	if len(errs) != 1 {
		t.Fatalf("E_ROW_KEY count = %d, want 1; errors: %v", len(errs), res.Errors)
	}
	joined := errs[0].Msg + "\n" + strings.Join(errs[0].Hints, "\n")
	for _, want := range []string{"Secret<String>", "public identity"} {
		if !strings.Contains(joined, want) {
			t.Errorf("E_ROW_KEY diagnostic missing %q:\n%s", want, joined)
		}
	}
}

// TestRowsKeyOutsideRowsRefused pins the surface rule: the marker is a
// rows-schema surface. On a `type` field and on a `body` field it has no
// meaning — both are E_ROW_KEY naming the schema that carries the stray
// marker.
func TestRowsKeyOutsideRowsRefused(t *testing.T) {
	t.Run("type_field", func(t *testing.T) {
		res := checkSource(t, `type Holder {
  path: String key
}

role Student
scope Student(id: Int) for Student

fn work(p: Principal<Student>) -> Int
{
  0
}
`)
		errs := errorsWithCode(res.Errors, belayerr.ERowKey)
		if len(errs) != 1 {
			t.Fatalf("E_ROW_KEY count = %d, want 1; errors: %v", len(errs), res.Errors)
		}
		if !strings.Contains(errs[0].Msg, "Holder") || !strings.Contains(errs[0].Msg, "`path`") {
			t.Errorf("E_ROW_KEY message = %q, want the type schema and field named", errs[0].Msg)
		}
	})
	t.Run("body_field", func(t *testing.T) {
		res := checkSource(t, `body Claim {
  path: String key
  value: Int
}

role Student
scope Student(id: Int) for Student

route POST /work (p: Principal<Student>) body Claim -> Int
{
  0
}
`)
		errs := errorsWithCode(res.Errors, belayerr.ERowKey)
		if len(errs) != 1 {
			t.Fatalf("E_ROW_KEY count = %d, want 1; errors: %v", len(errs), res.Errors)
		}
		if !strings.Contains(errs[0].Msg, "Claim") || !strings.Contains(errs[0].Msg, "`path`") {
			t.Errorf("E_ROW_KEY message = %q, want the body schema and field named", errs[0].Msg)
		}
	})
}

// TestKeyedVerbsOnKeylessTableRefused pins the keyed verbs' keyless gate
// (record-surface arc I2, design-record-surface §4.3): `db.upsert_for`,
// `db.row_for_key`, and `db.delete_for_key` on a table that declares no
// `key` field are E_TYPE naming the verb and the schema — a keyless table
// has nothing to conflict on or select by, so the refusal is AT CHECK and
// there is no silent plain-insert fallback. The diagnostic's hint names the
// repair (mark the natural key), not a verb switch.
func TestKeyedVerbsOnKeylessTableRefused(t *testing.T) {
	keyless := `rows Entry {
  path: String
  n: Int
}

role Student
scope Student(id: Int) for Student
`
	for _, tc := range []struct {
		verb string
		ret  string
		call string
	}{
		{"upsert_for", "Result<Row, DbError>", `db.upsert_for(p, Entry(path: "/a", n: 1))`},
		{"row_for_key", "Result<Row, DbError>", `db.row_for_key(p, "/a")`},
		{"delete_for_key", "Result<Unit, DbError>", `db.delete_for_key(p, "/a")`},
	} {
		t.Run(tc.verb, func(t *testing.T) {
			src := keyless + `
fn work(p: Principal<Student, Write>, db: DbRead) -> ` + tc.ret + `
{
  ` + tc.call + `
}
`
			res := checkSource(t, src)
			errs := errorsWithCode(res.Errors, belayerr.EType)
			if len(errs) != 1 {
				t.Fatalf("E_TYPE count = %d, want 1; errors: %v", len(errs), res.Errors)
			}
			joined := errs[0].Msg + "\n" + strings.Join(errs[0].Hints, "\n")
			for _, want := range []string{"`" + tc.verb + "`", "`Entry`", "no `key` field", "String key"} {
				if !strings.Contains(joined, want) {
					t.Errorf("keyless-refusal diagnostic missing %q:\n%s", want, joined)
				}
			}
		})
	}
}

// TestKeyedVerbsOnKeyedTableCheckClean is the positive control for the same
// gate: the three keyed verbs over a keyed schema check clean, and the key
// argument type-checks against the declared key field's type (an Int key
// refuses a String argument — the argument is the key field's type, never a
// loose string).
func TestKeyedVerbsOnKeyedTableCheckClean(t *testing.T) {
	keyed := `rows Entry {
  path: String key
  n: Int
}

role Student
scope Student(id: Int) for Student

fn work(p: Principal<Student, Write>, db: DbRead) -> Result<Unit, DbError>
{
  let a = db.upsert_for(p, Entry(path: "/a", n: 1))
  let b = db.row_for_key(p, "/a")
  let _ = a
  let _ = b
  db.delete_for_key(p, "/b")
}
`
	if res := checkSource(t, keyed); len(res.Errors) != 0 {
		t.Fatalf("keyed verbs errors = %v, want none", res.Errors)
	}

	// The key argument is the key field's type: an Int key field refuses a
	// String argument.
	intKey := `rows Counters {
  slot: Int key
  hits: Int
}

role Student
scope Student(id: Int) for Student

fn work(p: Principal<Student>, db: DbRead) -> Result<Row, DbError>
{
  db.row_for_key(p, "one")
}
`
	res := checkSource(t, intKey)
	errs := errorsWithCode(res.Errors, belayerr.EType)
	if len(errs) != 1 {
		t.Fatalf("E_TYPE count = %d, want 1; errors: %v", len(errs), res.Errors)
	}
	joined := errs[0].Msg + "\n" + strings.Join(errs[0].Hints, "\n")
	for _, want := range []string{"String", "Int", "key field"} {
		if !strings.Contains(joined, want) {
			t.Errorf("key-argument diagnostic missing %q:\n%s", want, joined)
		}
	}
}
