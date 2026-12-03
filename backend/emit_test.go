package backend

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/belay-lang/belay/check"
	"github.com/belay-lang/belay/construct"
	belayerr "github.com/belay-lang/belay/errors"
	"github.com/belay-lang/belay/interp"
	"github.com/belay-lang/belay/syntax"
)

// parseFile parses src as one Belay file.
func parseFile(t *testing.T, src string) *syntax.File {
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
	return f
}

// emitProgram parses and emits src.
func emitProgram(t *testing.T, src string, seed int64) string {
	t.Helper()
	f := parseFile(t, src)
	out, err := Emit([]byte(src), f, seed)
	if err != nil {
		t.Fatalf("Emit: %v", err)
	}
	return out
} // requireCC skips a test when no C compiler is present.
func requireCC(t *testing.T) {
	t.Helper()
	if _, ok := FindCC(); !ok {
		t.Skip("no C compiler found (cc, gcc, clang); skipping C backend test")
	}
}

// runCompiled builds src and runs the resulting binary, returning stdout.
func runCompiled(t *testing.T, src string, seed int64) string {
	t.Helper()
	requireCC(t)
	f := parseFile(t, src)
	res := check.CheckWithExternals([]byte(src), f, nil)
	csrc, err := EmitWithInstantiations([]byte(src), f, seed, obligationsFromResult(res), instantiationsFromResult(res))
	if err != nil {
		t.Fatalf("Emit: %v", err)
	}
	out := filepath.Join(t.TempDir(), "prog")
	if err := Build(csrc, out); err != nil {
		t.Fatalf("Build: %v", err)
	}
	cmd := exec.Command(out)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("run compiled: %v\nstderr: %s\nC source:\n%s", err, stderr.String(), csrc)
	}
	return stdout.String()
}

// obligationsFromResult converts a checker summary into the runtime-check set
// shared by the interpreter and the C backend. A statically proven claim has no
// record, so neither runtime inserts a guard for it. M34: the result is always
// materialized (possibly empty), so an authoritative "no guards" decision is
// distinguishable from a missing summary.
// TestMonomorphization pins the M20 C model: one C function per USED type
// combination, named by the concrete arguments; an unused generic emits
// nothing; call sites rewrite to the monomorphized name.
func TestMonomorphization(t *testing.T) {
	src := `fn same<T>(x: T) -> T
{
  x
}

fn unused<T>(x: T) -> T
{
  x
}

fn main(out: PrintCapability) -> Int
{
  let a = same(1)
  let s = same("x")
  let _ = out.print(s)
  a
}
`
	f := parseFile(t, src)
	res := check.CheckWithExternals([]byte(src), f, nil)
	if len(res.Errors) != 0 {
		t.Fatalf("check errors = %v", res.Errors)
	}
	if len(res.Instantiations) != 2 {
		t.Fatalf("instantiations = %+v, want two", res.Instantiations)
	}
	out, err := EmitWithInstantiations([]byte(src), f, 1, obligationsFromResult(res), instantiationsFromResult(res))
	if err != nil {
		t.Fatalf("Emit: %v", err)
	}
	for _, want := range []string{
		"static bel_val fn_same__Int(bel_gym",
		"static bel_val fn_same__String(bel_gym",
		"fn_same__Int(g,",
		"fn_same__String(g,",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("emitted C missing %q", want)
		}
	}
	if strings.Contains(out, "fn_unused") {
		t.Error("an unused generic function must emit nothing")
	}
	if strings.Contains(out, "fn_same(bel_gym") {
		t.Error("a generic function must have no un-instantiated base copy")
	}
	if strings.Contains(out, "fn_same__Bool") {
		t.Error("an unused type combination must emit nothing")
	}
}

// instantiationsFromResult mirrors the checker's recorded generic
// instantiations into the backend's monomorphization plan (M20).
func instantiationsFromResult(res *check.Result) []Instantiation {
	if res == nil || len(res.Instantiations) == 0 {
		return nil
	}
	out := make([]Instantiation, len(res.Instantiations))
	for i, in := range res.Instantiations {
		out[i] = Instantiation{
			Function: in.Function,
			Caller:   in.Caller,
			Line:     in.Line,
			Col:      in.Col,
			TypeArgs: append([]string(nil), in.TypeArgs...),
		}
	}
	return out
}

