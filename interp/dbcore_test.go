package interp

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/belay-lang/belay/authcore"
	"github.com/belay-lang/belay/construct"
	belayerr "github.com/belay-lang/belay/errors"
	"github.com/belay-lang/belay/internal/dbproto"
	"github.com/belay-lang/belay/syntax"
)

var (
	belayDBOnce sync.Once
	belayDBBin  string
	belayDBErr  error
)

// belayDBBinary builds cmd/belay-db once per test process. The binary the
// persistent client spawns is the source in this repository, not a checked-in
// blob.
func belayDBBinary(t *testing.T) string {
	t.Helper()
	belayDBOnce.Do(func() {
		root, err := testRepoRoot()
		if err != nil {
			belayDBErr = err
			return
		}
		dir, err := os.MkdirTemp("", "belay-db-")
		if err != nil {
			belayDBErr = err
			return
		}
		out := filepath.Join(dir, "belay-db")
		cmd := exec.Command("go", "build", "-o", out, "./cmd/belay-db")
		cmd.Dir = root
		if build, err := cmd.CombinedOutput(); err != nil {
			belayDBErr = err
			t.Logf("go build output: %s", build)
			return
		}
		belayDBBin = out
	})
	if belayDBErr != nil {
		t.Fatalf("build belay-db: %v", belayDBErr)
	}
	return belayDBBin
}

// declaredRowsSchemas is the single declared `rows` schema every db fixture
// uses: a `rows` declaration IS a table declaration (storage-generalization
// §3.1), so the table surface — sandbox materialization AND the child's
// declare-op DDL — comes from this schema. There is no built-in table
// anymore, and the child's declare creates the table EMPTY
// (storage-generalization I5, ruling 5): the only seeding is the app's own
// inserts, which these tests perform through the real db verbs.
func declaredRowsSchemas() map[string]*construct.RowsSchema {
	return map[string]*construct.RowsSchema{
		"Students": {
			Name:  "Students",
			Table: "students",
			Fields: map[string]construct.Type{
				"name":  {Text: "String"},
				"tag":   {Text: "Atom"},
				"value": {Text: "Int"},
			},
			Order: []string{"name", "tag", "value"},
		},
	}
}

// studentsTable is the table the declared Students schema materializes: the
// selector dbTableFor resolves and the wire Table every store call carries.
const studentsTable = "students"

// declaredSandboxGym builds the sandbox-tier gym with the Students schema
// declared: SetProgram materializes the demo-permutation table, and the db
// verbs resolve `students` through dbTableFor's exactly-one-schema path.
func declaredSandboxGym() *Gym {
	g := NewGym(1, nil)
	g.SetProgram(&Program{RowsSchemas: declaredRowsSchemas()})
	return g
}

// sqliteGym installs the persistent SQLite foreign over a fresh temp file and
// returns the gym plus that file's path. Enforce is off so the test does not
// depend on Landlock availability; the path is already confined by the caller
// in production. The Students schema is declared BEFORE the foreign installs,
// and the declared table starts EMPTY (storage-generalization I5, ruling 5) —
// a test that wants rows seeds them through seedSQLiteForeign.
func sqliteGym(t *testing.T, dbPath string) *Gym {
	t.Helper()
	g := NewGym(1, nil)
	g.SetProgram(&Program{RowsSchemas: declaredRowsSchemas()})
	h := &Harness{
		Binaries: map[string]string{"go.sqlite": belayDBBinary(t)},
		Timeout:  10 * time.Second,
	}
	g.SetForeignHarness(h)
	decl := &syntax.ForeignDecl{Name: "go.sqlite", Trusted: true}
	if err := g.SetDBForeign(decl, dbPath, "", DBSeal{Key: testSealKeyEnv}); err != nil {
		t.Fatalf("SetDBForeign: %v", err)
	}
	return g
}

// testSealKeyEnv is a fixed era-1 seal key the interp-level child tests
// deliver (sealed-at-rest I6): the mapped children these tests spawn run in
// SEALED mode, exactly as a door-resolved run does — the wire behavior is
// unchanged (the child opens before filling), so every existing assertion
// here pins the sealed path for free.
const testSealKeyEnv = "era=1:101112131415161718191a1b1c1d1e1f101112131415161718191a1b1c1d1e1f"

