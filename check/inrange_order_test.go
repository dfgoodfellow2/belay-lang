package check_test

import (
	"strings"
	"testing"

	"github.com/belay-lang/belay/check"
	belayerr "github.com/belay-lang/belay/errors"
	"github.com/belay-lang/belay/tracepin"
)

// P9-RL-1: in_range is documented as (value, lo, hi) and half-open
// [lo, hi). These fixtures pin the prover's order: a state outside the
// documented interval must be REFUTED, not proven under the old (lo, x, hi)
// reading. The named-arg spelling remains opaque to the prover (an honest
// ergonomics gap); the runtime belt still evaluates it in the documented order.

const inRangeLoopTemplate = `module inrange exposing (boot, bump)

enum Msg {
  Bump(n: Int)
}

enum Err {
  Bad
}

type Desk {
  open: Int
}

fn boot() -> Desk
{
  Desk(open: 0)
}

fn desk_ok(d: Desk) -> Bool
{
  %s
}

fn bump(d: Desk, n: Int) -> Result<Desk, Err>
{
  Result.ok(Desk(open: %d))
}

runloop loop
  on inbox(Msg)
  capacity 8
  drain at_most(16)
  state Desk
  init boot()
  invariant desk_ok
  pin "test.pin"
{
  when Msg.Bump(n) -> bump(desk, n)
}
`

func inRangeRecord(t *testing.T, source string) []byte {
	t.Helper()
	state := tracepin.StateDigest("test")
	data, err := tracepin.Encode([]tracepin.Event{
		{Index: 0, Variant: "Bump", Fields: map[string]any{"n": 0.0}, State: state},
	}, state)
	if err != nil {
		t.Fatalf("encode record: %v", err)
	}
	return data
}

func loadInRangeFixture(t *testing.T, source string) belayerr.List {
	t.Helper()
	p := check.LoadProjectWithOptions(
		[]check.Source{{Name: "inrange.belay", Src: []byte(source)}},
		check.ProjectOptions{PinFS: map[string][]byte{
			check.PinKey("inrange.belay", "test.pin"): inRangeRecord(t, source),
		}},
	)
	return p.AllErrors()
}

func TestInRangeProverUsesDocumentedOrder(t *testing.T) {
	// open=3 is outside [5, 100): the documented order refutes it.
	src := strings.Replace(inRangeLoopTemplate, "%s", "in_range(d.open, 5, 100)", 1)
	src = strings.Replace(src, "%d", "3", 1)
	errs := loadInRangeFixture(t, src)
	if len(errs) == 0 {
		t.Fatal("violating in_range state check-green; want E_COUNTEREXAMPLE")
	}
	found := false
	for _, e := range errs {
		if e.Code == belayerr.ECounterexample && strings.Contains(e.Msg, "desk_ok") {
			found = true
		}
	}
	if !found {
		t.Fatalf("errors = %v, want E_COUNTEREXAMPLE naming desk_ok", errs)
	}
}

func TestInRangeProverAcceptsValidState(t *testing.T) {
	src := strings.Replace(inRangeLoopTemplate, "%s", "in_range(d.open, 5, 100)", 1)
	src = strings.Replace(src, "%d", "10", 1)
	if errs := loadInRangeFixture(t, src); len(errs) != 0 {
		t.Fatalf("valid in_range state errors = %v, want none", errs)
	}
}

func TestInRangeNamedArgProverIsOpaque(t *testing.T) {
	// The named spelling is accepted by the checker but does not reach the
	// ordered relation adapter: it stays unproven instead of refuting. That is
	// an honest ergonomics gap (no unsoundness); the runtime belt is fixed.
	src := strings.Replace(inRangeLoopTemplate, "%s", "in_range(value: d.open, lo: 5, hi: 100)", 1)
	src = strings.Replace(src, "%d", "3", 1)
	errs := loadInRangeFixture(t, src)
	for _, e := range errs {
		if e.Code == belayerr.ECounterexample {
			t.Fatalf("named-arg violating state refuted; the prover is documented opaque, got %v", e)
		}
	}
}
