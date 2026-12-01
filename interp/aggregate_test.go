package interp

import (
	"path/filepath"
	"testing"

	belayerr "github.com/belay-lang/belay/errors"
)

// TestListReductions pins IT-3's in-memory reduction family: sum/min/max are
// Int-valued, avg is truncating integer division (Q6), and the empty list is
// honest — sum=0 but avg/min/max are Result.err(LookupError.empty), never a
// sentinel (Q4).
func TestListReductions(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want string
	}{
		{"sum", `fn main() -> Int {
  let xs: List<Int> = [3, -1, 4, 1, 5]
  xs.sum()
}`, "12"},
		{"avg", `fn main() -> Result<Int, LookupError> {
  let xs: List<Int> = [3, -1, 4, 1, 5]
  xs.avg()
}`, "Result.ok(2)"},
		{"min", `fn main() -> Result<Int, LookupError> {
  let xs: List<Int> = [3, -1, 4, 1, 5]
  xs.min()
}`, "Result.ok(-1)"},
		{"max", `fn main() -> Result<Int, LookupError> {
  let xs: List<Int> = [3, -1, 4, 1, 5]
  xs.max()
}`, "Result.ok(5)"},
		// -3 / 2 truncates toward zero to -1; floor would be -2. This pins
		// Go's division, the language's only division rule (M13).
		{"avg_truncates_toward_zero", `fn main() -> Result<Int, LookupError> {
  let xs: List<Int> = [-7, 4]
  xs.avg()
}`, "Result.ok(-1)"},
		{"empty_sum", `fn main() -> Int {
  let xs: List<Int> = []
  xs.sum()
}`, "0"},
		{"empty_avg", `fn main() -> Result<Int, LookupError> {
  let xs: List<Int> = []
  xs.avg()
}`, "Result.err(LookupError.empty)"},
		{"empty_min", `fn main() -> Result<Int, LookupError> {
  let xs: List<Int> = []
  xs.min()
}`, "Result.err(LookupError.empty)"},
		{"empty_max", `fn main() -> Result<Int, LookupError> {
  let xs: List<Int> = []
  xs.max()
}`, "Result.err(LookupError.empty)"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res := runSource(t, tc.src, 1, Options{})
			if res.err != nil {
				t.Fatalf("run: %v", res.err)
			}
			if got := Render(res.val); got != tc.want {
				t.Fatalf("value = %s, want %s", got, tc.want)
			}
		})
	}
}

// TestScopedAggregatesOwnerCorrect pins the central IT-3 claim: the aggregate's
// row set is exactly rows()'s set. s1's sum is the fold of s1's four rows, not
// the whole table; an admin sees all ten. The scratch fold is the reference the
// SQLite foreign must agree with.
func TestScopedAggregatesOwnerCorrect(t *testing.T) {
	g := NewGym(1, nil)
	db := capOf(t, g, "DbCapability")
	s1 := bindPrincipal(t, g, "student@demo.belay")
	admin := bindPrincipal(t, g, "admin@demo.belay")

	wantS1, wantAdmin := int64(0), int64(0)
	for _, row := range g.db.RowsFor(g.scopeFromPrincipal(s1), g.nowMillis()) {
		n, ok := rowInt(row, "value")
		if !ok {
			t.Fatalf("seed row lost its Int value field")
		}
		wantS1 += n
	}
	for _, row := range g.db.RowsFor(g.scopeFromPrincipal(admin), g.nowMillis()) {
		n, _ := rowInt(row, "value")
		wantAdmin += n
	}

	v, err := db.Call("sum_for", []Value{s1, AtomValue(".value")}, 1, 1)
	if err != nil {
		t.Fatalf("s1 sum_for: %v", err)
	}
	if got := int64(v.(IntValue)); got != wantS1 {
		t.Fatalf("s1 sum = %d, want %d (the four rows s1 owns)", got, wantS1)
	}
	v, _ = db.Call("sum_for", []Value{admin, AtomValue(".value")}, 1, 1)
	if got := int64(v.(IntValue)); got != wantAdmin {
		t.Fatalf("admin sum = %d, want %d (every row)", got, wantAdmin)
	}
	if wantS1 == wantAdmin {
		t.Fatal("test is vacuous: s1 and admin sums coincide")
	}
}

