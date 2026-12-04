package main

// P9-PD-1: the proof door consumes the check-side claims. The runloop
// induction rows and the builtin summary claims must appear in `belay proof`'s
// output; the runloop rows are honestly UNKNOWN (the threaded state is opaque),
// so the proof gate exits 3 instead of the old silent 0.

import (
	"os/exec"
	"strings"
	"testing"
)

func TestProofConsumesRunloopAndBuiltinClaims(t *testing.T) {
	if _, err := exec.LookPath("z3"); err != nil {
		t.Skip("z3 not on PATH: the proof door needs the solver to report verdicts")
	}
	code, stdout, stderr := runCLI(t, "", "proof", fixture("apsis_spine.belay"))
	if code != 3 {
		t.Fatalf("proof exit = %d, want 3 (unknown runloop claims are not proven) (stdout %q stderr %q)", code, stdout, stderr)
	}
	for _, want := range []string{
		"min builtin ensures min(a, b) <= a",
		"max builtin ensures max(a, b) >= a",
		"proof: 13 proven, 7 unknown, 0 violated, 0 vacuous",
	} {
		if !strings.Contains(stdout, want) {
			t.Errorf("proof stdout missing %q:\n%s", want, stdout)
		}
	}
	for _, want := range []string{
		"init establishes spine_consistent",
		"runloop apsis_spine arm Judged -> on_judged",
		"runloop apsis_spine arm Timer -> on_timer",
		"mastery >= 0 and mastery <= 100",
	} {
		if !strings.Contains(stderr, want) {
			t.Errorf("proof stderr missing %q:\n%s", want, stderr)
		}
	}
	if !strings.Contains(stderr, "E_UNKNOWN") {
		t.Errorf("proof stderr does not report the unknown runloop claim:\n%s", stderr)
	}
}
