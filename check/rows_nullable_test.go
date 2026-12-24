package check_test

import (
	"strings"
	"testing"

	belayerr "github.com/belay-lang/belay/errors"
)

// The nullable rows-field surface (record-surface arc I4, design-record-
// surface §3.3–§3.7): a `?` on a rows-schema field makes the field OPTIONAL in
// the record literal — its omission is legal and the wire omits the key —
// while a read of the field carries the `has(field)` obligation, proven ONLY
// by an enclosing `row.has(.field)` when-condition guard. The guard is a
// checker-proven CITATION, never a value. The refusal shapes:
//
//   - unguarded nullable read          -> E_HAS_GUARD
//   - the guard cited as a value       -> E_TYPE (HasGuardValue)
//   - non-nullable omission            -> E_TYPE (Construction, unchanged)
//   - `?` on a type/body field         -> E_TYPE (NullableMarker)
//   - `?` on the key field             -> E_ROW_KEY
//   - Secret<String>?                  -> legal (§3.7 composition)
//   - non-nullable access              -> unchanged (the serial pin)

// nullableSchema is the minimal nullable-bearing schema the flow tests use.
const nullableSchema = `rows Entry {
  path: String key
  title: String?
}

role Student
scope Student(id: Int) for Student kind owner
`

// TestRowsNullableFieldOmitIsLegal pins the §3.3 relaxation: a nullable
// field's omission in the record literal checks green — its absence is the
// key's omission on the wire, never a missing-field refusal.
func TestRowsNullableFieldOmitIsLegal(t *testing.T) {
	src := nullableSchema + `fn edit(p: Principal<Student, Write>, db: DbRead) -> Result<Row, DbError>
{
  db.upsert_for(p, Entry(path: "/a"))
}
`
	if res := checkSource(t, src); len(res.Errors) != 0 {
		t.Fatalf("nullable-omit record errors = %v, want none", res.Errors)
	}
}

// TestRowsNonNullableFieldOmitStillRefused pins the relaxation's other face:
// a NON-nullable field's omission still refuses — the diagnostic names the
// non-nullable set as required, and the hint teaches the `?` optionality.
func TestRowsNonNullableFieldOmitStillRefused(t *testing.T) {
	src := `rows Entry {
  path: String key
  n: Int
  title: String?
}

role Student
scope Student(id: Int) for Student kind owner

fn edit(p: Principal<Student, Write>, db: DbRead) -> Result<Row, DbError>
{
  db.upsert_for(p, Entry(path: "/a"))
}
`
	res := checkSource(t, src)
	errs := errorsWithCode(res.Errors, belayerr.EType)
	if len(errs) != 1 {
		t.Fatalf("E_TYPE count = %d, want 1; errors: %v", len(errs), res.Errors)
	}
	if !strings.Contains(errs[0].Msg, "missing field `n`") {
		t.Errorf("message = %q, want the missing non-nullable field named", errs[0].Msg)
	}
	joined := strings.Join(errs[0].Hints, " ")
	if !strings.Contains(joined, "every non-nullable field is required") {
		t.Errorf("hints = %q, want the non-nullable-required surface", joined)
	}
}

// guardedReadSrc is the guarded read shape the pass/refuse pair uses: the
// dispatch arm's payload `row` types as Row, so the `row.has(.title)` guard
// discharges the read inside its branch.
const guardedReadSrc = nullableSchema + `fn edit(p: Principal<Student, Write>, db: DbRead, out: PrintCapability) -> Result<Row, DbError>
{
  let r = db.row_for_key(p, "/a")
  dispatch r on Result {
    when ok(row) {
      when row.has(.title) {
        let _ = out.print(row.title)
      }
    }
    when err(e) {
      out.print(e)
    }
  }
  r
}
`

// TestRowsHasGuardDischargesRead pins the pass shape: the guarded nullable
// read checks green — exactly one enclosing non-negated `row.has(.title)`
// citation proves the obligation for the branch body.
func TestRowsHasGuardDischargesRead(t *testing.T) {
	if res := checkSource(t, guardedReadSrc); len(res.Errors) != 0 {
		t.Fatalf("guarded read errors = %v, want none", res.Errors)
	}
}

