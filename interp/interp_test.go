package interp

import (
	"bytes"
	"io"
	"strings"
	"testing"

	belayerr "github.com/belay-lang/belay/errors"
	"github.com/belay-lang/belay/syntax"
)

// loadSource parses and loads one test program.
func loadSource(t *testing.T, src string) *Program {
	t.Helper()
	name := "test.belay"
	for _, line := range strings.Split(src, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "module ") {
			fields := strings.Fields(strings.TrimSpace(line))
			if len(fields) >= 2 {
				name = fields[1] + ".belay"
			}
			break
		}
	}
	f, err := syntax.Parse(name, []byte(src))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	prog, lerr := Load([]byte(src), f)
	if lerr != nil {
		t.Fatalf("load: %v", lerr)
	}
	return prog
}

type runResult struct {
	out   string
	val   Value
	err   *belayerr.Err
	steps int
}

// runSource loads and runs src with a fresh gym.
func runSource(t *testing.T, src string, seed int64, opts Options) runResult {
	t.Helper()
	prog := loadSource(t, src)
	var buf bytes.Buffer
	gym := NewGym(seed, &buf)
	in := New(prog, gym, opts)
	v, rerr := in.RunEntry()
	return runResult{out: buf.String(), val: v, err: rerr, steps: in.Steps()}
}

func capType(name string) *syntax.Type {
	return &syntax.Type{Kind: syntax.TypeName, Name: name}
}

// capOf binds one capability directly from the gym for tests that exercise a
// capability surface without a full program.
func capOf(t *testing.T, g *Gym, typeName string) Capability {
	t.Helper()
	cv, ok := g.CapabilityFor(capType(typeName), "cap").(CapValue)
	if !ok || cv.Cap == nil {
		t.Fatalf("capability %s: no handle", typeName)
	}
	return cv.Cap
}

func TestEnvLookupAndShadowing(t *testing.T) {
	outer := NewEnv(nil)
	outer.Define("x", IntValue(1))
	if v, ok := outer.Lookup("x"); !ok || v != IntValue(1) {
		t.Fatalf("outer x = %v, %v", v, ok)
	}

	inner := NewEnv(outer)
	inner.Define("x", IntValue(2))
	if v, ok := inner.Lookup("x"); !ok || v != IntValue(2) {
		t.Fatalf("inner x = %v, %v (want 2)", v, ok)
	}
	if v, ok := outer.Lookup("x"); !ok || v != IntValue(1) {
		t.Fatalf("outer x after shadow = %v, %v (want 1)", v, ok)
	}
	// Same-scope rebinding shadows, matching the checker.
	inner.Define("x", IntValue(3))
	if v, _ := inner.Lookup("x"); v != IntValue(3) {
		t.Fatalf("rebound inner x = %v (want 3)", v)
	}
	if _, ok := inner.Lookup("missing"); ok {
		t.Fatal("missing name resolved")
	}
	names := inner.Names()
	if len(names) != 1 || names[0] != "x" {
		t.Fatalf("names = %v, want [x]", names)
	}
}

func TestRunLetAndFieldChains(t *testing.T) {
	// M22: db.row returns Result<Row, LookupError>, so the caller dispatches to
	// reach the row's fields. This tests binding, enum dispatch, and field
	// chains together. The table is declared first (I3 declare-first): the
	// materialized-shape model has no built-in seeded table.
	src := `rows Students {
  name: String
  tag: Atom
  value: Int
}

fn main(db: DbCapability<X>, out: PrintCapability) -> String
{
  let r = db.row(2)
  dispatch r on Result {
    when ok(row) {
      let _ = out.print(row.name)
      let _ = out.print(row.tag)
    }
    when err(e) {
      let _ = out.print(e)
    }
  }
  "done"
}`
	res := runSource(t, src, 3, Options{})
	if res.err != nil {
		t.Fatalf("run: %v", res.err)
	}
	if got, want := res.val, StringValue("done"); got != want {
		t.Fatalf("value = %s, want %s", Render(got), Render(want))
	}
	sdb := NewScratchDB(3)
	sdb.Materialize(declaredRowsSchemas())
	row, _ := sdb.Row(studentsTable, 2)
	wantName, _ := row.Fields["name"].(StringValue)
	want := string(wantName) + "\n" + Render(row.Fields["tag"]) + "\n"
	if res.out != want {
		t.Fatalf("stdout = %q, want %q", res.out, want)
	}
}

func TestRunSameFileCallAndArgumentBinding(t *testing.T) {
	src := `fn identity(x: Int) -> Int
{
  x
}

fn main() -> Int
{
  identity(41)
}`
	res := runSource(t, src, 1, Options{})
	if res.err != nil {
		t.Fatalf("run: %v", res.err)
	}
	if res.val != IntValue(41) {
		t.Fatalf("value = %s, want 41", Render(res.val))
	}
}

