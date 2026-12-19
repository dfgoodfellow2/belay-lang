package checkbridge

import (
	"encoding/json"
	"testing"

	belayerr "github.com/belay-lang/belay/errors"
)

// The canonical pair, transcribed verbatim from the repo's
// docs/SKILLS.md (the same literals gate_test.go verifies through the gate).
const (
	brokenSnippet = `role Student

route GET /report
  (db: DbRead, id: Int) -> Int
{
  db.count()
}
`

	fixedSnippet = `role Student

route GET /report
  (p: Principal<Student>, db: DbRead, id: Int) -> Int
{
  db.count_for(p)
}
`
)

// TestCheckBrokenAndFixed exercises the bridge against the real in-repo
// compiler: the broken snippet yields exactly one diagnostic, E_NO_IDENTITY
// with three hints; the repaired snippet yields zero diagnostics.
func TestCheckBrokenAndFixed(t *testing.T) {
	diags, err := Check("broken.belay", brokenSnippet)
	if err != nil {
		t.Fatalf("Check(broken) error = %v, want nil", err)
	}
	if len(diags) != 1 {
		t.Fatalf("Check(broken) returned %d diagnostic(s), want exactly 1: %+v", len(diags), diags)
	}
	d := diags[0]
	if d.Code != string(belayerr.ENoIdentity) {
		t.Errorf("broken diagnostic code = %q, want %q", d.Code, belayerr.ENoIdentity)
	}
	if d.Msg == "" {
		t.Error("broken diagnostic has empty message")
	}
	if len(d.Hints) != 3 {
		t.Errorf("broken diagnostic has %d hint(s), want 3", len(d.Hints))
	}
	for i, h := range d.Hints {
		if h == "" {
			t.Errorf("broken diagnostic hint %d is empty", i)
		}
	}

	fixed, err := Check("fixed.belay", fixedSnippet)
	if err != nil {
		t.Fatalf("Check(fixed) error = %v, want nil", err)
	}
	if len(fixed) != 0 {
		t.Fatalf("Check(fixed) returned %d diagnostic(s), want 0: %+v", len(fixed), fixed)
	}
}

// TestCheckJSONShape pins the wire shape the WASM shell returns: a top-level
// diagnostics array, fixed field names, and hints as an array (never null).
func TestCheckJSONShape(t *testing.T) {
	raw, err := CheckJSON("broken.belay", brokenSnippet)
	if err != nil {
		t.Fatalf("CheckJSON(broken) error = %v, want nil", err)
	}
	var payload struct {
		Diagnostics []struct {
			Line  int      `json:"line"`
			Col   int      `json:"col"`
			Code  string   `json:"code"`
			Msg   string   `json:"msg"`
			Hints []string `json:"hints"`
		} `json:"diagnostics"`
	}
	if err := json.Unmarshal([]byte(raw), &payload); err != nil {
		t.Fatalf("CheckJSON(broken) produced invalid JSON: %v\n%s", err, raw)
	}
	if len(payload.Diagnostics) != 1 {
		t.Fatalf("CheckJSON(broken) diagnostics = %d, want 1", len(payload.Diagnostics))
	}
	if payload.Diagnostics[0].Code != string(belayerr.ENoIdentity) {
		t.Errorf("CheckJSON(broken) code = %q, want %q", payload.Diagnostics[0].Code, belayerr.ENoIdentity)
	}
	if len(payload.Diagnostics[0].Hints) != 3 {
		t.Errorf("CheckJSON(broken) hints = %d, want 3", len(payload.Diagnostics[0].Hints))
	}

	rawGreen, err := CheckJSON("fixed.belay", fixedSnippet)
	if err != nil {
		t.Fatalf("CheckJSON(fixed) error = %v, want nil", err)
	}
	var green map[string]json.RawMessage
	if err := json.Unmarshal([]byte(rawGreen), &green); err != nil {
		t.Fatalf("CheckJSON(fixed) produced invalid JSON: %v\n%s", err, rawGreen)
	}
	if string(green["diagnostics"]) != "[]" {
		t.Errorf("CheckJSON(fixed) diagnostics = %s, want []", green["diagnostics"])
	}
}

// TestCheckModuleHeader: a source that already declares a module is left
// untouched (no duplicate module line).
func TestCheckModuleHeader(t *testing.T) {
	src := "module demo exposing ()\n\nfn one() -> Int {\n  1\n}\n"
	diags, err := Check("demo.belay", src)
	if err != nil {
		t.Fatalf("Check(module) error = %v, want nil", err)
	}
	if len(diags) != 0 {
		t.Fatalf("Check(module) returned %d diagnostic(s), want 0: %+v", len(diags), diags)
	}
}
