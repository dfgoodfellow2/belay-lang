package interp

import "testing"

// TestScratchDBUpdateMergesPartialRow pins the RowStore merge contract on the
// deterministic backend: a named-field update preserves the fields it did not
// mention (the old whole-row replace dropped tag/value).
func TestScratchDBUpdateMergesPartialRow(t *testing.T) {
	d := NewScratchDB(1)
	before, ok := d.Row(1)
	if !ok {
		t.Fatal("seed row 1 is missing")
	}
	tag, value := before.Fields["tag"], before.Fields["value"]

	got, ok := d.Update(1, &RowValue{Fields: map[string]Value{
		"name": StringValue("Renamed"),
	}})
	if !ok {
		t.Fatal("partial Update returned false")
	}
	if name := got.Fields["name"]; name != StringValue("Renamed") {
		t.Fatalf("name = %v, want Renamed", name)
	}
	if got.Fields["tag"] != tag {
		t.Fatalf("tag = %v, want preserved %v", got.Fields["tag"], tag)
	}
	if got.Fields["value"] != value {
		t.Fatalf("value = %v, want preserved %v", got.Fields["value"], value)
	}
	for _, key := range []string{"id", "owner", "school"} {
		if got.Fields[key] != before.Fields[key] {
			t.Errorf("%s = %v, want preserved %v", key, got.Fields[key], before.Fields[key])
		}
	}
}

// TestScratchDBUpdateForMergesPartialRow pins the same merge through the
// scoped seam the routes use.
func TestScratchDBUpdateForMergesPartialRow(t *testing.T) {
	d := NewScratchDB(1)
	sv := ScopeValue{Scope: "Student", User: "s1", Write: true}
	before, ok := d.RowFor(sv, 0, 1)
	if !ok {
		t.Fatal("s1 cannot read its own row 1")
	}
	got, ok := d.UpdateFor(sv, 0, 1, &RowValue{Fields: map[string]Value{
		"name": StringValue("Scoped"),
	}})
	if !ok {
		t.Fatal("UpdateFor denied a partial in-scope update")
	}
	if got.Fields["name"] != StringValue("Scoped") {
		t.Fatalf("name = %v, want Scoped", got.Fields["name"])
	}
	if got.Fields["tag"] != before.Fields["tag"] || got.Fields["value"] != before.Fields["value"] {
		t.Fatalf("partial scoped update dropped tag/value: got %+v, before %+v", got.Fields, before.Fields)
	}
}
