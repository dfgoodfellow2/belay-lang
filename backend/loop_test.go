package backend

import (
	"bytes"
	stdErrors "errors"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/belay-lang/belay/check"
	belayerr "github.com/belay-lang/belay/errors"
	"github.com/belay-lang/belay/interp"
)

// TestLoopCParity is IT-1's backend promise: a program with a collection loop,
// a map loop, and a counted loop produces byte-identical output under the
// interpreter and the compiled C binary. The C emitter lowers a real loop in
// each branch (List, Map, range), so this is the differential check for the
// new control-flow shape.
func TestLoopCParity(t *testing.T) {
	requireCC(t)
	src := `fn main(out: PrintCapability) -> Int
{
  let xs: List<Int> = [5, 6, 7]
  for x in xs { let _ = out.print(x) }
  let m: Map<String, Int> = ["a": 1, "b": 2]
  for k, v in m {
    let _ = out.print(k)
    let _ = out.print(v)
  }
  for i in 0..3 at_most(10) { let _ = out.print(i) }
  xs.len()
}
`
	want := runInterpreted(t, src, 1)
	got := runCompiled(t, src, 1)
	if got != want {
		t.Fatalf("loop output diverged:\n--- interpreted ---\n%s\n--- compiled ---\n%s", want, got)
	}
}

// TestLoopEmissionShape pins the lowering's audit surface: the collection loop
// uses the fail-closed source guard and iterates both the List and Map views,
// while the counted loop uses the Int range guard. A truncating or silently
// wrong loop would not carry these guards.
func TestLoopEmissionShape(t *testing.T) {
	src := `fn main(out: PrintCapability) -> Int
{
  let xs: List<Int> = [1, 2]
  for x in xs { let _ = out.print(x) }
  let m: Map<String, Int> = ["a": 1]
  for k, v in m { let _ = out.print(k) }
  for i in 0..2 at_most(5) { let _ = out.print(i) }
  0
}
`
	csrc := emitProgram(t, src, 1)
	for _, want := range []string{
		"bel_rt_expect_collection",
		"bel_rt_expect_int",
		".nitems",
		".nmap",
		".keys[",
		".values[",
		"bel_tick(g,",
	} {
		if !strings.Contains(csrc, want) {
			t.Errorf("emitted C missing %q\n%s", want, csrc)
		}
	}
}

// interpretedErr runs src through the interpreter and returns its stdout and
// the run error, so a test can compare a fail-closed stop across both backends.
func interpretedErr(t *testing.T, src string, seed int64) (string, *belayerr.Err) {
	t.Helper()
	f := parseFile(t, src)
	res := check.CheckWithExternals([]byte(src), f, nil)
	prog, lerr := interp.Load([]byte(src), f)
	if lerr != nil {
		t.Fatalf("load: %v", lerr)
	}
	prog.SetFieldObligations(obligationsFromResult(res))
	var out bytes.Buffer
	gym := interp.NewGym(seed, &out)
	in := interp.New(prog, gym, interp.Options{})
	_, rerr := in.RunEntry()
	return out.String(), rerr
}

// runCompiledProcess builds src and runs the binary, returning stdout, stderr,
// and the process exit code. Unlike runCompiled it does not treat a non-zero
// exit as a test failure: the fail-closed cases ARE exit 4.
func runCompiledProcess(t *testing.T, src string, seed int64) (string, string, int) {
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
	err = cmd.Run()
	if err == nil {
		return stdout.String(), stderr.String(), 0
	}
	var ee *exec.ExitError
	if stdErrors.As(err, &ee) {
		return stdout.String(), stderr.String(), ee.ExitCode()
	}
	t.Fatalf("run compiled: %v\nstderr: %s\nC source:\n%s", err, stderr.String(), csrc)
	return "", "", -1
}

