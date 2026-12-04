package interp

import "testing"

// ============================================================================
// KNOWN HOLE — this test pins today's (wrong) behaviour on purpose.
//
// A runloop handler MAY declare `requires` clauses, but nothing enforces them:
//
//   - check/runloop.go's handler row (the loop over x.Arms, lines ~126-227)
//     validates arity, parameter types, principal-role receipts, capability
//     coverage, and the Result<State, E> return — it never looks at the
//     handler's declared `requires`. A violating handler therefore passes
//     `belay check` green.
//   - interp/runloop.go's runloopHandleEvent (~line 325) binds payloads and
//     calls invokeByName by name; it has no access to, and does not evaluate,
//     the handler's contracts. So a violating event is dispatched, the arm
//     returns Result.ok, the event reports OK=true, and the state folds.
//
// The ratified fix is the runloop-laws arc: give each arm per-arm `ensures`
// and evaluate the handler's `requires` at the dispatch seam (and the same
// contract at the gate — check's handler row must reject, or at least record,
// a runloop whose arm cannot discharge its own requires). When that lands this
// test must flip: the violating event becomes OK=false and the probe event
// observes an unfolded state. Until then, this test asserts the hole so the
// behaviour is visible in CI rather than folklore.
//
// It is deliberately NOT t.Skip'd: a skipped test documents intent but cannot
// detect drift. Asserting today's behaviour means the fix — or an accidental
// half-fix in only one of the two sites — breaks this test and forces the
// author to reconcile both sites and the comment above.
// ============================================================================

// runloopRequiresFixture is a minimal runloop whose Tally handler declares
// `requires is_at_least(n, 0)`. Tally(-1) violates the contract, yet (today)
// the handler body runs and folds total = -1. Peek proves the fold happened:
// it succeeds only when the state is negative.
const runloopRequiresFixture = `module desk exposing (boot)

enum DeskMsg {
  Tally(n: Int)
  Peek(marker: Int)
}

enum DeskError {
  BadTally
}

type Desk {
  total: Int
}

fn boot() -> Desk
{
  Desk(total: 0)
}

fn tally(desk: Desk, n: Int) -> Result<Desk, DeskError>
  requires is_at_least(n, 0)
{
  Result.ok(Desk(total: desk.total + n))
}

fn peek(desk: Desk, marker: Int) -> Result<Desk, DeskError>
{
  when is_negative(desk.total) {
    Result.ok(desk)
  } else {
    Result.err(DeskError.BadTally)
  }
}

runloop desk
  on inbox(DeskMsg)
  capacity 8
  drain at_most(16)
  state Desk
  init boot()
  pin "test.pin"
  with record: DbCapability
{
  when DeskMsg.Tally(n) -> tally(desk, n)
  when DeskMsg.Peek(marker) -> peek(desk, marker)
}
`

// TestRunLoopHandlerRequiresUnchecked_KNOWN_HOLE pins the arm-requires hole:
// an event violating the handler's declared `requires` still reports OK=true
// and the state folds. See the block comment above for the fix sites and the
// ratified fix (the runloop-laws arc). This test is a regression test FOR the
// hole — when the contracts are enforced, update (do not delete) it so it
// asserts the rejection instead.
func TestRunLoopHandlerRequiresUnchecked_KNOWN_HOLE(t *testing.T) {
	prog, in := newRunloopInterp(t, runloopRequiresFixture)
	out, err := in.RunLoop(prog, prog.Runloops[0], []RawLoopEvent{
		// Violates requires is_at_least(n, 0). Today the handler runs anyway.
		{Variant: "Tally", Fields: map[string]any{"n": -1}},
		// Succeeds only if total is negative: witness that the fold happened.
		{Variant: "Peek", Fields: map[string]any{"marker": 1}},
	})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if len(out.Events) != 2 {
		t.Fatalf("events = %d, want 2", len(out.Events))
	}

	// THE HOLE: a contract-violating event is reported as a successful event.
	if !out.Events[0].OK {
		t.Fatalf("Tally(n=-1) reported OK=false; the arm-requires hole appears fixed — " +
			"flip this test to assert the rejection (see the block comment)")
	}

	// THE FOLD: the violating event mutated the state, proven by Peek.
	if !out.Events[1].OK {
		t.Fatalf("Peek reported OK=false: the violating event did not fold the state, " +
			"so the hole's observable consequence changed — reconcile this test with the fix")
	}

	// Guard the test itself: if a future change made the loop skip the
	// violating event, Peek would fail above; these receipts are the
	// non-skipped witness that both variants were actually dispatched.
	for i, e := range out.Events {
		if e.Variant != []string{"Tally", "Peek"}[i] {
			t.Fatalf("event %d variant = %q, want dispatch order preserved", i, e.Variant)
		}
	}
}
