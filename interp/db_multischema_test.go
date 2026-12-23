package interp

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/belay-lang/belay/construct"
	"github.com/belay-lang/belay/internal/dbproto"
	"github.com/belay-lang/belay/syntax"
)

// twoTableRowsSchemas is the multi-table wire's two-schema program (I1 of the
// indexer-prerequisites arc): `Notes` carries a plain String field,
// `Salaries` an Int — two real tables under ONE foreign child. The declare
// metadata the interpreter now sends is one OpDeclare per table, in sorted
// name order.
func twoTableRowsSchemas() map[string]*construct.RowsSchema {
	return map[string]*construct.RowsSchema{
		"Notes": {
			Name:   "Notes",
			Table:  "notes",
			Fields: map[string]construct.Type{"title": {Text: "String"}},
			Order:  []string{"title"},
		},
		"Salaries": {
			Name:   "Salaries",
			Table:  "salaries",
			Fields: map[string]construct.Type{"amount": {Text: "Int"}},
			Order:  []string{"amount"},
		},
	}
}

// TestMultiSchemaForeignRunDeclaresBoth pins the multi-table wire (I1): a
// two-schema program + a mapped foreign db STARTS — the historical
// single-schema E_FOREIGN refusal is dead — and BOTH tables declare, in
// sorted name order, so the child's per-table registry holds both names and
// both tables serve CRUD. The storage arc's machinery underneath is verified
// by the same run: the MAC-bound table selector, the verbs' per-handle
// resolution, and the per-table blob AAD all already compose.
func TestMultiSchemaForeignRunDeclaresBoth(t *testing.T) {
	g := NewGym(1, nil)
	g.SetForeignHarness(&Harness{
		Binaries: map[string]string{"go.sqlite": belayDBBinary(t)},
		Timeout:  10 * time.Second,
	})
	g.SetProgram(&Program{RowsSchemas: twoTableRowsSchemas()})
	decl := &syntax.ForeignDecl{Name: "go.sqlite", Trusted: true}
	if err := g.SetDBForeign(decl, filepath.Join(t.TempDir(), "app.sqlite"), "", DBSeal{Key: testSealKeyEnv}); err != nil {
		t.Fatalf("two rows schemas + a foreign db refused: %v (the single-schema refusal is dead — the multi-table wire is legal)", err)
	}
	defer g.Close()

	// Declare = create-empty on BOTH tables (storage-generalization I5,
	// ruling 5): the registry holds both names, and neither table has rows.
	if got := g.db.Count("notes"); got != 0 {
		t.Fatalf("notes count after declare = %d, want 0 (declare is create-empty)", got)
	}
	if got := g.db.Count("salaries"); got != 0 {
		t.Fatalf("salaries count after declare = %d, want 0 (declare is create-empty)", got)
	}

	// CRUD across BOTH tables on the ONE child: an insert into each, then a
	// read-back of each. A table the child never declared would park the
	// child's undeclared-table refusal here (loud, not an empty answer).
	sv := ScopeValue{Scope: "Student", Role: "Student", User: "s1", Write: true}
	now := int64(1000)
	inserted, ok := g.db.InsertFor("notes", sv, now, &RowValue{
		Table:  "notes",
		Fields: map[string]Value{"title": StringValue("hello")},
	})
	if !ok {
		t.Fatal("insert into notes = denied, want ok (both tables declared)")
	}
	if title, _ := inserted.Fields["title"].(StringValue); title != "hello" {
		t.Fatalf("notes insert read-back title = %v, want hello", inserted.Fields["title"])
	}
	inserted, ok = g.db.InsertFor("salaries", sv, now, &RowValue{
		Table:  "salaries",
		Fields: map[string]Value{"amount": IntValue(42)},
	})
	if !ok {
		t.Fatal("insert into salaries = denied, want ok (both tables declared)")
	}
	if amount, _ := inserted.Fields["amount"].(IntValue); amount != 42 {
		t.Fatalf("salaries insert read-back amount = %v, want 42", inserted.Fields["amount"])
	}
	row, ok := g.db.Row("notes", 1)
	if !ok {
		t.Fatal("notes row 1 missing, want the inserted row (the table the declare named serves)")
	}
	if title, _ := row.Fields["title"].(StringValue); title != "hello" {
		t.Fatalf("notes row 1 title = %v, want hello", row.Fields["title"])
	}
	row, ok = g.db.Row("salaries", 1)
	if !ok {
		t.Fatal("salaries row 1 missing, want the inserted row (the table the declare named serves)")
	}
	if amount, _ := row.Fields["amount"].(IntValue); amount != 42 {
		t.Fatalf("salaries row 1 amount = %v, want 42", row.Fields["amount"])
	}
	if got := g.db.Count("notes"); got != 1 {
		t.Fatalf("notes count = %d, want 1", got)
	}
	if got := g.db.Count("salaries"); got != 1 {
		t.Fatalf("salaries count = %d, want 1", got)
	}
}