func TestRunPrintCaptureAndImplicitReturn(t *testing.T) {
	src := `fn main(out: PrintCapability) -> Unit
{
  let _ = out.print("hello")
  out.print("bye")
}`
	res := runSource(t, src, 1, Options{})
	if res.err != nil {
		t.Fatalf("run: %v", res.err)
	}
	if res.out != "hello\nbye\n" {
		t.Fatalf("stdout = %q", res.out)
	}
	if res.val != (UnitValue{}) {
		t.Fatalf("value = %s, want ()", Render(res.val))
	}
}

func TestRunDatabaseCountAndRows(t *testing.T) {
	// I3 declare-first: the table is declared before any db verb — the
	// materialized shape is the declared schema's table.
	count := runSource(t, `rows Students {
  name: String
  value: Int
}

fn main(db: DbCapability<X>) -> Int
{
  db.count()
}`, 9, Options{})
	if count.err != nil {
		t.Fatalf("count: %v", count.err)
	}
	if count.val != IntValue(ScratchRows) {
		t.Fatalf("count = %s, want %d", Render(count.val), ScratchRows)
	}

	rows := runSource(t, `rows Students {
  name: String
  value: Int
}

fn main(db: DbCapability<X>) -> List<Row>
{
  db.rows()
}`, 9, Options{})
	if rows.err != nil {
		t.Fatalf("rows: %v", rows.err)
	}
	if got := strings.Count(Render(rows.val), "Row{"); got != ScratchRows {
		t.Fatalf("rows rendered = %d, want %d", got, ScratchRows)
	}
}

func TestRunClockAndRandomAreSeededStable(t *testing.T) {
	src := `fn main(clock: ClockCapability, dice: RandomCapability, out: PrintCapability) -> Int
{
  let t1 = clock.now()
  let t2 = clock.now()
  let r = dice.int(1000)
  let _ = out.print(t1)
  let _ = out.print(t2)
  out.print(r)
}`
	first := runSource(t, src, 42, Options{})
	second := runSource(t, src, 42, Options{})
	if first.err != nil || second.err != nil {
		t.Fatalf("run: %v / %v", first.err, second.err)
	}
	if first.out != second.out {
		t.Fatalf("same seed diverged:\n%q\n%q", first.out, second.out)
	}
	lines := strings.Split(strings.TrimSuffix(first.out, "\n"), "\n")
	if len(lines) != 3 {
		t.Fatalf("stdout = %q", first.out)
	}
	if lines[0] != "1767225600000" {
		t.Fatalf("first clock = %q, want demo epoch", lines[0])
	}
	if lines[1] != "1767225601000" {
		t.Fatalf("second clock = %q, want +1s", lines[1])
	}

	other := runSource(t, src, 43, Options{})
	if other.err != nil {
		t.Fatalf("run seed 43: %v", other.err)
	}
	if first.out == other.out {
		t.Fatal("different seeds produced identical output")
	}
}

func TestRunFuelExhaustion(t *testing.T) {
	src := `fn spin(n: Int) -> Int
{
  spin(n)
}

fn main(db: DbCapability<X>) -> Int
{
  spin(1)
}`
	res := runSource(t, src, 1, Options{Fuel: 50})
	if res.err == nil {
		t.Fatal("expected E_FUEL")
	}
	if res.err.Code != belayerr.EFuel {
		t.Fatalf("code = %s, want %s (%v)", res.err.Code, belayerr.EFuel, res.err)
	}
	if res.steps <= 50 {
		t.Fatalf("steps = %d, want > 50", res.steps)
	}
}

func TestRunHoleAtRuntime(t *testing.T) {
	res := runSource(t, `fn main() -> Int
{
  ...
}`, 1, Options{})
	if res.err == nil {
		t.Fatal("expected E_HOLE")
	}
	if res.err.Code != belayerr.EHole {
		t.Fatalf("code = %s, want %s", res.err.Code, belayerr.EHole)
	}
	if !strings.Contains(res.err.Msg, "never filled") {
		t.Fatalf("message = %q", res.err.Msg)
	}
}

func TestRunForeignInGym(t *testing.T) {
	src := `foreign go.ping() -> Bool

fn main() -> Bool
{
  go.ping()
}`
	res := runSource(t, src, 1, Options{})
	if res.err == nil {
		t.Fatal("expected E_FOREIGN")
	}
	if res.err.Code != belayerr.EForeign {
		t.Fatalf("code = %s, want %s", res.err.Code, belayerr.EForeign)
	}
	if !strings.Contains(res.err.Msg, "not available in the gym") {
		t.Fatalf("message = %q", res.err.Msg)
	}
}