// seedSQLiteForeign seeds the declared table through the REAL write path —
// the `db.insert_for` verb a route would call — because declare =
// create-empty (storage-generalization I5, ruling 5): the child-side hidden
// demo seed is GONE. s1 (student@demo.belay) gets four rows and s2
// (other@demo.belay) gets one, which keeps the anti-oracle tooth: s1's
// out-of-scope id 5 is s2's row, so the miss stays a miss and row ids stay
// dense from 1. The same surface is what appSeededScratch mirrors.
func seedSQLiteForeign(t *testing.T, g *Gym) {
	t.Helper()
	db := capOf(t, g, "DbCapability")
	write := func(email string, n int, name, tag string, base int64) {
		t.Helper()
		p := bindPrincipal(t, g, email)
		p.Write = true
		// The v2 (attested) scope claim must carry a live expiry: a freshly
		// bound principal has ExpiresAt 0, and the child refuses a claim
		// without expires_at. One minute is live for the whole test. The v1
		// local claims are unaffected — scopeToWire carries ExpiresAt with
		// Now, so a future expiry reads as live there too.
		p.ExpiresAt = time.Now().Add(time.Minute).UnixMilli()
		for i := 0; i < n; i++ {
			row := &RowValue{Fields: map[string]Value{
				"name":  StringValue(name),
				"tag":   AtomValue(tag),
				"value": IntValue(base + int64(10*i)),
			}}
			v, err := db.Call(nil, "insert_for", []Value{p, row}, 1, 1)
			if err != nil {
				t.Fatalf("seed insert_for (%s): %v", email, err)
			}
			if caseName, _ := resultOf(t, v); caseName != "ok" {
				t.Fatalf("seed insert_for (%s) = %v, want ok", email, v)
			}
		}
	}
	write("student@demo.belay", 4, "Ada", ".alpha", 10)
	write("other@demo.belay", 1, "Babbage", ".beta", 999)
}

// appSeededScratch is the sandbox fixture that mirrors the app-seeded foreign
// state (storage-generalization I5, ruling 5): a declared table starts EMPTY,
// so materialize's 10 determinism rows are deleted and the same rows the
// foreign seeds through insert_for go in through the same InsertFor path.
// ScratchDB.InsertFor stamps ids over the fixture's row count, which Delete
// does not rewind, so the empty table's counter is rewound in-package —
// fixture bookkeeping, not store behavior under test — to keep the ids the
// app-seeded foreign carries (1..5, dense).
func appSeededScratch() *ScratchDB {
	scratch := NewScratchDB(1)
	scratch.Materialize(declaredRowsSchemas())
	for id := int64(1); id <= ScratchRows; id++ {
		scratch.Delete(studentsTable, id)
	}
	tbl := scratch.table(studentsTable)
	tbl.count = 0
	// The emptied-out table's delete marks shadow the re-inserted ids: Row
	// consults the overlay's deleted map BEFORE the overrides, so an id
	// emptied above would answer missing even after InsertFor re-stamps it
	// under the same id. In-package fixture bookkeeping — clear the marks so
	// the app-seeded rows are visible; a production table never carries a
	// delete mark for an id at or below its counter.
	for id := int64(1); id <= ScratchRows; id++ {
		delete(tbl.deleted, id)
	}
	now := demoEpoch.UnixMilli() // any live instant works; InsertFor stamps its own
	seed := func(user string, n int, name, tag string, base int64) {
		sv := ScopeValue{Scope: "owner", Role: "Student", User: user, Write: true}
		for i := 0; i < n; i++ {
			if _, ok := scratch.InsertFor(studentsTable, sv, now, &RowValue{Fields: map[string]Value{
				"name":  StringValue(name),
				"tag":   AtomValue(tag),
				"value": IntValue(base + int64(10*i)),
			}}); !ok {
				panic("scratch seed insert denied")
			}
		}
	}
	seed("s1", 4, "Ada", ".alpha", 10)
	seed("s2", 1, "Babbage", ".beta", 999)
	return scratch
}