// TestMultiSchemaRedeclareRefused pins declare-PER-TABLE's same-table face:
// the registry is a map, so a second declare of the SAME table — from the
// same run or a later one against the same child lifetime — is refused
// BYTE-IDENTICALLY to the declare-ONCE refusal (dbproto's shared text, both
// dialect children emit it), while different tables register. The duplicate
// rides the same N-declare stream the interpreter sends, so the refusal is
// exactly what a program-side bug or a future second caller would hit.
func TestMultiSchemaRedeclareRefused(t *testing.T) {
	h := &Harness{
		Binaries: map[string]string{"go.sqlite": belayDBBinary(t)},
		Timeout:  10 * time.Second,
	}
	dup := twoTableRowsSchemas()["Notes"]
	schemaA, err := buildSchemaMeta(dup, "go.sqlite")
	if err != nil {
		t.Fatalf("buildSchemaMeta(notes): %v", err)
	}
	schemaB, err := buildSchemaMeta(dup, "go.sqlite")
	if err != nil {
		t.Fatalf("buildSchemaMeta(notes): %v", err)
	}
	_, dbErr := startDBClient(h, &syntax.ForeignDecl{Name: "go.sqlite", Trusted: true},
		filepath.Join(t.TempDir(), "app.sqlite"), "", DBSeal{Key: testSealKeyEnv}, DataTrust{},
		[]*dbproto.SchemaMeta{schemaA, schemaB})
	if dbErr == nil {
		t.Fatal("two declares of the same table = nil, want the loud declare-ONCE refusal")
	}
	if dbErr.Code != "E_FOREIGN" {
		t.Fatalf("code = %s, want E_FOREIGN", dbErr.Code)
	}
	// Byte-identical: the message carries the child's own refusal text
	// verbatim — the exact string dbproto defines, unchanged since
	// declare-ONCE.
	want := dbproto.ErrorRedeclaredTable("notes")
	if !strings.Contains(dbErr.Msg, want) {
		t.Fatalf("refusal = %q, want the byte-identical child text %q", dbErr.Msg, want)
	}
}

// TestMultiSchemaPlainKeyBackstopIsDisjunction pins risk register (c): the
// `plain`+secret fields-key backstop fires per RUN, not per table — a
// two-schema program where only ONE table is secret-bearing still demands the
// key under `plain` (the disjunction over the declared tables), and a
// fully-secretless pair stays keyless-legal.
func TestMultiSchemaPlainKeyBackstopIsDisjunction(t *testing.T) {
	h := &Harness{
		Binaries: map[string]string{"go.sqlite": belayDBBinary(t)},
		Timeout:  10 * time.Second,
	}
	secretNotes := &construct.RowsSchema{
		Name:    "Notes",
		Table:   "notes",
		Fields:  map[string]construct.Type{"title": {Text: "Secret<String>"}},
		Order:   []string{"title"},
		Secrecy: map[string]bool{"title": true},
	}
	plainSalaries := twoTableRowsSchemas()["Salaries"]

	secretMeta, err := buildSchemaMeta(secretNotes, "go.sqlite")
	if err != nil {
		t.Fatalf("buildSchemaMeta(secret notes): %v", err)
	}
	plainMeta, err := buildSchemaMeta(plainSalaries, "go.sqlite")
	if err != nil {
		t.Fatalf("buildSchemaMeta(salaries): %v", err)
	}

	// Only ONE table is secret-bearing: under `plain` with no key the spawn
	// still refuses — the fields-only mode's rule is the disjunction.
	_, dbErr := startDBClient(h, &syntax.ForeignDecl{Name: "go.sqlite", Trusted: true, Plain: true},
		filepath.Join(t.TempDir(), "app.sqlite"), "", DBSeal{}, DataTrust{},
		[]*dbproto.SchemaMeta{secretMeta, plainMeta})
	if dbErr == nil {
		t.Fatal("plain + one secret-bearing table of two = nil, want the keyless-plain refusal (the disjunction)")
	}
	if dbErr.Code != "E_FOREIGN" {
		t.Fatalf("code = %s, want E_FOREIGN", dbErr.Code)
	}
	if !strings.Contains(dbErr.Msg, "Secret<String> field") {
		t.Fatalf("refusal = %q, want the fields-only backstop naming the Secret field", dbErr.Msg)
	}

	// The control: a fully-secretless pair under keyless plain spawns fine.
	notesMeta, err := buildSchemaMeta(twoTableRowsSchemas()["Notes"], "go.sqlite")
	if err != nil {
		t.Fatalf("buildSchemaMeta(notes): %v", err)
	}
	client, dbErr := startDBClient(h, &syntax.ForeignDecl{Name: "go.sqlite", Trusted: true, Plain: true},
		filepath.Join(t.TempDir(), "app.sqlite"), "", DBSeal{}, DataTrust{},
		[]*dbproto.SchemaMeta{notesMeta, plainMeta})
	if dbErr != nil {
		t.Fatalf("plain keyless spawn of two secretless tables: %v (a secretless run stays keyless-legal)", dbErr)
	}
	_ = client.Close()
}
