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
	g := declaredSandboxGym()
	db := capOf(t, g, "DbCapability")
	s1 := bindPrincipal(t, g, "student@demo.belay")
	admin := bindPrincipal(t, g, "admin@demo.belay")

	wantS1, wantAdmin := int64(0), int64(0)
	for _, row := range g.db.RowsFor(studentsTable, g.scopeFromPrincipal(s1), g.nowMillis()) {
		n, ok := rowInt(row, "value")
		if !ok {
			t.Fatalf("seed row lost its Int value field")
		}
		wantS1 += n
	}
	for _, row := range g.db.RowsFor(studentsTable, g.scopeFromPrincipal(admin), g.nowMillis()) {
		n, _ := rowInt(row, "value")
		wantAdmin += n
	}

	v, err := db.Call(nil, "sum_for", []Value{s1, AtomValue(".value")}, 1, 1)
	if err != nil {
		t.Fatalf("s1 sum_for: %v", err)
	}
	if got := int64(v.(IntValue)); got != wantS1 {
		t.Fatalf("s1 sum = %d, want %d (the four rows s1 owns)", got, wantS1)
	}
	v, _ = db.Call(nil, "sum_for", []Value{admin, AtomValue(".value")}, 1, 1)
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
	g := declaredSandboxGym()
	db := capOf(t, g, "DbCapability")
	s1 := bindPrincipal(t, g, "student@demo.belay")
	s2 := bindPrincipal(t, g, "other@demo.belay")

	v1, err := db.Call(nil, "sum_for", []Value{s1, AtomValue(".value")}, 1, 1)
	if err != nil {
		t.Fatalf("s1 sum_for: %v", err)
	}
	v2, err := db.Call(nil, "sum_for", []Value{s2, AtomValue(".value")}, 1, 1)
	if err != nil {
		t.Fatalf("s2 sum_for: %v", err)
	}
	admin := bindPrincipal(t, g, "admin@demo.belay")
	vAll, _ := db.Call(nil, "sum_for", []Value{admin, AtomValue(".value")}, 1, 1)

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
			seedSQLiteForeign(t, g)
			// The scratch fixture mirrors the app-seeded state (I5, ruling 5):
			// the determinism rows are gone, the same app rows go in through
			// InsertFor, so the differential compares the same row surface.
			scratch := appSeededScratch()
			p := bindPrincipal(t, g, email)
			sv := g.scopeFromPrincipal(p)
			for _, op := range []string{"sum", "avg", "min", "max"} {
				got, gs := g.db.AggregateFor(studentsTable, sv, g.nowMillis(), op, "value")
				want, ws := scratch.AggregateFor(studentsTable, sv, g.nowMillis(), op, "value")
				if gs != ws || got != want {
					t.Fatalf("%s(.value): sqlite (%d,%v) != scratch (%d,%v)", op, got, gs, want, ws)
				}
			}
			// The bad-field probe needs a scope that sees rows: the app-seeded
			// rows carry no org (students have none), so the teacher's set is
			// legitimately empty (AggEmpty); admin sees all five rows, whose
			// `name` is a String, so the fold refuses with AggBadField.
			admin := bindPrincipal(t, g, "admin@demo.belay")
			if _, s := g.db.AggregateFor(studentsTable, g.scopeFromPrincipal(admin), g.nowMillis(), "sum", "name"); s != AggBadField {
				t.Fatalf("sqlite sum(.name) status = %v, want AggBadField", s)
			}
			expired := PrincipalValue{Role: "Student", User: p.User, ExpiresAt: 1}
			if _, s := g.db.AggregateFor(studentsTable, g.scopeFromPrincipal(expired), g.nowMillis(), "avg", "value"); s != AggEmpty {
				t.Fatalf("sqlite avg(expired) status = %v, want AggEmpty", s)
			}
		})
	}
}