// TestDBEngineDeclSelection pins the ruling-6 selection seam: the engine is
// resolved only from an explicit `engine:` clause — there is NO default
// engine. A MAPPED db foreign with no clause refuses loudly with
// E_ENGINE_UNDECLARED, naming the closed engine set; an UNMAPPED db-shaped
// declaration stays inert ((nil, nil), the sandbox tier answers it). Two
// engines are a refusal, never a guess.
func TestDBEngineDeclSelection(t *testing.T) {
	// Mapped db foreign, no `engine:` clause → the loud ruling-6 refusal.
	// The message and hints name the foreign and the closed engine set.
	mapped := &Program{Foreigns: map[string]*syntax.ForeignDecl{
		"go.sqlite": {Name: "go.sqlite", Trusted: true},
	}}
	decl, err := mapped.DBEngineDecl(map[string]bool{"go.sqlite": true})
	if err == nil {
		t.Fatalf("mapped no-clause DBEngineDecl = %v, want E_ENGINE_UNDECLARED", decl)
	}
	if err.Code != belayerr.EEngineUndeclared {
		t.Fatalf("mapped no-clause code = %s, want E_ENGINE_UNDECLARED", err.Code)
	}
	for _, want := range []string{"go.sqlite", "go.sqlite, go.postgres"} {
		if !strings.Contains(err.Msg+"\n"+strings.Join(err.Hints, "\n"), want) {
			t.Fatalf("E_ENGINE_UNDECLARED does not name %q: %s %v", want, err.Msg, err.Hints)
		}
	}

	// Unmapped db-shaped foreign, no clause → inert: (nil, nil). The run
	// without --foreign stays byte-identical to the sandbox tier.
	unmapped := &Program{Foreigns: map[string]*syntax.ForeignDecl{
		"go.sqlite": {Name: "go.sqlite", Trusted: true},
	}}
	decl, err = unmapped.DBEngineDecl(nil)
	if err != nil {
		t.Fatalf("unmapped no-clause DBEngineDecl: %v", err)
	}
	if decl != nil {
		t.Fatalf("unmapped no-clause engine = %v, want nil", decl)
	}

	// Explicit path: a foreign naming `engine: go.sqlite` selects that
	// declaration; it drives the sqlite store.
	ex := &Program{Foreigns: map[string]*syntax.ForeignDecl{
		"go.custom": {Name: "go.custom", Trusted: true, Engine: "go.sqlite"},
	}}
	decl, err = ex.DBEngineDecl(nil)
	if err != nil {
		t.Fatalf("explicit DBEngineDecl: %v", err)
	}
	if decl == nil || decl.Name != "go.custom" {
		t.Fatalf("explicit engine = %v, want go.custom", decl)
	}

	// More than one engine is refused.
	both := &Program{Foreigns: map[string]*syntax.ForeignDecl{
		"go.sqlite": {Name: "go.sqlite", Trusted: true, Engine: "go.sqlite"},
		"go.pg":     {Name: "go.pg", Trusted: true, Engine: "go.sqlite"},
	}}
	if _, err := both.DBEngineDecl(nil); err == nil {
		t.Fatal("two engines: want a refusal")
	}
}

// TestSQLiteForeignScopeAndAntiOracle drives the real SQLite backend through
// the db capability exactly as a route would: s1 sees its four rows, another
// student's row is the SAME answer as a missing row, an admin sees all five
// (the app-seeded surface: 4 rows owned by s1, 1 by s2).
func TestSQLiteForeignScopeAndAntiOracle(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "app.sqlite")
	g := sqliteGym(t, dbPath)
	defer g.Close()
	seedSQLiteForeign(t, g)
	db := capOf(t, g, "DbCapability")
	s1 := bindPrincipal(t, g, "student@demo.belay")
	admin := bindPrincipal(t, g, "admin@demo.belay")

	v, err := db.Call(nil, "row_for", []Value{s1, IntValue(1)}, 1, 1)
	if err != nil {
		t.Fatalf("s1 row 1: %v", err)
	}
	if caseName, _ := resultOf(t, v); caseName != "ok" {
		t.Fatalf("s1 row 1 = %v, want ok", v)
	}
	row := v.(EnumValue).Payload.(*RowValue)
	if owner, _ := row.Fields["owner"].(AtomValue); owner != ".s1" {
		t.Fatalf("row 1 owner = %v, want .s1 (AtomValue convention)", row.Fields["owner"])
	}

	// Out-of-scope is missing, never a denial: no existence oracle over SQL.
	v, err = db.Call(nil, "row_for", []Value{s1, IntValue(5)}, 1, 1)
	if err != nil {
		t.Fatalf("s1 row 5: %v", err)
	}
	if caseName, _ := resultOf(t, v); caseName != "err" || errCase(t, v) != "missing" {
		t.Fatalf("s1 row 5 = %v, want LookupError.missing", v)
	}

	v, _ = db.Call(nil, "count_for", []Value{s1}, 1, 1)
	if got := int64(v.(IntValue)); got != 4 {
		t.Fatalf("s1 scoped count = %d, want 4", got)
	}
	v, _ = db.Call(nil, "count_for", []Value{admin}, 1, 1)
	if got := int64(v.(IntValue)); got != 5 {
		t.Fatalf("admin scoped count = %d, want 5 (the app-seeded surface)", got)
	}

	// The file is a real SQLite database, not the sandbox map.
	raw, rerr := os.ReadFile(dbPath)
	if rerr != nil {
		t.Fatalf("read db file: %v", rerr)
	}
	if len(raw) < 16 || string(raw[:16]) != "SQLite format 3\x00" {
		t.Fatalf("db file is not SQLite: %q", raw[:min(16, len(raw))])
	}
}

