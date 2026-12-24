package interp

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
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

// ---------------------------------------------------------------------------
// The child-set pins (the concurrency arc I3, design-concurrency §5.5 + §9.3).
// The dbClient is the CHILD-SET MANAGER now; these tests drive it over
// test-double children — in-proc io.Pipe fakes that speak the newline-JSON
// child protocol — so the pins hold at set sizes the v1 constant does not
// build, exactly as §5.5's proof/pin asks: test doubles, not real pool
// children (the pool increment's harness work is I8's).
//
// The pins:
//   - the wire-identity golden (§5.5's v1 behavior-identity pin): at set size
//     1 the parent's wire traffic is the historical single-pipe traffic,
//     byte for byte — same IDs from one set-wide counter, same declare
//     sequence, same v1 claim bytes;
//   - the broadcast-declare pin (req b): every child of the set receives the
//     health handshake and the SAME declare sequence, so each child holds ALL
//     tables, and the broadcast bypasses the routing policy;
//   - the dbRoutePolicy pin (req e): routeAll is v1's whole policy, and a
//     test-double policy routes reads and writes to different children of a
//     two-child set without touching the call path — pluggability, proven;
//   - the set-wide ID pin (req a): concurrent ops across the set mint
//     DISTINCT Request.IDs from the ONE per-client counter — the exact
//     bake-in §5.5(a) forbids (a per-pipe counter) shows up here as duplicate
//     IDs across the two fakes, so the pin catches it even at v1's
//     serialization;
//   - the claim-coverage pin (req c): a v3 claim binds exactly the tenancy
//     facts the MAC covers and names NO child, so the same claim verifies
//     against any child holding the shared key.
// ---------------------------------------------------------------------------

// fakeDBChild is one test-double child of a set: a dbChild whose pipes are
// in-proc os.Pipes and whose "process" is the serve goroutine below. It
// records every request line byte-for-byte (the parent's wire traffic — the
// bytes the wire-identity pin compares) and answers each request through the
// caller's handler with the request's own ID echoed back, exactly as a real
// child must.
type fakeDBChild struct {
	child *dbChild

	// the pipe ends the fake's own loop owns; closed in stop
	reqR  *os.File // reads what the parent writes to child.stdin
	respW *os.File // writes what child.stdout reads

	mu       sync.Mutex
	frames   [][]byte          // raw request lines, including the '\n'
	requests []dbproto.Request // the decoded requests, in arrival order

	done chan struct{} // closed when the serve loop exits
}

// newFakeDBChild builds one fake child. handle answers one decoded request;
// the returned Response's ID is assigned by the loop (a real child echoes the
// request's ID — the same rule roundTripLocked verifies).
func newFakeDBChild(t *testing.T, handle func(dbproto.Request) dbproto.Response) *fakeDBChild {
	t.Helper()
	reqR, reqW, err := os.Pipe()
	if err != nil {
		t.Fatalf("fake child request pipe: %v", err)
	}
	respR, respW, err := os.Pipe()
	if err != nil {
		t.Fatalf("fake child response pipe: %v", err)
	}
	f := &fakeDBChild{reqR: reqR, respW: respW, done: make(chan struct{})}
	// The command is never started: the fake's "process" is the serve loop.
	// Close/Wait on an unstarted Cmd are the no-ops the dbChild cleanup paths
	// already treat as ignorable (Process is nil, Wait errors).
	f.child = &dbChild{
		cmd:         exec.Command("belay-test-fake-child"),
		stdin:       reqW,
		stdout:      bufio.NewReaderSize(respR, 1<<20),
		stderr:      &lockedBuffer{limit: harnessStderrLimit},
		scratch:     t.TempDir(),
		confinement: "test double (in-proc pipe child)",
	}
	go f.serve(reqR, respW, handle)
	t.Cleanup(f.stop)
	return f
}

// serve is the fake child's main loop: one framed request per line in, one
// framed response per line out — the newline-JSON protocol, verbatim.
func (f *fakeDBChild) serve(reqR, respW *os.File, handle func(dbproto.Request) dbproto.Response) {
	defer func() {
		_ = respW.Close()
		close(f.done)
	}()
	r := bufio.NewReader(reqR)
	for {
		line, err := r.ReadBytes('\n')
		if err != nil {
			return // EOF: the parent closed the set — a real child exits too
		}
		f.mu.Lock()
		f.frames = append(f.frames, append([]byte(nil), line...))
		f.mu.Unlock()
		var req dbproto.Request
		if err := json.Unmarshal(dbproto.TrimFrameNewline(line), &req); err != nil {
			return // a protocol violation ends the fake, like a real child
		}
		f.mu.Lock()
		f.requests = append(f.requests, req)
		f.mu.Unlock()
		resp := handle(req)
		resp.ID = req.ID
		out, err := json.Marshal(resp)
		if err != nil {
			return
		}
		if _, err := respW.Write(append(out, '\n')); err != nil {
			return
		}
	}
}

