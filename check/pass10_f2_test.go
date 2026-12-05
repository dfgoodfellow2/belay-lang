package check_test

// Pass 10 F2 (P10-CO-1): NameCollision renders the "first declared as ..." hint
// with the FIRST declaration's kind, not the reporting (second) one. Cross-kind
// collisions must name the surface the agent should re-audit.

import (
	"strings"
	"testing"

	"github.com/belay-lang/belay/check"
)

func collisionHint(t *testing.T, src string) string {
	t.Helper()
	p := check.LoadProject([]check.Source{{Name: "c.belay", Src: []byte(src)}})
	for _, e := range p.AllErrors() {
		if e.Code == "E_COLLISION" {
			return strings.Join(e.Hints, "\n")
		}
	}
	t.Fatalf("no E_COLLISION in %v", p.AllErrors())
	return ""
}

// The runloop is declared first; the route (aliased `probe`) collides. The hint
// must name the runloop, the first declaration.
func TestCollisionHintFirstIsRunloop(t *testing.T) {
	src := `module c exposing ()
role Student
scope Student(id: Int) for Student

enum Msg {
  Tick
}

type St {
  n: Int
}

fn boot() -> St { St(n: 0) }

fn h(st: St) -> Result<St, St> { Result.ok(st) }

runloop probe
  on inbox(Msg)
  capacity 8
  drain at_most(16)
  state St
  init boot()
  pin "test.pin"
{
  when Msg.Tick() -> h(st)
}

route POST /probe public_write as probe -> Int { 0 }
`
	hint := collisionHint(t, src)
	if !strings.Contains(hint, "first declared as runloop `probe`") {
		t.Fatalf("hint = %q, want `first declared as runloop`", hint)
	}
	if strings.Contains(hint, "first declared as route") {
		t.Fatalf("hint = %q, still names the reporting kind", hint)
	}
}

// The foreign is declared first; the runloop collides. The hint must name the
// foreign.
func TestCollisionHintFirstIsForeign(t *testing.T) {
	src := `module c exposing ()

foreign probe
  (x: Int) -> Int

enum Msg {
  Tick
}

type St {
  n: Int
}

fn boot() -> St { St(n: 0) }

fn h(st: St) -> Result<St, St> { Result.ok(st) }

runloop probe
  on inbox(Msg)
  capacity 8
  drain at_most(16)
  state St
  init boot()
  pin "test.pin"
{
  when Msg.Tick() -> h(st)
}
`
	hint := collisionHint(t, src)
	if !strings.Contains(hint, "first declared as foreign `probe`") {
		t.Fatalf("hint = %q, want `first declared as foreign`", hint)
	}
}