// TestSQLiteForeignWritesPersist exercises the write path over real SQL and
// proves persistence: a second process reads the value the first one stored.
func TestSQLiteForeignWritesPersist(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "app.sqlite")
	g := sqliteGym(t, dbPath)
	db := capOf(t, g, "DbCapability")
	seedSQLiteForeign(t, g)
	s1 := bindPrincipal(t, g, "student@demo.belay")
	s1.Write = true

	// The identity columns are the store's: the update names only the record's
	// own fields, and the merge preserves the rest.
	row := &RowValue{Fields: map[string]Value{
		"name":  StringValue("Renamed"),
		"tag":   AtomValue(".alpha"),
		"value": IntValue(7),
	}}
	v, err := db.Call(nil, "update_for", []Value{s1, IntValue(1), row}, 1, 1)
	if err != nil {
		t.Fatalf("update_for: %v", err)
	}
	if caseName, _ := resultOf(t, v); caseName != "ok" {
		t.Fatalf("update_for = %v, want ok", v)
	}
	g.Close()

	// A fresh gym/process reads the persisted row from the same file.
	g2 := sqliteGym(t, dbPath)
	defer g2.Close()
	db2 := capOf(t, g2, "DbCapability")
	s2 := bindPrincipal(t, g2, "student@demo.belay")
	v, err = db2.Call(nil, "row_for", []Value{s2, IntValue(1)}, 1, 1)
	if err != nil {
		t.Fatalf("reopen row 1: %v", err)
	}
	row2 := v.(EnumValue).Payload.(*RowValue)
	if name, _ := row2.Fields["name"].(StringValue); name != "Renamed" {
		t.Fatalf("name after reopen = %v, want Renamed", row2.Fields["name"])
	}
}

// TestSQLiteForeignTTL pins expiry over the real backend: an expired scope
// reads nothing and writes nothing.
func TestSQLiteForeignTTL(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "app.sqlite")
	g := sqliteGym(t, dbPath)
	defer g.Close()
	db := capOf(t, g, "DbCapability")

	expired := PrincipalValue{Role: "Student", User: "s1", ExpiresAt: 1}
	v, err := db.Call(nil, "count_for", []Value{expired}, 1, 1)
	if err != nil {
		t.Fatalf("expired count_for: %v", err)
	}
	if got := int64(v.(IntValue)); got != 0 {
		t.Fatalf("expired count = %d, want 0", got)
	}
	v, _ = db.Call(nil, "row_for", []Value{expired, IntValue(1)}, 1, 1)
	if caseName, _ := resultOf(t, v); caseName != "err" || errCase(t, v) != "missing" {
		t.Fatalf("expired row_for = %v, want missing", v)
	}

	expiredWrite := PrincipalValue{Role: "Student", User: "s1", Write: true, ExpiresAt: 1}
	row := &RowValue{Fields: map[string]Value{"id": IntValue(1), "name": StringValue("x")}}
	v, err = db.Call(nil, "update_for", []Value{expiredWrite, IntValue(1), row}, 1, 1)
	if err != nil {
		t.Fatalf("expired update_for: %v", err)
	}
	if caseName, _ := resultOf(t, v); caseName != "err" || errCase(t, v) != "denied" {
		t.Fatalf("expired update_for = %v, want DbError.denied", v)
	}
}

// TestSQLiteForeignCrashIsLoud pins the failure model: a child that cannot
// start is E_FOREIGN at SetDBForeign, never a silent ScratchDB fallback.
func TestSQLiteForeignCrashIsLoud(t *testing.T) {
	g := NewGym(1, nil)
	g.SetForeignHarness(&Harness{Binaries: map[string]string{"go.sqlite": "/bin/true"}, Timeout: time.Second})
	decl := &syntax.ForeignDecl{Name: "go.sqlite", Trusted: true}
	err := g.SetDBForeign(decl, filepath.Join(t.TempDir(), "app.sqlite"), "", DBSeal{Key: testSealKeyEnv})
	if err == nil {
		t.Fatal("SetDBForeign with an exited child = nil, want E_FOREIGN")
	}
	if err.Code != "E_FOREIGN" {
		t.Fatalf("code = %s, want E_FOREIGN", err.Code)
	}
}

