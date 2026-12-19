package check_test

import (
	"strings"
	"testing"

	"github.com/belay-lang/belay/check"
	belayerr "github.com/belay-lang/belay/errors"
)

// F3: bare `len(t)` passed check but failed at run with E_RUNTIME — the two
// green doors of the same tool disagreed on one program. The method form
// (`t.len()`) is the intended surface (BUILTINS.md documents `len` only as a
// method; the free Functions table holds only `min`/`max`), so the checker now
// refuses the bare spelling with the method-form hint. The refusal sits after
// every legitimate resolution — declared fn, foreign, in-scope binding, free
// built-in, Base verb — so the shadowing rule is preserved, and the proof
// side's free-call spelling in law claims is untouched.

// TestBareLenRefusedWithMethodFormHint pins the refusal itself: the code is
// E_TYPE and the hint teaches the receiver form with the carriers named.
func TestBareLenRefusedWithMethodFormHint(t *testing.T) {
	res := checkSource(t, `
fn f(xs: List<Int>) -> Int
{
  len(xs)
}
`)
	errs := resultErrorsWithCode(res, belayerr.EType)
	if len(errs) != 1 {
		t.Fatalf("bare len errors = %d (%v), want 1 E_TYPE", len(resultErrorsWithCode(res, belayerr.EType)), res.Errors)
	}
	e := errs[0]
	if !strings.Contains(e.Msg, "`len` is a built-in method, not a free function") {
		t.Errorf("message = %q, want the method-form refusal", e.Msg)
	}
	hint := strings.Join(e.Hints, "\n")
	for _, want := range []string{
		"`len` is a method — call it on the value",
		"`v.len()`",
		"String, List, Map, Set",
	} {
		if !strings.Contains(hint, want) {
			t.Errorf("hints = %q, want the method-form teaching including %q", hint, want)
		}
	}
}

// TestMethodFormAccepted pins the intended surface: the receiver spelling
// checks clean on every carrier.
func TestMethodFormAccepted(t *testing.T) {
	cases := []struct {
		name string
		src  string
	}{
		{
			name: "String.len",
			src: `fn f(s: String) -> Int
{
  s.len()
}
`,
		},
		{
			name: "List.len",
			src: `fn f(xs: List<Int>) -> Int
{
  xs.len()
}
`,
		},
		{
			name: "Map.len",
			src: `fn f(m: Map<String, Int>) -> Int
{
  m.len()
}
`,
		},
		{
			name: "Set.len",
			src: `fn f(ss: Set<String>) -> Int
{
  ss.len()
}
`,
		},
	}
	for _, tc := range cases {
		res := checkSource(t, tc.src)
		if len(res.Errors) != 0 {
			t.Errorf("%s: errors = %v, want none", tc.name, res.Errors)
		}
	}
}

// TestFreeMinMaxStillAccepted pins the free built-ins: `min`/`max` are the
// only members of the free Functions table, so their bare spelling keeps
// resolving ahead of any method-form refusal.
func TestFreeMinMaxStillAccepted(t *testing.T) {
	res := checkSource(t, `
fn f(a: Int, b: Int) -> Int
{
  min(a, b) + max(a, b)
}
`)
	if len(res.Errors) != 0 {
		t.Fatalf("free min/max errors = %v, want none", res.Errors)
	}
}

// TestDeclaredLenShadowsMethodForm pins the shadowing rule: a declared fn of
// the same spelling wins over the method-form refusal, exactly as it wins
// over the free built-ins.
func TestDeclaredLenShadowsMethodForm(t *testing.T) {
	res := checkSource(t, `
fn len(xs: List<Int>) -> Int
{
  xs.len()
}

fn f(xs: List<Int>) -> Int
{
  len(xs)
}
`)
	if len(res.Errors) != 0 {
		t.Fatalf("declared len errors = %v, want none (the shadowing rule must hold)", res.Errors)
	}
}

// TestMethodFormSweepRefusesTableNames is the sibling sweep: every name in
// the builtins Method table is refused bare, with a hint naming its actual
// carriers — not just `len`.
func TestMethodFormSweepRefusesTableNames(t *testing.T) {
	cases := []struct {
		name     string
		src      string
		carriers string
	}{
		{
			name:     "count",
			src:      `fn f(xs: List<Int>) -> Int { count(xs) }`,
			carriers: "List",
		},
		{
			name:     "contains",
			src:      `fn f(s: String) -> Bool { contains(s, "a") }`,
			carriers: "String, Map, Set",
		},
		{
			name:     "trim",
			src:      `fn f(s: String) -> String { trim(s) }`,
			carriers: "String",
		},
		{
			name:     "keys",
			src:      `fn f(m: Map<String, Int>) -> List<String> { keys(m) }`,
			carriers: "Map",
		},
		{
			name:     "to_str",
			src:      `fn f(n: Int) -> String { to_str(n) }`,
			carriers: "Int",
		},
	}
	for _, tc := range cases {
		res := checkSource(t, tc.src)
		errs := resultErrorsWithCode(res, belayerr.EType)
		if len(errs) != 1 {
			t.Errorf("%s: errors = %v, want exactly the method-form refusal", tc.name, res.Errors)
			continue
		}
		if !strings.Contains(errs[0].Msg, "`"+tc.name+"` is a built-in method, not a free function") {
			t.Errorf("%s: message = %q, want the method-form refusal", tc.name, errs[0].Msg)
		}
		hint := strings.Join(errs[0].Hints, "\n")
		if !strings.Contains(hint, tc.carriers) {
			t.Errorf("%s: hints = %q, want carriers %q", tc.name, hint, tc.carriers)
		}
	}
}

// TestUnknownBareCalleeKeepsExternalSeam pins the boundary of the refusal: a
// bare callee that is in no table is not a method-form defect — it keeps the
// M4 external-call seam behavior (check passes; the gym refuses at run).
func TestUnknownBareCalleeKeepsExternalSeam(t *testing.T) {
	res := checkSource(t, `
fn f(xs: List<Int>) -> Int
{
  zap(xs)
}
`)
	for _, e := range res.Errors {
		if e.Code == belayerr.EType && strings.Contains(e.Msg, "built-in method") {
			t.Fatalf("unknown bare callee got the method-form refusal: %v", res.Errors)
		}
	}
}

// TestMethodFormRefusalIsPerSite pins one diagnostic per offending call: two
// bare spellings in one body are two refusals, not a cascade.
func TestMethodFormRefusalIsPerSite(t *testing.T) {
	res := checkSource(t, `
fn f(xs: List<Int>) -> Int
{
  len(xs) + count(xs)
}
`)
	if got := len(resultErrorsWithCode(res, belayerr.EType)); got != 2 {
		t.Fatalf("two bare method calls produced %d E_TYPE diagnostics, want 2 (%v)", got, res.Errors)
	}
}

// loadProject re-exported for the fixture-level guard below: the redteam
// corpus fixture must reproduce exactly one method-form refusal.
func TestF3CorpusFixture(t *testing.T) {
	res := checkFixture(t, "redteam/f3_bare_len.belay")
	errs := resultErrorsWithCode(res, belayerr.EType)
	if len(errs) != 1 {
		t.Fatalf("f3_bare_len errors = %v, want exactly one E_TYPE", res.Errors)
	}
	if !strings.Contains(errs[0].Msg, "`len` is a built-in method, not a free function") {
		t.Errorf("f3_bare_len message = %q, want the method-form refusal", errs[0].Msg)
	}
	if res.Summary == nil {
		t.Fatal("f3_bare_len summary missing")
	}
	_ = check.Result{} // keep the check import pinned if helpers change
}
