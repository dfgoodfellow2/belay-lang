package main

// Pass 10 F1 (P10-PD-1): the proof door must not append a nil diagnostic for an
// advisory verdict. `ClaimResult.Err()` returns nil for VerdictDeprecated /
// VerdictAuditVerified (their rows are already on stdout); appending nil printed
// a literal `[null]` on stderr. After the fix, an advisory-bearing program
// proofs with EMPTY stderr (and the advisory row still on stdout, exit 0).

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestProofAdvisoryStderrEmpty(t *testing.T) {
	cases := []struct {
		name string
		file string
	}{
		{"deprecated", fixture("redteam/vb2_deprecated.belay")},
		{"audit-verified", fixture(filepath.Join("redteam", "tf1_foreign_contract", "src", "tf1_foreign_contract.belay"))},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			code, stdout, stderr := runCLI(t, "", "proof", tc.file)
			if code != 0 {
				t.Fatalf("proof exit = %d, want 0 (stderr %q)", code, stderr)
			}
			if stderr != "" {
				t.Fatalf("stderr = %q, want empty (the [null] artifact is gone)", stderr)
			}
			if strings.Contains(stdout, "[null]") {
				t.Fatalf("stdout = %q, want no [null]", stdout)
			}
		})
	}
}
