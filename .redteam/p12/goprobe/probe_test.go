package goprobe

import (
	"strings"
	"testing"
)

// P12-B — mixed-scale Decimal keys in one Map. Round 1: annotated literal
// (refused: got Decimal<3>, want Decimal<2>). Round 2: UNANNOTATED literal —
// what key type is inferred, and do the two scales collapse to one?
const p12B1 = `module probe exposing ()

fn main(out: PrintCapability) -> Int {
  let m: Map<Decimal<2>, Int> = [2.50: 1, 2.500: 2]
  let _ = out.print(m)
  0
}
`

const p12B2 = `module probe exposing ()

fn main(out: PrintCapability) -> Int {
  let m = [2.50: 1, 2.500: 2]
  let _ = out.print(m)
  let _ = out.print(m.contains(2.50))
  let _ = out.print(m.get(2.500))
  0
}
`

// P12-C — scale coercion at annotated positions.
const p12C = `module probe exposing ()

fn main(out: PrintCapability) -> Int {
  let a: Decimal<3> = 2.50
  let _ = out.print(a)
  0
}
`

const p12C2 = `module probe exposing ()

fn main(out: PrintCapability) -> Int {
  let a: Decimal<2> = 2.5000
  let _ = out.print(a)
  0
}
`

// P12-H — Interval bounds: is lo > hi refused at check (or run)? And do the
// endpoint reads (lo/hi) keep the scale?
const p12H = `module probe exposing ()

fn main(out: PrintCapability) -> Int {
  let iv = Interval(5, 2)
  let _ = out.print(iv)
  0
}
`

func TestP12Numeric(t *testing.T) {
	for name, src := range map[string]string{
		"B1 annotated":   p12B1,
		"B2 unannotated": p12B2,
		"C1 up-coerce":   p12C,
		"C2 down-coerce": p12C2,
		"H interval":     p12H,
	} {
		diags := checkSrc(t, src, "demo")
		t.Logf("%s check diags (%d):\n%s", name, len(diags), strings.Join(diags, "\n"))
		out, rerr := runSrc(t, src, "demo")
		t.Logf("%s run stdout:\n%s", name, out)
		t.Logf("%s run err: %s", name, errText(rerr))
	}
}