// TestDBEngineDialectPostgres pins increment 1's interp side: the dialect
// table maps the opened engine name to its banner label, and the engine a
// program resolves is exactly the declaration the `engine:` clause names
// (design-sqlite-postgres-spec §2, increment 1) — there is no resolver that
// renames or defaults it (ruling 6).
func TestDBEngineDialectPostgres(t *testing.T) {
	if got := dialectForEngine("go.postgres"); got != "postgres" {
		t.Fatalf("dialectForEngine(go.postgres) = %q, want postgres", got)
	}
	decl := &syntax.ForeignDecl{Name: "go.pg", Trusted: true, Engine: "go.postgres"}
	prog := &Program{Foreigns: map[string]*syntax.ForeignDecl{"go.pg": decl}}
	resolved, err := prog.DBEngineDecl(map[string]bool{"go.pg": true})
	if err != nil {
		t.Fatalf("DBEngineDecl: %v", err)
	}
	if resolved != decl {
		t.Fatalf("resolved engine = %v, want the `engine: go.postgres` declaration", resolved)
	}
}

// TestPostgresForeignNotBuiltRefusal pins the child seam's honest not-built
// refusal (pack-ization increment 1): a go.postgres declaration whose child
// the build does not ship refuses loudly at the resolution seam, naming the
// engine, the pack's child, and the spec — never a silent fallback to the
// sqlite child. The default engine keeps the generic no-binary diagnostic.
func TestPostgresForeignNotBuiltRefusal(t *testing.T) {
	h := &Harness{Binaries: map[string]string{}, Timeout: time.Second}
	decl := &syntax.ForeignDecl{Name: "go.postgres", Trusted: true, Engine: "go.postgres"}
	_, err := startDBClient(h, decl, filepath.Join(t.TempDir(), "app.sqlite"), "", DBSeal{}, DataTrust{}, nil)
	if err == nil {
		t.Fatal("startDBClient for go.postgres with no child = nil, want the not-built refusal")
	}
	if err.Code != "E_FOREIGN" {
		t.Fatalf("code = %s, want E_FOREIGN", err.Code)
	}
	want := "the go.postgres engine's child (belay-db-pg) is not built — the pack ships it; see .redteam/design-sqlite-postgres-spec.md §2"
	if !strings.Contains(err.Msg, want) {
		t.Fatalf("message = %q, want it to name the engine, the child, and the pack", err.Msg)
	}

	// The default engine keeps the generic diagnostic: an unmapped go.sqlite
	// declaration is "no binary provided", not "not built" — the sqlite child
	// is bundled, so its absence is a mapping gap, not a missing pack.
	defaultDecl := &syntax.ForeignDecl{Name: "go.sqlite", Trusted: true}
	_, err = startDBClient(h, defaultDecl, filepath.Join(t.TempDir(), "app.sqlite"), "", DBSeal{}, DataTrust{}, nil)
	if err == nil {
		t.Fatal("startDBClient for unmapped go.sqlite = nil, want E_FOREIGN")
	}
	if !strings.Contains(err.Msg, "no binary provided for foreign `go.sqlite`") {
		t.Fatalf("default-engine message = %q, want the generic no-binary diagnostic", err.Msg)
	}
}

// TestDBWireValueExactOnePointer pins the interpreter-side codec contract: a
// multi-pointer or zero-pointer tagged value from the child is a protocol
// error, not a lossy decode.
func TestDBWireValueExactOnePointer(t *testing.T) {
	for _, bad := range []string{`{}`, `{"i":1,"s":"x"}`, `{"a":".x","b":true}`} {
		var w dbproto.Value
		if err := json.Unmarshal([]byte(bad), &w); err == nil {
			t.Errorf("json.Unmarshal(%s) = %+v, want the exact-one protocol error", bad, w)
		}
	}
	var w dbproto.Value
	if err := json.Unmarshal([]byte(`{"i":0}`), &w); err != nil {
		t.Fatalf("json.Unmarshal({\"i\":0}) = %v, want a valid tagged zero", err)
	}
	if w.I == nil || *w.I != 0 {
		t.Fatalf("decoded = %+v, want I=0", w)
	}
}

