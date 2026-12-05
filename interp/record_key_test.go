package interp

import "testing"

// RK-1: a flat record key in a Map — sorted structural-lexicographic iteration,
// structural contains, and upsert at the sorted position.
func TestRecordKeyMap(t *testing.T) {
	src := `type CellKey {
  row: Int
  col: Int
}

fn main() -> Map<CellKey, Int>
{
  let m: Map<CellKey, Int> = [CellKey(row: 2, col: 1): 21, CellKey(row: 1, col: 2): 12]
  let _ = m.contains(CellKey(row: 1, col: 2))
  let m2 = m.set(CellKey(row: 1, col: 2), 99)
  m2.set(CellKey(row: 1, col: 1), 11)
}`
	r := runSource(t, src, 1, Options{})
	if r.err != nil {
		t.Fatalf("run: %v", r.err)
	}
	want := `[CellKey{row: 1, col: 1}: 11, CellKey{row: 1, col: 2}: 99, CellKey{row: 2, col: 1}: 21]`
	if got := Render(r.val); got != want {
		t.Fatalf("record-key map = %s, want %s", got, want)
	}
}

// RK-1: contains is structural — same field values and same type is the same
// slot; a different record type is a different key (never equal).
func TestRecordKeyStructuralEquality(t *testing.T) {
	src := `type CellKey {
  row: Int
  col: Int
}

fn main() -> Bool
{
  let m: Map<CellKey, Int> = [CellKey(row: 1, col: 2): 7]
  m.contains(CellKey(row: 1, col: 2))
}`
	r := runSource(t, src, 1, Options{})
	if r.err != nil {
		t.Fatalf("run: %v", r.err)
	}
	if r.val != BoolValue(true) {
		t.Fatalf("contains(same fields) = %v, want true", r.val)
	}
}
