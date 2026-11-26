package backend

import (
	"bytes"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestCompiledDivZeroIsRuntimeDiagnostic checks the C backend's zero-divisor
// guard: the emitted program never performs the C division, and instead stops
// with the same structured E_RUNTIME diagnostic as `belay run`.
func TestCompiledDivZeroIsRuntimeDiagnostic(t *testing.T) {
	requireCC(t)
	src := `fn main() -> Int
{
  let z = 0
  7 / z
}
`
	csrc := emitProgram(t, src, 1)
	out := filepath.Join(t.TempDir(), "prog")
	if err := Build(csrc, out); err != nil {
		t.Fatalf("Build: %v", err)
	}
	cmd := exec.Command(out)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if err == nil {
		t.Fatal("compiled program exited 0, want runtime failure")
	}
	if exitErr, ok := err.(*exec.ExitError); !ok || exitErr.ExitCode() != 4 {
		t.Fatalf("run error = %v, want exit code 4", err)
	}
	msg := stderr.String()
	for _, want := range []string{`"code":"E_RUNTIME"`, "division by zero"} {
		if !strings.Contains(msg, want) {
			t.Errorf("stderr missing %q:\n%s", want, msg)
		}
	}
}