// TestSQLiteAttestedScope drives the real foreign over the v2 wire: the
// interpreter signs the scope claim with the shared key (passed to the child
// over fd 3), and the foreign verifies it before building the predicate. A
// scoped read still sees only the principal's rows, and an out-of-scope id is
// the same anti-oracle miss as before.
func TestSQLiteAttestedScope(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "app.sqlite")
	g := NewGym(1, nil)
	g.SetProgram(&Program{RowsSchemas: declaredRowsSchemas()})
	g.SetForeignHarness(&Harness{
		Binaries: map[string]string{"go.sqlite": belayDBBinary(t)},
		Timeout:  10 * time.Second,
	})
	key := bytes.Repeat([]byte{0x5a}, 32)
	g.SetDataTrust(DataTrust{Tier: authcore.TierShared, Key: key, KeySource: authcore.KeySourceFD})
	decl := &syntax.ForeignDecl{Name: "go.sqlite", Trusted: true}
	if err := g.SetDBForeign(decl, dbPath, "", DBSeal{Key: testSealKeyEnv}); err != nil {
		t.Fatalf("SetDBForeign: %v", err)
	}
	defer g.Close()

	db := capOf(t, g, "DbCapability")
	s1 := bindPrincipal(t, g, "student@demo.belay")
	s1.ExpiresAt = time.Now().Add(time.Minute).UnixMilli()
	// Declare = create-empty (I5, ruling 5): the attested seed rides the same
	// insert_for verb under the live s1 write claim.
	seedSQLiteForeign(t, g)

	v, err := db.Call(nil, "count_for", []Value{s1}, 1, 1)
	if err != nil {
		t.Fatalf("attested count_for: %v", err)
	}
	if got := int64(v.(IntValue)); got != 4 {
		t.Fatalf("attested s1 count = %d, want 4", got)
	}
	v, _ = db.Call(nil, "row_for", []Value{s1, IntValue(1)}, 1, 1)
	if caseName, _ := resultOf(t, v); caseName != "ok" {
		t.Fatalf("attested s1 row 1 = %v, want ok", v)
	}
	v, _ = db.Call(nil, "row_for", []Value{s1, IntValue(5)}, 1, 1)
	if caseName, _ := resultOf(t, v); caseName != "err" || errCase(t, v) != "missing" {
		t.Fatalf("attested s1 row 5 = %v, want missing (anti-oracle)", v)
	}
}

// sameRowIDs compares two row slices by id order (the row contents are already
// pinned by the other foreign tests; here the question is WHICH rows the time
// bound selects).
func sameRowIDs(a, b []*RowValue) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		ai, _ := a[i].Fields["id"].(IntValue)
		bi, _ := b[i].Fields["id"].(IntValue)
		if ai != bi {
			return false
		}
	}
	return true
}

// TestSQLiteRowsSinceParity (R2) drives the REAL go.sqlite foreign through the
// scoped range query. The store's clock differs by tier (logical in the gym,
// wall in the foreign), so the parity claim is about the FILTER SEMANTICS on the
// same operations: `since=0` sees exactly the same visible rows as the ScratchDB
// (scope pushdown preserved), a future bound sees none, and an expired scope
// sees none.
func TestSQLiteRowsSinceParity(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "app.sqlite")
	g := sqliteGym(t, dbPath)
	defer g.Close()
	seedSQLiteForeign(t, g)

	admin := bindPrincipal(t, g, "admin@demo.belay")
	s1 := bindPrincipal(t, g, "student@demo.belay")
	adminSV := g.scopeFromPrincipal(admin)
	s1SV := g.scopeFromPrincipal(s1)
	now := g.nowMillis()
	// The scratch fixture mirrors the app-seeded state (I5, ruling 5): the
	// determinism rows are gone, the same app rows go in through InsertFor.
	scratch := appSeededScratch()

	for _, tc := range []struct {
		name string
		sv   ScopeValue
	}{
		{"admin", adminSV},
		{"student", s1SV},
	} {
		want := scratch.RowsSince(studentsTable, tc.sv, now, 0)
		got := g.db.RowsSince(studentsTable, tc.sv, now, 0)
		if !sameRowIDs(want, got) {
			t.Fatalf("%s rows_since(0): sqlite %d rows, scratch %d rows (scope pushdown diverged)",
				tc.name, len(got), len(want))
		}
	}

	// A lower bound in the future sees nothing on either tier.
	future := time.Now().Add(365 * 24 * time.Hour).UnixMilli()
	if n := len(g.db.RowsSince(studentsTable, adminSV, now, future)); n != 0 {
		t.Fatalf("sqlite rows_since(future) = %d rows, want 0", n)
	}
	if n := len(scratch.RowsSince(studentsTable, adminSV, now, future)); n != 0 {
		t.Fatalf("scratch rows_since(future) = %d rows, want 0", n)
	}

	// An expired scope reads nothing, time bound or not.
	expired := adminSV
	expired.ExpiresAt = now - 1
	if n := len(g.db.RowsSince(studentsTable, expired, now, 0)); n != 0 {
		t.Fatalf("sqlite expired rows_since(0) = %d rows, want 0", n)
	}
}

// twoSecretTableSchemas is the multi-table wire's Secret-bearing pair (risk
// register (a) of I1): `Notes` declares a `Secret<String>` field, `Salaries`
// a plain Int — the shape the single-schema read-back pick would have missed
// (a Secret<String> on table B echoing plaintext on table A).
func twoSecretTableSchemas() map[string]*construct.RowsSchema {
	return map[string]*construct.RowsSchema{
		"Notes": {
			Name:    "Notes",
			Table:   "notes",
			Fields:  map[string]construct.Type{"title": {Text: "Secret<String>"}},
			Order:   []string{"title"},
			Secrecy: map[string]bool{"title": true},
		},
		"Salaries": {
			Name:   "Salaries",
			Table:  "salaries",
			Fields: map[string]construct.Type{"amount": {Text: "Int"}},
			Order:  []string{"amount"},
		},
	}
}

