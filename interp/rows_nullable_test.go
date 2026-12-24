package interp

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/belay-lang/belay/construct"
	belayerr "github.com/belay-lang/belay/errors"
)

// The nullable rows-field runtime surface (record-surface arc I4, design-
// record-surface §3.5–§3.6): `row.has(.field)` evaluates the row's own field
// PRESENCE (absence is the omitted key, never a value), a record construction
// may omit a nullable field, aggregates skip absent rows while a PRESENT
// non-Int still fails closed, and absence survives the read-back round-trip
// as the omitted key.

// nullableDbSrc is the keyed nullable schema the runtime pins run through.
const nullableDbSrc = `rows Entry {
  path: String key
  title: String?
}

role Student
scope Student(id: Int) for Student kind owner

fn main(p: Principal<Student, Write>, db: DbRead) -> Result<Row, DbError>
{
  let _ = db.upsert_for(p, ENTRY)
  db.row_for_key(p, "/a")
}
`

// guardedHasSrc runs the has-guard against a freshly written row and renders
// the guard's answer plus, on the true branch, the guarded field access —
// the run-time face of the checker-proven guard. The dispatch's value is the
// branch marker (the dispatch is value-capable; bodies implicit-return).
const guardedHasSrc = `rows Entry {
  path: String key
  title: String?
}

role Student
scope Student(id: Int) for Student kind owner

fn main(p: Principal<Student, Write>, db: DbRead, out: PrintCapability) -> String
{
  let _ = db.upsert_for(p, ENTRY)
  let r = db.row_for_key(p, "/a")
  dispatch r on Result {
    when ok(row) {
      when row.has(.title) {
        let _ = out.print(row.title)
        "guarded-present"
      }
      else {
        "guarded-absent"
      }
    }
    when err(e) {
      "miss"
    }
  }
}
`

// TestRowsNullableWriteAbsentReadBackAbsent pins the round-trip half: a
// nullable field OMITTED at the write is absent on read-back — the guard
// answers false, and the record's omitted key survives (the Row render names
// no `title`).
func TestRowsNullableWriteAbsentReadBackAbsent(t *testing.T) {
	res := runSource(t, strings.ReplaceAll(nullableDbSrc, "ENTRY", `Entry(path: "/a")`), 1, Options{})
	if res.err != nil {
		t.Fatalf("run: %v", res.err)
	}
	caseName, payload := resultOf(t, res.val)
	if caseName != "ok" {
		t.Fatalf("row_for_key = %v, want ok", res.val)
	}
	row := payload.(*RowValue)
	if _, present := row.Fields["title"]; present {
		t.Fatalf("read-back row carries `title` %v, want the omitted key", row.Fields["title"])
	}
	rendered := Render(res.val)
	if strings.Contains(rendered, "title") {
		t.Fatalf("Row render = %s, want no `title` key on the wire shape", rendered)
	}
}

// TestRowsNullableWritePresentReadBackPresent pins the other half: a nullable
// field NAMED at the write round-trips its value — the guard answers true and
// the guarded access sees the written value.
func TestRowsNullableWritePresentReadBackPresent(t *testing.T) {
	res := runSource(t, strings.ReplaceAll(guardedHasSrc,
		"ENTRY", `Entry(path: "/a", title: "hello")`), 1, Options{})
	if res.err != nil {
		t.Fatalf("run: %v", res.err)
	}
	if got := res.out; !strings.Contains(got, "hello") {
		t.Fatalf("guarded access printed %q, want the written value", got)
	}
	if got := Render(res.val); got != `"guarded-present"` {
		t.Fatalf("guard branch = %s, want the present branch", got)
	}
}

// TestRowsGuardedAccessRunsOnAbsent pins the absent branch: the same guarded
// program over an omitted write answers the guard FALSE and takes the else
// branch — the guard is a real Bool at run time, not a checker fiction.
func TestRowsGuardedAccessRunsOnAbsent(t *testing.T) {
	res := runSource(t, strings.ReplaceAll(guardedHasSrc,
		"ENTRY", `Entry(path: "/a")`), 1, Options{})
	if res.err != nil {
		t.Fatalf("run: %v", res.err)
	}
	if got := Render(res.val); got != `"guarded-absent"` {
		t.Fatalf("guard branch = %s, want the absent branch", got)
	}
}

