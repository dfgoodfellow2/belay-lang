package main

import (
	"strings"
	"testing"

	belayerr "github.com/belay-lang/belay/errors"
)

// TestM34DottedCallObligationIsEnforced pins the wave-5 S1 lead: a dotted
// capability/interface call now carries its declared `requires` obligation, so
// a violating argument is rejected at the call site exactly as a bare call is.
func TestM34DottedCallObligationIsEnforced(t *testing.T) {
	requireZ3CLI(t)
	code, stdout, stderr := runCLI(t, "", "check", "--world", "local", fixture("m34/iface_requires_lead.belay"))
	if code != 2 {
		t.Fatalf("exit = %d, want 2 (stdout %q stderr %q)", code, stdout, stderr)
	}
	list := decodeErrList(t, stderr)
	if len(list) != 1 || list[0].Code != belayerr.ECounterexample {
		t.Fatalf("diagnostics = %v, want one E_COUNTEREXAMPLE", list)
	}
	if !strings.Contains(list[0].Msg, "AcctSource.fetch") ||
		!strings.Contains(list[0].Msg, "smt.ge(-5, 0)") {
		t.Errorf("message = %q, want the dotted callee and substituted argument", list[0].Msg)
	}
}

// TestM34CompliantDottedCallerIsGreen: the same impl discharge stands when the
// caller establishes the precondition. The positive control must stay green and
// record no runtime guard.
func TestM34CompliantDottedCallerIsGreen(t *testing.T) {
	requireZ3CLI(t)
	code, stdout, stderr := runCLI(t, "", "check", "--world", "local", fixture("m34/iface_requires_ok.belay"))
	if code != 0 {
		t.Fatalf("exit = %d, want 0 (stderr %q)", code, stderr)
	}
	if strings.Contains(stdout, "field_checks") {
		t.Errorf("compliant caller emitted a runtime guard: %s", stdout)
	}
}

// TestM34UndecidedDischargeCallerRejected pins the wave-5 S2 critical: a callee
// that dropped its field guard by assuming `requires` may not be called with an
// undecided argument. check and run must both reject, so the program never runs
// with the invariant violated.
func TestM34UndecidedDischargeCallerRejected(t *testing.T) {
	requireZ3CLI(t)
	path := fixture("m34/discharge_undecided.belay")
	code, _, stderr := runCLI(t, "", "check", path)
	if code != 2 {
		t.Fatalf("check exit = %d, want 2 (stderr %q)", code, stderr)
	}
	list := decodeErrList(t, stderr)
	if len(list) != 1 || list[0].Code != belayerr.EUnknown {
		t.Fatalf("check diagnostics = %v, want one E_UNKNOWN", list)
	}
	joined := strings.Join(list[0].Hints, "\n")
	if !strings.Contains(joined, "M34") {
		t.Errorf("hints should explain the M34 enforcement:\n%s", joined)
	}

	code, _, stderr = runCLI(t, "", "run", path)
	if code != 2 {
		t.Fatalf("run exit = %d, want 2 (check and run must agree; stderr %q)", code, stderr)
	}
	list = decodeErrList(t, stderr)
	if len(list) != 1 || list[0].Code != belayerr.EUnknown {
		t.Fatalf("run diagnostics = %v, want the same E_UNKNOWN", list)
	}
}

// TestM34OpenAccountPositiveControl: a proved construction in a function whose
// callers (if any) establish the precondition keeps its M33 discharge.
func TestM34OpenAccountPositiveControl(t *testing.T) {
	code, stdout, stderr := runCLI(t, "", "check", fixture("types/open_account.belay"))
	if code != 0 {
		t.Fatalf("exit = %d, want 0 (stderr %q)", code, stderr)
	}
	if strings.Contains(stdout, "field_checks") {
		t.Errorf("M33 discharge regressed: %s", stdout)
	}
}
