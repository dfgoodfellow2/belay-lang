package interp

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/belay-lang/belay/construct"
	"github.com/belay-lang/belay/syntax"
)

// TestMultiSchemaForeignRunIsRefused pins the storage-generalization I2
// runtime ruling: a program may declare many rows schemas (they are real
// tables now), but the db foreign takes exactly one declare per child — so a
// run that binds a foreign db to a two-schema program is a loud refusal at
// startup, naming EVERY declared schema. A silent pick of one table would drop
// the other tables' declares.
func TestMultiSchemaForeignRunIsRefused(t *testing.T) {
	g := NewGym(1, nil)
	g.SetForeignHarness(&Harness{
		Binaries: map[string]string{"go.sqlite": belayDBBinary(t)},
		Timeout:  10 * time.Second,
	})
	g.SetProgram(&Program{
		RowsSchemas: map[string]*construct.RowsSchema{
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
		},
	})
	decl := &syntax.ForeignDecl{Name: "go.sqlite", Trusted: true}
	err := g.SetDBForeign(decl, filepath.Join(t.TempDir(), "app.sqlite"), "", DBSeal{Key: testSealKeyEnv})
	if err == nil {
		t.Fatal("two rows schemas + a foreign db = nil, want the loud startup refusal")
	}
	if err.Code != "E_FOREIGN" {
		t.Fatalf("code = %s, want E_FOREIGN", err.Code)
	}
	joined := err.Msg + "\n" + strings.Join(err.Hints, "\n")
	// The refusal names ALL declared schemas (sorted, the house order), states
	// the count, and names the repair: one declare per child.
	for _, want := range []string{"2 rows schemas", "Notes, Salaries", "one declare per child"} {
		if !strings.Contains(joined, want) {
			t.Errorf("refusal missing %q:\n%s", want, joined)
		}
	}
}