func obligationsFromResult(res *check.Result) []interp.FieldObligation {
	if res == nil || res.Summary == nil {
		return nil
	}
	out := make([]interp.FieldObligation, 0)
	for _, fn := range res.Summary.Functions {
		for _, c := range fn.FieldChecks {
			out = append(out, interp.FieldObligation{
				Function:     c.Function,
				Construction: c.Construction,
				Field:        c.Field,
				Claim:        c.Claim,
				Line:         c.Line,
				Col:          c.Col,
			})
		}
	}
	return out
}

// runInterpreted runs src through the same pipeline as `belay run`: parse,
// check, load, interpret in the gym, then print the rendered final value.
func runInterpreted(t *testing.T, src string, seed int64) string {
	t.Helper()
	f := parseFile(t, src)
	foreignNames := make(map[string]bool)
	for _, d := range f.Decls {
		if fd, ok := d.(*syntax.ForeignDecl); ok {
			foreignNames[fd.Name] = true
		}
	}
	var errs belayerr.List
	errs = append(errs, syntax.CheckRoutes([]byte(src), f)...)
	errs = append(errs, syntax.CheckRegistry([]byte(src), f)...)
	res := check.CheckWithExternals([]byte(src), f, foreignNames)
	errs = append(errs, res.Errors...)
	if len(errs) > 0 {
		t.Fatalf("check: %v", errs)
	}
	prog, lerr := interp.Load([]byte(src), f)
	if lerr != nil {
		t.Fatalf("load: %v", lerr)
	}
	prog.SetFieldObligations(obligationsFromResult(res))
	var out bytes.Buffer
	gym := interp.NewGym(seed, &out)
	in := interp.New(prog, gym, interp.Options{})
	v, rerr := in.RunEntry()
	if rerr != nil {
		t.Fatalf("run: %v", rerr)
	}
	fmt.Fprintln(&out, interp.Render(v))
	return out.String()
}

// TestEmitSmokeOneFunction is the first end-to-end check: a single function
// binding capabilities from the emitted main, compiled against the runtime.
func TestEmitSmokeOneFunction(t *testing.T) {
	src := `fn main(out: PrintCapability) -> Int
{
  let _ = out.print("smoke")
  10
}
`
	csrc := emitProgram(t, src, 7)
	for _, want := range []string{
		"#include \"belay_rt.h\"",
		"static bel_val fn_main(bel_gym *g, int line, int col, bel_val p0)",
		"bel_enter(g, line, col);",
		"bel_cap(NULL, \"print\", \"PrintCapability\")",
	} {
		if !strings.Contains(csrc, want) {
			t.Errorf("emitted C missing %q:\n%s", want, csrc)
		}
	}
	got := runCompiled(t, src, 7)
	if !strings.HasSuffix(got, "\n10\n") {
		t.Fatalf("compiled stdout = %q, want the final value 10", got)
	}
	want := runInterpreted(t, src, 7)
	if got != want {
		t.Fatalf("compiled != interpreted:\ncompiled: %q\ninterpreted: %q", got, want)
	}
}

// TestEmitHoleIsEHole rejects typed holes at build time.
func TestEmitHoleIsEHole(t *testing.T) {
	src := `fn main(out: PrintCapability) -> Int
{
  ...
}
`
	f := parseFile(t, src)
	_, err := Emit([]byte(src), f, 1)
	e := asErr(t, err)
	if e.Code != belayerr.EHole {
		t.Fatalf("code = %s, want E_HOLE", e.Code)
	}
}

// TestEmitForeignPending pins C1-1b's foreign boundary: a declaration emits
// nothing, so an unused foreign costs nothing; a CALLED foreign lowers to
// bel_rt_foreign_pending, which dies naming C1-2 rather than forging a reply.
func TestEmitForeignPending(t *testing.T) {
	unused := `foreign ping() -> Int

fn main() -> Int
{
  1
}
`
	f := parseFile(t, unused)
	csrc, err := Emit([]byte(unused), f, 1)
	if err != nil {
		t.Fatalf("Emit rejected an unused foreign: %v", err)
	}
	if strings.Contains(csrc, "bel_rt_foreign_pending") {
		t.Fatal("an unused foreign emitted a pending call")
	}
	if got := runCompiled(t, unused, 1); got != "1\n" {
		t.Fatalf("compiled stdout = %q, want the final value 1", got)
	}

	called := `foreign ping() -> Int

fn main() -> Int
{
  ping()
}
`
	cf := parseFile(t, called)
	csrc2, err := Emit([]byte(called), cf, 1)
	if err != nil {
		t.Fatalf("Emit rejected a called foreign: %v", err)
	}
	if !strings.Contains(csrc2, "bel_rt_foreign_pending") {
		t.Fatalf("a called foreign did not emit bel_rt_foreign_pending:\n%s", csrc2)
	}
	requireCC(t)
	out := filepath.Join(t.TempDir(), "prog")
	if err := Build(csrc2, out); err != nil {
		t.Fatalf("build: %v", err)
	}
	cmd := exec.Command(out)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err == nil {
		t.Fatalf("compiled binary exited 0; want the foreign call to die\nstdout: %s", stdout.String())
	}
	if !strings.Contains(stderr.String(), "C1-2") {
		t.Fatalf("stderr = %q, want it to name C1-2", stderr.String())
	}
	if !strings.Contains(stderr.String(), "E_FOREIGN") {
		t.Fatalf("stderr = %q, want E_FOREIGN", stderr.String())
	}
}

