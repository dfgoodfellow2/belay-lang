package construct

import "testing"

// runloopSource is the minimal construct fixture for IT5-1b: one runloop whose
// header names a declared inbox enum, state record, and init function, plus the
// handler its one arm cites. Prior passes (resolution, signatures) must stay
// green; the arm itself is inert until the checker rows land in IT5-1c.
const runloopSource = `module orders exposing (boot)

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
`

// TestConstructRunloopVisible pins IT5-1b's construct seam: a runloop is
// construct-visible, registered in Program.Runloops with module, name, and
// keyword provenance, and indexed in the shared top-level namespace. The arms
// block is a declaration body, so it must not desynchronize later bodies.
func TestConstructRunloopVisible(t *testing.T) {
	p := Construct([]Source{src("orders.belay", runloopSource)}, "demo")
	for _, f := range p.Files {
		if len(f.Errors) != 0 {
			t.Fatalf("construct errors in %s = %v, want none", f.Name, f.Errors)
		}
	}
	if len(p.Runloops) != 1 {
		t.Fatalf("runloops = %d, want 1", len(p.Runloops))
	}
	rl := p.Runloops[0]
	if rl.Name != "orders" {
		t.Errorf("name = %q, want orders", rl.Name)
	}
	if rl.File == nil || rl.File.Name != "orders.belay" {
		t.Errorf("file = %v, want orders.belay", rl.File)
	}
	if rl.Module == nil || rl.Module.Name != "orders" {
		t.Errorf("module = %v, want orders", rl.Module)
	}
	if rl.Line != 21 || rl.Col != 1 {
		t.Errorf("provenance = %d:%d, want 21:1 (the runloop keyword)", rl.Line, rl.Col)
	}
	if rl.Decl == nil {
		t.Fatal("runloop carries no parsed declaration")
	}
	if rl.Decl.Name != "orders" || len(rl.Decl.Arms) != 1 {
		t.Errorf("decl = %q with %d arms, want orders with 1", rl.Decl.Name, len(rl.Decl.Arms))
	}
	if kind := ModuleItems(p.Files[0].AST.Decls)["orders"]; kind != "runloop" {
		t.Errorf("ModuleItems kind = %q, want runloop", kind)
	}
}