func TestRunNetIsNoneInGym(t *testing.T) {
	res := runSource(t, `fn main(net: NetCapability) -> Bool
{
  net.fetch("example.com")
}`, 1, Options{})
	if res.err == nil {
		t.Fatal("expected E_RUNTIME")
	}
	if res.err.Code != belayerr.ERuntime {
		t.Fatalf("code = %s, want %s", res.err.Code, belayerr.ERuntime)
	}
	// NET-1: the gym's net family is the HOST-SCOPED client (`host` then
	// `get`/`post`), not a raw fetch verb; the transport is scripted (NET-2 is
	// the real go.net foreign).
	if !strings.Contains(res.err.Msg, "has no method `fetch`") {
		t.Fatalf("message = %q", res.err.Msg)
	}
}

func TestRunMissingCapability(t *testing.T) {
	// M26: an undeclared `*Capability` head no longer binds by name; it has no
	// declared family, so entry cannot bind it.
	res := runSource(t, `fn main(auth: AuthCapability) -> Bool
{
  auth.check()
}`, 1, Options{})
	if res.err == nil {
		t.Fatal("expected E_RUNTIME")
	}
	if res.err.Code != belayerr.ERuntime {
		t.Fatalf("code = %s, want %s", res.err.Code, belayerr.ERuntime)
	}
	if !strings.Contains(res.err.Msg, "AuthCapability") {
		t.Fatalf("message = %q, want the unbindable head named", res.err.Msg)
	}
}

func TestRunUnknownMethodDidYouMean(t *testing.T) {
	res := runSource(t, `fn main(db: DbCapability<X>) -> Int
{
  db.roww(1)
}`, 1, Options{})
	if res.err == nil {
		t.Fatal("expected E_RUNTIME")
	}
	hints := strings.Join(res.err.Hints, "\n")
	if !strings.Contains(hints, "did you mean `row`?") {
		t.Fatalf("hints = %q, want a did-you-mean for row", hints)
	}
	if !strings.Contains(res.err.Msg, "has no method `roww`") {
		t.Fatalf("message = %q", res.err.Msg)
	}
}

func TestRunEntrySelection(t *testing.T) {
	preferred := runSource(t, `fn helper() -> Int
{
  1
}

fn main() -> Int
{
  2
}`, 1, Options{})
	if preferred.err != nil {
		t.Fatalf("main preferred: %v", preferred.err)
	}
	if preferred.val != IntValue(2) {
		t.Fatalf("main preferred value = %s, want 2", Render(preferred.val))
	}

	sole := runSource(t, `fn report() -> Int
{
  7
}`, 1, Options{})
	if sole.err != nil {
		t.Fatalf("sole fn: %v", sole.err)
	}
	if sole.val != IntValue(7) {
		t.Fatalf("sole fn value = %s, want 7", Render(sole.val))
	}

	ambiguous := runSource(t, `fn alpha() -> Int
{
  1
}

fn beta() -> Int
{
  2
}`, 1, Options{})
	if ambiguous.err == nil || ambiguous.err.Code != belayerr.ENoMain {
		t.Fatalf("ambiguous entry = %v, want E_NO_MAIN", ambiguous.err)
	}

	empty := runSource(t, "# no functions\n", 1, Options{})
	if empty.err == nil || empty.err.Code != belayerr.ENoMain {
		t.Fatalf("empty entry = %v, want E_NO_MAIN", empty.err)
	}
}

func TestRunEntryRejectsNonCapabilityParameter(t *testing.T) {
	res := runSource(t, `fn main(x: Int) -> Int
{
  x
}`, 1, Options{})
	if res.err == nil {
		t.Fatal("expected E_RUNTIME")
	}
	if res.err.Code != belayerr.ERuntime {
		t.Fatalf("code = %s, want %s", res.err.Code, belayerr.ERuntime)
	}
	if !strings.Contains(strings.Join(res.err.Hints, "; "), "capability and Principal parameters only") {
		t.Fatalf("hints = %q", strings.Join(res.err.Hints, "; "))
	}
}

func TestScratchDBDeterminism(t *testing.T) {
	a := NewScratchDB(1)
	b := NewScratchDB(1)
	a.Materialize(declaredRowsSchemas())
	b.Materialize(declaredRowsSchemas())
	if a.Count(studentsTable) != ScratchRows || len(a.Rows(studentsTable)) != ScratchRows {
		t.Fatalf("count = %d, rows = %d", a.Count(studentsTable), len(a.Rows(studentsTable)))
	}
	for id := int64(1); id <= ScratchRows; id++ {
		ra, ok := a.Row(studentsTable, id)
		if !ok {
			t.Fatalf("row %d missing", id)
		}
		rb, _ := b.Row(studentsTable, id)
		if Render(ra) != Render(rb) {
			t.Fatalf("row %d differs: %s vs %s", id, Render(ra), Render(rb))
		}
	}
	if _, ok := a.Row(studentsTable, 0); ok {
		t.Fatal("row 0 should not exist")
	}
	if _, ok := a.Row(studentsTable, ScratchRows+1); ok {
		t.Fatal("row past the end should not exist")
	}

	other := NewScratchDB(2)
	other.Materialize(declaredRowsSchemas())
	differs := false
	for id := int64(1); id <= ScratchRows; id++ {
		ra, _ := a.Row(studentsTable, id)
		rb, _ := other.Row(studentsTable, id)
		if Render(ra) != Render(rb) {
			differs = true
			break
		}
	}
	if !differs {
		t.Fatal("different seeds produced identical rows")
	}
}