// TestScopedAggregateEmptySet pins Q4's empty-set honesty through the verb
// layer: an expired scope sees nothing, so sum is 0 and avg/min/max are
// Result.err(LookupError.empty). No sentinel, no denial.
func TestScopedAggregateEmptySet(t *testing.T) {
	g := declaredSandboxGym()
	db := capOf(t, g, "DbCapability")
	expired := PrincipalValue{Role: "Student", User: "s1", ExpiresAt: 1}

	v, err := db.Call(nil, "sum_for", []Value{expired, AtomValue(".value")}, 1, 1)
	if err != nil {
		t.Fatalf("expired sum_for: %v", err)
	}
	if got := int64(v.(IntValue)); got != 0 {
		t.Fatalf("empty sum = %d, want 0", got)
	}
	for _, op := range []string{"avg_for", "min_for", "max_for"} {
		v, err = db.Call(nil, op, []Value{expired, AtomValue(".value")}, 1, 1)
		if err != nil {
			t.Fatalf("%s: %v", op, err)
		}
		if caseName, _ := resultOf(t, v); caseName != "err" || errCase(t, v) != "empty" {
			t.Fatalf("%s(empty) = %v, want Result.err(LookupError.empty)", op, v)
		}
	}
}

// TestScopedAggregateBadFieldFailsClosed pins the runtime field stop: a
// PRESENT non-Int field (here the String `name`) is E_RUNTIME, never a silently
// skipped row and never a wrong number (Q5's runtime face). Absence is a
// different answer (§3.6): a field absent from every row is not a type error —
// the fold skips it and the empty fold keeps the empty-set semantics
// (sum→0; avg/min/max→err(empty)).
func TestScopedAggregateBadFieldFailsClosed(t *testing.T) {
	g := declaredSandboxGym()
	db := capOf(t, g, "DbCapability")
	s1 := bindPrincipal(t, g, "student@demo.belay")

	for _, op := range []string{"sum_for", "avg_for", "min_for", "max_for"} {
		_, err := db.Call(nil, op, []Value{s1, AtomValue(".name")}, 1, 1)
		if err == nil || err.Code != belayerr.ERuntime {
			t.Fatalf("%s(.name) = %v, want E_RUNTIME", op, err)
		}
	}
	// The §3.6 skip-absent (record-surface arc I4): `.nonesuch` is absent from
	// every row, so the fold runs over nothing and keeps the empty-set
	// semantics. The checker refuses a misspelled field up front (E_AGG_FIELD),
	// so checked code never reaches this shape; the direct-capability caller
	// does, and sees absence, not a field error.
	v, err := db.Call(nil, "sum_for", []Value{s1, AtomValue(".nonesuch")}, 1, 1)
	if err != nil {
		t.Fatalf("sum_for(.nonesuch): %v", err)
	}
	if got := int64(v.(IntValue)); got != 0 {
		t.Fatalf("sum_for(.nonesuch) = %d, want 0 (the empty fold)", got)
	}
	for _, op := range []string{"avg_for", "min_for", "max_for"} {
		v, err = db.Call(nil, op, []Value{s1, AtomValue(".nonesuch")}, 1, 1)
		if err != nil {
			t.Fatalf("%s(.nonesuch): %v", op, err)
		}
		if caseName, _ := resultOf(t, v); caseName != "err" || errCase(t, v) != "empty" {
			t.Fatalf("%s(.nonesuch) = %v, want Result.err(LookupError.empty)", op, v)
		}
	}
}

