package check_test

import (
	"strings"
	"testing"

	belayerr "github.com/belay-lang/belay/errors"
)

// RK-1: a record key must be a flat record of scalars. A record containing a
// record field is refused, naming the field and the one-level boundary.
func TestRecordKeyNestedRefused(t *testing.T) {
	res := checkSource(t, `
type CellKey {
  row: Int
  col: Int
}

type Bad {
  inner: CellKey
}

fn f(m: Map<Bad, Int>) -> Int
{
  m.len()
}
`)
	found := false
	for _, e := range res.Errors {
		if e.Code == belayerr.EType && strings.Contains(strings.Join(e.Hints, "\n"), "ONE level") {
			found = true
		}
	}
	if !found {
		t.Fatalf("errors = %v, want an E_TYPE naming the one-level key boundary", res.Errors)
	}
}

// RK-1: a record key into a scalar-keyed map is E_TYPE (the key types must
// unify).
func TestRecordKeyMixedTypeRefused(t *testing.T) {
	res := checkSource(t, `
type CellKey {
  row: Int
  col: Int
}

fn f() -> Int
{
  let m: Map<Int, Int> = [CellKey(row: 1, col: 2): 1]
  m.len()
}
`)
	found := false
	for _, e := range res.Errors {
		if e.Code == belayerr.EType {
			found = true
		}
	}
	if !found {
		t.Fatalf("errors = %v, want an E_TYPE for the record key into Map<Int, Int>", res.Errors)
	}
}

// RK-1: a record key's field claim proves on the constructed-field route (the
// interval precedent), so no runtime guard is recorded.
func TestRecordKeyFieldClaimProven(t *testing.T) {
	res := checkSource(t, `
type CellKey {
  row: Int where row >= 0
  col: Int
}

fn make() -> Map<CellKey, Int>
{
  let k = CellKey(row: 1, col: 2)
  [k: 1]
}
`)
	if len(res.Errors) != 0 {
		t.Fatalf("errors = %v, want none", res.Errors)
	}
	if got := fieldChecks(res); len(got) != 0 {
		t.Fatalf("field checks = %v, want none (the constant key proves `row >= 0`)", got)
	}
}
