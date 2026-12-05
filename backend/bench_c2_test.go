package backend

// C2-3-ii: the fold benchmark. The claim under test is the RC claim itself:
// a long-lived fold whose transition replaces the record shell must keep peak
// RSS FLAT because the proven drop-then-construct adjacency hands the fields
// block straight back to the next construction. Three arms:
//
//   1. compiled default   — BEL_RC_FREE on, the same-kind stash armed.
//   2. compiled no-free   — -DBEL_RC_NO_FREE, reclamation/reuse compiled out.
//   3. interpreter         — `belay run` on a bounded recursive fold. This is a
//                            DIFFERENT runtime (tree-walking, Go heap, every
//                            call frame live) and its call-depth guard (256)
//                            caps the run, so its number is a labeled baseline,
//                            never compared as an RC measurement.
//
// The parity half of the fixture is byte-identical to `belay run`; the
// benchmark half drives the emitted per-transition function directly, because
// the caller owns the state (parameters are borrowed) and must issue the reuse
// token itself between transitions.

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"

	"github.com/belay-lang/belay/check"
	"github.com/belay-lang/belay/construct"
)

const (
	c2FoldFixture = "testdata/c2/review_desk_fold.belay"
	c2LoopFixture = "testdata/c2/review_desk_loop.belay"
	c2Harness     = "testdata/c2/fold_harness.c"

	// c2FoldBigN is the benchmark scale the design fixes: 10^6 transitions.
	c2FoldBigN = 1000000
	// c2FoldSmallN is the flatness control: ten times fewer transitions must
	// land on the same peak. A leaky fold would differ by ~9x its per-state
	// footprint, far above c2FlatToleranceKB.
	c2FoldSmallN = 100000
	// c2FlatToleranceKB absorbs allocator/binary-startup noise. The reused arm
	// is expected to be flat to within a few hundred KB; the no-free arm grows
	// by tens of MB at c2FoldBigN.
	c2FlatToleranceKB = int64(8192)
	// c2NoFreeMinGrowthKB is the floor below which the no-free arm did not
	// demonstrably grow — the benchmark would be vacuous.
	c2NoFreeMinGrowthKB = int64(20000)
)

// foldRun is one harness run: the final rendered state, the BEL_RC_STATS
// counters, and the peak RSS the kernel recorded for the process.
type foldRun struct {
	state    string
	allocs   uint64
	mallocs  uint64
	stashes  uint64
	hits     uint64
	maxrssKB int64
	stdout   string
}

// buildFoldArm writes the embedded runtime, the emitted program, and the
// harness into one directory and compiles them as one run, exactly as Build
// does. `fold_harness.c` includes `fold_program.c`, so the program is a header
// to the harness rather than a fourth translation unit.
func buildFoldArm(t *testing.T, csrc, name string, extra ...string) string {
	t.Helper()
	requireCC(t)
	cc, ok := FindCC()
	if !ok {
		t.Skip("no C compiler found (cc, gcc, clang); skipping fold benchmark")
	}

	harness, err := os.ReadFile(c2Harness)
	if err != nil {
		t.Fatalf("read harness: %v", err)
	}
	header, runtimeSrc, foreign := RuntimeFiles()

	dir := t.TempDir()
	files := []struct {
		name string
		data []byte
	}{
		{"belay_rt.h", header},
		{"runtime.c", runtimeSrc},
		{"foreign.c", foreign},
		{"session.c", sessionSource},
		{"fold_program.c", []byte(csrc)},
		{"fold_harness.c", harness},
	}
	for _, f := range files {
		if err := os.WriteFile(filepath.Join(dir, f.name), f.data, 0o644); err != nil {
			t.Fatalf("write %s: %v", f.name, err)
		}
	}
	writeVendoredFiles(t, dir)

	bin := filepath.Join(dir, name)
	args := []string{"-std=c11", "-O2", "-I", "vendor"}
	args = append(args, extra...)
	args = append(args, "-o", bin, "fold_harness.c", "runtime.c", "foreign.c",
		"session.c", "vendor/monocypher.c")
	cmd := exec.Command(cc, args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("compile fold arm %s: %v\n%s\nemitted program:\n%s", name, err, out, csrc)
	}
	return bin
}

