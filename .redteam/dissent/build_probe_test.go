package main

import (
	"os/exec"
	"testing"
)

// Temporary verification probe, injected into package main with go test
// -overlay. Not part of the repository source tree.
func TestDissentBuildBypassProbe(t *testing.T) {
	path := fixture("m34/discharge_undecided.belay")
	out := "/tmp/opencode/dissent_build_probe"

	checkCode, checkOut, checkErr := runCLI(t, "", "check", path)
	t.Logf("CHECK exit=%d stdout=%s stderr=%s", checkCode, checkOut, checkErr)

	buildCode, buildOut, buildErr := runCLI(t, "", "build", path, "-o", out)
	t.Logf("BUILD exit=%d stdout=%s stderr=%s", buildCode, buildOut, buildErr)

	if buildCode == 0 {
		runOut, runErr := exec.Command(out).CombinedOutput()
		t.Logf("BINARY stdout=%q err=%v", string(runOut), runErr)
	}

	runCode, runOut, runErr := runCLI(t, "", "run", path)
	t.Logf("RUN exit=%d stdout=%s stderr=%s", runCode, runOut, runErr)

	proofCode, proofOut, proofErr := runCLI(t, "", "proof", path)
	t.Logf("PROOF exit=%d stdout=%s stderr=%s", proofCode, proofOut, proofErr)
}