// TestEmitForeignConfigLowers is the C1-2b sibling of TestEmitForeignPending:
// with a ForeignConfig every declaration emits its table, a CALLED foreign
// lowers to the harness entry point, and the preamble is emitted only for a
// mapped declaration. The compiled program then executes the mapped binary.
func TestEmitForeignConfigLowers(t *testing.T) {
	requireCC(t)
	src := `foreign ping() -> Bool
foreign unused() -> Bool

fn main() -> Tainted<Bool>
{
  ping()
}
`
	srcBytes := []byte(src)
	f := parseFile(t, src)
	res := check.CheckWithExternals(srcBytes, f, map[string]bool{"ping": true, "unused": true})
	if len(res.Errors) != 0 {
		t.Fatalf("check errors = %v", res.Errors)
	}
	cp := construct.Construct([]construct.Source{{Name: "test.belay", Src: srcBytes}}, "demo")
	fc := &ForeignConfig{
		Specs: map[string]ForeignSpec{
			"ping": {Name: "ping", Binary: foreignDemo(t)},
		},
		Enforce: false,
	}
	csrc, err := EmitProgramWithForeigns(cp, 1, obligationsFromResult(res), instantiationsFromResult(res), fc)
	if err != nil {
		t.Fatalf("EmitProgramWithForeigns: %v", err)
	}
	for _, want := range []string{
		"static const bel_foreign_decl bel_foreign_ping = {",
		"static const bel_foreign_decl bel_foreign_unused = {",
		"bel_rt_foreign_call(g, &bel_foreign_ping, NULL, 0",
		`strcmp(argv[1], "__belay-fs-sandbox")`,
	} {
		if !strings.Contains(csrc, want) {
			t.Errorf("emitted C missing %q:\n%s", want, csrc)
		}
	}
	if strings.Contains(csrc, "bel_rt_foreign_pending") {
		t.Error("a configured foreign call kept the pending boundary")
	}
	if got := strings.Count(csrc, "bel_rt_foreign_preamble(&g, &bel_foreign_ping,"); got != 1 {
		t.Errorf("mapped foreign preamble calls = %d, want 1", got)
	}
	if strings.Contains(csrc, "bel_rt_foreign_preamble(&g, &bel_foreign_unused,") {
		t.Error("an unmapped declaration emitted a preamble line")
	}

	out := filepath.Join(t.TempDir(), "prog")
	if err := Build(csrc, out); err != nil {
		t.Fatalf("Build: %v", err)
	}
	cmd := exec.Command(out)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("run compiled: %v\nstderr: %s", err, stderr.String())
	}
	for _, want := range []string{"harness: foreign ping tier=sandboxed", "true\n"} {
		if !strings.Contains(stdout.String(), want) {
			t.Errorf("compiled stdout missing %q:\n%s", want, stdout.String())
		}
	}
}

// TestEmitNonCapabilityEntry rejects an entry point the gym cannot bind.
func TestEmitNonCapabilityEntry(t *testing.T) {
	src := `fn main(n: Int) -> Int
{
  n
}
`
	f := parseFile(t, src)
	_, err := Emit([]byte(src), f, 1)
	e := asErr(t, err)
	if e.Code != belayerr.EBuild {
		t.Fatalf("code = %s, want E_BUILD", e.Code)
	}
}

