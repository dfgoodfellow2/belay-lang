package main

import (
	"os"
	"testing"

	"github.com/belay-lang/belay/interp"
)

// TestMain dispatches the M32 foreign filesystem sandbox shim. The CLI tests
// call run() in-process, so os.Executable() is this test binary; without the
// early dispatch the shim would be parsed as a test flag and fail.
func TestMain(m *testing.M) {
	if len(os.Args) >= 2 && os.Args[1] == interp.ForeignSandboxArg {
		os.Exit(interp.RunForeignSandbox(os.Args[2:]))
	}
	os.Exit(m.Run())
}
