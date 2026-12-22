package backend

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/belay-lang/belay/check"
	"github.com/belay-lang/belay/construct"
	"github.com/belay-lang/belay/interp"
)

var updateGolden = flag.Bool("update", false, "rewrite golden C emission files")

// differentialFixtures are the programs compared against the interpreter.
// M36a: identity-bound programs (any Db capability without a Principal) are
// interpreter-only; the C backend refuses them with E_BUILD. The db fixtures
// are exercised by `belay run` and the refusal test instead of this matrix.
var differentialFixtures = []string{
	"unit_and_audit.belay",
	"branches_statements.belay",
	"dispatch_partition.belay",
	"dispatch_expr.belay",
	"strings.belay",
	"strings_order.belay",
	"times.belay",
	"generics.belay",
	"divmod.belay",
	"records.belay",
	"records_runtime_check.belay",
	"chained_calls.belay",
	"collections.belay",
	"minmax.belay",
	"map_contains.belay",
	"set.belay",
	"map_comprehension.belay",
	"record_keys.belay",
	"collection_family.belay",
	"decimal.belay",
	"interval.belay",
	"result.belay",
	"arena_copy.belay",
	"arena_alloc.belay",
	"arena_preamble.belay",
	"arena_containers.belay",
	"identity_entry.belay",
	"principal_role.belay",
}

// differentialProjects are multi-file project fixtures under
// testdata/differential/multifile. Each directory is one project: the harness
// loads it as one construct, the interpreter runs it, and EmitProgram lowers
// the same construct to one translation unit. MF-3 extends the differential
// from one file to the project; the programs are compared byte-for-byte at the
// same seeds as the single-file matrix.
var differentialProjects = []string{
	"mf_types",
	"mf_records",
	"mf_strings",
	"mf_aggregates",
	"mf_arena",
	"mf_routes",
	"mf_mono",
}

// readProjectSources reads one project directory's `*.belay` files in canonical
// (sorted) order, the same order the doors feed the construct.
func readProjectSources(t *testing.T, dir string) []construct.Source {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read project %s: %v", dir, err)
	}
	var names []string
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".belay") {
			continue
		}
		names = append(names, e.Name())
	}
	sort.Strings(names)
	if len(names) == 0 {
		t.Fatalf("project %s has no .belay files", dir)
	}
	out := make([]construct.Source, 0, len(names))
	for _, name := range names {
		path := filepath.Join(dir, name)
		src, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read %s: %v", path, err)
		}
		out = append(out, construct.Source{Name: path, Src: src})
	}
	return out
}

// projectObligations merges every file's field-claim obligations into the one
// project set the backend and interpreter consume.
func projectObligations(p *check.Project) []interp.FieldObligation {
	if p == nil {
		return nil
	}
	var out []interp.FieldObligation
	for _, f := range p.Files {
		out = append(out, obligationsFromResult(f.Result)...)
	}
	return out
}

// projectInstantiations merges every file's recorded generic instantiations.
// Call sites are NOT deduplicated: the backend needs each (caller, line, col)
// to rewrite that call, and deduplicates the emitted copies by combination
// itself. Dropping a shared combination here would miss a call site in the
// second file (the MF-3 one-TU bug this matrix pins).
func projectInstantiations(p *check.Project) []Instantiation {
	if p == nil {
		return nil
	}
	var out []Instantiation
	for _, f := range p.Files {
		out = append(out, instantiationsFromResult(f.Result)...)
	}
	return out
}