// TestRowsUnguardedNullableReadRefused pins the refusal shape: an unguarded
// read of a nullable field is E_HAS_GUARD, and the diagnostic names the
// receiver, the field, and the exact guard spelling in its hints — the repair
// is the guard.
func TestRowsUnguardedNullableReadRefused(t *testing.T) {
	src := nullableSchema + `fn edit(p: Principal<Student, Write>, db: DbRead, out: PrintCapability) -> Result<Row, DbError>
{
  let r = db.row_for_key(p, "/a")
  dispatch r on Result {
    when ok(row) {
      let _ = out.print(row.title)
    }
    when err(e) {
      out.print(e)
    }
  }
  r
}
`
	res := checkSource(t, src)
	errs := errorsWithCode(res.Errors, belayerr.EHasGuard)
	if len(errs) != 1 {
		t.Fatalf("E_HAS_GUARD count = %d, want 1; errors: %v", len(errs), res.Errors)
	}
	if !strings.Contains(errs[0].Msg, "`row.title`") {
		t.Errorf("message = %q, want the receiver and field named", errs[0].Msg)
	}
	joined := strings.Join(errs[0].Hints, " ")
	if !strings.Contains(joined, "when row.has(.title)") {
		t.Errorf("hints = %q, want the exact guard spelling", joined)
	}
}

// TestRowsHasGuardValuePositionRefused pins the citation-not-a-value rule:
// `row.has(.title)` cited in value position (a let initializer) is E_TYPE —
// the one legal spelling is the when condition, where the checker proves the
// guard. Presence is proven by the guard, never queried into a comparison.
func TestRowsHasGuardValuePositionRefused(t *testing.T) {
	src := nullableSchema + `fn edit(p: Principal<Student, Write>, db: DbRead, out: PrintCapability) -> Result<Row, DbError>
{
  let r = db.row_for_key(p, "/a")
  dispatch r on Result {
    when ok(row) {
      let b = row.has(.title)
      let _ = out.print(b)
    }
    when err(e) {
      out.print(e)
    }
  }
  r
}
`
	res := checkSource(t, src)
	errs := errorsWithCode(res.Errors, belayerr.EType)
	if len(errs) != 1 {
		t.Fatalf("E_TYPE count = %d, want 1; errors: %v", len(errs), res.Errors)
	}
	if !strings.Contains(errs[0].Msg, "when-condition guard citation, not a value") {
		t.Errorf("message = %q, want the citation-not-a-value text", errs[0].Msg)
	}
}

// TestRowsHasGuardNegatedElseDoesNotDischarge pins the guard asymmetry: the
// read inside the ELSE branch — where the condition's NEGATION is assumed —
// is still refused. Absence proven on the else path is not presence; the
// negative branch never discharges the has obligation.
func TestRowsHasGuardNegatedElseDoesNotDischarge(t *testing.T) {
	src := nullableSchema + `fn edit(p: Principal<Student, Write>, db: DbRead, out: PrintCapability) -> Result<Row, DbError>
{
  let r = db.row_for_key(p, "/a")
  dispatch r on Result {
    when ok(row) {
      let _ = when row.has(.title) {
        out.print(row.title)
        true
      }
      else {
        out.print(row.title)
        false
      }
    }
    when err(e) {
      out.print(e)
    }
  }
  r
}
`
	res := checkSource(t, src)
	errs := errorsWithCode(res.Errors, belayerr.EHasGuard)
	if len(errs) != 1 {
		t.Fatalf("E_HAS_GUARD count = %d, want 1; errors: %v", len(errs), res.Errors)
	}
	if !strings.Contains(errs[0].Msg, "`row.title`") {
		t.Errorf("message = %q, want the else-branch read named", errs[0].Msg)
	}
}

// TestRowsHasGuardSiblingReceiverDoesNotDischarge pins the receiver shape:
// one row's guard never discharges ANOTHER row's read — the obligation is
// receiver-and-field shaped, so a sibling row payload still refuses.
func TestRowsHasGuardSiblingReceiverDoesNotDischarge(t *testing.T) {
	src := nullableSchema + `fn edit(p: Principal<Student, Write>, db: DbRead, out: PrintCapability) -> Result<Row, DbError>
{
  let r = db.row_for_key(p, "/a")
  let other = db.row_for_key(p, "/b")
  dispatch r on Result {
    when ok(row) {
      when row.has(.title) {
        dispatch other on Result {
          when ok(row2) {
            out.print(row2.title)
          }
          when err(e) {
            out.print(e)
          }
        }
      }
    }
    when err(e) {
      out.print(e)
    }
  }
  r
}
`
	res := checkSource(t, src)
	errs := errorsWithCode(res.Errors, belayerr.EHasGuard)
	if len(errs) != 1 {
		t.Fatalf("E_HAS_GUARD count = %d, want 1; errors: %v", len(errs), res.Errors)
	}
	if !strings.Contains(errs[0].Msg, "`row2.title`") {
		t.Errorf("message = %q, want the sibling receiver named", errs[0].Msg)
	}
	joined := strings.Join(errs[0].Hints, " ")
	if !strings.Contains(joined, "when row2.has(.title)") {
		t.Errorf("hints = %q, want the sibling's own guard spelling", joined)
	}
}