// runFoldArm runs one arm at N transitions and parses the stable report lines
// the harness prints after the final state.
func runFoldArm(t *testing.T, bin string, n int) foldRun {
	t.Helper()
	cmd := exec.Command(bin, strconv.Itoa(n))
	var out, errb strings.Builder
	cmd.Stdout = &out
	cmd.Stderr = &errb
	if err := cmd.Run(); err != nil {
		t.Fatalf("run fold arm %s N=%d: %v\nstdout:\n%s\nstderr:\n%s", bin, n, err, out.String(), errb.String())
	}

	run := foldRun{stdout: out.String()}
	for _, line := range strings.Split(out.String(), "\n") {
		switch {
		case strings.HasPrefix(line, "state: "):
			run.state = strings.TrimPrefix(line, "state: ")
		case strings.HasPrefix(line, "stats "):
			for _, field := range strings.Fields(strings.TrimPrefix(line, "stats ")) {
				k, v, ok := strings.Cut(field, "=")
				if !ok {
					continue
				}
				nv, err := strconv.ParseUint(v, 10, 64)
				if err != nil {
					t.Fatalf("parse counter %q: %v", field, err)
				}
				switch k {
				case "allocs":
					run.allocs = nv
				case "mallocs":
					run.mallocs = nv
				case "stashes":
					run.stashes = nv
				case "hits":
					run.hits = nv
				}
			}
		case strings.HasPrefix(line, "maxrss_kb="):
			v, err := strconv.ParseInt(strings.TrimPrefix(line, "maxrss_kb="), 10, 64)
			if err != nil {
				t.Fatalf("parse maxrss: %v", err)
			}
			run.maxrssKB = v
		}
	}
	if run.state == "" || run.maxrssKB == 0 {
		t.Fatalf("fold arm printed no complete report:\n%s", run.stdout)
	}
	return run
}

// buildBelayCLI builds the real `belay` binary once for the interpreter
// baseline. The measured process is then the CLI itself, so ProcessState's
// rusage is the interpreter's peak and not a `go run` wrapper's.
func buildBelayCLI(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatalf("repo root: %v", err)
	}
	bin := filepath.Join(t.TempDir(), "belay")
	cmd := exec.Command("go", "build", "-o", bin, "./cmd/belay")
	cmd.Dir = root
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build belay CLI: %v\n%s", err, out)
	}
	return bin
}

// runInterpreterBaseline runs the bounded recursive fold through `belay run`
// and returns its peak RSS and output. It is a different runtime and is capped
// by the interpreter's depth guard; label it, do not grade it as RC.
func runInterpreterBaseline(t *testing.T) (int64, string) {
	t.Helper()
	bin := buildBelayCLI(t)
	fixture, err := filepath.Abs(c2LoopFixture)
	if err != nil {
		t.Fatalf("fixture path: %v", err)
	}
	cmd := exec.Command(bin, "run", fixture)
	var out, errb strings.Builder
	cmd.Stdout = &out
	cmd.Stderr = &errb
	if err := cmd.Run(); err != nil {
		t.Fatalf("belay run baseline: %v\nstdout:\n%s\nstderr:\n%s", err, out.String(), errb.String())
	}
	usage, ok := cmd.ProcessState.SysUsage().(*syscall.Rusage)
	if !ok {
		t.Fatalf("interpreter baseline: no rusage in ProcessState")
	}
	return usage.Maxrss, out.String()
}