// TestPCGParity drives next() and int(100) through both implementations for
// the same seed; Go's math/rand/v2 is the specification.
func TestPCGParity(t *testing.T) {
	requireCC(t)
	var b strings.Builder
	b.WriteString("fn main(dice: RandomCapability, out: PrintCapability) -> Int\n{\n")
	for i := 0; i < 12; i++ {
		if i%2 == 0 {
			fmt.Fprintf(&b, "  let r%d = dice.next()\n", i)
		} else {
			fmt.Fprintf(&b, "  let r%d = dice.int(100)\n", i)
		}
		fmt.Fprintf(&b, "  let _ = out.print(r%d)\n", i)
	}
	b.WriteString("  0\n}\n")
	src := b.String()
	for _, seed := range []int64{1, 42, 9999} {
		want := runInterpreted(t, src, seed)
		got := runCompiled(t, src, seed)
		if got != want {
			t.Fatalf("seed %d: PCG sequence diverged:\ncompiled:\n%s\ninterpreted:\n%s", seed, got, want)
		}
	}
}

func asErr(t *testing.T, err error) *belayerr.Err {
	t.Helper()
	if err == nil {
		t.Fatal("expected an error, got nil")
	}
	e, ok := err.(*belayerr.Err)
	if !ok {
		t.Fatalf("error = %T %v, want *belayerr.Err", err, err)
	}
	return e
}

// TestRecordGuardsOnlyWhereObligated pins the parity rule: a statically proven
// construction emits NO runtime field-check call; an unprovable one emits it.
func TestRecordGuardsOnlyWhereObligated(t *testing.T) {
	staticSrc := `type Account {
  balance: Int where balance >= 0
}

fn main(out: PrintCapability) -> Int
{
  let a = Account(balance: 0)
  a.balance
}
`
	f := parseFile(t, staticSrc)
	res := check.CheckWithExternals([]byte(staticSrc), f, nil)
	if len(res.Errors) != 0 {
		t.Fatalf("static check: %v", res.Errors)
	}
	csrc, err := EmitWithObligations([]byte(staticSrc), f, 1, obligationsFromResult(res))
	if err != nil {
		t.Fatalf("emit static: %v", err)
	}
	if strings.Contains(csrc, "bel_rt_field_check") {
		t.Fatalf("statically proven claim emitted a runtime guard:\n%s", csrc)
	}

	runtimeSrc := `type Account {
  balance: Int where balance >= 0
}

fn open(n: Int) -> Account
{
  Account(balance: n)
}

fn main(out: PrintCapability) -> Int
{
  let a = open(3)
  a.balance
}
`
	f2 := parseFile(t, runtimeSrc)
	res2 := check.CheckWithExternals([]byte(runtimeSrc), f2, nil)
	if len(res2.Errors) != 0 {
		t.Fatalf("runtime check: %v", res2.Errors)
	}
	obs := obligationsFromResult(res2)
	if len(obs) == 0 {
		t.Fatal("unprovable construction recorded no runtime obligation")
	}
	csrc2, err := EmitWithObligations([]byte(runtimeSrc), f2, 1, obs)
	if err != nil {
		t.Fatalf("emit runtime: %v", err)
	}
	if !strings.Contains(csrc2, "bel_rt_field_check") {
		t.Fatalf("unprovable claim emitted no runtime guard:\n%s", csrc2)
	}
}

