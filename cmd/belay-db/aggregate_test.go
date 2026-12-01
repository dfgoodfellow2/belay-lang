package main

import (
	"path/filepath"
	"testing"
)

// TestScopedAggregatesOverTheWire pins the belay-db aggregate contract (IT-3):
// each op pushes the SAME scope predicate rows_for uses, folds the Int field,
// and answers value-shaped. The sum equals a fold of the same scoped rows; avg
// is truncating; a non-Int field is BadField (fail closed), and a zero-row scope
// is Empty. The field travels as a name, never as SQL (the row's fields column
// is JSON and is folded in Go).
func TestScopedAggregatesOverTheWire(t *testing.T) {
	bin := buildBelayDB(t)
	p := startTestDB(t, bin, filepath.Join(t.TempDir(), "app.sqlite"))
	defer p.stop(t)

	scope := &wireScope{Kind: "Student", Owner: "s1"}
	rows := p.send(t, request{ID: 1, Op: "rows_for", Scope: scope})
	if !rows.OK || len(rows.Rows) == 0 {
		t.Fatalf("rows_for = %+v, want s1's rows", rows)
	}
	var wantSum, wantMin, wantMax int64
	for i, row := range rows.Rows {
		v, ok := row.Fields["value"]
		if !ok || v.I == nil {
			t.Fatalf("row %d has no Int value field", i)
		}
		n := *v.I
		if i == 0 || n < wantMin {
			wantMin = n
		}
		if i == 0 || n > wantMax {
			wantMax = n
		}
		wantSum += n
	}
	wantAvg := wantSum / int64(len(rows.Rows))

	sum := p.send(t, request{ID: 2, Op: "sum_for", Scope: scope, Field: ".value"})
	if !sum.OK || sum.Value == nil || *sum.Value != wantSum {
		t.Fatalf("sum_for = %+v, want %d", sum, wantSum)
	}
	avg := p.send(t, request{ID: 3, Op: "avg_for", Scope: scope, Field: "value"})
	if !avg.OK || avg.Value == nil || *avg.Value != wantAvg {
		t.Fatalf("avg_for = %+v, want %d (truncating)", avg, wantAvg)
	}
	min := p.send(t, request{ID: 4, Op: "min_for", Scope: scope, Field: "value"})
	if !min.OK || min.Value == nil || *min.Value != wantMin {
		t.Fatalf("min_for = %+v, want %d", min, wantMin)
	}
	max := p.send(t, request{ID: 5, Op: "max_for", Scope: scope, Field: "value"})
	if !max.OK || max.Value == nil || *max.Value != wantMax {
		t.Fatalf("max_for = %+v, want %d", max, wantMax)
	}

	// A non-Int field is a value-shaped field stop, not a transport failure and
	// never a silent skip.
	bad := p.send(t, request{ID: 6, Op: "sum_for", Scope: scope, Field: "name"})
	if !bad.OK || bad.BadField == "" {
		t.Fatalf("sum_for(.name) = %+v, want OK with BadField", bad)
	}

	// A scope that sees no rows is Empty; the interpreter maps it to the verb's
	// empty-set value (sum=0, avg/min/max=err(empty)).
	none := p.send(t, request{ID: 7, Op: "sum_for", Scope: &wireScope{Kind: "Student", Owner: "nobody"}, Field: "value"})
	if !none.OK || !none.Empty || none.Value != nil {
		t.Fatalf("sum_for(empty scope) = %+v, want Empty with no value", none)
	}
}
