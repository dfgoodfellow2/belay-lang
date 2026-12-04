package check_test

import (
	"strings"
	"testing"

	"github.com/belay-lang/belay/check"
	belayerr "github.com/belay-lang/belay/errors"
	"github.com/belay-lang/belay/tracepin"
)

const pinLoopSource = `module orders exposing (boot, place, paid)

enum OrderMsg {
  Placed(p: Int)
  Paid(id: Int)
}

enum DeskError {
  Busy
}

type OrderDesk {
  open: Int
}

fn boot() -> OrderDesk
{
  OrderDesk(open: 0)
}

fn place(desk: OrderDesk, p: Int) -> Result<OrderDesk, DeskError>
{
  Result.ok(desk)
}

fn paid(desk: OrderDesk, id: Int) -> Result<OrderDesk, DeskError>
{
  Result.ok(desk)
}

law desk_ordered:
  for d: OrderDesk
  is_at_least(d.open, 0)

runloop orders
  on inbox(OrderMsg)
  capacity 8
  drain at_most(16)
  state OrderDesk
  init boot()
  ensures desk_ordered
  pin "orders.pin"
  with record: DbCapability
{
  when OrderMsg.Placed(p) -> place(desk, p)
  when OrderMsg.Paid(id) -> paid(desk, id)
}
`

func pinRecordBytes(t *testing.T, variants ...string) []byte {
	t.Helper()
	state := tracepin.StateDigest("test")
	events := make([]tracepin.Event, len(variants))
	for i, variant := range variants {
		events[i] = tracepin.Event{Index: i, Variant: variant, State: state}
	}
	data, err := tracepin.Encode(events, state)
	if err != nil {
		t.Fatalf("encode record: %v", err)
	}
	return data
}

func checkPinnedSource(t *testing.T, src string, records map[string][]byte) belayerr.List {
	t.Helper()
	p := check.LoadProjectWithOptions(
		[]check.Source{{Name: "orders.belay", Src: []byte(src)}},
		check.ProjectOptions{PinFS: records},
	)
	if len(p.Files) != 1 {
		t.Fatalf("files = %d, want 1", len(p.Files))
	}
	return p.Files[0].Errors
}

func findPinCode(errs belayerr.List, code belayerr.Code) *belayerr.Err {
	for _, e := range errs {
		if e.Code == code {
			return e
		}
	}
	return nil
}

func TestPinUnpinnedRefusal(t *testing.T) {
	src := strings.Replace(pinLoopSource, "  pin \"orders.pin\"\n", "", 1)
	errs := checkPinnedSource(t, src, nil)
	e := findPinCode(errs, belayerr.ERunloopUnpinned)
	if e == nil {
		t.Fatalf("errors = %v, want %s", errs, belayerr.ERunloopUnpinned)
	}
	joined := e.Msg + "\n" + strings.Join(e.Hints, "\n")
	for _, want := range []string{"orders", "pin", "belay pin --update"} {
		if !strings.Contains(joined, want) {
			t.Errorf("diagnostic does not name %q:\n%s", want, joined)
		}
	}
}

func TestPinMissingAndMalformedAreDistinguished(t *testing.T) {
	t.Run("missing", func(t *testing.T) {
		errs := checkPinnedSource(t, pinLoopSource, nil)
		e := findPinCode(errs, belayerr.EPinMalformed)
		if e == nil {
			t.Fatalf("errors = %v, want %s", errs, belayerr.EPinMalformed)
		}
		joined := e.Msg + "\n" + strings.Join(e.Hints, "\n")
		if !strings.Contains(joined, "does not exist") {
			t.Errorf("missing diagnostic does not distinguish absence:\n%s", joined)
		}
		if !strings.Contains(joined, "belay pin --update") {
			t.Errorf("missing diagnostic does not name the generator:\n%s", joined)
		}
		if strings.Contains(e.Msg, "malformed") {
			t.Errorf("missing record was reported as malformed: %s", e.Msg)
		}
	})

	t.Run("malformed", func(t *testing.T) {
		records := map[string][]byte{check.PinKey("orders.belay", "orders.pin"): []byte("not a record")}
		errs := checkPinnedSource(t, pinLoopSource, records)
		e := findPinCode(errs, belayerr.EPinMalformed)
		if e == nil {
			t.Fatalf("errors = %v, want %s", errs, belayerr.EPinMalformed)
		}
		if !strings.Contains(e.Msg, "malformed") {
			t.Errorf("corrupt record message = %q, want malformed", e.Msg)
		}
		if strings.Contains(e.Msg, "does not exist") {
			t.Errorf("corrupt record was reported as missing: %s", e.Msg)
		}
	})
}

func TestPinArmCoverageNamesUncoveredArm(t *testing.T) {
	records := map[string][]byte{
		check.PinKey("orders.belay", "orders.pin"): pinRecordBytes(t, "Placed"),
	}
	errs := checkPinnedSource(t, pinLoopSource, records)
	e := findPinCode(errs, belayerr.EPinArmUncovered)
	if e == nil {
		t.Fatalf("errors = %v, want %s", errs, belayerr.EPinArmUncovered)
	}
	joined := e.Msg + "\n" + strings.Join(e.Hints, "\n")
	if !strings.Contains(joined, "Paid") {
		t.Errorf("coverage diagnostic does not name the uncovered arm `Paid`:\n%s", joined)
	}
	if strings.Contains(joined, "Placed") && !strings.Contains(e.Msg, "Placed") {
		t.Errorf("coverage diagnostic names a covered arm:\n%s", joined)
	}
}

func TestPinEnsuresResolves(t *testing.T) {
	records := map[string][]byte{
		check.PinKey("orders.belay", "orders.pin"): pinRecordBytes(t, "Placed", "Paid"),
	}

	t.Run("declared law", func(t *testing.T) {
		errs := checkPinnedSource(t, pinLoopSource, records)
		if len(errs) != 0 {
			t.Fatalf("green pinned loop errors = %v, want none", errs)
		}
	})

	t.Run("undeclared law", func(t *testing.T) {
		src := strings.Replace(pinLoopSource, "  ensures desk_ordered\n", "  ensures not_a_law\n", 1)
		errs := checkPinnedSource(t, src, records)
		e := findPinCode(errs, belayerr.ERunloopHandler)
		if e == nil {
			t.Fatalf("errors = %v, want %s", errs, belayerr.ERunloopHandler)
		}
		joined := e.Msg + "\n" + strings.Join(e.Hints, "\n")
		if !strings.Contains(joined, "not_a_law") {
			t.Errorf("ensures diagnostic does not name the law:\n%s", joined)
		}
	})
}