// TestRecordGuardsCallerRequiresDischarge pins the M33 boundary in the C
// backend: a field claim the caller's `requires` establishes produces no
// obligation, so no guard is emitted. A precondition that does not establish
// the claim keeps the guard, exactly as before.
func TestRecordGuardsCallerRequiresDischarge(t *testing.T) {
	discharged := `type Account {
  balance: Int where balance >= 0
}

fn open(deposit: Int) -> Account
  requires smt.ge(deposit, 0)
{
  Account(balance: deposit)
}

fn main(out: PrintCapability) -> Int
{
  let a = open(3)
  a.balance
}
`
	f := parseFile(t, discharged)
	res := check.CheckWithExternals([]byte(discharged), f, nil)
	if len(res.Errors) != 0 {
		t.Fatalf("discharged check: %v", res.Errors)
	}
	if obs := obligationsFromResult(res); len(obs) != 0 {
		t.Fatalf("discharged construction recorded %v, want no obligation", obs)
	} else if obs == nil {
		// M34: an authoritative "no guards" decision must be materialized, not
		// nil; nil is reserved for a missing checker summary.
		t.Fatal("discharged construction returned nil obligations; want an empty, non-nil set")
	}
	csrc, err := EmitWithObligations([]byte(discharged), f, 1, obligationsFromResult(res))
	if err != nil {
		t.Fatalf("emit discharged: %v", err)
	}
	if strings.Contains(csrc, "bel_rt_field_check") {
		t.Fatalf("requires-discharged claim emitted a runtime guard:\n%s", csrc)
	}

	guarded := `type Deposit {
  balance: Int where balance >= 10
}

fn open(deposit: Int) -> Deposit
  requires is_positive(deposit)
{
  Deposit(balance: deposit)
}

fn main(out: PrintCapability) -> Int
{
  let d = open(11)
  d.balance
}
`
	f2 := parseFile(t, guarded)
	res2 := check.CheckWithExternals([]byte(guarded), f2, nil)
	if len(res2.Errors) != 0 {
		t.Fatalf("guarded check: %v", res2.Errors)
	}
	obs := obligationsFromResult(res2)
	if len(obs) != 1 {
		t.Fatalf("non-implying requires recorded %v, want one guard", obs)
	}
	csrc2, err := EmitWithObligations([]byte(guarded), f2, 1, obs)
	if err != nil {
		t.Fatalf("emit guarded: %v", err)
	}
	if !strings.Contains(csrc2, "bel_rt_field_check") {
		t.Fatalf("non-implying requires emitted no runtime guard:\n%s", csrc2)
	}
}

// TestCompiledFieldClaimGuardFires: the compiled binary fails with the same
// E_RUNTIME diagnostic as the interpreter when an unprovable claim is violated.
func TestCompiledFieldClaimGuardFires(t *testing.T) {
	requireCC(t)
	src := `type Account {
  balance: Int where balance >= 0
}

fn open(n: Int) -> Account
{
  Account(balance: n)
}

fn main(out: PrintCapability) -> Int
{
  let a = open(0 - 1)
  a.balance
}
`
	f := parseFile(t, src)
	res := check.CheckWithExternals([]byte(src), f, nil)
	csrc, err := EmitWithObligations([]byte(src), f, 1, obligationsFromResult(res))
	if err != nil {
		t.Fatalf("emit: %v", err)
	}
	out := filepath.Join(t.TempDir(), "prog")
	if err := Build(csrc, out); err != nil {
		t.Fatalf("build: %v", err)
	}
	cmd := exec.Command(out)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err == nil {
		t.Fatalf("compiled binary exited 0; want the field-claim guard to fire\nstdout: %s", stdout.String())
	}
	if !strings.Contains(stderr.String(), "field claim violated: balance >= 0") {
		t.Fatalf("stderr = %q, want the shared field-claim diagnostic", stderr.String())
	}
	if !strings.Contains(stderr.String(), "E_RUNTIME") {
		t.Fatalf("stderr = %q, want E_RUNTIME", stderr.String())
	}
}

// TestEmitInterpolationLowers pins the M17b lowering end to end: an
// interpolated literal becomes bel_interp parts folded with bel_concat, and the
// compiled program prints exactly what the interpreter prints.
func TestEmitInterpolationLowers(t *testing.T) {
	requireCC(t)
	src := `fn main() -> String
{
  let n = 7
  "count=$n"
}
`
	got := runCompiled(t, src, 1)
	want := "\"count=7\"\n"
	if got != want {
		t.Fatalf("compiled output = %q, want %q", got, want)
	}
	if interpreted := runInterpreted(t, src, 1); interpreted != got {
		t.Fatalf("interp/compiled diverged: %q vs %q", interpreted, got)
	}
}