// aggregateSkipSrc writes one row WITH the nullable Int field and one row
// WITHOUT it, then folds the field. The skip-absent fold answers the present
// rows' fold only — the absent row contributes nothing, and `avg`'s divisor
// is the folded count (the present rows), never len(rows).
const aggregateSkipSrc = `rows Entry {
  path: String key
  n: Int?
}

role Student
scope Student(id: Int) for Student kind owner

fn main(p: Principal<Student, Write>, db: DbRead, out: PrintCapability) -> Int
{
  let _ = db.upsert_for(p, Entry(path: "/a", n: 7))
  let _ = db.upsert_for(p, Entry(path: "/b"))
  db.sum_for(p, .n)
}
`

// TestRowsAggregateSkipsAbsentRows pins the §3.6 aggregate skip: sum over a
// field that one row carries and one omits is the PRESENT rows' sum (7), and
// avg divides by the folded count (1) — never len(rows) (2).
func TestRowsAggregateSkipsAbsentRows(t *testing.T) {
	res := runSource(t, aggregateSkipSrc, 1, Options{})
	if res.err != nil {
		t.Fatalf("run: %v", res.err)
	}
	if got := Render(res.val); got != "7" {
		t.Fatalf("sum over skip-absent = %s, want the present rows' 7", got)
	}

	avgSrc := strings.ReplaceAll(aggregateSkipSrc, "sum_for", "avg_for")
	avgSrc = strings.ReplaceAll(avgSrc, "-> Int", "-> Result<Int, LookupError>")
	res = runSource(t, avgSrc, 1, Options{})
	if res.err != nil {
		t.Fatalf("avg run: %v", res.err)
	}
	if got := Render(res.val); got != "Result.ok(7)" {
		t.Fatalf("avg over skip-absent = %s, want Result.ok(7) (divisor is the folded count 1, not len 2)", got)
	}
}

// TestRowsAggregateAllAbsentIsEmpty pins the all-absent face: every row
// omits the field, so the fold is empty — sum answers 0, avg/min/max answer
// the empty Result, never a fabricated zero.
func TestRowsAggregateAllAbsentIsEmpty(t *testing.T) {
	src := `rows Entry {
  path: String key
  n: Int?
}

role Student
scope Student(id: Int) for Student kind owner

fn main(p: Principal<Student, Write>, db: DbRead) -> Result<Int, LookupError>
{
  let _ = db.upsert_for(p, Entry(path: "/a"))
  let _ = db.upsert_for(p, Entry(path: "/b"))
  db.avg_for(p, .n)
}
`
	res := runSource(t, src, 1, Options{})
	if res.err != nil {
		t.Fatalf("run: %v", res.err)
	}
	if got := Render(res.val); got != "Result.err(LookupError.empty)" {
		t.Fatalf("avg over all-absent = %s, want the empty Result", got)
	}
}

// TestRowsAggregatePresentNonIntStillRefused pins the fail-closed face: a
// PRESENT non-Int value under an aggregate field is still E_RUNTIME — the
// skip is absence's, never a type error's.
func TestRowsAggregatePresentNonIntStillRefused(t *testing.T) {
	src := `rows Entry {
  path: String key
  n: Int
}

role Student
scope Student(id: Int) for Student kind owner

fn main(p: Principal<Student, Write>, db: DbRead, out: PrintCapability) -> Result<Int, LookupError>
{
  let _ = db.upsert_for(p, Entry(path: "/a", n: 1))
  db.sum_for(p, .path)
}
`
	res := runSource(t, src, 1, Options{})
	if res.err == nil || res.err.Code != belayerr.ERuntime {
		t.Fatalf("sum over a present String field = %v, want E_RUNTIME", res.err)
	}
}

// TestRowsGroupedAggregateSkipsAbsent pins the grouped family's skip: a
// group is formed only from rows that carry the value field (counts
// included), so an absent row's key never appears in the map.
func TestRowsGroupedAggregateSkipsAbsent(t *testing.T) {
	src := `rows Entry {
  path: String key
  tag: String
  n: Int?
}

role Student
scope Student(id: Int) for Student kind owner

fn main(p: Principal<Student, Write>, db: DbRead) -> Map<String, Int>
{
  let _ = db.upsert_for(p, Entry(path: "/a", tag: "work", n: 7))
  let _ = db.upsert_for(p, Entry(path: "/b", tag: "home"))
  db.sum_by_for(p, .tag, .n)
}
`
	res := runSource(t, src, 1, Options{})
	if res.err != nil {
		t.Fatalf("run: %v", res.err)
	}
	if got := Render(res.val); got != `["work": 7]` {
		t.Fatalf("grouped sum = %s, want only the present row's group", got)
	}
}