// twoTableGym is the sqlite foreign gym over a TWO-schema program (the
// multi-table wire): both tables declare at spawn, one OpDeclare per table.
func twoTableGym(t *testing.T, dbPath string, schemas map[string]*construct.RowsSchema) *Gym {
	t.Helper()
	g := NewGym(1, nil)
	g.SetProgram(&Program{RowsSchemas: schemas})
	h := &Harness{
		Binaries: map[string]string{"go.sqlite": belayDBBinary(t)},
		Timeout:  10 * time.Second,
	}
	g.SetForeignHarness(h)
	decl := &syntax.ForeignDecl{Name: "go.sqlite", Trusted: true}
	if err := g.SetDBForeign(decl, dbPath, "", DBSeal{Key: testSealKeyEnv}); err != nil {
		t.Fatalf("SetDBForeign: %v", err)
	}
	return g
}

// TestSQLiteForeignTwoTableCRUD drives the full declare/CRUD round-trip
// across BOTH tables on ONE child (the multi-table wire, I1): insert,
// select, and update on notes and salaries through the same store handle —
// the per-table registry the declares built serves every selector, and the
// tables' ids are independent sequences.
func TestSQLiteForeignTwoTableCRUD(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "app.sqlite")
	g := twoTableGym(t, dbPath, twoTableRowsSchemas())
	defer g.Close()
	sv := ScopeValue{Scope: "owner", Role: "Student", User: "s1", Write: true}
	now := int64(1000)

	// Insert into both tables (declare = create-empty; the app seeds itself).
	if _, ok := g.db.InsertFor("notes", sv, now, &RowValue{
		Table:  "notes",
		Fields: map[string]Value{"title": StringValue("first")},
	}); !ok {
		t.Fatal("notes insert = denied")
	}
	if _, ok := g.db.InsertFor("notes", sv, now, &RowValue{
		Table:  "notes",
		Fields: map[string]Value{"title": StringValue("second")},
	}); !ok {
		t.Fatal("notes insert 2 = denied")
	}
	if _, ok := g.db.InsertFor("salaries", sv, now, &RowValue{
		Table:  "salaries",
		Fields: map[string]Value{"amount": IntValue(42)},
	}); !ok {
		t.Fatal("salaries insert = denied")
	}

	// Select: each table's rows come back from its own sequence.
	if got := g.db.Count("notes"); got != 2 {
		t.Fatalf("notes count = %d, want 2", got)
	}
	if got := g.db.Count("salaries"); got != 1 {
		t.Fatalf("salaries count = %d, want 1", got)
	}
	row, ok := g.db.Row("notes", 2)
	if !ok {
		t.Fatal("notes row 2 missing")
	}
	if title, _ := row.Fields["title"].(StringValue); title != "second" {
		t.Fatalf("notes row 2 title = %v, want second", row.Fields["title"])
	}
	row, ok = g.db.Row("salaries", 1)
	if !ok {
		t.Fatal("salaries row 1 missing")
	}
	if amount, _ := row.Fields["amount"].(IntValue); amount != 42 {
		t.Fatalf("salaries row 1 amount = %v, want 42", row.Fields["amount"])
	}

	// Update across both tables: the merge writes through each table's own
	// belt.
	updated, ok := g.db.UpdateFor("notes", sv, now, 2, &RowValue{
		Table:  "notes",
		Fields: map[string]Value{"title": StringValue("renamed")},
	})
	if !ok {
		t.Fatal("notes update = denied")
	}
	if title, _ := updated.Fields["title"].(StringValue); title != "renamed" {
		t.Fatalf("notes update read-back = %v, want renamed", updated.Fields["title"])
	}
	updated, ok = g.db.UpdateFor("salaries", sv, now, 1, &RowValue{
		Table:  "salaries",
		Fields: map[string]Value{"amount": IntValue(43)},
	})
	if !ok {
		t.Fatal("salaries update = denied")
	}
	if amount, _ := updated.Fields["amount"].(IntValue); amount != 43 {
		t.Fatalf("salaries update read-back = %v, want 43", updated.Fields["amount"])
	}

	// The persisted state survives a reopen: a fresh gym over the same file
	// re-declares both tables (the DDL is idempotent) and reads both.
	g.Close()
	g2 := twoTableGym(t, dbPath, twoTableRowsSchemas())
	defer g2.Close()
	row, ok = g2.db.Row("notes", 2)
	if !ok {
		t.Fatal("reopened notes row 2 missing")
	}
	if title, _ := row.Fields["title"].(StringValue); title != "renamed" {
		t.Fatalf("reopened notes row 2 title = %v, want renamed", row.Fields["title"])
	}
	row, ok = g2.db.Row("salaries", 1)
	if !ok {
		t.Fatal("reopened salaries row 1 missing")
	}
	if amount, _ := row.Fields["amount"].(IntValue); amount != 43 {
		t.Fatalf("reopened salaries row 1 amount = %v, want 43", row.Fields["amount"])
	}
}

