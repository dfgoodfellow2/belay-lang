package fmt_test

import (
	"testing"

	belayfmt "github.com/belay-lang/belay/fmt"
)

const runloopCanonical = `runloop orders
  on inbox(OrderMsg)
  capacity 4096
  drain at_most(8192)
  state OrderDesk
  init load_desk(config)
  invariant desk_consistent
  ensures desk_ordered
  pin "orders.pin"
  with record: DbCapability, audit: AuditCapability
{
  when OrderMsg.Placed(p) -> open_order(p)
  when OrderMsg.Paid(id) -> settle(id)
}
`

// TestRunloopCanonicalRoundTrip pins the canonical layout: the fixed header
// clauses in order (invariant before with), then the closed handler set with one
// arm per line. Formatting the canonical text is a fixed point.
func TestRunloopCanonicalRoundTrip(t *testing.T) {
	got := formatSource(t, runloopCanonical)
	if got != runloopCanonical {
		t.Fatalf("got:\n%s\nwant:\n%s", got, runloopCanonical)
	}

	first, err := belayfmt.FormatSource("t.belay", []byte(got))
	if err != nil {
		t.Fatalf("format: %v", err)
	}
	second, err := belayfmt.FormatSource("t.belay (formatted)", first)
	if err != nil {
		t.Fatalf("reformat: %v", err)
	}
	if string(first) != string(second) {
		t.Fatalf("formatter is not a fixed point:\n--- first ---\n%s\n--- second ---\n%s", first, second)
	}
}

// TestRunloopNoWithCanonical pins EG-1's form: a pure loop emits no `with`
// line, and the optional clauses still round-trip.
func TestRunloopNoWithCanonical(t *testing.T) {
	src := `runloop orders
  on inbox(OrderMsg)
  capacity 16
  drain at_most(32)
  state OrderDesk
  init load_desk(config)
  ensures desk_ordered
  pin "orders.pin"
{
  when OrderMsg.Placed(p) -> open_order(p)
}
`
	got := formatSource(t, src)
	if got != src {
		t.Fatalf("got:\n%s\nwant:\n%s", got, src)
	}
}

// TestRunloopNoInvariantCanonical pins the optional clause: it is omitted from
// canonical output when absent, and the rest of the layout is unchanged.
func TestRunloopNoInvariantCanonical(t *testing.T) {
	src := `runloop orders
  on inbox(OrderMsg)
  capacity 16
  drain at_most(32)
  state OrderDesk
  init load_desk(config)
  with record: DbCapability
{
  when OrderMsg.Placed(p) -> open_order(p)
}
`
	got := formatSource(t, src)
	if got != src {
		t.Fatalf("got:\n%s\nwant:\n%s", got, src)
	}
}
