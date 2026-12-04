package check_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/belay-lang/belay/check"
	belayerr "github.com/belay-lang/belay/errors"
)

// eg1PureLoop is a loop whose handlers are pure over (state, event): no `with`
// clause is needed and none is declared.
const eg1PureLoop = `module orders exposing (boot, place)

enum OrderMsg {
  Placed(p: Int)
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

runloop orders
  on inbox(OrderMsg)
  capacity 8
  drain at_most(16)
  state OrderDesk
  init boot()
{
  when OrderMsg.Placed(p) -> place(desk, p)
}
`

// eg1CapabilityLoop adds a trailing capability parameter. The grant is required
// exactly because the handler references it.
const eg1CapabilityLoop = `module orders exposing (boot, place)

enum OrderMsg {
  Placed(p: Int)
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

fn place(desk: OrderDesk, p: Int, audit: AuditCapability) -> Result<OrderDesk, DeskError>
{
  Result.ok(desk)
}

runloop orders
  on inbox(OrderMsg)
  capacity 8
  drain at_most(16)
  state OrderDesk
  init boot()
%s{
  when OrderMsg.Placed(p) -> place(desk, p)
}
`

// eg1SelfEnqueueLoop references the loop's own handle. The LoopHandle grant is
// required exactly because the handler takes it.
const eg1SelfEnqueueLoop = `module orders exposing (boot, place)

enum OrderMsg {
  Placed(p: Int)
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

fn place(desk: OrderDesk, p: Int, h: LoopHandle<OrderMsg>) -> Result<OrderDesk, DeskError>
{
  Result.ok(desk)
}

runloop orders
  on inbox(OrderMsg)
  capacity 8
  drain at_most(16)
  state OrderDesk
  init boot()
%s{
  when OrderMsg.Placed(p) -> place(desk, p)
}
`

func TestEG1PureLoopNeedsNoWith(t *testing.T) {
	p := loadProject([]check.Source{{Name: "orders.belay", Src: []byte(eg1PureLoop)}})
	if errs := p.AllErrors(); len(errs) != 0 {
		t.Fatalf("pure loop errors = %v, want none", errs)
	}
}

func TestEG1ReferencedCapabilityIsRequired(t *testing.T) {
	p := loadProject([]check.Source{{Name: "orders.belay", Src: []byte(fmt.Sprintf(eg1CapabilityLoop, ""))}})
	errs := errorsWithCode(p.AllErrors(), belayerr.ERunloopCapabilityUndeclared)
	if len(errs) != 1 {
		t.Fatalf("E_RUNLOOP_CAPABILITY_UNDECLARED = %d, want 1 (all: %v)", len(errs), p.AllErrors())
	}
	e := errs[0]
	joined := e.Msg + "\n" + strings.Join(e.Hints, "\n")
	for _, want := range []string{"Placed", "place", "AuditCapability"} {
		if !strings.Contains(joined, want) {
			t.Errorf("diagnostic does not name %q:\n%s", want, joined)
		}
	}
}

func TestEG1DeclaredCapabilityGrantSatisfies(t *testing.T) {
	src := fmt.Sprintf(eg1CapabilityLoop, "  with audit: AuditCapability\n")
	p := loadProject([]check.Source{{Name: "orders.belay", Src: []byte(src)}})
	if errs := p.AllErrors(); len(errs) != 0 {
		t.Fatalf("declared-grant loop errors = %v, want none", errs)
	}
}

func TestEG1SelfEnqueueGrantIsRequired(t *testing.T) {
	p := loadProject([]check.Source{{Name: "orders.belay", Src: []byte(fmt.Sprintf(eg1SelfEnqueueLoop, ""))}})
	errs := errorsWithCode(p.AllErrors(), belayerr.ERunloopCapabilityUndeclared)
	if len(errs) != 1 {
		t.Fatalf("self-enqueue without grant = %v, want one E_RUNLOOP_CAPABILITY_UNDECLARED", p.AllErrors())
	}
	joined := errs[0].Msg + "\n" + strings.Join(errs[0].Hints, "\n")
	if !strings.Contains(joined, "LoopHandle") {
		t.Errorf("diagnostic does not name the LoopHandle authority:\n%s", joined)
	}
}

func TestEG1SelfEnqueueDeclaredGrantSatisfies(t *testing.T) {
	src := fmt.Sprintf(eg1SelfEnqueueLoop, "  with h: LoopHandle<OrderMsg>\n")
	p := loadProject([]check.Source{{Name: "orders.belay", Src: []byte(src)}})
	if errs := p.AllErrors(); len(errs) != 0 {
		t.Fatalf("self-enqueue with grant errors = %v, want none", errs)
	}
}