// TestSQLiteForeignTwoTableSecretNoEcho is the multi-table wire's dedicated
// cross-table no-echo test (risk register (a)): a `Secret<String>` field
// declared on table B (Notes.title) must NEVER surface on table A's
// (Salaries) read-backs — the read-back layer is per-table now, keyed by the
// addressed table's own secrecy set — and table B's own read-back still
// wraps the field as the opaque SecretValue (the no-echo belt unchanged).
func TestSQLiteForeignTwoTableSecretNoEcho(t *testing.T) {
	const marker = "sk-live-two-table-noecho"
	dbPath := filepath.Join(t.TempDir(), "app.sqlite")
	g := twoTableGym(t, dbPath, twoSecretTableSchemas())
	defer g.Close()
	sv := ScopeValue{Scope: "owner", Role: "Student", User: "s1", Write: true}
	now := int64(1000)

	// The app's own plaintext rides the memberwise seam into Notes.title
	// (I7): a String, no widening, no laundering. Salaries gets its plain
	// Int beside it on the SAME child.
	if _, ok := g.db.InsertFor("notes", sv, now, &RowValue{
		Table:  "notes",
		Fields: map[string]Value{"title": StringValue(marker)},
	}); !ok {
		t.Fatal("notes insert = denied")
	}
	if _, ok := g.db.InsertFor("salaries", sv, now, &RowValue{
		Table:  "salaries",
		Fields: map[string]Value{"amount": IntValue(77)},
	}); !ok {
		t.Fatal("salaries insert = denied")
	}

	// CROSS-TABLE NO-ECHO: Salaries' read-back is a plain Int. No SecretValue
	// wrap (that is Notes' secrecy set, not Salaries'), and — the actual
	// hazard the old single-schema pick carried — no plaintext of the
	// Notes secret anywhere in the row.
	row, ok := g.db.Row("salaries", 1)
	if !ok {
		t.Fatal("salaries row 1 missing")
	}
	if _, wrapped := row.Fields["amount"].(SecretValue); wrapped {
		t.Fatalf("salaries amount came back as a SecretValue %v — table A must not consult table B's secrecy set", row.Fields["amount"])
	}
	if amount, _ := row.Fields["amount"].(IntValue); amount != 77 {
		t.Fatalf("salaries amount = %v, want 77 (plain Int read-back)", row.Fields["amount"])
	}
	for name, v := range row.Fields {
		if name == "amount" || name == "id" || name == "owner" || name == "org" || name == "created_at" {
			continue
		}
		t.Fatalf("salaries row carries unexpected field %q = %v (a cross-table leak shape)", name, v)
	}
	if strings.Contains(renderValue(t, row), marker) {
		t.Fatalf("salaries row renders the Notes secret marker — cross-table echo")
	}

	// The second salary row read (the list shape) carries the same guarantee.
	rows := g.db.Rows("salaries")
	if len(rows) != 1 {
		t.Fatalf("salaries rows = %d, want 1", len(rows))
	}

	// TABLE B's OWN read-back: the wrap fires — the field is the opaque
	// SecretValue named `<Schema>.<field>`, and the stored value rides
	// unexported (only a declared sink reads it; a render shows the name).
	nrow, ok := g.db.Row("notes", 1)
	if !ok {
		t.Fatal("notes row 1 missing")
	}
	sec, ok := nrow.Fields["title"].(SecretValue)
	if !ok {
		t.Fatalf("notes title = %T %v, want the SecretValue wrap", nrow.Fields["title"], nrow.Fields["title"])
	}
	if sec.Name != "Notes.title" {
		t.Fatalf("secret name = %q, want Notes.title", sec.Name)
	}
}

// renderValue renders a row the way a display path would (the anti-oracle's
// concern is the RENDERED form, not the Go type).
func renderValue(t *testing.T, row *RowValue) string {
	t.Helper()
	var sb strings.Builder
	for _, v := range row.Fields {
		sb.WriteString(Display(v))
	}
	return sb.String()
}
