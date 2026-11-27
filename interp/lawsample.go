package interp

import (
	"fmt"
	"math"
	"math/rand/v2"
	"strings"

	"github.com/belay-lang/belay/syntax"
)

// This file is M29's law-as-test sampler. `belay test` evaluates a central
// law's claim against a bounded, deterministic set of CONCRETE inputs for the
// quantifier variables, using the same evaluator the runtime field guards use
// (evalClaimBool/evalClaimInt in records.go).
//
// The limitation is deliberate and stated everywhere it matters: a bound on the
// samples is not a proof. Sampling can REFUTE a universal law with one concrete
// counterexample (a sound failure), but a passing sample is evidence, never a
// proof. The SMT gate remains `belay proof`; `belay test` is the fast CI story
// that catches the violated-claim class the interpreter can see today.
//
// A law the sampler cannot evaluate honestly — a non-Int quantifier, a claim
// that calls a predicate, a string term — is reported `unsampleable` with the
// reason, not silently skipped (rule 10: every outcome is an explicit verdict).

// LawSampleVerdict is the concrete outcome of sampling one law.
type LawSampleVerdict string

const (
	// LawSampled means every sampled input satisfied every claim. Passing
	// samples are evidence, not a proof.
	LawSampled LawSampleVerdict = "sampled"
	// LawViolated means one concrete sample falsified a claim. The sample is
	// a genuine counterexample because the evaluator ran the real claim.
	LawViolated LawSampleVerdict = "violated"
	// LawUnsampleable means the law is outside the concrete sampler's honest
	// fragment (a non-Int quantifier, a call, or an opaque term).
	LawUnsampleable LawSampleVerdict = "unsampleable"
)

// DefaultLawSamples is the per-law sample budget. It is large enough to cover
// the full 9^2 Cartesian product for two quantifiers (81) and to take a
// deterministic slice beyond that. `belay test` uses it unless the caller asks
// for a different bound.
const DefaultLawSamples = 256

// lawIntSamples is the deterministic base domain for an Int quantifier: a small
// window around zero plus the int64 boundaries. Boundary values are included on
// purpose: wrapping arithmetic bugs (INT64_MIN - 1, INT64_MIN / -1) are exactly
// the class a "small numbers" sampler would miss.
var lawIntSamples = []int64{
	-2, -1, 0, 1, 2,
	math.MinInt64, math.MinInt64 + 1, math.MaxInt64 - 1, math.MaxInt64,
}

// LawSampleResult is one law's sampled outcome.
type LawSampleResult struct {
	Name           string           `json:"name"`
	Verdict        LawSampleVerdict `json:"verdict"`
	Reason         string           `json:"reason,omitempty"`
	Samples        int              `json:"samples"`
	Quantifiers    []string         `json:"quantifiers,omitempty"`
	Counterexample map[string]int64 `json:"counterexample,omitempty"`
}

// SampleLaw evaluates every claim of law against concrete inputs. seed selects
// the sample slice when the Cartesian product exceeds maxSamples; maxSamples <=
// 0 means DefaultLawSamples. The result is deterministic for a given
// (law, seed, maxSamples).
func SampleLaw(law *syntax.LawDecl, seed int64, maxSamples int) LawSampleResult {
	if law == nil {
		return LawSampleResult{Name: "<nil>", Verdict: LawUnsampleable, Reason: "no law declaration"}
	}
	res := LawSampleResult{Name: law.Name}
	if maxSamples <= 0 {
		maxSamples = DefaultLawSamples
	}

	// The sampler's concrete domain is Int. Anything else is outside the
	// honest fragment today (strings, records, routes, polymorphic values).
	for _, q := range law.For {
		if q.Type == nil || q.Type.Kind != syntax.TypeName || q.Type.Name != "Int" || len(q.Type.Args) > 0 {
			typeName := "an absent type"
			if q.Type != nil {
				typeName = "`" + q.Type.String() + "`"
			}
			return LawSampleResult{
				Name:    law.Name,
				Verdict: LawUnsampleable,
				Reason: "quantifier `" + q.Name + "` has " + typeName +
					"; the concrete sampler enumerates Int only",
			}
		}
		res.Quantifiers = append(res.Quantifiers, q.Name)
	}

	combos := lawSampleCombos(len(law.For), seed, maxSamples)
	for _, values := range combos {
		env := make(map[string]Value, len(law.For))
		ce := make(map[string]int64, len(law.For))
		for i, q := range law.For {
			env[q.Name] = IntValue(values[i])
			ce[q.Name] = values[i]
		}
		for _, claim := range law.Claims {
			ok, supported := evalClaimBool(claim, env)
			if !supported {
				return LawSampleResult{
					Name:        law.Name,
					Verdict:     LawUnsampleable,
					Quantifiers: res.Quantifiers,
					Reason: "claim `" + syntax.RenderClaim(claim) +
						"` is outside the concrete evaluator (no calls, strings, or opaque terms)",
				}
			}
			if !ok {
				res.Verdict = LawViolated
				res.Samples = len(combos)
				res.Counterexample = ce
				res.Reason = "claim `" + syntax.RenderClaim(claim) +
					"` is false at " + renderSample(law, ce)
				return res
			}
		}
	}

	res.Verdict = LawSampled
	res.Samples = len(combos)
	res.Reason = samplingReason(res.Quantifiers, len(combos))
	return res
}