// stop tears the fake down in dependency order: close the set's stdin (the
// child's shutdown path: pipe, kill-if-any, wait), wait for the loop, then
// close the remaining fds.
func (f *fakeDBChild) stop() {
	f.child.shutdown()
	select {
	case <-f.done:
	case <-time.After(5 * time.Second):
	}
	_ = f.reqR.Close()
	_ = f.respW.Close()
}

// recordedFrames returns the raw request lines the fake saw.
func (f *fakeDBChild) recordedFrames() [][]byte {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([][]byte, len(f.frames))
	copy(out, f.frames)
	return out
}

// recordedRequests returns the decoded requests the fake saw.
func (f *fakeDBChild) recordedRequests() []dbproto.Request {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]dbproto.Request, len(f.requests))
	copy(out, f.requests)
	return out
}

// newFakeChildSet builds a client over n fake children with the given policy.
// Every cleanup registers itself; Close of the returned client is the test's
// to do (the fakes' stop handles the pipes).
func newFakeChildSet(t *testing.T, n int, policy dbRoutePolicy, handle func(dbproto.Request) dbproto.Response) (*dbClient, []*fakeDBChild) {
	t.Helper()
	c := &dbClient{policy: policy, timeout: 10 * time.Second}
	var fakes []*fakeDBChild
	for i := 0; i < n; i++ {
		f := newFakeDBChild(t, handle)
		c.children = append(c.children, f.child)
		fakes = append(fakes, f)
	}
	return c, fakes
}

// stampedFakeRow is the fake child's canned stamped row: the tenancy columns
// a real child stamps (id, owner, org, created_at) plus the declared fields.
// The store's belt re-checks the owner against the scope, so the row must
// carry it.
func stampedFakeRow(id int64, name string) dbproto.Row {
	return dbproto.Row{Fields: map[string]dbproto.Value{
		"id":         dbproto.NewInt(id),
		"name":       dbproto.NewString(name),
		"tag":        dbproto.NewAtom(".alpha"),
		"value":      dbproto.NewInt(10),
		"owner":      dbproto.NewAtom(".s1"),
		"org":        dbproto.NewAtom(".sch1"),
		"created_at": dbproto.NewInt(1000),
	}}
}