// TestScopeReceiverAggregates pins the scoped receiver spelling: `s.sum(field)`
// is the scope doing the proving; there is no separate scope argument. The
// `_for` one-shot and the receiver agree exactly.
func TestScopeReceiverAggregates(t *testing.T) {
	g := declaredSandboxGym()
	db := capOf(t, g, "DbCapability")
	s1 := bindPrincipal(t, g, "student@demo.belay")
	sv := g.scopeFromPrincipal(s1)
	in := &Interp{gym: g}

	recv, err := in.dispatchScope(sv, "sum", []Value{AtomValue(".value")}, 1, 1)
	if err != nil {
		t.Fatalf("scope sum: %v", err)
	}
	oneShot, _ := db.Call(nil, "sum_for", []Value{s1, AtomValue(".value")}, 1, 1)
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

// TestGroupedAggregatesOwnerCorrect pins the central grouped-family claim: the
// groups are exactly the rows the scope already admits. s1 owns only sch1 rows;
// admin sees both orgs. Keys are sorted, so the rendered map is stable.
func TestGroupedAggregatesOwnerCorrect(t *testing.T) {
	g := declaredSandboxGym()
	db := capOf(t, g, "DbCapability")
	s1 := bindPrincipal(t, g, "student@demo.belay")
	s2 := bindPrincipal(t, g, "other@demo.belay")
	admin := bindPrincipal(t, g, "admin@demo.belay")

	cases := []struct {
		name string
		p    PrincipalValue
		want string
	}{
		{"s1", s1, `[".sch1": 4]`},
		{"s2", s2, `[".sch1": 4, ".sch2": 2]`},
		{"admin", admin, `[".sch1": 8, ".sch2": 2]`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			v, err := db.Call(nil, "count_by_for", []Value{tc.p, AtomValue(".org")}, 1, 1)
			if err != nil {
				t.Fatalf("count_by_for: %v", err)
			}
			if got := Render(v); got != tc.want {
				t.Fatalf("count_by(.org) = %s, want %s", got, tc.want)
			}
		})
	}
}

// TestGroupedAggregateAntiOracle pins the anti-oracle: a cross-scope row is not
// in the set, so it cannot influence any group. s1's grouped sum equals the
// manual fold of s1's own rows and never contains a sch2 key.
func TestGroupedAggregateAntiOracle(t *testing.T) {
	g := declaredSandboxGym()
	db := capOf(t, g, "DbCapability")
	s1 := bindPrincipal(t, g, "student@demo.belay")
	sv := g.scopeFromPrincipal(s1)

	var want int64
	for _, row := range g.db.RowsFor(studentsTable, sv, g.nowMillis()) {
		n, ok := rowInt(row, "value")
		if !ok {
			t.Fatalf("seed row lost its Int value field")
		}
		want += n
	}
	v, err := db.Call(nil, "sum_by_for", []Value{s1, AtomValue(".org"), AtomValue(".value")}, 1, 1)
	if err != nil {
		t.Fatalf("sum_by_for: %v", err)
	}
	m := v.(MapValue)
	if len(m) != 1 || m[0].Key != StringValue(".sch1") {
		t.Fatalf("s1 groups = %s, want only .sch1", Render(v))
	}
	if got := int64(m[0].Value.(IntValue)); got != want {
		t.Fatalf("s1 sum_by(.org, .value) = %d, want %d (its own rows)", got, want)
	}
}

// TestGroupedAggregateEmptySet pins the honest empty case: an expired scope sees
// nothing, so every grouped verb returns an empty Map, never a sentinel.
func TestGroupedAggregateEmptySet(t *testing.T) {
	g := declaredSandboxGym()
	db := capOf(t, g, "DbCapability")
	expired := PrincipalValue{Role: "Student", User: "s1", ExpiresAt: 1}

	for _, op := range []string{"count_by_for", "sum_by_for", "avg_by_for", "min_by_for", "max_by_for"} {
		args := []Value{expired, AtomValue(".org")}
		if op != "count_by_for" {
			args = append(args, AtomValue(".value"))
		}
		v, err := db.Call(nil, op, args, 1, 1)
		if err != nil {
			t.Fatalf("%s: %v", op, err)
		}
		if got := Render(v); got != "[:]" {
			t.Fatalf("%s(empty) = %s, want [:]", op, got)
		}
	}
}

// TestGroupedAvgTruncatesPerGroup pins Q6 consistency: avg truncates toward
// zero per group after that group's total/count are known. The synthetic rows
// make the truncation explicit (7/2 -> 3 and -7/2 -> -3, not -4).
func TestGroupedAvgTruncatesPerGroup(t *testing.T) {
	rows := []*RowValue{
		{Fields: map[string]Value{"g": AtomValue(".a"), "n": IntValue(7)}},
		{Fields: map[string]Value{"g": AtomValue(".a"), "n": IntValue(4)}},
		{Fields: map[string]Value{"g": AtomValue(".b"), "n": IntValue(-7)}},
		{Fields: map[string]Value{"g": AtomValue(".b"), "n": IntValue(4)}},
	}
	groups, bad, status := groupScopedRows(rows, "avg", "g", "n")
	if status != AggValue || bad != "" {
		t.Fatalf("status = %v bad = %q, want AggValue", status, bad)
	}
	if groups[".a"] != 5 || groups[".b"] != -1 {
		t.Fatalf("avg groups = %v, want .a=5 (11/2), .b=-1 (-3/2 truncated)", groups)
	}
}

