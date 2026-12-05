package backend

import (
	"bytes"
	"io"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/belay-lang/belay/check"
	"github.com/belay-lang/belay/construct"
	"github.com/belay-lang/belay/interp"
)

// NT-2: zero-straddle interval division is refused by BOTH tiers with the same
// message. The refusal is fail-closed (no honest v1 enclosure shape); the
// fixture pins that the compiled tier does not silently differ.
func TestIntervalZeroDivisorRefusedBothTiers(t *testing.T) {
	requireCC(t)
	const src = `module interval exposing ()
rounding half_up

fn main() -> Interval<2>
{
  interval(1.00, 2.00) / interval(0.00, 1.00)
}
`
	sources := []construct.Source{{Name: "interval.belay", Src: []byte(src)}}
	p := check.LoadProject(sources)
	if errs := p.AllErrors(); len(errs) > 0 {
		t.Fatalf("check: %v", errs)
	}
	prog, lerr := interp.LoadProgram(p.Program)
	if lerr != nil {
		t.Fatalf("load: %v", lerr)
	}
	prog.SetFieldObligations(projectObligations(p))

	in := interp.New(prog, interp.NewGym(1, io.Discard), interp.Options{})
	if _, rerr := in.RunEntry(); rerr == nil || !strings.Contains(rerr.Msg, "containing zero") {
		t.Fatalf("interpreter = %v, want the zero-straddle refusal", rerr)
	}

	csrc, err := EmitProgram(p.Program, 1, projectObligations(p), projectInstantiations(p))
	if err != nil {
		t.Fatalf("EmitProgram: %v", err)
	}
	out := filepath.Join(t.TempDir(), "prog")
	if err := Build(csrc, out); err != nil {
		t.Fatalf("Build: %v", err)
	}
	cmd := exec.Command(out)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	runErr := cmd.Run()
	if runErr == nil {
		t.Fatalf("compiled binary accepted zero-straddle division; want a refusal\nstdout: %s", stdout.String())
	}
	if !strings.Contains(stderr.String(), "containing zero") {
		t.Fatalf("compiled stderr = %q, want the zero-straddle refusal", stderr.String())
	}
}