// TestDBChildSetWireIdentity is §5.5's v1 behavior-identity pin: at set size
// 1, the parent's wire traffic over one fixed op sequence is the historical
// single-pipe traffic BYTE FOR BYTE — the health handshake id 1, one declare
// per table in sorted order, then the data ops with sequential set-wide IDs
// and the v1 plain claim's exact bytes. The expected frames below are
// hand-written (a golden, not a re-encode), so a change to the ID allocator,
// the declare sequence, the claim shape, or the framing fails loudly — the
// cheap pin that makes I8's N-child pin a comparison.
func TestDBChildSetWireIdentity(t *testing.T) {
	handle := func(req dbproto.Request) dbproto.Response {
		switch req.Op {
		case dbproto.OpHealth, dbproto.OpDeclare, dbproto.OpDeleteFor:
			return dbproto.Response{OK: true}
		case dbproto.OpCount, dbproto.OpCountFor:
			n := int64(0)
			return dbproto.Response{OK: true, Count: &n}
		case dbproto.OpRowsFor:
			return dbproto.Response{OK: true}
		case dbproto.OpRowFor, dbproto.OpInsertFor, dbproto.OpUpdateFor:
			name := "Ada"
			if req.Row != nil {
				if v, ok := req.Row["name"]; ok && v.S != nil {
					name = *v.S
				}
			}
			id := req.RowID
			if id == 0 {
				id = 1
			}
			row := stampedFakeRow(id, name)
			return dbproto.Response{OK: true, Found: true, Row: &row}
		case dbproto.OpSumFor:
			v := int64(42)
			return dbproto.Response{OK: true, Value: &v}
		default:
			return dbproto.Response{OK: false, Error: "the wire-identity fixture does not serve op " + req.Op}
		}
	}
	c, fakes := newFakeChildSet(t, 1, routeAll, handle)
	store := &dbForeignStore{client: c}

	// The Students schema rides the spawn exactly as a real run's does.
	schema, err := buildSchemaMeta(declaredRowsSchemas()["Students"], "go.sqlite")
	if err != nil {
		t.Fatalf("buildSchemaMeta: %v", err)
	}
	if serr := c.bootstrapChild(fakes[0].child, []*dbproto.SchemaMeta{schema}, "go.sqlite"); serr != nil {
		t.Fatalf("bootstrapChild: %v", serr)
	}

	// The scripted op sequence, through the REAL store surface (the belt and
	// the scope rendering are production code, so the golden covers their
	// bytes too).
	sv := ScopeValue{Scope: "owner", Role: "Student", User: "s1", Write: true}
	now := int64(1000)
	if got := store.Count(studentsTable); got != 0 {
		t.Fatalf("count = %d, want 0", got)
	}
	if rows := store.RowsFor(studentsTable, sv, now); len(rows) != 0 {
		t.Fatalf("rows_for = %d rows, want 0", len(rows))
	}
	if got := store.CountFor(studentsTable, sv, now); got != 0 {
		t.Fatalf("count_for = %d, want 0", got)
	}
	inserted, ok := store.InsertFor(studentsTable, sv, now, &RowValue{Table: studentsTable,
		Fields: map[string]Value{"name": StringValue("Ada")}})
	if !ok {
		t.Fatal("insert_for = denied, want ok")
	}
	if name, _ := inserted.Fields["name"].(StringValue); name != "Ada" {
		t.Fatalf("insert read-back name = %v, want Ada", inserted.Fields["name"])
	}
	updated, ok := store.UpdateFor(studentsTable, sv, now, 1, &RowValue{Table: studentsTable,
		Fields: map[string]Value{"name": StringValue("Renamed")}})
	if !ok {
		t.Fatal("update_for = denied, want ok")
	}
	if name, _ := updated.Fields["name"].(StringValue); name != "Renamed" {
		t.Fatalf("update read-back name = %v, want Renamed", updated.Fields["name"])
	}
	if ok := store.DeleteFor(studentsTable, sv, now, 1); !ok {
		t.Fatal("delete_for = denied, want ok")
	}
	if got, status := store.AggregateFor(studentsTable, sv, now, "sum", "value"); got != 42 || status != AggValue {
		t.Fatalf("sum_for = (%d, %v), want (42, AggValue)", got, status)
	}
	if msg := store.TakeBackendError(); msg != "" {
		t.Fatalf("the fixture parked a backend error: %s", msg)
	}

	// THE GOLDEN: the recorded frames are the expected bytes, in order.
	want := []string{
		`{"id":1,"op":"health"}`,
		`{"id":2,"op":"declare","schema":{"table":"students","fields":[{"name":"name","type":"String"},{"name":"tag","type":"Atom"},{"name":"value","type":"Int"}]}}`,
		`{"id":3,"op":"count","table":"students"}`,
		`{"id":4,"op":"rows_for","table":"students","scope":{"version":1,"kind":"owner","owner":"s1","table":"students","write":true,"now":1000}}`,
		`{"id":5,"op":"count_for","table":"students","scope":{"version":1,"kind":"owner","owner":"s1","table":"students","write":true,"now":1000}}`,
		`{"id":6,"op":"insert_for","table":"students","scope":{"version":1,"kind":"owner","owner":"s1","table":"students","write":true,"now":1000},"row":{"name":{"s":"Ada"}}}`,
		`{"id":7,"op":"row_for","table":"students","scope":{"version":1,"kind":"owner","owner":"s1","table":"students","write":true,"now":1000},"row_id":1}`,
		`{"id":8,"op":"update_for","table":"students","scope":{"version":1,"kind":"owner","owner":"s1","table":"students","write":true,"now":1000},"row_id":1,"row":{"name":{"s":"Renamed"}}}`,
		`{"id":9,"op":"row_for","table":"students","scope":{"version":1,"kind":"owner","owner":"s1","table":"students","write":true,"now":1000},"row_id":1}`,
		`{"id":10,"op":"delete_for","table":"students","scope":{"version":1,"kind":"owner","owner":"s1","table":"students","write":true,"now":1000},"row_id":1}`,
		`{"id":11,"op":"sum_for","table":"students","scope":{"version":1,"kind":"owner","owner":"s1","table":"students","write":true,"now":1000},"field":"value"}`,
	}
	frames := fakes[0].recordedFrames()
	if len(frames) != len(want) {
		t.Fatalf("recorded %d frames, want %d:\n%s", len(frames), len(want), rawFrameDump(frames))
	}
	for i, got := range frames {
		if string(got) != want[i]+"\n" {
			t.Fatalf("frame %d wire bytes diverged:\n got  %s\n want %s", i, got, want[i]+"\n")
		}
	}
	// One set-wide counter: eleven frames, nextID 11 — the per-client counter
	// (req a), not a per-pipe one, and the framing carries no routing field
	// (§5.5 g-iv: no "which child" anywhere in these bytes).
	if got := c.nextID; got != int64(len(want)) {
		t.Fatalf("nextID = %d, want %d (the set-wide counter's final value)", got, len(want))
	}
}

// rawFrameDump renders recorded frames for a failure message.
func rawFrameDump(frames [][]byte) string {
	var sb strings.Builder
	for i, f := range frames {
		sb.WriteString(fmt.Sprintf("  %d: %s", i, f))
	}
	return sb.String()
}

