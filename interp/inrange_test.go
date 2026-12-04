package interp

import (
	"strings"
	"testing"

	belayerr "github.com/belay-lang/belay/errors"
)

// P9-RL-1 runtime belt: in_range is (value, lo, hi) and half-open. Both the
// positional and named spellings must enforce the documented predicate at the
// run door; a state outside [5, 100) stops with E_RUNLOOP_INVARIANT.
const inRangeBeltTemplate = `module inrange exposing (boot, bump)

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
  Result.ok(Desk(open: d.open + n))
}

runloop loop
  on inbox(Msg)
  capacity 8
  drain at_most(16)
  state Desk
  init boot()
  invariant desk_ok
{
  when Msg.Bump(n) -> bump(desk, n)
}
`

func TestInRangeRuntimeBeltDocumentedOrder(t *testing.T) {
	for _, tc := range []struct {
		name string
		expr string
	}{
		{"positional", "in_range(d.open, 5, 100)"},
		{"named", "in_range(value: d.open, lo: 5, hi: 100)"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := strings.Replace(inRangeBeltTemplate, "%s", tc.expr, 1)
			prog := loadSource(t, src)
			if len(prog.Runloops) != 1 {
				t.Fatalf("runloops = %d, want 1", len(prog.Runloops))
			}
			rl := prog.Runloops[0]
			if rl.InvariantFn == nil {
				t.Fatal("invariant did not resolve to a fn")
			}
			in := New(prog, NewGym(1, nil), Options{})
			_, err := in.RunLoop(prog, rl, []RawLoopEvent{
				{Variant: "Bump", Fields: map[string]any{"n": -10}},
			})
			if err == nil {
				t.Fatal("violating in_range state ran green; want E_RUNLOOP_INVARIANT")
			}
			be, ok := err.(*belayerr.Err)
			if !ok || be.Code != belayerr.ERunloopInvariant {
				t.Fatalf("error = %v, want E_RUNLOOP_INVARIANT", err)
			}
		})
	}
}