// TestScopedAggregateAntiOracle pins the anti-oracle: an out-of-scope row is not
// in the set, so it cannot influence the sum. s1's sum must exclude row 5 (s2's)
// and the whole sch2 tail.
func TestScopedAggregateAntiOracle(t *testing.T) {
	g := NewGym(1, nil)
	db := capOf(t, g, "DbCapability")
	s1 := bindPrincipal(t, g, "student@demo.belay")
	s2 := bindPrincipal(t, g, "other@demo.belay")

	v1, err := db.Call("sum_for", []Value{s1, AtomValue(".value")}, 1, 1)
	if err != nil {
		t.Fatalf("s1 sum_for: %v", err)
	}
	v2, err := db.Call("sum_for", []Value{s2, AtomValue(".value")}, 1, 1)
	if err != nil {
		t.Fatalf("s2 sum_for: %v", err)
	}
	admin := bindPrincipal(t, g, "admin@demo.belay")
	vAll, _ := db.Call("sum_for", []Value{admin, AtomValue(".value")}, 1, 1)

	// The two disjoint student sums plus any unowned middle rows must total the
	// admin sum; crucially s1 never sees s2's rows.
	if i1, i2 := int64(v1.(IntValue)), int64(v2.(IntValue)); i1+i2 > int64(vAll.(IntValue)) {
		t.Fatalf("scoped sums overlap: s1=%d s2=%d total=%d", i1, i2, int64(vAll.(IntValue)))
	}
}

// TestSQLiteAggregateParity pins the pushdown-vs-scratch differential for the
// whole family: for the same seed and scope, the SQLite foreign's scoped fold
// equals ScratchDB's in-memory fold. A non-Int field and an expired scope agree
// too (AggBadField / AggEmpty), so a pushdown bug cannot silently change an
// aggregate.
func TestSQLiteAggregateParity(t *testing.T) {
	for _, email := range []string{"student@demo.belay", "teacher@demo.belay", "admin@demo.belay"} {
		t.Run(email, func(t *testing.T) {
			dbPath := filepath.Join(t.TempDir(), "app.sqlite")
			g := sqliteGym(t, dbPath)
			defer g.Close()
			scratch := NewScratchDB(1)
			p := bindPrincipal(t, g, email)
			sv := g.scopeFromPrincipal(p)
			for _, op := range []string{"sum", "avg", "min", "max"} {
				got, gs := g.db.AggregateFor(sv, g.nowMillis(), op, "value")
				want, ws := scratch.AggregateFor(sv, g.nowMillis(), op, "value")
				if gs != ws || got != want {
					t.Fatalf("%s(.value): sqlite (%d,%v) != scratch (%d,%v)", op, got, gs, want, ws)
				}
			}
			if _, s := g.db.AggregateFor(sv, g.nowMillis(), "sum", "name"); s != AggBadField {
				t.Fatalf("sqlite sum(.name) status = %v, want AggBadField", s)
			}
			expired := PrincipalValue{Role: "Student", User: p.User, ExpiresAt: 1}
			if _, s := g.db.AggregateFor(g.scopeFromPrincipal(expired), g.nowMillis(), "avg", "value"); s != AggEmpty {
				t.Fatalf("sqlite avg(expired) status = %v, want AggEmpty", s)
			}
		})
	}
}