// TestDBDeclareBroadcastReachesEveryChild is req b's pin over a set of TWO
// fake children: bootstrapChild (the broadcast the real spawn runs) gives
// EVERY child the health handshake and the SAME declare sequence, so each
// child's table registry holds ALL declared tables and any child can serve
// any op the policy routes to it. The set-wide ID counter numbers the whole
// broadcast sequentially across both children (req a) — child 0 gets 1..3,
// child 1 gets 4..6 — and the routing policy is NEVER consulted: a declare
// is a set operation, not a routed one. A policy that routed declares would
// leave the un-picked children holding an empty registry the moment the set
// grows past one.
func TestDBDeclareBroadcastReachesEveryChild(t *testing.T) {
	handle := func(dbproto.Request) dbproto.Response { return dbproto.Response{OK: true} }
	rec := &routingRecord{}
	c, fakes := newFakeChildSet(t, 2, rec.policy, handle)

	notes, err := buildSchemaMeta(twoTableRowsSchemas()["Notes"], "go.sqlite")
	if err != nil {
		t.Fatalf("buildSchemaMeta(notes): %v", err)
	}
	salaries, err := buildSchemaMeta(twoTableRowsSchemas()["Salaries"], "go.sqlite")
	if err != nil {
		t.Fatalf("buildSchemaMeta(salaries): %v", err)
	}
	metas := []*dbproto.SchemaMeta{notes, salaries} // the sorted order dbSchemaMetas builds

	for _, child := range c.children {
		if serr := c.bootstrapChild(child, metas, "go.sqlite"); serr != nil {
			t.Fatalf("bootstrapChild: %v", serr)
		}
	}

	wantFrames := []string{
		`{"id":%d,"op":"health"}`,
		`{"id":%d,"op":"declare","schema":{"table":"notes","fields":[{"name":"title","type":"String"}]}}`,
		`{"id":%d,"op":"declare","schema":{"table":"salaries","fields":[{"name":"amount","type":"Int"}]}}`,
	}
	// EVERY child holds ALL tables (req b), with the SAME sequence; the IDs
	// are the set-wide counter's, sequential across the broadcast (req a).
	for i, f := range fakes {
		frames := f.recordedFrames()
		if len(frames) != len(wantFrames) {
			t.Fatalf("child %d recorded %d frames, want %d:\n%s", i, len(frames), len(wantFrames), rawFrameDump(frames))
		}
		for j, frame := range frames {
			want := fmt.Sprintf(wantFrames[j], i*len(wantFrames)+j+1)
			if string(frame) != want+"\n" {
				t.Fatalf("child %d frame %d:\n got  %s\n want %s", i, j, frame, want+"\n")
			}
		}
		reqs := f.recordedRequests()
		tables := map[string]bool{}
		for _, req := range reqs {
			if req.Op == dbproto.OpDeclare {
				tables[req.Schema.Table] = true
			}
		}
		if !tables["notes"] || !tables["salaries"] {
			t.Fatalf("child %d's registry got tables %v, want notes AND salaries (each child holds ALL tables)", i, tables)
		}
	}
	// The broadcast bypassed the policy: zero routed ops.
	if got := len(rec.ops); got != 0 {
		t.Fatalf("the broadcast consulted the routing policy %d times — a declare is a set operation, not a routed one", got)
	}
}

// routingRecord is the policy test-double's recorder: it routes writes to
// child 0 and reads to child 1 and remembers what it was asked.
type routingRecord struct {
	mu  sync.Mutex
	ops []string
}

func (r *routingRecord) policy(op dbOp, _ childSet) childRef {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.ops = append(r.ops, op.req.Op)
	if op.write() {
		return 0
	}
	return 1
}

