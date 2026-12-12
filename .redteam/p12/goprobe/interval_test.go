package goprobe

import (
	"strings"
	"testing"
)

// P12-I — Interval construction (GRAMMAR NT-2): `interval(lo, hi)`; a literal
// lo > hi is a check-time E_CLAIM refusal; the endpoints read `iv.lo`/`iv.hi`.
const p12I1 = `module probe exposing ()

rounding half_up

fn main(out: PrintCapability) -> Int {
  let iv = interval(2.00, 5.00)
  let _ = out.print(iv)
  0
}
`

const p12I2 = `module probe exposing ()

rounding half_up

fn main(out: PrintCapability) -> Int {
  let iv = interval(5.00, 2.00)
  let _ = out.print(iv)
  0
}
`

// P12-J — the M2 opaque fallthrough: an unknown CAPITALIZED call is accepted
// silently at check (looksLikeTypeName type-namespace call) and dies at run
// with E_RUNTIME. Control: an unknown lowercase call is an UnmatchedSymbol.
const p12J1 = `module probe exposing ()

fn main(out: PrintCapability) -> Int {
  let x = Interval(5, 2)
  let _ = out.print(x)
  0
}
`

const p12J2 = `module probe exposing ()

fn main(out: PrintCapability) -> Int {
  let x = notARealVerb(5)
  let _ = out.print(x)
  0
}
`

func TestP12IntervalAndOpaque(t *testing.T) {
	for name, src := range map[string]string{
		"I1 interval ok":      p12I1,
		"I2 swapped lo>hi":    p12I2,
		"J1 capitalized call": p12J1,
		"J2 lowercase call":   p12J2,
	} {
		diags := checkSrc(t, src, "demo")
		t.Logf("%s check diags (%d):\n%s", name, len(diags), strings.Join(diags, "\n"))
		out, rerr := runSrc(t, src, "demo")
		t.Logf("%s run stdout:\n%s", name, out)
		t.Logf("%s run err: %s", name, errText(rerr))
	}
}
