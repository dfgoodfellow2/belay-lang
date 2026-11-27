package main

import (
	"path/filepath"
	"strings"
	"testing"
)

// TestWave3SamplerVerdictIsSampled pins the M30 verdict vocabulary: a law that
// held on every bounded sample is `sampled`, never `pass`. It is non-fatal, but
// it never counts as a decided success, so an all-pass CI bar cannot be met by
// sampling alone. The enforcing gate refutes both laws.
func TestWave3SamplerVerdictIsSampled(t *testing.T) {
	requireZ3CLI(t)
	cases := []struct{ fixture, law string }{
		{"w3_law_range_gap", "range_gap"},
		{"w3_law_square_nonneg", "square_nonneg"},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.fixture, func(t *testing.T) {
			path := fixture(filepath.Join("redteam", tc.fixture+".belay"))

			code, stdout, stderr := runCLI(t, "", "test", path)
			if code != 0 {
				t.Fatalf("test exit = %d, want 0 (sampled is non-fatal): %s", code, stderr)
			}
			sum := decodeTestSummary(t, stdout)
			rec, ok := findTestKind(sum, testLaw, tc.law)
			if !ok {
				t.Fatalf("no law record for %q in %s", tc.law, stdout)
			}
			if rec.Verdict != testSampled {
				t.Fatalf("law verdict = %s, want sampled", rec.Verdict)
			}
			if sum.Counts.Sampled < 1 {
				t.Errorf("counts = %+v, want at least one sampled", sum.Counts)
			}
			if sum.Counts.Pass != 0 {
				t.Errorf("counts = %+v, a sampled-only law must never count as pass", sum.Counts)
			}

			proofCode, _, proofErr := runCLI(t, "", "proof", path)
			if proofCode != 2 {
				t.Fatalf("proof exit = %d, want 2 (stderr %q)", proofCode, proofErr)
			}
			list := decodeErrList(t, proofErr)
			if len(list) == 0 || string(list[0].Code) != "E_COUNTEREXAMPLE" {
				t.Fatalf("proof diagnostics = %v, want E_COUNTEREXAMPLE", list)
			}
		})
	}
}

// TestTestEmptyFileIsUnsampleable pins rule 10 for a claim-free named file: it
// tested nothing, so it records `unsampleable`, never a synthetic `pass`.
func TestTestEmptyFileIsUnsampleable(t *testing.T) {
	path := writeTemp(t, "empty_claims.belay", "fn main() -> Int\n{\n  0\n}\n")
	code, stdout, stderr := runCLI(t, "", "test", path)
	if code != 0 {
		t.Fatalf("test exit = %d, want 0 (stderr %q)", code, stderr)
	}
	sum := decodeTestSummary(t, stdout)
	if sum.Counts.Pass != 0 {
		t.Fatalf("counts = %+v, a claim-free file must not increment pass", sum.Counts)
	}
	if sum.Counts.Unsampleable != 1 {
		t.Fatalf("counts = %+v, want exactly one unsampleable", sum.Counts)
	}
	if _, ok := findTest(sum, "no laws or contract claims were selected"); !ok {
		t.Fatalf("missing the honest unsampleable record: %s", stdout)
	}
}

// TestWave3EmptyLawRejected pins empty-law handling: a law with no claim is a
// parse error, so `test` fails and `proof` rejects — both consistent.
func TestWave3EmptyLawRejected(t *testing.T) {
	path := fixture(filepath.Join("redteam", "w3_empty_law.belay"))
	if code, stdout, _ := runCLI(t, "", "test", path); code != 1 {
		t.Fatalf("test exit = %d, want 1 (stdout %q)", code, stdout)
	}
	code, _, stderr := runCLI(t, "", "proof", path)
	if code != 2 {
		t.Fatalf("proof exit = %d, want 2 (stderr %q)", code, stderr)
	}
	if !strings.Contains(stderr, "E_PARSE") {
		t.Fatalf("proof diagnostics = %q, want E_PARSE", stderr)
	}
}