// TestDispatchExpressionTickParity pins the M31 statement/value tick model.
// A value-position dispatch charges the expression node plus the dispatch op
// (2 ticks at the dispatch); the statement position charges only the dispatch
// op (1). The interpreter and the C backend must agree, including the extra
// `let` tick that only the value form pays.
func TestDispatchExpressionTickParity(t *testing.T) {
	const partition = `law sign_partition:
  for n: Int
  is_negative(n) or is_zero(n) or is_positive(n)

`
	const dispatchBlock = `dispatch n on sign_partition {
    when is_negative(n) {
      0 - 1
    }
    when is_zero(n) {
      0
    }
    when is_positive(n) {
      1
    }
  }`
	stmtBody := "  " + dispatchBlock + "\n  n\n"
	exprBody := "  let x = " + dispatchBlock + "\n  x\n"
	program := func(body string) string {
		return partition + `fn pick(n: Int) -> Int
{
` + body + `}

fn main(out: PrintCapability) -> Int
{
  let v = pick(0 - 2)
  out.print(v)
  v
}
`
	}
	stmtSrc, exprSrc := program(stmtBody), program(exprBody)

	stmtSteps := interpSteps(t, stmtSrc)
	exprSteps := interpSteps(t, exprSrc)
	if d := exprSteps - stmtSteps; d != 2 {
		t.Fatalf("interp steps: value form - statement form = %d, want 2 (expression node + `let`)", d)
	}

	stmtSrcPos, _ := sourcePos(t, stmtSrc, "dispatch n on sign_partition")
	exprSrcPos, _ := sourcePos(t, exprSrc, "dispatch n on sign_partition")
	stmtC := emitProgram(t, stmtSrc, 1)
	exprC := emitProgram(t, exprSrc, 1)
	stmtTicks := strings.Count(stmtC, fmt.Sprintf("bel_tick(g, %d, %d);", stmtSrcPos.line, stmtSrcPos.col))
	exprTicks := strings.Count(exprC, fmt.Sprintf("bel_tick(g, %d, %d);", exprSrcPos.line, exprSrcPos.col))
	if stmtTicks != 1 {
		t.Errorf("statement dispatch ticks = %d, want 1", stmtTicks)
	}
	if exprTicks != 2 {
		t.Errorf("value dispatch ticks = %d, want 2 (expression node + dispatch op)", exprTicks)
	}

	// The C line total also includes the `let` tick, so its delta must equal
	// the interpreter's step delta: the two runtimes charge the same work.
	stmtLine := strings.Count(stmtC, fmt.Sprintf("bel_tick(g, %d, ", stmtSrcPos.line))
	exprLine := strings.Count(exprC, fmt.Sprintf("bel_tick(g, %d, ", exprSrcPos.line))
	if d := exprLine - stmtLine; d != exprSteps-stmtSteps {
		t.Fatalf("C ticks on the dispatch line: delta = %d, interp step delta = %d; the runtimes disagree",
			d, exprSteps-stmtSteps)
	}
}

// interpSteps runs src through the same pipeline as `belay run` and reports the
// interpreter's fuel charge.
func interpSteps(t *testing.T, src string) int {
	t.Helper()
	f := parseFile(t, src)
	res := check.CheckWithExternals([]byte(src), f, map[string]bool{})
	if len(res.Errors) != 0 {
		t.Fatalf("check: %v", res.Errors)
	}
	prog, lerr := interp.Load([]byte(src), f)
	if lerr != nil {
		t.Fatalf("load: %v", lerr)
	}
	var out bytes.Buffer
	gym := interp.NewGym(1, &out)
	in := interp.New(prog, gym, interp.Options{})
	if _, rerr := in.RunEntry(); rerr != nil {
		t.Fatalf("run: %v", rerr)
	}
	return in.Steps()
}

type srcPos struct {
	line, col int
}

// sourcePos returns the 1-based position of the first occurrence of needle.
func sourcePos(t *testing.T, src, needle string) (srcPos, bool) {
	t.Helper()
	i := strings.Index(src, needle)
	if i < 0 {
		t.Fatalf("needle %q not found", needle)
	}
	line := 1 + strings.Count(src[:i], "\n")
	col := i - strings.LastIndex(src[:i], "\n")
	return srcPos{line: line, col: col}, true
}

// TestEmitRefusesAuthForeignFixture pins that the audited go.auth_core fixture
// is refused at its chain position, not because it declares a foreign. The
// fixture's world declares fs_root, and the C tier does not confine fs I/O to
// declared roots; that is the frontier the emitter names. A foreign declaration
// alone is no longer a refusal (an unused one compiles; a call dies pending).
func TestEmitRefusesAuthForeignFixture(t *testing.T) {
	src, err := os.ReadFile(filepath.Join("..", "testdata", "identity", "auth_core.belay"))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	f := parseFile(t, string(src))
	_, emitErr := Emit(src, f, 1)
	if emitErr == nil {
		t.Fatal("Emit accepted the auth foreign fixture, want E_BUILD")
	}
	e, ok := emitErr.(*belayerr.Err)
	if !ok || e.Code != belayerr.EBuild {
		t.Fatalf("error = %v, want E_BUILD", emitErr)
	}
	joined := e.Msg + "\n" + strings.Join(e.Hints, "\n")
	for _, want := range []string{
		"later chain link",
		"fs_root",
		"confining a child is not confining the program",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("message missing %q:\n%s", want, joined)
		}
	}
	if strings.Contains(strings.ToLower(joined), "foreign") {
		t.Errorf("refusal still mentions foreign; it should name the fs_root chain position:\n%s", joined)
	}
}

