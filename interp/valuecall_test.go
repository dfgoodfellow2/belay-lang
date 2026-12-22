package interp

import (
	"testing"
)

// M25: Base condition verbs evaluate in value position. The M9a limitation
// recorded `let b = is_positive(n)` as an unknown call; it is now a Bool
// expression evaluated by the same table the citation path uses.
func TestRunBaseConditionVerbsInValuePosition(t *testing.T) {
	src := `fn main() -> Bool
{
  let a = is_positive(3)
  let b = is_negative(-1)
  let c = divisible_by(10, 2)
  let d = in_range(5, 5, 6)
  let e = is_empty("")
  let f = nonempty("x")
  let g = is_positive(value: 7)
  a and b and c and d and e and f and g
}`
	res := runSource(t, src, 1, Options{})
	if res.err != nil {
		t.Fatalf("run: %v", res.err)
	}
	if res.val != BoolValue(true) {
		t.Fatalf("value = %s, want true", Render(res.val))
	}
}

func TestRunBaseConditionVerbValueEvaluatesArguments(t *testing.T) {
	// A value-position verb is an ordinary call: its argument is evaluated
	// before the verb applies, matching the C backend's left-to-right order.
	src := `fn main(out: PrintCapability) -> Bool
{
  let a = is_positive(other(out))
  a
}

fn other(out: PrintCapability) -> Int
{
  let _ = out.print("arg")
  2
}`
	res := runSource(t, src, 1, Options{})
	if res.err != nil {
		t.Fatalf("run: %v", res.err)
	}
	if res.val != BoolValue(true) {
		t.Fatalf("value = %s, want true", Render(res.val))
	}
	if res.out != "arg\n" {
		t.Fatalf("stdout = %q, want the evaluated argument", res.out)
	}
}

func TestDeclaredFunctionShadowsBaseVerbAtRuntime(t *testing.T) {
	src := `fn is_positive(n: Int) -> Bool
{
  n < 0
}

fn main() -> Bool
{
  is_positive(3)
}`
	res := runSource(t, src, 1, Options{})
	if res.err != nil {
		t.Fatalf("run: %v", res.err)
	}
	if res.val != BoolValue(false) {
		t.Fatalf("value = %s, want the declared function's false", Render(res.val))
	}
}

// Capability methods already worked in value position before M25. This pins
// every position the design names: a let-bound Result, argument position, an
// interpolated part, and the final return of a capability call.
func TestRunCapabilityCallsInValuePosition(t *testing.T) {
	// The table is declared first (I3 declare-first): the materialized shape
	// is the declared schema's table, never a built-in.
	src := `rows Students {
  name: String
  value: Int
}

fn show(r: Result<Row, LookupError>, out: PrintCapability) -> String
{
  dispatch r on Result {
    when ok(row) { out.print(row.name) }
    when err(e) { out.print(e) }
  }
  "shown"
}

fn main(db: DbCapability, out: PrintCapability) -> String
{
  let r = db.row(2)
  let label = show(r, out)
  let c = db.count()
  let msg = "count=$c"
  let _ = out.print(msg)
  label
}`
	res := runSource(t, src, 3, Options{})
	if res.err != nil {
		t.Fatalf("run: %v", res.err)
	}
	sdb := NewScratchDB(3)
	sdb.Materialize(declaredRowsSchemas())
	row, _ := sdb.Row(studentsTable, 2)
	wantName, _ := row.Fields["name"].(StringValue)
	wantOut := string(wantName) + "\ncount=10\n"
	if res.out != wantOut {
		t.Fatalf("stdout = %q, want %q", res.out, wantOut)
	}
	if res.val != StringValue("shown") {
		t.Fatalf("value = %s, want shown", Render(res.val))
	}
}

func TestRunBaseVerbValueResultComposes(t *testing.T) {
	src := `fn hot(n: Int) -> String
{
  let h = in_range(n, 0, 10) and is_positive(n)
  "hot=$h"
}

fn main() -> String
{
  hot(5)
}`
	res := runSource(t, src, 1, Options{})
	if res.err != nil {
		t.Fatalf("run: %v", res.err)
	}
	if res.val != StringValue("hot=true") {
		t.Fatalf("value = %s, want hot=true", Render(res.val))
	}
}
