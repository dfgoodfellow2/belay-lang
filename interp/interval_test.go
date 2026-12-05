package interp

import (
	"strings"
	"testing"

	belayerr "github.com/belay-lang/belay/errors"
)

// intervalResult runs a Decimal<2>-interval program and returns the Interval.
func intervalResult(t *testing.T, body string) IntervalValue {
	t.Helper()
	src := "module ivtest exposing ()\nrounding half_up\n\nfn main() -> Interval<2>\n{\n" + body + "\n}\n"
	res := runSource(t, src, 1, Options{})
	if res.err != nil {
		t.Fatalf("run: %v", res.err)
	}
	iv, ok := res.val.(IntervalValue)
	if !ok {
		t.Fatalf("result = %T, want IntervalValue", res.val)
	}
	return iv
}

// NT-2 containment: multiplication takes the four products' min/max at the
// composed scale, so the result CONTAINS every exact product (outward, never
// narrower than the arithmetic justifies).
func TestIntervalMulContainment(t *testing.T) {
	iv := intervalResult(t, "  interval(1.00, 2.00) * interval(3.00, 4.00)")
	// scale 2x2 -> scale 4: [3.0000, 8.0000]
	if iv.Lo.Scale != 4 || iv.Hi.Scale != 4 {
		t.Fatalf("scale = %d/%d, want 4/4", iv.Lo.Scale, iv.Hi.Scale)
	}
	if iv.Lo.N != 30000 || iv.Hi.N != 80000 {
		t.Fatalf("result = [%d, %d], want [30000, 80000] (3.0000..8.0000)", iv.Lo.N, iv.Hi.N)
	}
	// Every exact product is inside the enclosure.
	for _, a := range []int64{100, 200} {
		for _, b := range []int64{300, 400} {
			prod := a * b // scale-4 exact product is a*b
			if prod < iv.Lo.N || prod > iv.Hi.N {
				t.Fatalf("product %d*%d = %d escapes [%d, %d]", a, b, prod, iv.Lo.N, iv.Hi.N)
			}
		}
	}
}

// NT-2 containment: division takes the four quotients' outward (floor/ceil)
// hull, so the result CONTAINS every exact quotient.
func TestIntervalDivContainment(t *testing.T) {
	iv := intervalResult(t, "  interval(1.00, 2.00) / interval(3.00, 4.00)")
	// [0.25, 0.67] at scale 2.
	if iv.Lo.N != 25 || iv.Hi.N != 67 {
		t.Fatalf("result = [%d, %d], want [25, 67] (0.25..0.67)", iv.Lo.N, iv.Hi.N)
	}
	// Exact quotient A/B (scaled by 100 both sides cancels) must be within the
	// enclosure: lo.N/100 <= A/B <= hi.N/100  <=>  lo.N*B <= A*100 <= hi.N*B.
	const scaleMul = 100
	for _, a := range []int64{100, 200} {
		for _, b := range []int64{300, 400} {
			if iv.Lo.N*b > a*scaleMul {
				t.Fatalf("quotient %d/%d below the enclosure (lo %d)", a, b, iv.Lo.N)
			}
			if iv.Hi.N*b < a*scaleMul {
				t.Fatalf("quotient %d/%d above the enclosure (hi %d)", a, b, iv.Hi.N)
			}
		}
	}
}

// NT-2 escalation: wide_div returns a guaranteed enclosure of the exact
// quotient. 1/3 has no terminating decimal, yet [0.33, 0.34] contains it.
func TestWideDivContainsThird(t *testing.T) {
	iv := intervalResult(t, "  wide_div(1.00, 3.00)")
	if iv.Lo.N != 33 || iv.Hi.N != 34 {
		t.Fatalf("wide_div(1.00,3.00) = [%d, %d], want [33, 34]", iv.Lo.N, iv.Hi.N)
	}
	// 1/3 is within [0.33, 0.34]: lo.N*3 <= 1*100 <= hi.N*3.
	const one = 100 // 1.00 at scale 2
	if iv.Lo.N*3 > one {
		t.Fatalf("1/3 is below the enclosure lo=%d", iv.Lo.N)
	}
	if iv.Hi.N*3 < one {
		t.Fatalf("1/3 is above the enclosure hi=%d", iv.Hi.N)
	}
}

// NT-2: dividing by an interval that straddles zero is refused fail-closed (no
// honest v1 enclosure shape; solving ops are a named follow-up).
func TestIntervalZeroStraddleRefused(t *testing.T) {
	src := "module ivtest exposing ()\nrounding half_up\n\nfn main() -> Interval<2>\n{\n  interval(1.00, 2.00) / interval(0.00, 1.00)\n}\n"
	res := runSource(t, src, 1, Options{})
	if res.err == nil {
		t.Fatal("zero-straddle division ran; want a refusal")
	}
	if res.err.Code != belayerr.EType {
		t.Fatalf("code = %s, want E_TYPE: %v", res.err.Code, res.err)
	}
	if !strings.Contains(res.err.Msg, "containing zero") {
		t.Fatalf("message = %q, want the zero-straddle refusal", res.err.Msg)
	}
}

// NT-2: the runtime belt refuses a symbolic construction with lo > hi (the
// checker catches literal endpoints statically; symbolic values reach here).
func TestIntervalRuntimeLoHiRefusal(t *testing.T) {
	src := "module ivtest exposing ()\nrounding half_up\n\nfn main() -> Interval<2>\n{\n  let lo: Decimal<2> = 2.00\n  let hi: Decimal<2> = 1.00\n  interval(lo, hi)\n}\n"
	res := runSource(t, src, 1, Options{})
	if res.err == nil {
		t.Fatal("lo > hi constructed at runtime; want a refusal")
	}
	if res.err.Code != belayerr.EClaim {
		t.Fatalf("code = %s, want E_CLAIM: %v", res.err.Code, res.err)
	}
	if !strings.Contains(res.err.Msg, "exceeds upper bound") {
		t.Fatalf("message = %q, want the lo > hi refusal", res.err.Msg)
	}
}