// TestEmitPrincipalEntryLowers pins C1-1b: identity lowers. The entry binder
// mints the Principal through the runtime's monotonic table, so the minimal
// identity program compiles and runs and its mint receipt precedes body output.
func TestEmitPrincipalEntryLowers(t *testing.T) {
	src := `role Student

fn main(p: Principal<Student>, out: PrintCapability) -> Int
{
  let _ = out.print(p)
  0
}
`
	got := runCompiled(t, src, 1)
	for _, want := range []string{
		"mint: h=1 role=Student user=s1 school= write=0 exp=0",
		"<principal Student>",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("compiled stdout missing %q:\n%s", want, got)
		}
	}
	if !strings.HasSuffix(got, "\n0\n") {
		t.Errorf("compiled stdout = %q, want the final value 0", got)
	}
}

// permFixture is the P8-S3-1 permutation fixture: a cross-file qualified call,
// a route, a cross-file unqualified call (E_PRIVATE), a duplicate top-level
// item (checker E_COLLISION), and a construct-level unknown module.
func permFixture() []construct.Source {
	return []construct.Source{
		{Name: "alpha.belay", Src: []byte(`module alpha exposing (one)

fn helper() -> Int
{
  1
}

fn one() -> Int
{
  helper()
}
`)},
		{Name: "beta.belay", Src: []byte(`module beta exposing (two)

fn helper() -> Int
{
  2
}

fn two() -> Int
{
  helper()
}
`)},
		{Name: "main.belay", Src: []byte(`module main exposing (main)

use alpha
use ghost

route GET /health public () -> Int
{
  200
}

fn main() -> Int
{
  alpha.one()
}

fn loose() -> Int
{
  one()
}
`)},
	}
}

// TestEmitProgramPermutationInvariant is the genuine MF-3 determinism pin
// (P8-S3-1): one file set loaded in three authored orders must yield one
// construct digest, one diagnostic stream, and byte-identical C. The fixture
// carries a cross-file call, a route, and a deliberate collision so a sort
// regression shows up in the check stream and in the emitted bytes at once.
func TestEmitProgramPermutationInvariant(t *testing.T) {
	files := permFixture()
	orders := [][]int{
		{0, 1, 2}, // natural
		{2, 1, 0}, // reversed
		{1, 0, 2}, // shuffled
	}
	var wantC, wantDigest, wantErrors string
	for i, order := range orders {
		srcs := make([]construct.Source, 0, len(order))
		for _, idx := range order {
			srcs = append(srcs, files[idx])
		}
		cp := construct.Construct(srcs, "demo")
		c, err := EmitProgram(cp, 1, nil, nil)
		if err != nil {
			t.Fatalf("order %v: EmitProgram: %v", order, err)
		}
		p := check.LoadProject(srcs)
		var rendered []string
		for _, f := range p.Files {
			for _, e := range f.Errors {
				rendered = append(rendered, f.Name+": "+e.Error())
			}
		}
		gotErrors := strings.Join(rendered, "\x00")

		if i == 0 {
			wantC, wantDigest, wantErrors = c, cp.Digest(), gotErrors
			if wantC == "" {
				t.Fatal("emitted C is empty")
			}
			for _, want := range []string{"E_PRIVATE", "declared in module `alpha`", "E_COLLISION", "first declared as fn `helper` at alpha.belay", "E_UNMATCHED_WORD"} {
				if !strings.Contains(gotErrors, want) {
					t.Fatalf("baseline diagnostics missing %q:\n%s", want, wantErrors)
				}
			}
			continue
		}
		if c != wantC {
			t.Fatalf("order %v: emitted C differs from the canonical order", order)
		}
		if gotErrors != wantErrors {
			t.Fatalf("order %v: diagnostics flipped:\n--- got ---\n%s\n--- want ---\n%s", order, gotErrors, wantErrors)
		}
		if cp.Digest() != wantDigest {
			t.Fatalf("order %v: digest = %s, want %s", order, cp.Digest(), wantDigest)
		}
	}
}
