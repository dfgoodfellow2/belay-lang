package check_test

import (
	"strings"
	"testing"

	"github.com/belay-lang/belay/check"
	belayerr "github.com/belay-lang/belay/errors"
)

// loopHandleProgram is the IT5-3a-iii green fixture: a runloop over OrderMsg
// and a route whose `h: LoopHandle<OrderMsg>` may enqueue exactly one message
// of that inbox type. `send` returns `Result<Unit, EnqueueError>`; the route
// and returns it. The handle's message type is the loop's inbox,
// so enqueue authority is declared (and only into the loop that consumes it).
const loopHandleProgram = `module orders exposing (boot, place)

enum OrderMsg {
  Placed(p: Int)
}

enum OtherMsg {
  Ignored
}

enum DeskError {
  Busy
}

enum EnqueueError {
  Full
  Stopped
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
  pin "test.pin"
  with record: DbCapability
{
  when OrderMsg.Placed(p) -> place(desk, p)
}

route POST /submit public_write (msg: OrderMsg, id: Int, h: LoopHandle<OrderMsg>) -> Result<Unit, EnqueueError>
  requires at_most(10, id)
{
  h.send(msg)
}
`

// TestLoopHandleSendGreen pins the positive control: a route parameter whose
// declared handle names the project's runloop inbox, and a `send` carrying one
// message of that type, produce no diagnostics at all. Without this a negative
// row could pass for the wrong reason (every LoopHandle refused).
func TestLoopHandleSendGreen(t *testing.T) {
	p := loadProject([]check.Source{{Name: "orders.belay", Src: []byte(loopHandleProgram)}})
	if errs := p.AllErrors(); len(errs) != 0 {
		t.Fatalf("green LoopHandle program errors = %v, want none", errs)
	}
}

// loopHandleMutated applies one exact substitution to the green fixture, so a
// row test changes only the shape it names and leaves the rest of the program
// (the runloop and its handlers) intact.
func loopHandleMutated(t *testing.T, old, new string) string {
	t.Helper()
	if !strings.Contains(loopHandleProgram, old) {
		t.Fatalf("fixture does not contain %q", old)
	}
	return strings.Replace(loopHandleProgram, old, new, 1)
}

// TestLoopHandleRows covers the three LoopHandle failures: a handle whose
// message type is a declared enum but not a runloop inbox (E_RUNLOOP_INBOX),
// and a `send` with the wrong arity or the wrong argument type (E_TYPE).
func TestLoopHandleRows(t *testing.T) {
	cases := []struct {
		name string
		src  string
		code belayerr.Code
		msg  string
	}{
		{
			// OtherMsg is a declared enum, so the failure is exactly the
			// inbox-shape mismatch: enqueue authority must name a loop.
			name: "message type is not a runloop inbox",
			src: loopHandleMutated(t,
				"(msg: OrderMsg, id: Int, h: LoopHandle<OrderMsg>)",
				"(msg: OtherMsg, id: Int, h: LoopHandle<OtherMsg>)"),
			code: belayerr.ERunloopInbox,
			msg:  "no runloop consumes `OtherMsg`",
		},
		{
			name: "send with too many arguments",
			src: loopHandleMutated(t,
				"  h.send(msg)",
				"  h.send(msg, msg)"),
			code: belayerr.EType,
			msg:  "2 argument(s)",
		},
		{
			name: "send with the wrong message type",
			src: loopHandleMutated(t,
				"  h.send(msg)",
				"  h.send(7)"),
			code: belayerr.EType,
			msg:  "want OrderMsg",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := loadProject([]check.Source{{Name: "orders.belay", Src: []byte(tc.src)}})
			errs := errorsWithCode(p.AllErrors(), tc.code)
			if len(errs) == 0 {
				t.Fatalf("%s = 0, want at least 1 (all: %v)", tc.code, p.AllErrors())
			}
			found := false
			for _, e := range errs {
				if strings.Contains(e.Msg, tc.msg) {
					found = true
					break
				}
			}
			if !found {
				t.Errorf("%s messages do not contain %q: %v", tc.code, tc.msg, errs)
			}
		})
	}
}
