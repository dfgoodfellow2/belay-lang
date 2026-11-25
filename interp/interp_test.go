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
	f, err := syntax.Parse("test.belay", []byte(src))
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
	src := `fn main(db: DbCapability<X>, out: PrintCapability) -> String
{
  let row = db.row(2)
  let name = row.name
  let tag = db.row(2).tag
  let _ = out.print(tag)
  name
}`
	res := runSource(t, src, 3, Options{})
	if res.err != nil {
		t.Fatalf("run: %v", res.err)
	}
	row, _ := NewScratchDB(3).Row(2)
	if got, want := res.val, row.Fields["name"]; got != want {
		t.Fatalf("value = %s, want %s", Render(got), Render(want))
	}
	if want := Render(row.Fields["tag"]) + "\n"; res.out != want {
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
	count := runSource(t, `fn main(db: DbCapability<X>) -> Int
{
  db.count()
}`, 9, Options{})
	if count.err != nil {
		t.Fatalf("count: %v", count.err)
	}
	if count.val != IntValue(ScratchRows) {
		t.Fatalf("count = %s, want %d", Render(count.val), ScratchRows)
	}

	rows := runSource(t, `fn main(db: DbCapability<X>) -> List<Row>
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
	if !strings.Contains(res.err.Msg, "no network in the gym") {
		t.Fatalf("message = %q", res.err.Msg)
	}
}

func TestRunMissingCapability(t *testing.T) {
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
	if !strings.Contains(res.err.Msg, "not part of the gym profile") {
		t.Fatalf("message = %q", res.err.Msg)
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
	if !strings.Contains(strings.Join(res.err.Hints, "; "), "capability parameters only") {
		t.Fatalf("hints = %q", strings.Join(res.err.Hints, "; "))
	}
}

func TestScratchDBDeterminism(t *testing.T) {
	a := NewScratchDB(1)
	b := NewScratchDB(1)
	if a.Count() != ScratchRows || len(a.Rows()) != ScratchRows {
		t.Fatalf("count = %d, rows = %d", a.Count(), len(a.Rows()))
	}
	for id := int64(1); id <= ScratchRows; id++ {
		ra, ok := a.Row(id)
		if !ok {
			t.Fatalf("row %d missing", id)
		}
		rb, _ := b.Row(id)
		if Render(ra) != Render(rb) {
			t.Fatalf("row %d differs: %s vs %s", id, Render(ra), Render(rb))
		}
	}
	if _, ok := a.Row(0); ok {
		t.Fatal("row 0 should not exist")
	}
	if _, ok := a.Row(ScratchRows + 1); ok {
		t.Fatal("row past the end should not exist")
	}

	other := NewScratchDB(2)
	differs := false
	for id := int64(1); id <= ScratchRows; id++ {
		ra, _ := a.Row(id)
		rb, _ := other.Row(id)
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

	if _, err := fs.Call("write", []Value{StringValue("/a/../secret.txt"), StringValue("x")}, 1, 1); err != nil {
		t.Fatalf("write: %v", err)
	}
	exists, err := fs.Call("exists", []Value{StringValue("/secret.txt")}, 1, 1)
	if err != nil {
		t.Fatalf("exists: %v", err)
	}
	if exists != BoolValue(true) {
		t.Fatalf("exists = %s, want true", Render(exists))
	}

	list, err := fs.Call("list", []Value{StringValue("/")}, 1, 1)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if got, want := Render(list), `["/secret.txt"]`; got != want {
		t.Fatalf("list = %s, want %s", got, want)
	}

	if _, err := fs.Call("read", []Value{StringValue("/missing.txt")}, 1, 1); err == nil {
		t.Fatal("read of a missing file should error")
	}
	if _, err := fs.Call("write", []Value{StringValue(""), StringValue("x")}, 1, 1); err == nil {
		t.Fatal("empty path should error")
	}
}

func TestGymAuditLog(t *testing.T) {
	g := NewGym(1, io.Discard)
	audit := capOf(t, g, "AuditCapability")

	first, err := audit.Call("record", []Value{AtomValue(".report_read")}, 1, 1)
	if err != nil {
		t.Fatalf("record: %v", err)
	}
	if got, want := Render(first), `AuditEntry{seq: 1, event: .report_read}`; got != want {
		t.Fatalf("entry = %s, want %s", got, want)
	}
	if _, err := audit.Call("record", []Value{StringValue("login")}, 1, 1); err != nil {
		t.Fatalf("record string: %v", err)
	}
	count, err := audit.Call("count", nil, 1, 1)
	if err != nil {
		t.Fatalf("count: %v", err)
	}
	if count != IntValue(2) {
		t.Fatalf("count = %s, want 2", Render(count))
	}
	entries, err := audit.Call("entries", nil, 1, 1)
	if err != nil {
		t.Fatalf("entries: %v", err)
	}
	if got, want := Render(entries), `[AuditEntry{seq: 1, event: .report_read}, AuditEntry{seq: 2, event: "login"}]`; got != want {
		t.Fatalf("entries = %s, want %s", got, want)
	}
	if _, err := audit.Call("record", []Value{IntValue(1)}, 1, 1); err == nil {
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
