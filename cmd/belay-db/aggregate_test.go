package main

import (
	"path/filepath"
	"testing"

	"github.com/belay-lang/belay/internal/dbproto"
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

	if resp := p.send(t, dbproto.Request{ID: 1, Op: dbproto.OpDeclare, Schema: demoSchemaMeta()}); !resp.OK {
		t.Fatalf("declare %s = %+v, want OK", demoTable, resp)
	}
	// Declare = create-empty (storage-generalization I5, ruling 5): the seed
	// rides insert_for — the old hidden demo rows are gone, and an empty scope
	// here would panic the avg fold, which is exactly the point.
	p.seedRows(t, demoTable, "s1", 4, func(i int) map[string]dbproto.Value {
		return map[string]dbproto.Value{"name": dbproto.NewString("Ada"), "tag": dbproto.NewAtom(".alpha"), "value": dbproto.NewInt(int64(10 * (i + 1)))}
	})
	scope := &dbproto.Scope{Kind: "Student", Owner: "s1"}
	rows := p.send(t, dbproto.Request{ID: 2, Op: dbproto.OpRowsFor, Table: demoTable, Scope: scope})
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

	sum := p.send(t, dbproto.Request{ID: 3, Op: dbproto.OpSumFor, Table: demoTable, Scope: scope, Field: ".value"})
	if !sum.OK || sum.Value == nil || *sum.Value != wantSum {
		t.Fatalf("sum_for = %+v, want %d", sum, wantSum)
	}
	avg := p.send(t, dbproto.Request{ID: 4, Op: dbproto.OpAvgFor, Table: demoTable, Scope: scope, Field: "value"})
	if !avg.OK || avg.Value == nil || *avg.Value != wantAvg {
		t.Fatalf("avg_for = %+v, want %d (truncating)", avg, wantAvg)
	}
	min := p.send(t, dbproto.Request{ID: 5, Op: dbproto.OpMinFor, Table: demoTable, Scope: scope, Field: "value"})
	if !min.OK || min.Value == nil || *min.Value != wantMin {
		t.Fatalf("min_for = %+v, want %d", min, wantMin)
	}
	max := p.send(t, dbproto.Request{ID: 6, Op: dbproto.OpMaxFor, Table: demoTable, Scope: scope, Field: "value"})
	if !max.OK || max.Value == nil || *max.Value != wantMax {
		t.Fatalf("max_for = %+v, want %d", max, wantMax)
	}

	// A non-Int field is a value-shaped field stop, not a transport failure and
	// never a silent skip.
	bad := p.send(t, dbproto.Request{ID: 7, Op: dbproto.OpSumFor, Table: demoTable, Scope: scope, Field: "name"})
	if !bad.OK || bad.BadField == "" {
		t.Fatalf("sum_for(.name) = %+v, want OK with BadField", bad)
	}

	// A scope that sees no rows is Empty; the interpreter maps it to the verb's
	// empty-set value (sum=0, avg/min/max=err(empty)).
	none := p.send(t, dbproto.Request{ID: 8, Op: dbproto.OpSumFor, Table: demoTable, Scope: &dbproto.Scope{Kind: "Student", Owner: "nobody"}, Field: "value"})
	if !none.OK || !none.Empty || none.Value != nil {
		t.Fatalf("sum_for(empty scope) = %+v, want Empty with no value", none)
	}
}
