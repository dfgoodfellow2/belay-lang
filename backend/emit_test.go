package backend

import (
	"bytes"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/belay-lang/belay/check"
	belayerr "github.com/belay-lang/belay/errors"
	"github.com/belay-lang/belay/interp"
	"github.com/belay-lang/belay/syntax"
)

// parseFile parses src as one Belay file.
func parseFile(t *testing.T, src string) *syntax.File {
	t.Helper()
	f, err := syntax.Parse("test.belay", []byte(src))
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
}

// requireCC skips a test when no C compiler is present.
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
	csrc := emitProgram(t, src, seed)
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
	errs = append(errs, check.CheckWithExternals([]byte(src), f, foreignNames).Errors...)
	if len(errs) > 0 {
		t.Fatalf("check: %v", errs)
	}
	prog, lerr := interp.Load([]byte(src), f)
	if lerr != nil {
		t.Fatalf("load: %v", lerr)
	}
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
	src := `fn main(db: DbCapability, out: PrintCapability) -> Int
{
  let row = db.row(2)
  let _ = out.print(row.name)
  db.count()
}
`
	csrc := emitProgram(t, src, 7)
	for _, want := range []string{
		"#include \"belay_rt.h\"",
		"static bel_val fn_main(bel_gym *g, int line, int col, bel_val p0, bel_val p1)",
		"bel_enter(g, line, col);",
		"bel_dispatch(g, p0, \"row\"",
		"bel_cap(\"db\", \"DbCapability\")",
		"bel_cap(\"print\", \"PrintCapability\")",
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

// TestEmitForeignIsEBuild rejects a foreign declaration with the harness hint.
func TestEmitForeignIsEBuild(t *testing.T) {
	src := `foreign ping() -> Int

fn main() -> Int
{
  1
}
`
	f := parseFile(t, src)
	_, err := Emit([]byte(src), f, 1)
	e := asErr(t, err)
	if e.Code != belayerr.EBuild {
		t.Fatalf("code = %s, want E_BUILD", e.Code)
	}
	joined := strings.Join(e.Hints, "\n")
	if !strings.Contains(joined, "sandboxed harness") {
		t.Fatalf("hints missing sandboxed-harness hint:\n%s", joined)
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
