package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/belay-lang/belay/interp"
)

// TestMain dispatches the M32 foreign filesystem sandbox shim. The CLI tests
// call run() in-process, so os.Executable() is this test binary; without the
// early dispatch the shim would be parsed as a test flag and fail.
//
// M44: the in-process CLI tests emit local telemetry. Point the store at a
// temporary directory for the whole package so the suite never writes the
// developer's real state directory. Tests that exercise telemetry set their
// own BELAY_TELEMETRY_PATH with t.Setenv.
func TestMain(m *testing.M) {
	if len(os.Args) >= 2 && os.Args[1] == interp.ForeignSandboxArg {
		os.Exit(interp.RunForeignSandbox(os.Args[2:]))
	}
	dir, err := os.MkdirTemp("", "belay-telemetry-")
	if err == nil {
		_ = os.Setenv("BELAY_TELEMETRY_PATH", filepath.Join(dir, "telemetry.jsonl"))
	}
	code := m.Run()
	if dir != "" {
		_ = os.RemoveAll(dir)
	}
	os.Exit(code)
}
