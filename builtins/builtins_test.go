package builtins

import "testing"

// TestToTimeStrTable pins the shared-table entry for the time formatting verb:
// the checker types the call, the interpreter executes it, and the C backend
// lowers it from this one row.
func TestToTimeStrTable(t *testing.T) {
	m, ok := Lookup(Int, "to_time_str")
	if !ok {
		t.Fatal("Int.to_time_str missing from the shared method table")
	}
	if len(m.Params) != 0 {
		t.Fatalf("Int.to_time_str params = %v, want none", m.Params)
	}
	if m.Return != String {
		t.Fatalf("Int.to_time_str returns %q, want %q", m.Return, String)
	}
	if got, want := m.Signature(), "Int.to_time_str() -> String"; got != want {
		t.Fatalf("signature = %q, want %q", got, want)
	}
}

// TestToTimeStrNames pins the diagnostic ordering: Int's methods are listed
// sorted, so `to_str` precedes `to_time_str`.
func TestToTimeStrNames(t *testing.T) {
	got := Names(Int)
	want := []string{"to_str", "to_time_str"}
	if len(got) != len(want) {
		t.Fatalf("Int methods = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("Int methods = %v, want %v", got, want)
		}
	}
}