// TestRowsNullableRecordInBulkBatch pins the bulk surface: a batch whose
// records mix present and omitted nullable fields inserts cleanly, and the
// stamped read-back keeps each record's own presence shape — absence is
// per-record, never normalized.
func TestRowsNullableRecordInBulkBatch(t *testing.T) {
	src := `rows Entry {
  path: String key
  title: String?
}

role Student
scope Student(id: Int) for Student kind owner

fn main(p: Principal<Student, Write>, db: DbRead) -> Result<List<Row>, DbError>
{
  db.insert_for(p, [Entry(path: "/a", title: "first"), Entry(path: "/b")])
}
`
	res := runSource(t, src, 1, Options{})
	if res.err != nil {
		t.Fatalf("run: %v", res.err)
	}
	caseName, payload := resultOf(t, res.val)
	if caseName != "ok" {
		t.Fatalf("bulk insert = %v, want ok", res.val)
	}
	rows, ok := payload.(ListValue)
	if !ok || len(rows) != 2 {
		t.Fatalf("bulk payload = %v, want a 2-row list", payload)
	}
	first, ok := rows[0].(*RowValue)
	if !ok {
		t.Fatalf("row 0 = %T, want a RowValue", rows[0])
	}
	if got := first.Fields["title"]; got != StringValue("first") {
		t.Fatalf("row 0 title = %v, want the written value", got)
	}
	second, ok := rows[1].(*RowValue)
	if !ok {
		t.Fatalf("row 1 = %T, want a RowValue", rows[1])
	}
	if _, present := second.Fields["title"]; present {
		t.Fatalf("row 1 title = %v, want the omitted key (absence is per-record)", second.Fields["title"])
	}
}

// ---------------------------------------------------------------------------
// The wire round-trip (record-surface arc I4, the map's unchecked step 4):
// absence is expressed by WIRE OMISSION — rowToWire maps only the fields the
// record carries, the child stores exactly those bytes (its fields JSONB
// holds the key never sent), and the read-back (scanRow → decodeRow) returns
// the row with the key STILL absent — absence survives the child unchanged.
// The Secret read-back wrap (§9.2.3) walks present fields only, so it skips
// absent keys: an omitted Secret field wraps nothing and leaks nothing.
// ---------------------------------------------------------------------------

// backendErr is the parked backend failure text ("" when none) — the store
// interface hides the foreign's pending-error seam, so the round-trip tests
// surface it through the same assertion db_bulk_test uses.
func backendErr(s RowStore) string {
	f, ok := s.(interface{ TakeBackendError() string })
	if !ok {
		return ""
	}
	return f.TakeBackendError()
}

// nullableSecretChildSchemas is the child round-trip schema: ONE declared
// table carrying the two corners the wire contract names — a nullable
// `Secret<String>?` field and a nullable `String?` field. The Fields' texts
// are the declared INNER types (absence is not a widened type; the Nullable
// map is the flag, exactly as construct materializes the `?`).
func nullableSecretChildSchemas() map[string]*construct.RowsSchema {
	return map[string]*construct.RowsSchema{
		"Vault": {
			Name:     "Vault",
			Table:    "vault",
			Fields:   map[string]construct.Type{"token": {Text: "Secret<String>"}, "note": {Text: "String"}},
			Order:    []string{"token", "note"},
			Secrecy:  map[string]bool{"token": true},
			Nullable: map[string]bool{"token": true, "note": true},
		},
	}
}