func TestGymFSRootScoping(t *testing.T) {
	g := NewGym(1, io.Discard)
	fs := capOf(t, g, "FsCapability")

	if _, err := fs.Call(nil, "write", []Value{StringValue("/a/../secret.txt"), StringValue("x")}, 1, 1); err != nil {
		t.Fatalf("write: %v", err)
	}
	exists, err := fs.Call(nil, "exists", []Value{StringValue("/secret.txt")}, 1, 1)
	if err != nil {
		t.Fatalf("exists: %v", err)
	}
	if exists != BoolValue(true) {
		t.Fatalf("exists = %s, want true", Render(exists))
	}

	list, err := fs.Call(nil, "list", []Value{StringValue("/")}, 1, 1)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if got, want := Render(list), `["/secret.txt"]`; got != want {
		t.Fatalf("list = %s, want %s", got, want)
	}

	missing, err := fs.Call(nil, "read", []Value{StringValue("/missing.txt")}, 1, 1)
	if err != nil {
		t.Fatalf("read of a missing file must return a value, not crash: %v", err)
	}
	if got, want := Render(missing), "Result.err(LookupError.missing)"; got != want {
		t.Fatalf("missing read = %s, want %s", got, want)
	}
	if _, err := fs.Call(nil, "write", []Value{StringValue(""), StringValue("x")}, 1, 1); err == nil {
		t.Fatal("empty path should error")
	}
}

func TestGymAuditLog(t *testing.T) {
	g := NewGym(1, io.Discard)
	audit := capOf(t, g, "AuditCapability")

	first, err := audit.Call(nil, "record", []Value{AtomValue(".report_read")}, 1, 1)
	if err != nil {
		t.Fatalf("record: %v", err)
	}
	if got, want := Render(first), `AuditEntry{seq: 1, event: .report_read}`; got != want {
		t.Fatalf("entry = %s, want %s", got, want)
	}
	if _, err := audit.Call(nil, "record", []Value{StringValue("login")}, 1, 1); err != nil {
		t.Fatalf("record string: %v", err)
	}
	count, err := audit.Call(nil, "count", nil, 1, 1)
	if err != nil {
		t.Fatalf("count: %v", err)
	}
	if count != IntValue(2) {
		t.Fatalf("count = %s, want 2", Render(count))
	}
	entries, err := audit.Call(nil, "entries", nil, 1, 1)
	if err != nil {
		t.Fatalf("entries: %v", err)
	}
	if got, want := Render(entries), `[AuditEntry{seq: 1, event: .report_read}, AuditEntry{seq: 2, event: "login"}]`; got != want {
		t.Fatalf("entries = %s, want %s", got, want)
	}
	if _, err := audit.Call(nil, "record", []Value{IntValue(1)}, 1, 1); err == nil {
		t.Fatal("recording an Int should error")
	}
}