// TestDBRoutePolicyPluggable is req e's pin: the policy is a plain function
// the manager consults per op — a test-double that splits reads and writes
// across a two-child set routes each op to the child its class names, WITHOUT
// touching the call path (the pool increment is a new function plus tests,
// not a rewrite). routeAll is pinned as v1's whole policy — it names child 0
// whatever the set holds, which is exactly why widening the set replaces the
// policy — and a policy naming a child outside the set is refused
// fail-closed, never guessed.
func TestDBRoutePolicyPluggable(t *testing.T) {
	handle := func(req dbproto.Request) dbproto.Response {
		if req.Op == dbproto.OpCountFor || req.Op == dbproto.OpRowsFor {
			n := int64(0)
			return dbproto.Response{OK: true, Count: &n}
		}
		return dbproto.Response{OK: true}
	}
	rec := &routingRecord{}
	c, fakes := newFakeChildSet(t, 2, rec.policy, handle)

	// A read lands on child 1; a write lands on child 0 — the policy chose,
	// the framing learned nothing.
	if _, err := c.call(dbproto.Request{Op: dbproto.OpRowsFor, Table: studentsTable}); err != nil {
		t.Fatalf("rows_for through the double: %v", err)
	}
	if _, err := c.call(dbproto.Request{Op: dbproto.OpInsertFor, Table: studentsTable}); err != nil {
		t.Fatalf("insert_for through the double: %v", err)
	}
	if got := len(fakes[1].recordedRequests()); got != 1 {
		t.Fatalf("child 1 served %d ops, want 1 (the read)", got)
	}
	if got := len(fakes[0].recordedRequests()); got != 1 {
		t.Fatalf("child 0 served %d ops, want 1 (the write)", got)
	}
	if fakes[0].recordedRequests()[0].Op != dbproto.OpInsertFor {
		t.Fatalf("child 0 served %q, want the write-class op", fakes[0].recordedRequests()[0].Op)
	}
	if fakes[1].recordedRequests()[0].Op != dbproto.OpRowsFor {
		t.Fatalf("child 1 served %q, want the read-class op", fakes[1].recordedRequests()[0].Op)
	}

	// routeAll is v1's policy: child 0, at any set size — the degenerate
	// broadcast that widening must replace (a wider set with routeAll would
	// pin every op to child 0).
	if got := routeAll(dbOp{}, childSet{fakes[0].child}); got != 0 {
		t.Fatalf("routeAll over a one-child set = %d, want 0", got)
	}
	if got := routeAll(dbOp{}, childSet{fakes[0].child, fakes[1].child}); got != 0 {
		t.Fatalf("routeAll over a two-child set = %d, want 0 (routeAll is v1's, not a pool policy)", got)
	}

	// Fail-closed: a policy naming a child outside the set is a programming
	// error the manager refuses, and the set survives the refusal (a routing
	// bug is not a transport failure).
	for _, bad := range []childRef{5, -1} {
		badC := &dbClient{
			policy:   func(dbOp, childSet) childRef { return bad },
			timeout:  5 * time.Second,
			children: childSet{fakes[0].child, fakes[1].child},
		}
		for round := 0; round < 2; round++ {
			_, err := badC.call(dbproto.Request{Op: dbproto.OpCountFor, Table: studentsTable})
			if err == nil {
				t.Fatalf("policy ref %d: call %d = nil error, want the fail-closed refusal", bad, round)
			}
			want := fmt.Sprintf("the routing policy named child %d outside the set's 2 children", int(bad))
			if !strings.Contains(err.Error(), want) {
				t.Fatalf("policy ref %d: error = %v, want it to name the out-of-set child", bad, err)
			}
		}
	}
}

// TestDBRoutePolicyRawTransportSeamPlumbed is I5's seam-presence pin
// (design-record-surface §5.3 — PLUMB, NOT PROGRAM): the rawTransport route —
// the pack-SQL seam's transport (pack-owned SQL, values-only, §5.1) — is named
// in the policy's contract, and this pin holds the seam OPEN without
// programming the route: no op, no wire tag, no child handler. It proves the
// three facts the future route needs from the landed shape:
//
//  1. The signature ADMITS a non-SQL route without change: a policy
//     implementation shaped exactly like dbRoutePolicy classifies a
//     raw-transport-class op and names a child of the set. The classification
//     below uses rawTransportProbeOp — the TEST's stand-in marker for the
//     future route's op class, never a protocol op (it crosses no wire: this
//     test touches no pipe; the real classification is the future route's
//     own, and dbOp is a parent-side struct that widens without changing the
//     signature).
//  2. The route decision never touches the framing: the policy returns a
//     childRef — the same value type v1's routeAll returns — and the wire
//     carries no "which child"/"which route" field (req g-iv holds by
//     construction; TestDBChildSetWireIdentity keeps v1's traffic byte-exact).
//  3. v1 behavior is unchanged: routeAll routes EVERY op — including the
//     raw-transport-shaped one — to child 0, transport-blind. The named route
//     changes nothing until a future policy is installed.
func TestDBRoutePolicyRawTransportSeamPlumbed(t *testing.T) {
	// rawTransportProbeOp is the test's stand-in for the future raw-transport
	// op class (design-record-surface §5.3): no op tag, no wire tag, no child
	// handler lands with the seam — I5 plumbs, never programs. The string is
	// deliberately outside dbproto's op vocabulary and never crosses a wire.
	const rawTransportProbeOp = "raw_transport_probe"

	set := childSet{
		&dbChild{confinement: "probe child 0"},
		&dbChild{confinement: "probe child 1"},
	}
	// The future route's policy shape, expressed at the landed signature: a
	// raw-transport-class op routes to the child that hosts the stream
	// handler; every other op routes exactly as v1 would. Same function type,
	// same input, same return — no widening, no second connection path.
	var rawTransportPolicy dbRoutePolicy = func(op dbOp, s childSet) childRef {
		if op.req.Op == rawTransportProbeOp {
			return 1
		}
		return 0
	}
	rawOp := dbOp{req: dbproto.Request{ID: 7, Op: rawTransportProbeOp, Table: "notes"}}
	if got := rawTransportPolicy(rawOp, set); got != 1 {
		t.Fatalf("raw-transport-shaped op routed to child %d, want the route-named child 1", got)
	}
	frameOp := dbOp{req: dbproto.Request{ID: 8, Op: dbproto.OpCountFor, Table: "notes"}}
	if got := rawTransportPolicy(frameOp, set); got != 0 {
		t.Fatalf("frame-loop op routed to child %d, want child 0 (the non-raw class)", got)
	}
	// The decision is over the SAME dbOp the manager hands every policy: the
	// request's set-wide ID is already assigned when the policy runs (req a),
	// so a raw-transport route inherits the set-wide ID discipline for free.
	if rawOp.req.ID != 7 || frameOp.req.ID != 8 {
		t.Fatalf("the policy's input ops lost their set-wide IDs: %d/%d", rawOp.req.ID, frameOp.req.ID)
	}

	// v1 behavior unchanged: routeAll is transport-blind — the
	// raw-transport-shaped op routes to child 0 like every op, so installing
	// nothing keeps the wire byte-identical to the single-pipe client.
	if got := routeAll(rawOp, set); got != 0 {
		t.Fatalf("routeAll over the raw-transport-shaped op = %d, want 0 (v1's whole policy, unchanged)", got)
	}
	if got := routeAll(frameOp, set); got != 0 {
		t.Fatalf("routeAll over a frame-loop op = %d, want 0", got)
	}
}