// TestGroupedAggregateSortedKeys pins the determinism thesis: map keys are
// sorted lexicographically, not insertion- or hash-ordered.
func TestGroupedAggregateSortedKeys(t *testing.T) {
	g := declaredSandboxGym()
	db := capOf(t, g, "DbCapability")
	admin := bindPrincipal(t, g, "admin@demo.belay")

	v, err := db.Call(nil, "sum_by_for", []Value{admin, AtomValue(".org"), AtomValue(".value")}, 1, 1)
	if err != nil {
		t.Fatalf("sum_by_for: %v", err)
	}
	m := v.(MapValue)
	if len(m) != 2 {
		t.Fatalf("groups = %s, want two orgs", Render(v))
	}
	if m[0].Key != StringValue(".sch1") || m[1].Key != StringValue(".sch2") {
		t.Fatalf("keys = %v, %v, want .sch1 then .sch2", m[0].Key, m[1].Key)
	}
	again, _ := db.Call(nil, "sum_by_for", []Value{admin, AtomValue(".org"), AtomValue(".value")}, 1, 1)
	if Render(again) != Render(v) {
		t.Fatalf("grouped aggregate is nondeterministic: %s vs %s", Render(v), Render(again))
	}
}

// TestGroupedAggregateOneShotMatchesScope pins the receiver/one-shot agreement:
// `s.count_by(g)` and `db.count_by_for(p, g)` are the same fold of the same set.
func TestGroupedAggregateOneShotMatchesScope(t *testing.T) {
	g := declaredSandboxGym()
	db := capOf(t, g, "DbCapability")
	s1 := bindPrincipal(t, g, "student@demo.belay")
	sv := g.scopeFromPrincipal(s1)
	in := &Interp{gym: g}

	for _, op := range []string{"count_by", "sum_by", "avg_by", "min_by", "max_by"} {
		args := []Value{AtomValue(".org")}
		if op != "count_by" {
			args = append(args, AtomValue(".value"))
		}
		recv, err := in.dispatchScope(sv, op, args, 1, 1)
		if err != nil {
			t.Fatalf("scope %s: %v", op, err)
		}
		forArgs := append([]Value{s1}, args...)
		oneShot, err := db.Call(nil, op+"_for", forArgs, 1, 1)
		if err != nil {
			t.Fatalf("%s_for: %v", op, err)
		}
		if Render(recv) != Render(oneShot) {
			t.Fatalf("%s = %s, %s_for = %s", op, Render(recv), op, Render(oneShot))
		}
	}
}

// TestGroupedAggregateBadFieldFailsClosed pins the runtime field stop for the
// grouped family: a non-Int value field and a non-key group field are
// E_RUNTIME, never a skipped row or a stringified Int.
func TestGroupedAggregateBadFieldFailsClosed(t *testing.T) {
	g := declaredSandboxGym()
	db := capOf(t, g, "DbCapability")
	s1 := bindPrincipal(t, g, "student@demo.belay")

	if _, err := db.Call(nil, "sum_by_for", []Value{s1, AtomValue(".org"), AtomValue(".name")}, 1, 1); err == nil || err.Code != belayerr.ERuntime {
		t.Fatalf("sum_by(.org, .name) = %v, want E_RUNTIME", err)
	}
	if _, err := db.Call(nil, "count_by_for", []Value{s1, AtomValue(".value")}, 1, 1); err == nil || err.Code != belayerr.ERuntime {
		t.Fatalf("count_by(.value) = %v, want E_RUNTIME (Int is not a key)", err)
	}
	if _, err := db.Call(nil, "sum_by_for", []Value{s1, AtomValue(".nonesuch"), AtomValue(".value")}, 1, 1); err == nil || err.Code != belayerr.ERuntime {
		t.Fatalf("sum_by(.nonesuch, .value) = %v, want E_RUNTIME", err)
	}
}