// TestCountedLoopBoundExceededCParity pins IT-2's fail-closed guard in both
// backends: a real trip count above `at_most(N)` exits 4 with
// LoopError.bound_exceeded, on stderr, with NO body output. The interpreter and
// the compiled binary agree, and the emitted C carries the guard helper rather
// than a truncating loop.
func TestCountedLoopBoundExceededCParity(t *testing.T) {
	src := `fn main(out: PrintCapability) -> Int
{
  for i in 0..5 at_most(2) { let _ = out.print(i) }
  0
}
`
	iout, ierr := interpretedErr(t, src, 1)
	if ierr == nil || ierr.Code != belayerr.ERuntime || !strings.Contains(ierr.Msg, "LoopError.bound_exceeded") {
		t.Fatalf("interpreted error = %v, want E_RUNTIME/LoopError.bound_exceeded", ierr)
	}
	if iout != "" {
		t.Fatalf("interpreted stdout = %q, want no body effect", iout)
	}

	cout, cerr, code := runCompiledProcess(t, src, 1)
	if code != 4 {
		t.Fatalf("compiled exit = %d, want 4\nstderr: %s", code, cerr)
	}
	if !strings.Contains(cerr, "LoopError.bound_exceeded") {
		t.Fatalf("compiled stderr = %q, want LoopError.bound_exceeded", cerr)
	}
	if cout != "" {
		t.Fatalf("compiled stdout = %q, want no body effect", cout)
	}

	csrc := emitProgram(t, src, 1)
	if !strings.Contains(csrc, "bel_rt_loop_trips") {
		t.Fatalf("emitted C missing the bound guard helper:\n%s", csrc)
	}
}

// TestCountedLoopWideRangeParity pins P7-012's parity break closed. The
// mid-width range `-2^62..2^62` has a span of 2^63, which overflows signed
// int64. The interpreter must compute the span as an unsigned magnitude clamped
// to MaxInt64 (exactly as bel_rt_loop_trips does), so BOTH tiers refuse
// `at_most(2)` with LoopError.bound_exceeded BEFORE any body effect. The old
// signed `hi - lo` wrapped negative, looked like zero trips, skipped the guard,
// and ran to E_FUEL mid-effect.
func TestCountedLoopWideRangeParity(t *testing.T) {
	src := `fn main(out: PrintCapability) -> Int
{
  for i in -4611686018427387904..4611686018427387904 at_most(2) {
    let _ = out.print(i)
  }
  0
}
`
	iout, ierr := interpretedErr(t, src, 1)
	if ierr == nil || ierr.Code != belayerr.ERuntime || !strings.Contains(ierr.Msg, "LoopError.bound_exceeded") {
		t.Fatalf("interpreted error = %v, want E_RUNTIME/LoopError.bound_exceeded", ierr)
	}
	if iout != "" {
		t.Fatalf("interpreted stdout = %q, want no body effect", iout)
	}

	cout, cerr, code := runCompiledProcess(t, src, 1)
	if code != 4 {
		t.Fatalf("compiled exit = %d, want 4\nstderr: %s", code, cerr)
	}
	if !strings.Contains(cerr, "LoopError.bound_exceeded") {
		t.Fatalf("compiled stderr = %q, want LoopError.bound_exceeded", cerr)
	}
	if cout != "" {
		t.Fatalf("compiled stdout = %q, want no body effect", cout)
	}
}

// TestCountedLoopReserveCParity pins the pre-entry affordability check in both
// backends: a declared bound larger than the whole budget fails with E_FUEL
// before ANY body step, so the body's print never runs. It is a pre-check of
// the header budget, not a deduction of the body's cost (P7-013).
func TestCountedLoopReserveCParity(t *testing.T) {
	src := `fn main(out: PrintCapability) -> Int
{
  for i in 0..1 at_most(200000) { let _ = out.print("BODY") }
  0
}
`
	iout, ierr := interpretedErr(t, src, 1)
	if ierr == nil || ierr.Code != belayerr.EFuel || !strings.Contains(ierr.Msg, "counted loop reserves") {
		t.Fatalf("interpreted error = %v, want E_FUEL reservation", ierr)
	}
	if iout != "" {
		t.Fatalf("interpreted stdout = %q, want the body never to run", iout)
	}

	cout, cerr, code := runCompiledProcess(t, src, 1)
	if code != 4 {
		t.Fatalf("compiled exit = %d, want 4\nstderr: %s", code, cerr)
	}
	if !strings.Contains(cerr, "E_FUEL") {
		t.Fatalf("compiled stderr = %q, want E_FUEL", cerr)
	}
	if cout != "" {
		t.Fatalf("compiled stdout = %q, want the body never to run", cout)
	}
}