// TestRowsNullableSecretFieldComposes pins the §3.7 corner: a
// `Secret<String>?` field is legal — the has-guard is a PRESENCE fact, so it
// leaks presence, never content, and the no-echo belt still wraps the
// read-back value. The guarded read of a nullable Secret field checks green.
func TestRowsNullableSecretFieldComposes(t *testing.T) {
	src := `rows Entry {
  path: String key
  token: Secret<String>?
}

role Student
scope Student(id: Int) for Student kind owner

fn edit(p: Principal<Student, Write>, db: DbRead, out: PrintCapability) -> Result<Row, DbError>
{
  let _ = db.upsert_for(p, Entry(path: "/a"))
  let r = db.row_for_key(p, "/a")
  dispatch r on Result {
    when ok(row) {
      when row.has(.token) {
        let _ = out.print(row.token)
      }
    }
    when err(e) {
      out.print(e)
    }
  }
  r
}
`
	if res := checkSource(t, src); len(res.Errors) != 0 {
		t.Fatalf("nullable-secret errors = %v, want none", res.Errors)
	}
}

// TestRowsNonNullableAccessCarriesNoObligation pins the serial-behavior pin
// (risk register c): a field with NO `?` reads unguarded, unchanged — the
// obligation is only on nullable fields, so existing programs never need a
// guard.
func TestRowsNonNullableAccessCarriesNoObligation(t *testing.T) {
	src := nullableSchema + `fn edit(p: Principal<Student, Write>, db: DbRead, out: PrintCapability) -> Result<Row, DbError>
{
  let r = db.row_for_key(p, "/a")
  dispatch r on Result {
    when ok(row) {
      let _ = out.print(row.path)
    }
    when err(e) {
      out.print(e)
    }
  }
  r
}
`
	if res := checkSource(t, src); len(res.Errors) != 0 {
		t.Fatalf("non-nullable read errors = %v, want none", res.Errors)
	}
}

// TestRowsNullableMarkerOnTypeRefused pins the stray-`?` refusal on a `type`
// field (§3.2): the marker is a rows-schema surface, so a `type` record's
// field refuses it — a `type` record is always total.
func TestRowsNullableMarkerOnTypeRefused(t *testing.T) {
	src := `module test exposing (T)

type T {
  name: String?
}
`
	res := checkSource(t, src)
	errs := errorsWithCode(res.Errors, belayerr.EType)
	if len(errs) != 1 {
		t.Fatalf("E_TYPE count = %d, want 1; errors: %v", len(errs), res.Errors)
	}
	if !strings.Contains(errs[0].Msg, "which has no meaning on a `type` field") {
		t.Errorf("message = %q, want the stray-marker text", errs[0].Msg)
	}
}

// TestRowsNullableMarkerOnBodyRefused pins the stray-`?` refusal on a route
// body field (§3.2): a body field is always present in every request value —
// there is no record-omission surface on the request side.
func TestRowsNullableMarkerOnBodyRefused(t *testing.T) {
	src := `module test exposing ()

body NewNote {
  title: String?
}

route POST /note public_write
  body NewNote
  -> String
{
  "ok"
}
`
	res := checkSource(t, src)
	errs := errorsWithCode(res.Errors, belayerr.EType)
	found := false
	for _, e := range errs {
		if strings.Contains(e.Msg, "which has no meaning on a `body` field") {
			found = true
		}
	}
	if !found {
		t.Fatalf("want the body stray-marker refusal; errors: %v", res.Errors)
	}
}

// TestRowsNullableKeyRefused pins the keyed contradiction (§3.2/§3.3): the
// key is the record's identity and cannot be absent — `key` + `?` on one
// field is E_ROW_KEY, naming the keyed index's need for a total field.
func TestRowsNullableKeyRefused(t *testing.T) {
	src := `rows Entry {
  path: String? key
  n: Int
}
`
	res := checkSource(t, src)
	errs := errorsWithCode(res.Errors, belayerr.ERowKey)
	if len(errs) != 1 {
		t.Fatalf("E_ROW_KEY count = %d, want 1; errors: %v", len(errs), res.Errors)
	}
	if !strings.Contains(errs[0].Msg, "a key field cannot be nullable") {
		t.Errorf("message = %q, want the nullable-key contradiction", errs[0].Msg)
	}
}
