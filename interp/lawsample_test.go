package interp

import (
	"testing"

	"github.com/belay-lang/belay/syntax"
)

// parseTestLaw parses the first law declaration in src.
func parseTestLaw(t *testing.T, src string) *syntax.LawDecl {
	t.Helper()
	f, err := syntax.Parse("law.belay", []byte(src))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	for _, d := range f.Decls {
		if law, ok := d.(*syntax.LawDecl); ok {
			return law
		}
	}
	t.Fatalf("no law declaration in %q", src)
	return nil
}

// TestSampleLawViolated finds a concrete counterexample to a false law.
func TestSampleLawViolated(t *testing.T) {
	law := parseTestLaw(t, "law nonneg:\n  for n: Int\n  0 <= n\n")
	got := SampleLaw(law, 1, 0)
	if got.Verdict != LawViolated {
		t.Fatalf("verdict = %s, want violated", got.Verdict)
	}
	if got.Counterexample["n"] != -2 {
		t.Fatalf("counterexample = %v, want n = -2 (the first deterministic sample)", got.Counterexample)
	}
}

// TestSampleLawSampled pins a true law passing the deterministic domain.
func TestSampleLawSampled(t *testing.T) {
	law := parseTestLaw(t, "law commutes:\n  for a: Int\n  for b: Int\n  a * b == b * a\n")
	got := SampleLaw(law, 1, 0)
	if got.Verdict != LawSampled {
		t.Fatalf("verdict = %s (%s), want sampled", got.Verdict, got.Reason)
	}
	if got.Samples != 81 {
		t.Fatalf("samples = %d, want the full 9x9 product", got.Samples)
	}
}

// TestSampleLawBoundaryCatchesWrap is why the boundary values are in the
// domain: `a - 1 < a` is false at INT64_MIN under wrapping arithmetic.
func TestSampleLawBoundaryCatchesWrap(t *testing.T) {
	law := parseTestLaw(t, "law order:\n  for a: Int\n  a - 1 < a\n")
	got := SampleLaw(law, 1, 0)
	if got.Verdict != LawViolated {
		t.Fatalf("verdict = %s, want violated at the int64 boundary", got.Verdict)
	}
	if got.Counterexample["a"] != -9223372036854775808 {
		t.Fatalf("counterexample = %v, want INT64_MIN", got.Counterexample)
	}
}

// TestSampleLawNonIntIsUnsampleable keeps the domain boundary honest.
func TestSampleLawNonIntIsUnsampleable(t *testing.T) {
	law := parseTestLaw(t, "law text:\n  for s: String\n  len(s) == len(s)\n")
	got := SampleLaw(law, 1, 0)
	if got.Verdict != LawUnsampleable {
		t.Fatalf("verdict = %s, want unsampleable", got.Verdict)
	}
}

// TestSampleLawCallIsUnsampleable keeps the evaluator boundary honest: the
// sampler does not invent a meaning for a predicate call.
func TestSampleLawCallIsUnsampleable(t *testing.T) {
	law := parseTestLaw(t, "law even:\n  for n: Int\n  divisible_by(n * 2, 2)\n")
	got := SampleLaw(law, 1, 0)
	if got.Verdict != LawUnsampleable {
		t.Fatalf("verdict = %s, want unsampleable", got.Verdict)
	}
	if got.Reason == "" {
		t.Fatal("unsampleable law must carry a reason")
	}
}

// TestSampleLawDeterministic pins that the same seed selects the same samples.
func TestSampleLawDeterministic(t *testing.T) {
	// Six quantifiers exceed the 256-sample budget and take the seeded slice.
	law := parseTestLaw(t, `law many:
  for a: Int
  for b: Int
  for c: Int
  for d: Int
  for e: Int
  for f: Int
  a + b + c + d + e + f == b + a + c + d + f + e
`)
	one := SampleLaw(law, 42, 64)
	two := SampleLaw(law, 42, 64)
	if one.Verdict != two.Verdict || one.Samples != two.Samples {
		t.Fatalf("same seed diverged: %+v vs %+v", one, two)
	}
	if one.Samples != 64 {
		t.Fatalf("samples = %d, want the 64-sample budget", one.Samples)
	}
}