// TestScopedAggregateEmptySet pins Q4's empty-set honesty through the verb
// layer: an expired scope sees nothing, so sum is 0 and avg/min/max are
// Result.err(LookupError.empty). No sentinel, no denial.
func TestScopedAggregateEmptySet(t *testing.T) {
	g := NewGym(1, nil)
	db := capOf(t, g, "DbCapability")
	expired := PrincipalValue{Role: "Student", User: "s1", ExpiresAt: 1}

	v, err := db.Call("sum_for", []Value{expired, AtomValue(".value")}, 1, 1)
	if err != nil {
		t.Fatalf("expired sum_for: %v", err)
	}
	if got := int64(v.(IntValue)); got != 0 {
		t.Fatalf("empty sum = %d, want 0", got)
	}
	for _, op := range []string{"avg_for", "min_for", "max_for"} {
		v, err = db.Call(op, []Value{expired, AtomValue(".value")}, 1, 1)
		if err != nil {
			t.Fatalf("%s: %v", op, err)
		}
		if caseName, _ := resultOf(t, v); caseName != "err" || errCase(t, v) != "empty" {
			t.Fatalf("%s(empty) = %v, want Result.err(LookupError.empty)", op, v)
		}
	}
}

// TestScopedAggregateBadFieldFailsClosed pins the runtime field stop: a
// non-Int field (here the String `name`) is E_RUNTIME, never a silently skipped
// row and never a wrong number (Q5's runtime face).
func TestScopedAggregateBadFieldFailsClosed(t *testing.T) {
	g := NewGym(1, nil)
	db := capOf(t, g, "DbCapability")
	s1 := bindPrincipal(t, g, "student@demo.belay")

	for _, op := range []string{"sum_for", "avg_for", "min_for", "max_for"} {
		_, err := db.Call(op, []Value{s1, AtomValue(".name")}, 1, 1)
		if err == nil || err.Code != belayerr.ERuntime {
			t.Fatalf("%s(.name) = %v, want E_RUNTIME", op, err)
		}
	}
	// A missing field is the same answer.
	_, err := db.Call("sum_for", []Value{s1, AtomValue(".nonesuch")}, 1, 1)
	if err == nil || err.Code != belayerr.ERuntime {
		t.Fatalf("sum_for(.nonesuch) = %v, want E_RUNTIME", err)
	}
}

// TestScopeReceiverAggregates pins the scoped receiver spelling: `s.sum(field)`
// is the scope doing the proving; there is no separate scope argument. The
// `_for` one-shot and the receiver agree exactly.
func TestScopeReceiverAggregates(t *testing.T) {
	g := NewGym(1, nil)
	db := capOf(t, g, "DbCapability")
	s1 := bindPrincipal(t, g, "student@demo.belay")
	sv := g.scopeFromPrincipal(s1)
	in := &Interp{gym: g}

	recv, err := in.dispatchScope(sv, "sum", []Value{AtomValue(".value")}, 1, 1)
	if err != nil {
		t.Fatalf("scope sum: %v", err)
	}
	oneShot, _ := db.Call("sum_for", []Value{s1, AtomValue(".value")}, 1, 1)
	if int64(recv.(IntValue)) != int64(oneShot.(IntValue)) {
		t.Fatalf("scope sum %v != sum_for %v", recv, oneShot)
	}

	for _, op := range []string{"avg", "min", "max"} {
		recv, err := in.dispatchScope(sv, op, []Value{AtomValue(".value")}, 1, 1)
		if err != nil {
			t.Fatalf("scope %s: %v", op, err)
		}
		if caseName, _ := resultOf(t, recv); caseName != "ok" {
			t.Fatalf("scope %s = %v, want ok", op, recv)
		}
	}
}

// TestAggregateDeterministic pins determinism: the same seeded scope folds to
// the same value and the same fuel on repeated runs.
func TestAggregateDeterministic(t *testing.T) {
	src := `fn main() -> Result<Int, LookupError>
{
  let xs: List<Int> = [9, -2, 4, 4, 7]
  let _ = xs.sum()
  xs.avg()
}`
	first := runSource(t, src, 11, Options{})
	if first.err != nil {
		t.Fatalf("first run: %v", first.err)
	}
	second := runSource(t, src, 11, Options{})
	if second.err != nil {
		t.Fatalf("second run: %v", second.err)
	}
	if Render(first.val) != Render(second.val) {
		t.Fatalf("nondeterministic value: %s vs %s", Render(first.val), Render(second.val))
	}
	if first.steps != second.steps {
		t.Fatalf("nondeterministic fuel: %d vs %d", first.steps, second.steps)
	}
}
