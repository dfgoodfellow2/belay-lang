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
  pin "test.pin"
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
  pin "test.pin"
  with record: DbCapability
{
  when OrderMsg.Placed(p) -> open(p)
}
`

// runloopGreenProgram is the IT5-1c green-loop fixture: a runloop with two
// variants, one arm each, a state record of durable values, a grant the demo
// world provides, and handlers returning `Result<state, _>`. Every check row
// passes, so this is the program the runtime doors must refuse (IT5-1d) and
// the baseline each row test mutates below.
const runloopGreenProgram = `module orders exposing (boot, place, paid)

role Student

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

fn paid(who: Principal<Student>, desk: OrderDesk, id: Int) -> Result<OrderDesk, DeskError>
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
  when OrderMsg.Paid(id) -> paid(desk, id)
}
`

// TestRunloopGreenProgram pins the fixture itself: a total arm set, matching
// handler signatures, and a durable state type produce no diagnostics at all.
// `paid` leads with `Principal<Student>` (IT-5 §11 per-event mint), so this is
// also the positive control for the handler row's principal offset and role
// receipt: a declared role is accepted with no diagnostic.
// Without this, a row test could pass for the wrong reason.
func TestRunloopGreenProgram(t *testing.T) {
	p := loadProject([]check.Source{{Name: "orders.belay", Src: []byte(runloopGreenProgram)}})
	if errs := p.AllErrors(); len(errs) != 0 {
		t.Fatalf("green runloop program errors = %v, want none", errs)
	}
}

// runloopMutated applies one exact substitution to the green fixture. Each row
// test names the unique fragment it changes, so the rest of the green program
// (and therefore the unrelated rows) stays intact.
func runloopMutated(t *testing.T, old, new string) string {
	t.Helper()
	if !strings.Contains(runloopGreenProgram, old) {
		t.Fatalf("fixture does not contain %q", old)
	}
	return strings.Replace(runloopGreenProgram, old, new, 1)
}

// TestRunloopRows covers every §2.1 row IT5-1c enforces: the checker gaps the
// batch report named. Each case mutates exactly one part of the green fixture
// and asserts the row's stable code.
func TestRunloopRows(t *testing.T) {
	cases := []struct {
		name string
		src  string
		code belayerr.Code
		msg  string
	}{
		{
			name: "unmatched variant",
			src: runloopMutated(t,
				"  when OrderMsg.Paid(id) -> paid(desk, id)\n", ""),
			code: belayerr.ERunloopUnmatched,
			msg:  "no arm for variant `Paid`",
		},
		{
			name: "duplicate arm",
			src: runloopMutated(t,
				"  when OrderMsg.Paid(id) -> paid(desk, id)",
				"  when OrderMsg.Placed(p) -> place(desk, p)"),
			code: belayerr.ERunloopDup,
			msg:  "more than one arm for variant `Placed`",
		},
		{
			name: "wildcard arm",
			src: runloopMutated(t,
				"  when OrderMsg.Paid(id) -> paid(desk, id)",
				"  when _() -> place(desk, p)"),
			code: belayerr.ERunloopWildcard,
			msg:  "is a wildcard",
		},
		{
			name: "handler arity mismatch",
			src: runloopMutated(t,
				"fn place(desk: OrderDesk, p: Int) -> Result<OrderDesk, DeskError>\n{\n  Result.ok(desk)\n}",
				"fn place(p: Int) -> Result<OrderDesk, DeskError>\n{\n  Result.ok(OrderDesk(open: p))\n}"),
			code: belayerr.ERunloopHandler,
			msg:  "arity",
		},
		{
			// The fn-decl principal check also emits E_TYPE for an undeclared
			// role, so this row negative asserts the ROW code specifically:
			// E_RUNLOOP_HANDLER with the role-receipt message. The pitfall is
			// real — asserting E_TYPE here would pass before the row ever runs.
			name: "principal role undeclared",
			src: runloopMutated(t,
				"fn paid(who: Principal<Student>, desk: OrderDesk, id: Int) -> Result<OrderDesk, DeskError>",
				"fn paid(who: Principal<Ghost>, desk: OrderDesk, id: Int) -> Result<OrderDesk, DeskError>"),
			code: belayerr.ERunloopHandler,
			msg:  "principal role `Ghost` is not declared",
		},
		{
			name: "handler return not Result",
			src: runloopMutated(t,
				"fn place(desk: OrderDesk, p: Int) -> Result<OrderDesk, DeskError>\n{\n  Result.ok(desk)\n}",
				"fn place(desk: OrderDesk, p: Int) -> Int\n{\n  p\n}"),
			code: belayerr.ERunloopStateType,
			msg:  "must return Result<OrderDesk, E>",
		},
		{
			name: "unknown state type",
			src: runloopMutated(t,
				"  state OrderDesk", "  state MissingDesk"),
			code: belayerr.ERunloopStateType,
			msg:  "is not a declared record/enum",
		},
		{
			name: "init return mismatch",
			src: runloopMutated(t,
				"fn boot() -> OrderDesk\n{\n  OrderDesk(open: 0)\n}",
				"fn boot() -> Int\n{\n  0\n}"),
			code: belayerr.ERunloopStateType,
			msg:  "must return the state `OrderDesk`",
		},
		{
			name: "unknown grant",
			src: runloopMutated(t,
				"with record: DbCapability", "with record: MissingCapability"),
			code: belayerr.ERunloopHandler,
			msg:  "undeclared authority `MissingCapability`",
		},
		{
			name: "zero capacity",
			src: runloopMutated(t,
				"capacity 8", "capacity 0"),
			code: belayerr.ERunloopInbox,
			msg:  "capacity must be a positive Int",
		},
		{
			name: "zero drain",
			src: runloopMutated(t,
				"drain at_most(16)", "drain at_most(0)"),
			code: belayerr.ERunloopDrain,
			msg:  "drain at_most must be a positive Int",
		},
		{
			name: "non-enum inbox",
			src: runloopMutated(t,
				"on inbox(OrderMsg)", "on inbox(OrderDesk)"),
			code: belayerr.ERunloopInbox,
			msg:  "is not a declared enum",
		},
		{
			name: "state authority",
			src: runloopMutated(t,
				"type OrderDesk {\n  open: Int\n}",
				"type OrderDesk {\n  owner: Principal<Student>,\n  open: Int\n}"),
			code: belayerr.ERunloopStateAuthority,
			msg:  "stores authority at `OrderDesk.owner`",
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
	if e.Line != 33 || e.Col != 1 {
		t.Errorf("position = %d:%d, want 33:1 (the second runloop)", e.Line, e.Col)
	}
	joined := strings.Join(e.Hints, "\n")
	for _, want := range []string{"first declared as runloop `orders`", "orders.belay:21:1"} {
		if !strings.Contains(joined, want) {
			t.Errorf("hints missing %q:\n%s", want, joined)
		}
	}
}