// TestDBChildSetIDsUniqueUnderConcurrentOps is req a's pin: 32 goroutines
// fire 256 ops through the set at once (the manager serializes the round
// trips, but the CALLERS do not), and the union of the IDs the two fake
// children saw on the wire is 256 DISTINCT values from the ONE per-client
// counter. This is the exact bake-in §5.5(a) forbids, made loud: a per-pipe
// counter shows up here as duplicate IDs across the two children (both
// starting at 1), a collision being a correctness bug the day the set grows
// past one pipe. The classes are mixed so both sides of the pluggable policy
// get traffic, and every response matched its request (the manager's set-wide
// matching held under load).
func TestDBChildSetIDsUniqueUnderConcurrentOps(t *testing.T) {
	handle := func(req dbproto.Request) dbproto.Response {
		if req.Op == dbproto.OpCountFor || req.Op == dbproto.OpRowsFor {
			n := int64(0)
			return dbproto.Response{OK: true, Count: &n}
		}
		return dbproto.Response{OK: true}
	}
	rec := &routingRecord{}
	c, fakes := newFakeChildSet(t, 2, rec.policy, handle)

	const workers = 32
	const perWorker = 8
	var wg sync.WaitGroup
	var callErrs atomic.Int64
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			for i := 0; i < perWorker; i++ {
				req := dbproto.Request{Op: dbproto.OpInsertFor, Table: studentsTable}
				if w%2 == 0 {
					req.Op = dbproto.OpCountFor
				}
				if _, err := c.call(req); err != nil {
					callErrs.Add(1)
					t.Errorf("concurrent call %d/%d: %v", w, i, err)
					return
				}
			}
		}(w)
	}
	wg.Wait()
	if got := callErrs.Load(); got != 0 {
		t.Fatalf("%d concurrent calls failed", got)
	}

	seen := make(map[int64]bool, workers*perWorker)
	for _, f := range fakes {
		for _, req := range f.recordedRequests() {
			if seen[req.ID] {
				t.Fatalf("Request.ID %d appeared twice across the set — a duplicated mint or a per-pipe counter (req a forbids both)", req.ID)
			}
			seen[req.ID] = true
		}
	}
	if len(seen) != workers*perWorker {
		t.Fatalf("saw %d distinct IDs, want %d (a lost or duplicated mint)", len(seen), workers*perWorker)
	}
	if got := c.nextID; got != int64(workers*perWorker) {
		t.Fatalf("nextID = %d, want %d (ONE counter over the whole set)", got, workers*perWorker)
	}
	// Both classes routed: the mixed load crossed the pluggable policy.
	if len(rec.ops) != workers*perWorker {
		t.Fatalf("the policy saw %d ops, want %d", len(rec.ops), workers*perWorker)
	}
}

