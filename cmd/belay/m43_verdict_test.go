package main

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	belayerr "github.com/belay-lang/belay/errors"
)

// TestM43VerdictRecordsHash pins the record half of the content-bind (D1/S2):
// the first proof writes the spec's SHA-256 beside it and names {path, hash}
// in its preamble. The same bytes prove green again and re-record the same
// hash, so a stable kernel spec is not noise.
func TestM43VerdictRecordsHash(t *testing.T) {
	requireZ3CLI(t)
	spec := writeTemp(t, "kernel.lean", "-- kernel spec v1\n")
	args := []string{"proof", "--allow-vacuous", "--verdict", spec, fixture("proof_ok.belay")}

	code, stdout, stderr := runCLI(t, "", args...)
	if code != 0 {
		t.Fatalf("first proof exit = %d, want 0 (stderr %q)", code, stderr)
	}
	hash := strings.TrimSpace(readFile(t, spec+verdictRecordSuffix))
	if hash == "" {
		t.Fatalf("record %s is empty, want the spec hash", spec+verdictRecordSuffix)
	}
	if !strings.Contains(stdout, "verdict: kernel spec "+spec+" sha256 "+hash) {
		t.Fatalf("stdout = %q, want the {path, hash} preamble", stdout)
	}

	// Same content: the proof proceeds and re-records the same hash.
	code, stdout2, stderr2 := runCLI(t, "", args...)
	if code != 0 {
		t.Fatalf("second proof exit = %d, want 0 (stderr %q)", code, stderr2)
	}
	if !strings.Contains(stdout2, "sha256 "+hash) {
		t.Fatalf("second stdout = %q, want the recorded hash", stdout2)
	}
	if again := strings.TrimSpace(readFile(t, spec+verdictRecordSuffix)); again != hash {
		t.Fatalf("record = %q, want %q re-recorded", again, hash)
	}
}

// TestM43VerdictDriftIsLoud pins the verification half: mutating the kernel
// spec after the hash was recorded is E_VERDICT_DRIFT (exit 2, the proof
// door's refusal convention), naming both hashes. The old record stays, so a
// silent re-pin never happens; the repair is human re-review.
func TestM43VerdictDriftIsLoud(t *testing.T) {
	requireZ3CLI(t)
	spec := writeTemp(t, "kernel.lean", "-- kernel spec v1\n")
	args := []string{"proof", "--allow-vacuous", "--verdict", spec, fixture("proof_ok.belay")}
	if code, _, stderr := runCLI(t, "", args...); code != 0 {
		t.Fatalf("record proof exit = %d, want 0 (stderr %q)", code, stderr)
	}
	recorded := strings.TrimSpace(readFile(t, spec+verdictRecordSuffix))

	if err := os.WriteFile(spec, []byte("-- kernel spec v2 (unreviewed)\n"), 0o644); err != nil {
		t.Fatalf("mutate spec: %v", err)
	}

	code, stdout, stderr := runCLI(t, "", args...)
	if code != 2 {
		t.Fatalf("drift proof exit = %d, want 2 (stderr %q)", code, stderr)
	}
	var diag belayerr.Err
	if err := json.Unmarshal([]byte(stderr), &diag); err != nil {
		t.Fatalf("decode diagnostic %q: %v", stderr, err)
	}
	if diag.Code != belayerr.EVerdictDrift {
		t.Fatalf("code = %s, want E_VERDICT_DRIFT", diag.Code)
	}
	if !strings.Contains(diag.Msg, "changed since it was last recorded") {
		t.Errorf("message = %q, want the loud drift explanation", diag.Msg)
	}
	if !hasHintContaining(&diag, recorded) {
		t.Errorf("hints = %v, want the recorded hash %q", diag.Hints, recorded)
	}
	if strings.Contains(stdout, "verdict: kernel spec") {
		t.Errorf("stdout = %q; a refused drift must not print a success preamble", stdout)
	}
	if got := strings.TrimSpace(readFile(t, spec+verdictRecordSuffix)); got != recorded {
		t.Errorf("record = %q, want the old hash %q kept (no silent re-pin)", got, recorded)
	}
}

// TestM43VerdictAbsentIsUnchanged pins the no-flag path: without --verdict the
// proof output is exactly the pre-M43 shape and no record is written.
func TestM43VerdictAbsentIsUnchanged(t *testing.T) {
	requireZ3CLI(t)
	code, stdout, stderr := runCLI(t, "", "proof", "--allow-vacuous", fixture("proof_ok.belay"))
	if code != 0 {
		t.Fatalf("exit = %d, want 0 (stderr %q)", code, stderr)
	}
	if strings.Contains(stdout, "verdict:") {
		t.Errorf("stdout = %q, want no verdict preamble without --verdict", stdout)
	}
}

// readFile is a test-only read that fails the test rather than returning an
// error, so each assertion above stays one line.
func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(data)
}

// hasHintContaining reports whether any hint names the wanted text.
func hasHintContaining(e *belayerr.Err, want string) bool {
	for _, hint := range e.Hints {
		if strings.Contains(hint, want) {
			return true
		}
	}
	return false
}