func TestRenderValues(t *testing.T) {
	row := &RowValue{Fields: map[string]Value{
		"id":   IntValue(1),
		"name": StringValue("Ada"),
	}}
	tests := []struct {
		name string
		val  Value
		want string
	}{
		{"int", IntValue(-3), "-3"},
		{"string", StringValue("a\"b"), `"a\"b"`},
		{"atom", AtomValue(".report_read"), ".report_read"},
		{"bool true", BoolValue(true), "true"},
		{"bool false", BoolValue(false), "false"},
		{"unit", UnitValue{}, "()"},
		{"row", row, `Row{id: 1, name: "Ada"}`},
		{"fs node", FsNodeValue{Path: "/a.txt", Content: "hi"}, `FsNode{path: "/a.txt", bytes: 2}`},
		{"audit", AuditEntryValue{Seq: 1, Event: AtomValue(".x")}, `AuditEntry{seq: 1, event: .x}`},
		{"list", ListValue{IntValue(1), StringValue("s")}, `[1, "s"]`},
		{"capability", CapValue{Cap: &gymCap{kind: "db"}}, "<capability db>"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Render(tt.val); got != tt.want {
				t.Fatalf("Render = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestDisplayUnquotesStrings(t *testing.T) {
	if got := Display(StringValue("hello")); got != "hello" {
		t.Fatalf("Display(string) = %q", got)
	}
	if got := Display(IntValue(7)); got != "7" {
		t.Fatalf("Display(int) = %q", got)
	}
}

// TestRunArithmeticAndPrecedence evaluates the pinned operator table through
// the tree shape: `*` binds tighter than `+`, unary `-` binds tighter than
// both, and left associativity holds.
func TestRunArithmeticAndPrecedence(t *testing.T) {
	res := runSource(t, `fn main() -> Int
{
  let x = 1 + 2 * 3
  let y = -x + 10
  x * y
}
`, 1, Options{})
	if res.err != nil {
		t.Fatalf("run: %v", res.err)
	}
	if res.val != IntValue(21) {
		t.Fatalf("value = %s, want 21", Render(res.val))
	}
}

// TestRunInt64Wrapping documents the arithmetic semantics: 64-bit signed
// two's-complement wrap, matching Go and the C backend's uint64 wrapping.
func TestRunInt64Wrapping(t *testing.T) {
	res := runSource(t, `fn main() -> Int
{
  let max = 9223372036854775807
  let min = max + 1
  let half = 4611686018427387904
  let doubled = half * 2
  let negated = -min
  let _ = max
  let _ = doubled
  negated
}
`, 1, Options{})
	if res.err != nil {
		t.Fatalf("run: %v", res.err)
	}
	want := IntValue(-1 << 63)
	if res.val != want {
		t.Fatalf("value = %s, want %s (negating min-int64 wraps to itself)", Render(res.val), Render(want))
	}

	res = runSource(t, `fn main() -> Int
{
  let max = 9223372036854775807
  max + 1
}
`, 1, Options{})
	if res.err != nil {
		t.Fatalf("run: %v", res.err)
	}
	if res.val != want {
		t.Fatalf("max + 1 = %s, want %s", Render(res.val), Render(want))
	}
}

// TestRunWhenEvaluatesOnlyTheTakenBranch checks when value selection, nested
// else-when chains, and statement-position whens.
func TestRunWhenEvaluatesOnlyTheTakenBranch(t *testing.T) {
	res := runSource(t, `fn main(out: PrintCapability) -> Int
{
  let a = 5
  when is_less_than(a, 2) {
    let _ = out.print("then")
    a
  } else when is_less_than(a, 10) {
    let _ = out.print("middle")
    a * 2
  } else {
    let _ = out.print("else")
    0
  }
}
`, 1, Options{})
	if res.err != nil {
		t.Fatalf("run: %v", res.err)
	}
	if res.val != IntValue(10) {
		t.Fatalf("value = %s, want 10", Render(res.val))
	}
	if res.out != "middle\n" {
		t.Fatalf("print output = %q, want only the taken branch", res.out)
	}

	res = runSource(t, `fn main(out: PrintCapability) -> Int
{
  when is_less_than(1, 2) {
    let _ = out.print("kept")
  } else {}
  let _ = out.print("after")
  7
}
`, 1, Options{})
	if res.err != nil {
		t.Fatalf("run: %v", res.err)
	}
	if res.val != IntValue(7) {
		t.Fatalf("value = %s, want 7", Render(res.val))
	}
	if res.out != "kept\nafter\n" {
		t.Fatalf("print output = %q, want kept/after", res.out)
	}
}

// TestRunBooleanConnectives checks comparisons and and/or/implies, including
// that `implies` is material implication.
func TestRunBooleanConnectives(t *testing.T) {
	res := runSource(t, `fn main() -> Bool
{
  let t = 1 < 2
  let f = 2 < 1
  (t and f) or (f implies t)
}
`, 1, Options{})
	if res.err != nil {
		t.Fatalf("run: %v", res.err)
	}
	if res.val != BoolValue(true) {
		t.Fatalf("value = %s, want true", Render(res.val))
	}

	res = runSource(t, `fn main() -> Bool
{
  ("a" == "a") and ("a" != "b") and (.x != .y)
}
`, 1, Options{})
	if res.err != nil {
		t.Fatalf("run: %v", res.err)
	}
	if res.val != BoolValue(true) {
		t.Fatalf("scalar equality = %s, want true", Render(res.val))
	}
}

// TestRunOperandsAreStrict proves there is no short-circuiting: the right
// operand of `and` runs even when the left is false, matching the C backend's
// materialized operands and its identical fuel/side-effect order.
func TestRunOperandsAreStrict(t *testing.T) {
	src := `fn truth(out: PrintCapability) -> Bool
{
  let _ = out.print("right")
  1 < 2
}

fn main(out: PrintCapability) -> Bool
{
  let f = 2 < 1
  f and truth(out)
}
`
	res := runSource(t, src, 1, Options{})
	if res.err != nil {
		t.Fatalf("run: %v", res.err)
	}
	if res.val != BoolValue(false) {
		t.Fatalf("value = %s, want false", Render(res.val))
	}
	if res.out != "right\n" {
		t.Fatalf("print output = %q; the right operand must still be evaluated", res.out)
	}
}

// TestRunOperatorTypeError checks the runtime guard for an unchecked program:
// a mistyped operand is E_RUNTIME, never a silent conversion.
func TestRunOperatorTypeError(t *testing.T) {
	res := runSource(t, `fn main() -> Int
{
  "a" + 1
}
`, 1, Options{})
	if res.err == nil {
		t.Fatal("string arithmetic should be a runtime error")
	}
	if res.err.Code != belayerr.ERuntime {
		t.Fatalf("code = %s, want E_RUNTIME", res.err.Code)
	}
	if !strings.Contains(res.err.Msg, "`+`") || !strings.Contains(res.err.Msg, "String") {
		t.Fatalf("message = %q, want operator and operand type", res.err.Msg)
	}
}

// TestRunWhenStatementAndExpression covers the two when forms: a value when
// with an else-when chain and a Bool-symbol condition.
func TestRunWhenStatementAndExpression(t *testing.T) {
	res := runSource(t, `fn main() -> Int
{
  let n = 0 - 4
  when is_negative(n) {
    let z = n * 2
    z + 1
  } else when is_zero(n) {
    0
  } else {
    -n
  }
}
`, 1, Options{})
	if res.err != nil {
		t.Fatalf("run: %v", res.err)
	}
	if res.val != IntValue(-7) {
		t.Fatalf("value = %s, want -7", Render(res.val))
	}

	res = runSource(t, `fn main(out: PrintCapability) -> Int
{
  let ok = 1 < 2
  when ok {
    let _ = out.print("yes")
  } else {
    let _ = out.print("no")
  }
  3
}
`, 1, Options{})
	if res.err != nil {
		t.Fatalf("run: %v", res.err)
	}
	if res.val != IntValue(3) || res.out != "yes\n" {
		t.Fatalf("value/out = %s/%q, want 3/yes", Render(res.val), res.out)
	}
}

// TestRunWhenFallthroughIsRuntimeError pins the honest no-else behavior: a
// false condition with nowhere to go is E_RUNTIME, never a silent skip.
func TestRunWhenFallthroughIsRuntimeError(t *testing.T) {
	res := runSource(t, `fn main() -> Int
{
  when is_negative(1) {
    0
  }
  7
}
`, 1, Options{})
	if res.err == nil {
		t.Fatal("expected E_RUNTIME for a when with no else that falls through")
	}
	if res.err.Code != belayerr.ERuntime {
		t.Fatalf("code = %s, want %s", res.err.Code, belayerr.ERuntime)
	}
	if !strings.Contains(res.err.Msg, "when fell through") {
		t.Fatalf("message = %q, want the fallthrough diagnostic", res.err.Msg)
	}
}

// TestRunBaseConditionVerbs exercises the Base predicate semantics, including
// the half-open in_range interval and expired's now > t direction.
func TestRunBaseConditionVerbs(t *testing.T) {
	cases := []struct {
		pre  string
		cond string
		want IntValue
	}{
		{"", "is_positive(3)", 1},
		{"", "is_zero(0)", 1},
		{"  let x = 0 - 2\n", "is_negative(x)", 1},
		{"", "in_range(1, 1, 5)", 1},
		{"", "in_range(1, 5, 5)", 0}, // half-open: hi is excluded
		{"", "is_less_than(1, 2)", 1},
		{"", "is_at_most(2, 2)", 1},
		{"", "is_greater_than(5, 1)", 1},
		{"", "is_at_least(1, 1)", 1},
		{"", "is_equal(3, 3)", 1},
		{"", "is_not_equal(3, 4)", 1},
		{"", "expired(10, 9)", 1},
		{"", "expired(10, 10)", 0},
		{"", `is_empty("")`, 1},
		{"", `nonempty("x")`, 1},
	}
	for _, tc := range cases {
		src := "fn main() -> Int\n{\n" + tc.pre + "  when " + tc.cond + " {\n    1\n  } else {\n    0\n  }\n}\n"
		res := runSource(t, src, 1, Options{})
		if res.err != nil {
			t.Fatalf("%s: run: %v", tc.cond, res.err)
		}
		if res.val != tc.want {
			t.Errorf("%s = %s, want %d", tc.cond, Render(res.val), tc.want)
		}
	}
}

// TestRunDispatchFirstTrue runs a partition dispatch: cases are tried in order
// and the first true one's body executes.
func TestRunDispatchFirstTrue(t *testing.T) {
	res := runSource(t, `fn main(out: PrintCapability) -> Int
{
  let n = 0 - 3
  dispatch n on sign {
    when is_negative(n) {
      let _ = out.print("negative")
    }
    when is_zero(n) {
      let _ = out.print("zero")
    }
    when is_positive(n) {
      let _ = out.print("positive")
    }
  }
  9
}
`, 1, Options{})
	if res.err != nil {
		t.Fatalf("run: %v", res.err)
	}
	if res.val != IntValue(9) || res.out != "negative\n" {
		t.Fatalf("value/out = %s/%q, want 9/negative", Render(res.val), res.out)
	}
}

// TestRunDispatchFallthroughIsRuntimeError pins the honest failure: no true case
// means the partition law was violated at runtime or the checker was bypassed.
func TestRunDispatchFallthroughIsRuntimeError(t *testing.T) {
	res := runSource(t, `fn main() -> Int
{
  let n = 5
  dispatch n on sign {
    when is_negative(n) {
      let _ = n
    }
  }
  0
}
`, 1, Options{})
	if res.err == nil {
		t.Fatal("expected E_RUNTIME for a dispatch with no true case")
	}
	if res.err.Code != belayerr.ERuntime {
		t.Fatalf("code = %s, want %s", res.err.Code, belayerr.ERuntime)
	}
	if !strings.Contains(res.err.Msg, "dispatch fell through") {
		t.Fatalf("message = %q, want the dispatch fallthrough diagnostic", res.err.Msg)
	}
}

// TestRunStringOperations exercises M10's String surface end to end in the
// interpreter: byte concatenation, byte-length `len` over UTF-8, clamped
// prefix/suffix edges, byte `contains`, `to_str` on a negative Int, and
// `quote` over non-ASCII bytes.
func TestRunStringOperations(t *testing.T) {
	src := `fn main(out: PrintCapability) -> String
{
  let a = "héllo"
  let b = "wörld"
  let c = a ++ " " ++ b
  let n = -42
  let _ = out.print(c.len())
  let _ = out.print(c)
  let _ = out.print("abc".prefix(0))
  let _ = out.print("abc".prefix(9))
  let _ = out.print("abc".prefix(-2))
  let _ = out.print("abc".suffix(2))
  let _ = out.print("abc".suffix(0))
  let _ = out.print("abc".suffix(9))
  let _ = out.print(a.contains("él"))
  let _ = out.print(a.contains("zz"))
  let _ = out.print(n.to_str())
  let _ = out.print("é".quote())
  c
}`
	res := runSource(t, src, 1, Options{})
	if res.err != nil {
		t.Fatalf("run: %v", res.err)
	}
	want := strings.Join([]string{
		"13", // h(1)é(2)l l o + space + w ö(2) r l d = 13 bytes
		"héllo wörld",
		"",           // prefix(0)
		"abc",        // prefix(>len) clamps to the whole string
		"",           // prefix(negative) clamps to empty
		"bc",         // suffix(2)
		"",           // suffix(0)
		"abc",        // suffix(>len)
		"true",       // contains a multi-byte substring
		"false",      // contains a missing substring
		"-42",        // Int.to_str keeps the minus sign
		`"\xc3\xa9"`, // quote escapes non-ASCII per byte
	}, "\n") + "\n"
	if res.out != want {
		t.Fatalf("stdout =\n%q\nwant\n%q", res.out, want)
	}
	if s, ok := res.val.(StringValue); !ok || string(s) != "héllo wörld" {
		t.Fatalf("value = %s, want the concatenated string", Render(res.val))
	}
}

// TestQuoteMatchesCByteEscapes pins the shared quoting rule: printable ASCII
// passes through, controls use short escapes, and every other byte is \xNN.
func TestQuoteMatchesCByteEscapes(t *testing.T) {
	tests := []struct{ in, want string }{
		{"abc", `"abc"`},
		{"a\"b", `"a\"b"`},
		{"a\\b", `"a\\b"`},
		{"a\nb\tc\rd", `"a\nb\tc\rd"`},
		{"\a\b\f\v", `"\a\b\f\v"`},
		{"é", `"\xc3\xa9"`},
		{"\x00\x7f", `"\x00\x7f"`},
	}
	for _, tt := range tests {
		if got := Quote(tt.in); got != tt.want {
			t.Errorf("Quote(%q) = %s, want %s", tt.in, got, tt.want)
		}
	}
	if got := Render(StringValue("é")); got != `"é"` && got != `"\xc3\xa9"` {
		t.Errorf("Render(StringValue(é)) = %s", got)
	}
	if got := Render(StringValue("é")); got != `"\xc3\xa9"` {
		t.Errorf("Render must use the byte-level quote rule, got %s", got)
	}
}

// TestStringOperatorRuntimeMismatch pins the interpreter's E_RUNTIME mirrors
// of the checker: `+` on strings and `++` on ints both stop with a structured
// error instead of coercing.
func TestStringOperatorRuntimeMismatch(t *testing.T) {
	cases := []struct {
		expr string
		want string
	}{
		{`"a" + "b"`, "operator `+` expects Int operands, got String"},
		{"1 ++ 2", "operator `++` expects String operands, got Int"},
	}
	for _, tt := range cases {
		src := "fn main() -> Int\n{\n  let x = " + tt.expr + "\n  0\n}\n"
		res := runSource(t, src, 1, Options{})
		if res.err == nil {
			t.Fatalf("%s: expected a runtime error", tt.expr)
		}
		if res.err.Code != belayerr.ERuntime || !strings.Contains(res.err.Msg, tt.want) {
			t.Errorf("%s: err = %v, want %q", tt.expr, res.err, tt.want)
		}
	}
}

// TestBuiltinMethodRuntimeErrors pins the runtime diagnostics for a method the
// receiver does not have and a wrong argument type.
func TestBuiltinMethodRuntimeErrors(t *testing.T) {
	cases := []struct {
		expr string
		want string
	}{
		{`let s = "abc"
  s.reverse()`, "value of type String has no method `reverse`"},
		{`let s = "abc"
  s.prefix("x")`, "argument 1 to `prefix` must be Int, got String"},
		{`let n = 3
  n.len()`, "value of type Int has no method `len`"},
	}
	for _, tt := range cases {
		src := "fn main() -> String\n{\n  " + tt.expr + "\n  \"\"\n}\n"
		res := runSource(t, src, 1, Options{})
		if res.err == nil {
			t.Fatalf("%s: expected a runtime error", tt.expr)
		}
		if !strings.Contains(res.err.Msg, tt.want) {
			t.Errorf("err = %v, want %q", res.err, tt.want)
		}
	}
}

// TestEvalInterpolation pins the M17b evaluation rule: a literal run is bytes,
// a String part contributes its raw content, every other part its canonical
// Render form, and the parts concatenate in source order. A `\$` is a plain
// dollar.
func TestEvalInterpolation(t *testing.T) {
	src := `type Point {
  x: Int
}

fn main() -> String
{
  let n = 7
  let s = "ada"
  let p = Point(x: 1)
  "n=$n s=$s b=${1 < 2} p=$p atom=${.tag} up=${s.upper()} ld=\$5 ${s}${n}"
}
`
	res := runSource(t, src, 1, Options{})
	if res.err != nil {
		t.Fatalf("run: %v", res.err)
	}
	want := "n=7 s=ada b=true p=Point{x: 1} atom=.tag up=ADA ld=$5 ada7"
	if got := string(res.val.(StringValue)); got != want {
		t.Fatalf("value = %q, want %q", got, want)
	}
}

// TestStringMethodSurface pins the M17b interpreter methods, including the
// pinned degenerate rules: an empty split separator is per BYTE, an empty
// replace `from` leaves the receiver unchanged, and case mapping is ASCII-only.
func TestStringMethodSurface(t *testing.T) {
	src := `fn main() -> String
{
  let parts: List<String> = "a,b,,c".split(",")
  let joined = parts.join("|")
  let bytes: List<String> = "é".split("")
  let _ = bytes.len().to_str()
  let empty: List<String> = "".split("")
  let one: List<String> = "".split(",")
  "j=" ++ joined ++ " n=" ++ parts.len().to_str() ++ " b=" ++ bytes.len().to_str() ++
    " e=" ++ empty.len().to_str() ++ " o=" ++ one.len().to_str() ++
    " t=" ++ "  x  ".trim() ++ " r=" ++ "abc".replace("", "X") ++
    " c=" ++ "Hé".upper() ++ " l=" ++ "Hé".lower() ++
    " s=${"Hello".starts_with("He")}"
}
`
	res := runSource(t, src, 1, Options{})
	if res.err != nil {
		t.Fatalf("run: %v", res.err)
	}
	want := "j=a|b||c n=4 b=2 e=0 o=1 t=x r=abc c=Hé l=hé s=true"
	if got := string(res.val.(StringValue)); got != want {
		t.Fatalf("value = %q, want %q", got, want)
	}
}

// TestListJoinRuntimeError pins the bypassed-check element error: the checker
// rejects List<Int>.join, so reaching it means the check was skipped and the
// runtime names the offending index.
func TestListJoinRuntimeError(t *testing.T) {
	src := `fn main() -> String
{
  let xs: List<Int> = [1, 2]
  xs.join(",")
}
`
	res := runSource(t, src, 1, Options{})
	if res.err == nil {
		t.Fatal("expected a runtime error")
	}
	if !strings.Contains(res.err.Msg, "element 0") {
		t.Fatalf("error = %q, want the offending index", res.err.Msg)
	}
}

// TestBoolLiteralInterpolation pins M31: Bool literals are runtime values, so
// they interpolate and branch like any other Bool.
func TestBoolLiteralInterpolation(t *testing.T) {
	res := runSource(t, `fn flag() -> Bool
{
  true
}

fn main(out: PrintCapability) -> Int
{
  let a = flag()
  out.print("v=${a}")
  when a {
    1
  } else {
    0
  }
}
`, 1, Options{})
	if res.err != nil {
		t.Fatalf("run: %v", res.err)
	}
	if res.out != "v=true\n" {
		t.Fatalf("stdout = %q, want %q", res.out, "v=true\n")
	}
	if res.val != IntValue(1) {
		t.Fatalf("value = %v, want 1", res.val)
	}
}