// samplingReason states the honest scope of a passing sample.
func samplingReason(quantifiers []string, n int) string {
	if len(quantifiers) == 0 {
		return "evaluated one concrete instance; a passing sample is evidence, not a proof"
	}
	return fmt.Sprintf("sampled %d concrete input(s) for %s (-2..2 plus int64 boundaries, deterministic); passing samples are evidence, not a proof",
		n, "`"+strings.Join(quantifiers, "`, `")+"`")
}

// renderSample renders a counterexample in law-declaration order.
func renderSample(law *syntax.LawDecl, ce map[string]int64) string {
	parts := make([]string, 0, len(law.For))
	for _, q := range law.For {
		parts = append(parts, fmt.Sprintf("%s = %d", q.Name, ce[q.Name]))
	}
	return strings.Join(parts, ", ")
}

// lawSampleCombos returns the concrete input tuples to evaluate. With no
// quantifiers it returns one empty tuple. When the full Cartesian product fits
// the budget it is used exactly; otherwise the sampler includes one boundary
// sweep per variable (the other variables at zero) and fills the rest from a
// deterministic, seed-derived random stream. This keeps boundary coverage and
// reproducibility while staying bounded for many-quantifier laws.
func lawSampleCombos(n int, seed int64, maxSamples int) [][]int64 {
	if n == 0 {
		return [][]int64{{}}
	}
	total := 1
	for i := 0; i < n; i++ {
		if total > maxSamples/len(lawIntSamples)+1 {
			total = maxSamples + 1
			break
		}
		total *= len(lawIntSamples)
	}
	combos := make([][]int64, 0, minInt(total, maxSamples))
	seen := make(map[string]bool, maxSamples)

	add := func(tuple []int64) bool {
		key := comboKey(tuple)
		if seen[key] {
			return false
		}
		seen[key] = true
		combos = append(combos, tuple)
		return true
	}

	if total <= maxSamples {
		// Full Cartesian product in mixed-radix order.
		idx := make([]int, n)
		for {
			tuple := make([]int64, n)
			for i := range idx {
				tuple[i] = lawIntSamples[idx[i]]
			}
			add(tuple)
			k := n - 1
			for k >= 0 {
				idx[k]++
				if idx[k] < len(lawIntSamples) {
					break
				}
				idx[k] = 0
				k--
			}
			if k < 0 {
				break
			}
		}
		return combos
	}

	// The all-zero anchor.
	zero := make([]int64, n)
	for i := range zero {
		zero[i] = 0
	}
	add(zero)
	// Boundary sweep: every value for one variable, the rest zero.
	for i := 0; i < n; i++ {
		for _, v := range lawIntSamples {
			tuple := make([]int64, n)
			tuple[i] = v
			add(tuple)
		}
	}
	// Deterministic fill from a dedicated PCG stream. The seed is the
	// caller's CI seed; a different seed explores different tuples but never
	// changes the boundary sweep above.
	rng := rand.New(rand.NewPCG(uint64(seed), 0x6d32396c61777331))
	for len(combos) < maxSamples {
		tuple := make([]int64, n)
		for i := range tuple {
			tuple[i] = lawIntSamples[rng.IntN(len(lawIntSamples))]
		}
		add(tuple)
	}
	return combos
}

func comboKey(tuple []int64) string {
	var b strings.Builder
	for i, v := range tuple {
		if i > 0 {
			b.WriteByte(',')
		}
		fmt.Fprintf(&b, "%d", v)
	}
	return b.String()
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