// runInterpretedProject runs a project through the same pipeline as `belay
// run`: one construct, the checker's annotations, the project-wide runtime
// tables, one gym, and the unique entry.
func runInterpretedProject(t *testing.T, sources []construct.Source, seed int64) string {
	t.Helper()
	p := check.LoadProject(sources)
	if errs := p.AllErrors(); len(errs) > 0 {
		t.Fatalf("check: %v", errs)
	}
	prog, lerr := interp.LoadProgram(p.Program)
	if lerr != nil {
		t.Fatalf("load: %v", lerr)
	}
	prog.SetFieldObligations(projectObligations(p))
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

// runCompiledProject emits the project as one C translation unit, compiles it,
// and runs it, returning stdout. This is the native half of the differential.
func runCompiledProject(t *testing.T, sources []construct.Source, seed int64) string {
	t.Helper()
	requireCC(t)
	p := check.LoadProject(sources)
	if errs := p.AllErrors(); len(errs) > 0 {
		t.Fatalf("check: %v", errs)
	}
	csrc, err := EmitProgram(p.Program, seed, projectObligations(p), projectInstantiations(p))
	if err != nil {
		t.Fatalf("EmitProgram: %v", err)
	}
	out := filepath.Join(t.TempDir(), "prog")
	if err := Build(csrc, out); err != nil {
		t.Fatalf("Build: %v\nC source:\n%s", err, csrc)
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

// identityEntrySrc is the C1-1b minimal identity program. It is the smallest
// program whose output witnesses the harness boundary: the mint receipt, the
// rendered Principal, and the returned Int. C1-3 pins that the interpreter and
// the compiled tier produce the same bytes for it — the receipt is the
// evidence, not a debug aid.
const identityEntrySrc = `role Student

fn main(p: Principal<Student>, out: PrintCapability) -> Int
{
  let _ = out.print(p)
  0
}
`

// TestIdentityReceiptParity is C1-3a: the minimal identity program through the
// interpreter and through the compiled C tier must be byte-identical. Before
// C1-3 only the compiled tier printed the receipt, so this test would have
// failed on a missing line rather than a different value.
func TestIdentityReceiptParity(t *testing.T) {
	requireCC(t)
	for _, seed := range []int64{1, 42} {
		t.Run(fmt.Sprintf("seed=%d", seed), func(t *testing.T) {
			want := runInterpreted(t, identityEntrySrc, seed)
			got := runCompiled(t, identityEntrySrc, seed)
			if got != want {
				t.Fatalf("identity output diverged:\n--- interpreted ---\n%q\n--- compiled ---\n%q", want, got)
			}
			for _, line := range []string{
				"mint: h=1 role=Student user=s1 org= write=0 exp=0\n",
				"<principal Student>\n",
				"0\n",
			} {
				if !strings.Contains(got, line) {
					t.Errorf("identity output missing %q:\n%s", line, got)
				}
			}
		})
	}
}

// sortedForeignNames returns the program's declared foreign names in the
// sorted order both tiers use for their preamble (`belay run`'s sortedKeys and
// the compiled emitter's foreignPreambleNames).
func sortedForeignNames(prog *interp.Program) []string {
	names := make([]string, 0, len(prog.Foreigns))
	for name := range prog.Foreigns {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// foreignDemoHash returns the lowercase-hex SHA-256 of the fixture foreign
// binary. It is the audit pin the compiled tier enforces before exec.
func foreignDemoHash(t *testing.T, bin string) string {
	t.Helper()
	body, err := os.ReadFile(bin)
	if err != nil {
		t.Fatalf("read foreign demo: %v", err)
	}
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:])
}

// runInterpretedForeign runs src with the harness installed, writing the
// mapped foreigns' audit lines in sorted-name order BEFORE RunEntry. That is
// the order `belay run` writes and the order emitMain lowers: preamble, then
// the principal mint receipt, then the body. Without the preamble here the
// interpreter would differ from the compiled tier by a whole line.
func runInterpretedForeign(t *testing.T, src string, seed int64) string {
	t.Helper()
	sources := []construct.Source{{Name: "identity_foreign.belay", Src: []byte(src)}}
	p := check.LoadProject(sources)
	if errs := p.AllErrors(); len(errs) > 0 {
		t.Fatalf("check: %v", errs)
	}
	prog, lerr := interp.LoadProgram(p.Program)
	if lerr != nil {
		t.Fatalf("load: %v", lerr)
	}
	prog.SetFieldObligations(projectObligations(p))
	bin := foreignDemo(t)
	pin := foreignDemoHash(t, bin)
	var out bytes.Buffer
	gym := interp.NewGym(seed, &out)
	h := &interp.Harness{
		Binaries:           map[string]string{"ping": bin},
		Enforce:            false,
		Timeout:            interp.DefaultForeignTimeout,
		ExpectedBinaryHash: map[string]string{"ping": pin},
	}
	gym.SetForeignHarness(h)
	for _, name := range sortedForeignNames(prog) {
		if !h.Has(name) {
			continue
		}
		for _, line := range h.Records(prog.Foreigns[name]) {
			fmt.Fprintln(&out, line)
		}
	}
	in := interp.New(prog, gym, interp.Options{})
	v, rerr := in.RunEntry()
	if rerr != nil {
		t.Fatalf("run: %v", rerr)
	}
	fmt.Fprintln(&out, interp.Render(v))
	return out.String()
}

// runCompiledForeign is the native half of the foreign differential: construct
// the program, emit its foreign declaration tables with the demo binary's real
// digest as the pin, build, and run. The pin is enforced by the harness body,
// not by emission; TestForeignPinRefusal and TestBuildForeignPinRefusal cover
// the refusal path (both tiers), so this test only needs the honest pin.
func runCompiledForeign(t *testing.T, src string, seed int64) string {
	t.Helper()
	requireCC(t)
	sources := []construct.Source{{Name: "identity_foreign.belay", Src: []byte(src)}}
	p := check.LoadProject(sources)
	if errs := p.AllErrors(); len(errs) > 0 {
		t.Fatalf("check: %v", errs)
	}
	bin := foreignDemo(t)
	pin := foreignDemoHash(t, bin)
	fc := &ForeignConfig{
		Specs: map[string]ForeignSpec{
			"ping": {Name: "ping", Binary: bin, ExpectedSHA256: pin},
		},
		Enforce: false,
		Timeout: interp.DefaultForeignTimeout,
	}
	csrc, err := EmitProgramWithForeigns(p.Program, seed, projectObligations(p), projectInstantiations(p), fc)
	if err != nil {
		t.Fatalf("EmitProgramWithForeigns: %v", err)
	}
	out := filepath.Join(t.TempDir(), "prog")
	if err := Build(csrc, out); err != nil {
		t.Fatalf("Build: %v\nC source:\n%s", err, csrc)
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

// TestDifferentialForeign is C1-3b: identity and a foreign seam cross tiers.
// The program binds a Principal, calls the mapped `ping` foreign, and returns
// its Tainted<Bool>; both tiers must emit the harness preamble, the mint
// receipt, the rendered Principal, and the rendered Bool in byte-identical
// order at both seeds. Pin and timeout refusals are covered by C1-2's
// TestForeignPinRefusal (harness) and TestBuildForeignPinRefusal (build door).
func TestDifferentialForeign(t *testing.T) {
	requireCC(t)
	srcBytes, err := os.ReadFile(filepath.Join("testdata", "differential", "identity_foreign.belay"))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	src := string(srcBytes)
	for _, seed := range []int64{1, 42} {
		t.Run(fmt.Sprintf("seed=%d", seed), func(t *testing.T) {
			want := runInterpretedForeign(t, src, seed)
			got := runCompiledForeign(t, src, seed)
			if got != want {
				t.Fatalf("foreign differential diverged:\n--- interpreted ---\n%q\n--- compiled ---\n%q", want, got)
			}
			for _, line := range []string{
				"harness: foreign ping tier=sandboxed ",
				"mint: h=1 role=Student user=s1 org= write=0 exp=0\n",
				"<principal Student>\n",
				"true\n",
			} {
				if !strings.Contains(got, line) {
					t.Errorf("foreign output missing %q:\n%s", line, got)
				}
			}
		})
	}
}

// TestDifferential is the headline M5b promise: for each fixture and seed,
// `belay run` and the compiled C binary produce byte-identical stdout.
func TestDifferential(t *testing.T) {
	requireCC(t)
	seeds := []int64{1, 42}
	for _, name := range differentialFixtures {
		srcBytes, err := os.ReadFile(filepath.Join("testdata", "differential", name))
		if err != nil {
			t.Fatalf("read fixture %s: %v", name, err)
		}
		src := string(srcBytes)
		for _, seed := range seeds {
			t.Run(fmt.Sprintf("%s/seed=%d", strings.TrimSuffix(name, ".belay"), seed), func(t *testing.T) {
				want := runInterpreted(t, src, seed)
				got := runCompiled(t, src, seed)
				if got != want {
					t.Fatalf("output diverged:\n--- interpreted ---\n%s\n--- compiled ---\n%s", want, got)
				}
			})
		}
	}
}

// TestDifferentialProjects is the MF-3 headline: for each multi-file project
// and seed, the interpreter and the one-TU native binary produce byte-identical
// stdout. The construct makes it a fair comparison: both engines received the
// same resolved project.
func TestDifferentialProjects(t *testing.T) {
	requireCC(t)
	seeds := []int64{1, 42}
	for _, name := range differentialProjects {
		sources := readProjectSources(t, filepath.Join("testdata", "differential", "multifile", name))
		for _, seed := range seeds {
			t.Run(fmt.Sprintf("%s/seed=%d", name, seed), func(t *testing.T) {
				want := runInterpretedProject(t, sources, seed)
				got := runCompiledProject(t, sources, seed)
				if got != want {
					t.Fatalf("output diverged:\n--- interpreted ---\n%s\n--- compiled ---\n%s", want, got)
				}
			})
		}
	}
}

// TestProjectMonomorphizationParity pins the project-wide plan: a generic
// declared in one module and instantiated from two files emits exactly one C
// copy per concrete combination, rewrites every call site, and emits no
// un-instantiated base copy.
func TestProjectMonomorphizationParity(t *testing.T) {
	sources := readProjectSources(t, filepath.Join("testdata", "differential", "multifile", "mf_mono"))
	p := check.LoadProject(sources)
	if errs := p.AllErrors(); len(errs) > 0 {
		t.Fatalf("check: %v", errs)
	}
	csrc, err := EmitProgram(p.Program, 1, projectObligations(p), projectInstantiations(p))
	if err != nil {
		t.Fatalf("EmitProgram: %v", err)
	}
	for _, want := range []string{
		"static bel_val fn_same__Int(",
		"static bel_val fn_same__String(",
		"fn_same__Int(g, 9, 15",
		"fn_same__String(g, 10, 11",
		"fn_same__Int(g, 7, 3",
	} {
		if !strings.Contains(csrc, want) {
			t.Errorf("emitted project C missing %q", want)
		}
	}
	for _, unwanted := range []struct {
		what, needle string
	}{
		{"a duplicate Int copy", "static bel_val fn_same__Int(bel_gym *g, int line, int col, bel_val p0);\nstatic bel_val fn_same__Int"},
		{"an un-instantiated base copy", "fn_same(bel_gym *g, int line, int col, bel_val p0) {"},
	} {
		if strings.Contains(csrc, unwanted.needle) {
			t.Errorf("emitted project C has %s", unwanted.what)
		}
	}
	if got := strings.Count(csrc, "static bel_val fn_same__Int(bel_gym *g, int line, int col, bel_val p0) {"); got != 1 {
		t.Errorf("fn_same__Int definitions = %d, want exactly 1 (project-wide dedupe)", got)
	}
	if got := strings.Count(csrc, "static bel_val fn_same__String(bel_gym *g, int line, int col, bel_val p0) {"); got != 1 {
		t.Errorf("fn_same__String definitions = %d, want exactly 1", got)
	}
	for _, seed := range []int64{1, 42} {
		want := runInterpretedProject(t, sources, seed)
		if got := runCompiledProject(t, sources, seed); got != want {
			t.Fatalf("seed %d: monomorphized project diverged:\n--- interpreted ---\n%s\n--- compiled ---\n%s", seed, want, got)
		}
	}
}

// TestScratchDBParity checks the row generator directly: the Go ScratchDb and
// the compiled binary's splitmix64 rows are identical for the same seed.
func TestScratchDBParity(t *testing.T) {
	t.Skip("identity-bound programs are interpreter-only at M36a (the C backend refuses a Principal)")
	requireCC(t)
	src := `fn main(db: DbCapability, out: PrintCapability) -> Int
{
  let rows = db.rows()
  let _ = out.print(rows)
  db.count()
}
`
	for _, seed := range []int64{1, 7, 42, -3} {
		db := interp.NewScratchDB(seed)
		// Table-parameterized store (I3): the demo permutation materializes
		// on an explicitly named table, never a seeded default.
		db.DemoTable("students")
		rows := make(interp.ListValue, 0, db.Count("students"))
		for id := int64(1); id <= db.Count("students"); id++ {
			row, ok := db.Row("students", id)
			if !ok {
				t.Fatalf("seed %d: row %d missing", seed, id)
			}
			rows = append(rows, row)
		}
		want := fmt.Sprintf("%s\n%d\n", interp.Render(rows), db.Count("students"))
		got := runCompiled(t, src, seed)
		if got != want {
			t.Fatalf("seed %d: ScratchDb rows diverged:\nwant:\n%s\ngot:\n%s", seed, want, got)
		}
	}
}

// goldenCases are small programs with byte-exact expected C output. The C is
// intentionally readable: it is the audit surface for the lowering.
var goldenCases = []string{"hello", "fields", "arithmetic", "strings", "interp"}

func TestGoldenC(t *testing.T) {
	for _, name := range goldenCases {
		t.Run(name, func(t *testing.T) {
			src, err := os.ReadFile(filepath.Join("testdata", "golden", name+".belay"))
			if err != nil {
				t.Fatalf("read source: %v", err)
			}
			got := emitProgram(t, string(src), 5)
			golden := filepath.Join("testdata", "golden", name+".c")
			if *updateGolden {
				if err := os.WriteFile(golden, []byte(got), 0o644); err != nil {
					t.Fatalf("write golden: %v", err)
				}
				return
			}
			want, err := os.ReadFile(golden)
			if err != nil {
				t.Fatalf("read golden (run with -update to create): %v", err)
			}
			if got != string(want) {
				t.Fatalf("emitted C differs from golden %s:\n--- got ---\n%s\n--- want ---\n%s", golden, got, want)
			}
		})
	}
}

// TestBuildNoCCDegrades exercises the missing-compiler path by emptying PATH:
// Build must report ErrNoCC, never a fabricated program error.
func TestBuildNoCCDegrades(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	if _, ok := FindCC(); ok {
		t.Fatal("FindCC found a compiler on an empty PATH")
	}
	err := Build("int main(void){return 0;}", filepath.Join(t.TempDir(), "x"))
	if err != ErrNoCC {
		t.Fatalf("Build without a compiler = %v, want ErrNoCC", err)
	}
}
