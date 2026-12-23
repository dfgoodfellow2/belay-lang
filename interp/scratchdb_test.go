package interp

import (
	"fmt"
	"sync"
	"testing"
)

// TestScratchDBUpdateMergesPartialRow pins the RowStore merge contract on the
// deterministic backend: a named-field update preserves the fields it did not
// mention (the old whole-row replace dropped tag/value).
func TestScratchDBUpdateMergesPartialRow(t *testing.T) {
	d := NewScratchDB(1)
	d.Materialize(declaredRowsSchemas())
	before, ok := d.Row(studentsTable, 1)
	if !ok {
		t.Fatal("seed row 1 is missing")
	}
	tag, value := before.Fields["tag"], before.Fields["value"]

	got, ok := d.Update(studentsTable, 1, &RowValue{Fields: map[string]Value{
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
	for _, key := range []string{"id", "owner", "org"} {
		if got.Fields[key] != before.Fields[key] {
			t.Errorf("%s = %v, want preserved %v", key, got.Fields[key], before.Fields[key])
		}
	}
}

// TestScratchDBUpdateForMergesPartialRow pins the same merge through the
// scoped seam the routes use.
func TestScratchDBUpdateForMergesPartialRow(t *testing.T) {
	d := NewScratchDB(1)
	d.Materialize(declaredRowsSchemas())
	sv := ScopeValue{Scope: "owner", User: "s1", Write: true}
	before, ok := d.RowFor(studentsTable, sv, 0, 1)
	if !ok {
		t.Fatal("s1 cannot read its own row 1")
	}
	got, ok := d.UpdateFor(studentsTable, sv, 0, 1, &RowValue{Fields: map[string]Value{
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

// TestScratchDBUpdateCopiesProgramRow is the memory-arc milestone ① exit test:
// the store retains a STORE-OWNED merge, so mutating the program's row after
// the call cannot reach the overlay. The nested list makes the check structural
// (a shallow map copy would still share the element slice).
func TestScratchDBUpdateCopiesProgramRow(t *testing.T) {
	d := NewScratchDB(1)
	d.Materialize(declaredRowsSchemas())
	programTags := ListValue{StringValue("first")}
	programRow := &RowValue{Fields: map[string]Value{
		"name": StringValue("Program"),
		"tags": programTags,
	}}
	got, ok := d.Update(studentsTable, 1, programRow)
	if !ok {
		t.Fatal("Update returned false")
	}

	// Mutate everything the program handed in, after the call.
	programRow.Fields["name"] = StringValue("Mutated")
	programTags[0] = StringValue("mutated")

	stored, ok := d.Row(studentsTable, 1)
	if !ok {
		t.Fatal("row 1 disappeared after Update")
	}
	if name := stored.Fields["name"]; name != StringValue("Program") {
		t.Fatalf("store name = %v, want Program (program map aliased the overlay)", name)
	}
	tags, ok := stored.Fields["tags"].(ListValue)
	if !ok || len(tags) == 0 || tags[0] != StringValue("first") {
		t.Fatalf("store tags = %v, want [\"first\"] (program slice aliased the overlay)", stored.Fields["tags"])
	}

	// The returned row is a second copy: mutating it must not reach the store.
	got.Fields["name"] = StringValue("Returned")
	got.Fields["tags"].(ListValue)[0] = StringValue("returned")
	again, _ := d.Row(studentsTable, 1)
	if name := again.Fields["name"]; name != StringValue("Program") {
		t.Fatalf("store name = %v after mutating the returned row, want Program", name)
	}
	if tags := again.Fields["tags"].(ListValue); tags[0] != StringValue("first") {
		t.Fatalf("store tags = %v after mutating the returned row, want [\"first\"]", tags)
	}
}

// TestScratchDBRowCopiesOut proves the other direction: the program's value is
// independent of the store, so a later update (or a mutation through a second
// read) cannot rewrite a row the caller is still holding.
func TestScratchDBRowCopiesOut(t *testing.T) {
	d := NewScratchDB(1)
	d.Materialize(declaredRowsSchemas())
	first, ok := d.Row(studentsTable, 1)
	if !ok {
		t.Fatal("seed row 1 is missing")
	}
	original := first.Fields["name"]

	// Mutate the program's copy; a later read must still see the seeded value.
	first.Fields["name"] = StringValue("ProgramMutation")
	second, _ := d.Row(studentsTable, 1)
	if second.Fields["name"] != original {
		t.Fatalf("read after program mutation = %v, want %v", second.Fields["name"], original)
	}

	// Change the store; the row the program still holds must not change.
	if _, ok := d.Update(studentsTable, 1, &RowValue{Fields: map[string]Value{"name": StringValue("StoredMutation")}}); !ok {
		t.Fatal("Update returned false")
	}
	if first.Fields["name"] != StringValue("ProgramMutation") {
		t.Fatalf("held row changed to %v when the store updated", first.Fields["name"])
	}
	if second.Fields["name"] != original {
		t.Fatalf("earlier read changed to %v when the store updated", second.Fields["name"])
	}

	// The override path has the same copy-out rule.
	third, _ := d.Row(studentsTable, 1)
	if third.Fields["name"] != StringValue("StoredMutation") {
		t.Fatalf("override read = %v, want StoredMutation", third.Fields["name"])
	}
	third.Fields["name"] = StringValue("MutatedOverrideCopy")
	fourth, _ := d.Row(studentsTable, 1)
	if fourth.Fields["name"] != StringValue("StoredMutation") {
		t.Fatalf("override read after mutating a copy = %v, want StoredMutation", fourth.Fields["name"])
	}
}

// TestScratchDBRowsForCopiesOut pins the scoped seam as well: the list a scope
// receives is independent of both the overlay and the rows handed out earlier.
func TestScratchDBRowsForCopiesOut(t *testing.T) {
	d := NewScratchDB(1)
	d.Materialize(declaredRowsSchemas())
	sv := ScopeValue{Scope: "admin"}
	rows := d.RowsFor(studentsTable, sv, 0)
	if len(rows) != ScratchRows {
		t.Fatalf("RowsFor returned %d rows, want %d", len(rows), ScratchRows)
	}
	rows[0].Fields["name"] = StringValue("Hijacked")
	again := d.RowsFor(studentsTable, sv, 0)
	if again[0].Fields["name"] == StringValue("Hijacked") {
		t.Fatal("RowsFor handed out a pointer into store state")
	}
}

// TestScratchDBConcurrentOverlay is the store guard's -race pin (the
// concurrency arc I3, design-concurrency §9.3): 32 goroutines hammer ONE
// ScratchDB — heavy mixed reads (Row/Rows/Count/CountFor/RowsFor/RowFor/
// RowsSince/AggregateFor over the seeded permutation and the overlay) racing
// each goroutine's own 10 scoped inserts plus an update and a delete of its
// OWN row — and the race detector is the primary witness that the one
// unsharded RWMutex holds. The lost-update witness is the arithmetic: 320
// inserts mint 320 DISTINCT ids (the counter never loses an increment), every
// id lands in [11, 330], and the settled live count is exactly
// ScratchRows + 32·9 (the last insert of each goroutine ends deleted).
func TestScratchDBConcurrentOverlay(t *testing.T) {
	d := NewScratchDB(1)
	d.Materialize(declaredRowsSchemas())
	sv := ScopeValue{Scope: "owner", Role: "Student", User: "s1", Write: true}
	admin := ScopeValue{Scope: "admin"}
	now := demoEpoch.UnixMilli()
	since := demoEpoch.AddDate(0, 0, -1).UnixMilli()

	const workers = 32
	const inserts = 10
	ids := make(chan int64, workers*inserts)
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			for r := 0; r < 50; r++ {
				if _, ok := d.Row(studentsTable, int64(r%ScratchRows)+1); !ok && r < ScratchRows {
					t.Errorf("seed row %d went missing mid-overlay", r+1)
					return
				}
				_ = d.Rows(studentsTable)
				_ = d.Count(studentsTable)
				_ = d.CountFor(studentsTable, admin, now)
				_ = d.RowsFor(studentsTable, sv, now)
				if _, ok := d.RowFor(studentsTable, sv, now, 1); !ok {
					t.Errorf("s1 lost its own row 1 mid-overlay")
					return
				}
				_ = d.RowsSince(studentsTable, admin, now, since)
				// The fold is value-shaped: AggValue while every visible row
				// carries `value`, AggBadField the moment a concurrent
				// goroutine's name-only insert is visible — both are honest
				// answers; a lost update is what the race detector watches.
				if _, status := d.AggregateFor(studentsTable, admin, now, "sum", "value"); status != AggValue && status != AggBadField {
					t.Errorf("aggregate mid-overlay returned a non-value status: %v", status)
					return
				}
			}
			last := int64(0)
			for i := 0; i < inserts; i++ {
				inserted, ok := d.InsertFor(studentsTable, sv, now, &RowValue{Table: studentsTable,
					Fields: map[string]Value{"name": StringValue(fmt.Sprintf("w%d", w))}})
				if !ok {
					t.Errorf("scoped insert denied mid-overlay")
					return
				}
				last = int64(inserted.Fields["id"].(IntValue))
				ids <- last
			}
			// The goroutine's own row: update it, then delete it. No other
			// writer touches this id, so the overlay answers are deterministic.
			if _, ok := d.UpdateFor(studentsTable, sv, now, int64(last), &RowValue{Table: studentsTable,
				Fields: map[string]Value{"name": StringValue("own")}}); !ok {
				t.Errorf("scoped update of own row %d denied", last)
				return
			}
			if !d.DeleteFor(studentsTable, sv, now, int64(last)) {
				t.Errorf("scoped delete of own row %d denied", last)
			}
		}(w)
	}
	wg.Wait()
	close(ids)

	seen := make(map[int64]bool, workers*inserts)
	for id := range ids {
		if seen[id] {
			t.Fatalf("insert id %d minted twice — the overlay counter lost an update under the guard", id)
		}
		if id < ScratchRows+1 || id > ScratchRows+workers*inserts {
			t.Fatalf("insert id %d outside [%d, %d]", id, ScratchRows+1, ScratchRows+workers*inserts)
		}
		seen[id] = true
	}
	if len(seen) != workers*inserts {
		t.Fatalf("saw %d distinct insert ids, want %d", len(seen), workers*inserts)
	}
	if got := d.Count(studentsTable); got != ScratchRows+workers*(inserts-1) {
		t.Fatalf("settled count = %d, want %d (seeded + %d inserts, one deleted each)", got, ScratchRows+workers*(inserts-1), workers*inserts)
	}
}
