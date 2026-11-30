package interp

import (
	"os"
	"testing"
)

// TestMain lets the M32 foreign filesystem sandbox run inside the test binary:
// the harness re-execs os.Executable() with ForeignSandboxArg, and under
// `go test` that executable is this test binary. Dispatch before the testing
// package parses its flags.
func TestMain(m *testing.M) {
	if len(os.Args) >= 2 && os.Args[1] == ForeignSandboxArg {
		os.Exit(RunForeignSandbox(os.Args[2:]))
	}
	if len(os.Args) >= 2 && os.Args[1] == selfConfineProbeArg {
		os.Exit(runSelfConfineProbe(os.Args[2:]))
	}
	os.Exit(m.Run())
}