// TestRowsNullableWireRoundTripThroughChild drives the FULL wire absence
// contract through a REAL child (the bundled sqlite engine): write-absent →
// the wire omits the key → the child stores the omission → read-back-absent,
// and a gym REOPEN over the same file still reads the key absent — absence
// survives the child's storage unchanged, per record.
func TestRowsNullableWireRoundTripThroughChild(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "app.sqlite")
	g := twoTableGym(t, dbPath, nullableSecretChildSchemas())
	defer g.Close()
	sv := ScopeValue{Scope: "owner", Role: "Student", User: "s1", Write: true}
	now := int64(1000)

	// The interp-side wire conversion first: an omitted key maps to no wire
	// key. There is no null representation to send — the omission IS the
	// absence (the three-valued trap stays structural).
	wire, err := rowToWire(&RowValue{Fields: map[string]Value{"note": StringValue("hi")}})
	if err != nil {
		t.Fatalf("rowToWire: %v", err)
	}
	if _, present := wire["token"]; present {
		t.Fatalf("wire row carries `token` %v for an omitted record field, want the key omitted", wire["token"])
	}

	// The write: BOTH nullable fields omitted. The child stamps id/owner/org
	// and stores the field map exactly as the wire carried it.
	if _, ok := g.db.InsertFor("vault", sv, now, &RowValue{Fields: map[string]Value{}}); !ok {
		t.Fatalf("all-absent insert: %s", backendErr(g.db))
	}

	// The read-back: the key is STILL absent — the child did not invent a
	// value, and the decodeRow path carried the omission through.
	row, ok := g.db.Row("vault", 1)
	if !ok {
		t.Fatalf("row 1 missing: %s", backendErr(g.db))
	}
	if _, present := row.Fields["token"]; present {
		t.Fatalf("read-back token = %v, want the key absent", row.Fields["token"])
	}
	if _, present := row.Fields["note"]; present {
		t.Fatalf("read-back note = %v, want the key absent", row.Fields["note"])
	}

	// Absence survives the child's storage AND the reopen: a fresh gym over
	// the same file re-declares (idempotent DDL) and reads the same shape.
	g.Close()
	g2 := twoTableGym(t, dbPath, nullableSecretChildSchemas())
	defer g2.Close()
	row, ok = g2.db.Row("vault", 1)
	if !ok {
		t.Fatalf("reopened row 1 missing: %s", backendErr(g2.db))
	}
	if _, present := row.Fields["token"]; present {
		t.Fatalf("reopened token = %v, want absence to survive the reopen", row.Fields["token"])
	}
	if _, present := row.Fields["note"]; present {
		t.Fatalf("reopened note = %v, want absence to survive the reopen", row.Fields["note"])
	}
}

// TestRowsSecretWrapSkipsAbsentKeys pins the §3.7 corner's wire face: an
// ABSENT nullable Secret field wraps nothing on read-back — the no-echo walk
// consults present fields only, so there is no SecretValue for a key the row
// does not carry and no plaintext of it anywhere. The control is the present
// face on the same table: a written Secret value round-trips INTO the opaque
// wrap (the belt unchanged where the value exists).
func TestRowsSecretWrapSkipsAbsentKeys(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "app.sqlite")
	g := twoTableGym(t, dbPath, nullableSecretChildSchemas())
	defer g.Close()
	sv := ScopeValue{Scope: "owner", Role: "Student", User: "s1", Write: true}
	now := int64(1000)

	// Row 1: token omitted, note present. Row 2: token present.
	if _, ok := g.db.InsertFor("vault", sv, now, &RowValue{Fields: map[string]Value{
		"note": StringValue("no token here"),
	}}); !ok {
		t.Fatalf("absent-token insert: %s", backendErr(g.db))
	}
	if _, ok := g.db.InsertFor("vault", sv, now, &RowValue{Fields: map[string]Value{
		"token": StringValue("sk-live-wrap-control"),
	}}); !ok {
		t.Fatalf("present-token insert: %s", backendErr(g.db))
	}

	// Row 1's read-back: NO wrap fired for the absent key — the field is not
	// there at all, never a wrapped or bare value.
	absent, ok := g.db.Row("vault", 1)
	if !ok {
		t.Fatalf("row 1 missing: %s", backendErr(g.db))
	}
	if _, present := absent.Fields["token"]; present {
		t.Fatalf("absent-token row carries `token` %T %v, want the key absent (the wrap skips absent keys)",
			absent.Fields["token"], absent.Fields["token"])
	}
	if got := Display(absent); strings.Contains(got, "sk-live") {
		t.Fatalf("absent-token row renders %q, want no token plaintext anywhere", got)
	}

	// Row 2's read-back (the control): the wrap fires for the PRESENT value —
	// the opaque SecretValue named `<Schema>.<field>`.
	present, ok := g.db.Row("vault", 2)
	if !ok {
		t.Fatalf("row 2 missing: %s", backendErr(g.db))
	}
	sec, ok := present.Fields["token"].(SecretValue)
	if !ok {
		t.Fatalf("present token = %T %v, want the SecretValue wrap", present.Fields["token"], present.Fields["token"])
	}
	if sec.Name != "Vault.token" {
		t.Fatalf("secret name = %q, want Vault.token", sec.Name)
	}
}