// TestDBScopeClaimChildAgnostic is req c's pin: a v3 claim binds exactly the
// tenancy facts the MAC covers — kind, owner, org, write, table, expiry,
// scope id — and names NO child, so the same claim verifies identically
// against ANY child holding the shared key. Three layers:
//
//  1. the coverage pin: the claim rebuilt from the wire scope's fields re-MACs
//     to the identical MAC — the MAC input is exactly the tenancy facts on
//     the wire, with no hidden input;
//  2. the field-set pin: authcore.ScopeClaim's fields are exactly the
//     tenancy facts plus the liveness authority — a future child-identifying
//     field on a claim is a design-epoch break (§5.5 c's standing rule:
//     claims are minted at check time and verified at serve time, so a
//     portable claim must survive the set's size changing between the two),
//     and this pin makes adding one loud;
//  3. the cross-child pin: two REAL children (two gyms sharing the key —
//     two single-child sets, the same shape a wider set repeats) both verify
//     the ONE minted claim, and a tampered field refuses on the wire while
//     the child keeps serving — the MAC, not the pipe, is the authority.
func TestDBScopeClaimChildAgnostic(t *testing.T) {
	key := bytes.Repeat([]byte{0x5a}, 32)
	trust := DataTrust{Tier: authcore.TierShared, Key: key, KeySource: authcore.KeySourceFD}

	// (1) The coverage pin: rebuild from the wire, re-MAC, compare.
	sv := ScopeValue{
		Scope:     "owner",
		Role:      "Student",
		User:      "s1",
		ExpiresAt: time.Now().Add(time.Minute).UnixMilli(),
	}
	scope, err := scopeToWire(sv, 0, trust, studentsTable)
	if err != nil {
		t.Fatalf("scopeToWire (the attested v3 arm): %v", err)
	}
	if scope.Version != 3 || scope.MAC == "" || scope.Now != 0 {
		t.Fatalf("v3 scope shape = %+v, want version 3, a MAC, and no Now", scope)
	}
	rebuilt := authcore.ScopeClaim{
		Kind:      scope.Kind,
		Owner:     scope.Owner,
		Org:       scope.Org,
		Write:     scope.Write,
		Table:     scope.Table,
		ExpiresAt: scope.ExpiresAt,
		ScopeID:   scope.ScopeID,
	}
	mac2, err := rebuilt.MAC(key)
	if err != nil {
		t.Fatalf("rebuilt claim MAC: %v", err)
	}
	if mac2 != scope.MAC {
		t.Fatalf("the claim rebuilt from the wire MACs to %q, want the minted %q — the MAC input must be exactly the tenancy facts on the wire", mac2, scope.MAC)
	}

	// (2) The field-set pin: exactly the tenancy facts plus the clock.
	claimType := reflect.TypeOf(authcore.ScopeClaim{})
	fields := make(map[string]bool, claimType.NumField())
	for i := 0; i < claimType.NumField(); i++ {
		fields[claimType.Field(i).Name] = true
	}
	wantFields := map[string]bool{
		"Kind": true, "Owner": true, "Org": true, "Write": true,
		"Table": true, "ExpiresAt": true, "ScopeID": true, "Clock": true,
	}
	if len(fields) != len(wantFields) {
		t.Fatalf("ScopeClaim grew to %d fields (%v) — a field outside the tenancy facts is a claim-coverage change and needs a design-epoch review (§5.5 c)", len(fields), fields)
	}
	for name := range wantFields {
		if !fields[name] {
			t.Fatalf("ScopeClaim lost field %s — the claim's coverage pin is stale", name)
		}
	}

	// (3) The cross-child pin over two REAL children sharing the key.
	ga := attestedSQLiteGym(t, filepath.Join(t.TempDir(), "a.sqlite"), key)
	gb := attestedSQLiteGym(t, filepath.Join(t.TempDir(), "b.sqlite"), key)
	clientA := ga.db.(*dbForeignStore).client
	clientB := gb.db.(*dbForeignStore).client
	for _, side := range []struct {
		name   string
		client *dbClient
	}{{"child A", clientA}, {"child B", clientB}} {
		resp, err := side.client.call(dbproto.Request{Op: dbproto.OpRowsFor, Table: studentsTable, Scope: scope})
		if err != nil {
			t.Fatalf("the minted claim failed verification on %s: %v (a child-agnostic claim verifies on any child)", side.name, err)
		}
		if !resp.OK {
			t.Fatalf("the minted claim was refused on %s: %s", side.name, resp.Error)
		}
	}

	// Tamper one MAC-covered field: the claim no longer verifies, on ANY
	// child — and the refusal is a value-level answer, not a transport
	// failure (the set keeps serving a valid claim right after).
	tampered := *scope
	tampered.Write = !tampered.Write
	_, err = clientB.call(dbproto.Request{Op: dbproto.OpRowsFor, Table: studentsTable, Scope: &tampered})
	if err == nil {
		t.Fatal("a tampered claim verified — the MAC is not covering the fields")
	}
	resp, err := clientB.call(dbproto.Request{Op: dbproto.OpRowsFor, Table: studentsTable, Scope: scope})
	if err != nil || !resp.OK {
		t.Fatalf("the valid claim stopped verifying after a refusal: (%v, %v) — a claim refusal is a value, the child stays serving", resp, err)
	}
}

