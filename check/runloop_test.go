package check_test

import (
	"strings"
	"testing"

	"github.com/belay-lang/belay/check"
	belayerr "github.com/belay-lang/belay/errors"
)

// runloopCollisionFixture declares one runloop shape twice: the same top-level
// name in the shared namespace. The support declarations keep prior passes
// green; the duplicate runloop is what IT5-1b's construct registration must
// expose to the checker's collision machinery.
const runloopCollisionFixture = `module orders exposing (boot)

enum OrderMsg {
  Placed(p: Int)
}

type OrderDesk {
  open: Int
}

fn boot() -> OrderDesk
{
  OrderDesk(open: 0)
}

fn open(p: Int) -> Int
{
  p
}

runloop orders
  on inbox(OrderMsg)
  capacity 8
  drain at_most(16)
  state OrderDesk
  init boot()
  with record: DbCapability
{
  when OrderMsg.Placed(p) -> open(p)
}

runloop orders
  on inbox(OrderMsg)
  capacity 8
  drain at_most(16)
  state OrderDesk
  init boot()
  with record: DbCapability
{
  when OrderMsg.Placed(p) -> open(p)
}
`

// TestRunloopNameCollision pins IT5-1b at the checker seam: a runloop is a
// top-level name, so a second declaration of that name is E_COLLISION naming
// both provenances (the duplicate site, and the first declaration's file:line:col
// in a hint).
func TestRunloopNameCollision(t *testing.T) {
	p := loadProject([]check.Source{{Name: "orders.belay", Src: []byte(runloopCollisionFixture)}})
	errs := errorsWithCode(p.AllErrors(), belayerr.ECollision)
	if len(errs) != 1 {
		t.Fatalf("E_COLLISION = %d, want 1 (all: %v)", len(errs), p.AllErrors())
	}
	e := errs[0]
	if !strings.Contains(e.Msg, "runloop `orders`") {
		t.Errorf("message = %q, want the runloop kind and name", e.Msg)
	}
	if e.Line != 32 || e.Col != 1 {
		t.Errorf("position = %d:%d, want 32:1 (the second runloop)", e.Line, e.Col)
	}
	joined := strings.Join(e.Hints, "\n")
	for _, want := range []string{"first declared as runloop `orders`", "orders.belay:21:1"} {
		if !strings.Contains(joined, want) {
			t.Errorf("hints missing %q:\n%s", want, joined)
		}
	}
}