// TestC2FoldBenchmark is C2-3-ii. It pins the parity of the update chain, then
// the three arms: default flat, no-free grows, interpreter as a labeled
// different-runtime baseline.
func TestC2FoldBenchmark(t *testing.T) {
	srcBytes, err := os.ReadFile(c2FoldFixture)
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	sources := []construct.Source{{Name: c2FoldFixture, Src: srcBytes}}

	// PARITY: `belay run` and the compiled tier are byte-identical on the
	// update-chain fixture (same project pipeline the CLI uses).
	want := runInterpretedProject(t, sources, 1)
	got := runCompiledProject(t, sources, 1)
	if got != want {
		t.Fatalf("fold parity diverged:\n--- interpreted ---\n%q\n--- compiled ---\n%q", want, got)
	}
	if !strings.Contains(got, "Desk{open: 3, served: 1}") {
		t.Fatalf("fold parity output missing the updated Desk:\n%s", got)
	}

	// EMIT: the harness includes this exact program C. The emitted step is the
	// per-transition surface the harness drives.
	p := check.LoadProject(sources)
	if errs := p.AllErrors(); len(errs) > 0 {
		t.Fatalf("check: %v", errs)
	}
	csrc, err := EmitProgram(p.Program, 1, projectObligations(p), projectInstantiations(p))
	if err != nil {
		t.Fatalf("EmitProgram: %v", err)
	}
	if !strings.Contains(csrc, "fn_step(bel_gym *g") {
		t.Fatalf("emitted program has no fn_step for the harness to drive:\n%s", csrc)
	}

	// Three arms. Both compiled arms carry BEL_RC_STATS so the counters are the
	// same instrumentation; only reclamation differs.
	freeBin := buildFoldArm(t, csrc, "fold_free", "-DBEL_RC_STATS")
	noFreeBin := buildFoldArm(t, csrc, "fold_nofree", "-DBEL_RC_STATS", "-DBEL_RC_NO_FREE")

	small := runFoldArm(t, freeBin, c2FoldSmallN)
	big := runFoldArm(t, freeBin, c2FoldBigN)
	noFree := runFoldArm(t, noFreeBin, c2FoldBigN)

	// The fold is genuine: both compiled arms reach the same final state.
	wantState := fmt.Sprintf("Desk{open: %d, served: %d}", c2FoldBigN, c2FoldBigN)
	if big.state != wantState || noFree.state != wantState {
		t.Fatalf("final state = %q / %q, want %q", big.state, noFree.state, wantState)
	}

	// COUNTERS. Every transition after the initial construction is a reuse hit
	// in the default arm; the no-free arm never stashes and never hits.
	if big.allocs != uint64(c2FoldBigN)+1 {
		t.Fatalf("default allocs = %d, want %d", big.allocs, c2FoldBigN+1)
	}
	if big.hits != uint64(c2FoldBigN)-1 {
		t.Fatalf("default reuse hits = %d, want %d", big.hits, c2FoldBigN-1)
	}
	if big.mallocs > 4 {
		t.Fatalf("default payload mallocs = %d, want a constant (initial + first transition)", big.mallocs)
	}
	if noFree.hits != 0 || noFree.stashes != 0 {
		t.Fatalf("no-free arm reused blocks: hits=%d stashes=%d, want 0/0", noFree.hits, noFree.stashes)
	}
	if noFree.mallocs != noFree.allocs {
		t.Fatalf("no-free arm mallocs=%d allocs=%d, want every allocation to malloc", noFree.mallocs, noFree.allocs)
	}

	// FLAT vs GROWS. This is the RC claim: peak does not scale with transitions
	// when the proven block is handed back.
	if big.maxrssKB-small.maxrssKB > c2FlatToleranceKB {
		t.Fatalf("default peak grew with N: %d KB at N=%d vs %d KB at N=%d (tolerance %d KB)",
			big.maxrssKB, c2FoldBigN, small.maxrssKB, c2FoldSmallN, c2FlatToleranceKB)
	}
	if noFree.maxrssKB-big.maxrssKB < c2NoFreeMinGrowthKB {
		t.Fatalf("no-free arm did not grow: %d KB vs default %d KB (need >= %d KB growth)",
			noFree.maxrssKB, big.maxrssKB, c2NoFreeMinGrowthKB)
	}

	// INTERPRETER BASELINE. A different runtime, depth-capped, reported with its
	// caveat. It is not an RC measurement; the compiled default's flatness is.
	interpKB, interpOut := runInterpreterBaseline(t)
	if interpKB <= 0 {
		t.Fatalf("interpreter baseline produced no rusage maxrss")
	}
	if !strings.Contains(interpOut, "Desk{open: 200, served: 200}") {
		t.Fatalf("interpreter baseline did not complete its bounded fold:\n%s", interpOut)
	}

	t.Logf("C2-3-ii fold benchmark (N=%d):", c2FoldBigN)
	t.Logf("  compiled default : maxrss=%6d KB  allocs=%d mallocs=%d stashes=%d hits=%d",
		big.maxrssKB, big.allocs, big.mallocs, big.stashes, big.hits)
	t.Logf("  compiled no-free : maxrss=%6d KB  allocs=%d mallocs=%d stashes=%d hits=%d",
		noFree.maxrssKB, noFree.allocs, noFree.mallocs, noFree.stashes, noFree.hits)
	t.Logf("  interpreter base : maxrss=%6d KB  (DIFFERENT runtime: depth-guarded K=200, Go heap; caveat, not an RC grade)",
		interpKB)
	t.Logf("  default flatness : N=%d -> %d KB, N=%d -> %d KB (delta %d KB)",
		c2FoldSmallN, small.maxrssKB, c2FoldBigN, big.maxrssKB, big.maxrssKB-small.maxrssKB)
}