// attestedSQLiteGym is sqliteGym over the attested (shared) tier: the shared
// key travels to the child over fd 3 and the tier env, exactly as a
// door-resolved attested run does. The Students schema declares before the
// foreign installs; the table starts empty (declare = create-empty).
func attestedSQLiteGym(t *testing.T, dbPath string, key []byte) *Gym {
	t.Helper()
	g := NewGym(1, nil)
	g.SetProgram(&Program{RowsSchemas: declaredRowsSchemas()})
	g.SetForeignHarness(&Harness{
		Binaries: map[string]string{"go.sqlite": belayDBBinary(t)},
		Timeout:  10 * time.Second,
	})
	g.SetDataTrust(DataTrust{Tier: authcore.TierShared, Key: key, KeySource: authcore.KeySourceFD})
	decl := &syntax.ForeignDecl{Name: "go.sqlite", Trusted: true}
	if err := g.SetDBForeign(decl, dbPath, "", DBSeal{Key: testSealKeyEnv}); err != nil {
		t.Fatalf("attested SetDBForeign: %v", err)
	}
	t.Cleanup(g.Close)
	return g
}

// TestBuildSchemaMetaKeyFields pins the natural-key surface's ride (record-
// surface arc I1, design-record-surface §4.1): the declared key field names
// cross the declare metadata IN DECLARATION ORDER exactly as the construct
// collected them, and a keyless schema rides NOTHING (omitempty — the
// keyless wire frame is byte-identically the pre-arc shape, the same shape
// TestDBChildSetWireIdentity's golden frames pin). KeyFields is composite-
// ready by construction: the slice carries whatever the schema declared, so
// a later composite key is a validation relaxation, never a plumbing change
// — this pin walks a two-entry slice to hold the order guarantee.
func TestBuildSchemaMetaKeyFields(t *testing.T) {
	keyed, err := buildSchemaMeta(&construct.RowsSchema{
		Name:  "Entry",
		Table: "entry",
		Fields: map[string]construct.Type{
			"path":  {Text: "String"},
			"title": {Text: "String"},
			"n":     {Text: "Int"},
		},
		Order:     []string{"path", "title", "n"},
		KeyFields: []string{"path"},
	}, "go.sqlite")
	if err != nil {
		t.Fatalf("buildSchemaMeta(keyed): %v", err)
	}
	if len(keyed.KeyFields) != 1 || keyed.KeyFields[0] != "path" {
		t.Fatalf("keyed meta KeyFields = %v, want [path]", keyed.KeyFields)
	}
	// The fields ride unchanged beside the keys — the key field is an
	// ordinary declared field with its wire type.
	if len(keyed.Fields) != 3 || keyed.Fields[0].Name != "path" || keyed.Fields[0].Type != "String" {
		t.Fatalf("keyed meta Fields = %+v, want path/title/n in order", keyed.Fields)
	}
	// Composite-ready: the declaration-order guarantee holds however many
	// entries the slice carries (a validation relaxation away, not a
	// plumbing change).
	composite, err := buildSchemaMeta(&construct.RowsSchema{
		Name:  "Pair",
		Table: "pair",
		Fields: map[string]construct.Type{
			"a": {Text: "String"},
			"b": {Text: "Int"},
		},
		Order:     []string{"a", "b"},
		KeyFields: []string{"a", "b"},
	}, "go.sqlite")
	if err != nil {
		t.Fatalf("buildSchemaMeta(composite): %v", err)
	}
	if len(composite.KeyFields) != 2 || composite.KeyFields[0] != "a" || composite.KeyFields[1] != "b" {
		t.Fatalf("composite meta KeyFields = %v, want [a b] in declaration order", composite.KeyFields)
	}
	// The wire shape: keyed carries `key_fields`, keyless omits it entirely.
	keyedJSON, merr := json.Marshal(keyed)
	if merr != nil {
		t.Fatal(merr)
	}
	if !strings.Contains(string(keyedJSON), `"key_fields":["path"]`) {
		t.Fatalf("keyed schema wire = %s, want the key_fields field", keyedJSON)
	}
	keyless, err := buildSchemaMeta(declaredRowsSchemas()["Students"], "go.sqlite")
	if err != nil {
		t.Fatalf("buildSchemaMeta(keyless): %v", err)
	}
	if len(keyless.KeyFields) != 0 {
		t.Fatalf("keyless meta KeyFields = %v, want empty", keyless.KeyFields)
	}
	keylessJSON, merr := json.Marshal(keyless)
	if merr != nil {
		t.Fatal(merr)
	}
	if strings.Contains(string(keylessJSON), "key_fields") {
		t.Fatalf("keyless schema wire = %s, want no key_fields field (omitempty — the pre-arc frame bytes)", keylessJSON)
	}
}
