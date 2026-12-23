package interp

import (
	"strings"
	"testing"

	belayerr "github.com/belay-lang/belay/errors"
	"github.com/belay-lang/belay/syntax"
)

// loadInWorld parses and loads one program targeting a world.
func loadInWorld(t *testing.T, src, world string) *Program {
	t.Helper()
	f, err := syntax.Parse("test.belay", []byte(src))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	prog, lerr := LoadInWorld([]byte(src), f, world)
	if lerr != nil {
		t.Fatalf("load: %v", lerr)
	}
	return prog
}

// TestDemoWorldTables pins the declared tables the runtime dispatches on: the
// demo world provides the read-only ScratchDb, and `DbRead` resolves to the db
// family through the declaration, not through its spelling.
func TestDemoWorldTables(t *testing.T) {
	prog := loadInWorld(t, `fn main(db: DbRead) -> Int
{
  db.count()
}
`, "demo")
	if prog.World != "demo" {
		t.Errorf("world = %q, want demo", prog.World)
	}
	if got := prog.Capabilities["DbCapability"]; len(got) != 1 || got[0] != "DbRead" {
		t.Errorf("demo DbCapability = %v, want the read-only narrowing", got)
	}
	if _, hasNet := prog.Capabilities["NetCapability"]; hasNet {
		t.Error("demo must not provide NetCapability")
	}
	if got := prog.Kinds["DbRead"]; got != "db" {
		t.Errorf("Kinds[DbRead] = %q, want db", got)
	}
	if got := prog.Kinds["DbCapability"]; got != "db" {
		t.Errorf("Kinds[DbCapability] = %q, want db", got)
	}
	for _, want := range []string{"count", "row", "rows"} {
		found := false
		for _, m := range prog.Methods["DbCapability"] {
			if m == want {
				found = true
			}
		}
		if !found {
			t.Errorf("DbCapability methods %v missing %q", prog.Methods["DbCapability"], want)
		}
	}
}

// TestInterfaceEntryPointRuns pins the interface-typed entry point: `db: DbRead`
// binds to the demo capability that provides DbRead.
func TestInterfaceEntryPointRuns(t *testing.T) {
	res := runSource(t, `rows Students {
  name: String
  value: Int
}

fn main(db: DbRead) -> Int
{
  db.count()
}`, 1, Options{})
	if res.err != nil {
		t.Fatalf("run: %v", res.err)
	}
	if got := Render(res.val); got != "10" {
		t.Errorf("value = %q, want 10", got)
	}
}

// TestVerifyWorldConforms pins the conformance claim: every method the demo
// world's declared interfaces require exists in the gym family that backs it.
func TestVerifyWorldConforms(t *testing.T) {
	prog := loadInWorld(t, `fn main(db: DbCapability) -> Int
{
  db.count()
}
`, "demo")
	g := NewGym(1, nil)
	if err := g.VerifyWorld(prog); err != nil {
		t.Fatalf("demo conformance: %v", err)
	}

	// A declared method the runtime lacks is a conformance failure, not a
	// surprise at the first call.
	prog.Methods["DbCapability"] = append(prog.Methods["DbCapability"], "publish")
	err := g.VerifyWorld(prog)
	if err == nil {
		t.Fatal("want an E_WORLD conformance failure")
	}
	if err.Code != belayerr.EWorld {
		t.Errorf("code = %s, want %s", err.Code, belayerr.EWorld)
	}
	if !strings.Contains(err.Msg, "publish") || !strings.Contains(err.Msg, "demo") {
		t.Errorf("message = %q, want the method and world named", err.Msg)
	}
}

// TestWorldNarrowedMethodGate pins the declared-set gate directly: a world's
// provided interface set narrows a capability even when the backing family has
// a wider surface.
func TestWorldNarrowedMethodGate(t *testing.T) {
	g := NewGym(1, nil)
	g.SetCapabilityTables(
		map[string][]string{"FsCapability": {"FsRead"}},
		map[string]string{"FsCapability": "fs"},
		map[string][]string{"FsCapability": {"read", "exists"}},
		nil,
	)
	cv, ok := g.CapabilityFor(capType("FsCapability"), "fs").(CapValue)
	if !ok || cv.Cap == nil {
		t.Fatal("no capability handle")
	}
	_, err := cv.Cap.Call(nil, "write", []Value{StringValue("/x"), StringValue("y")}, 1, 1)
	if err == nil {
		t.Fatal("want the narrowed-set refusal")
	}
	// The family HAS write, so this refusal comes from the declared set, not
	// from an unknown-method error.
	if !strings.Contains(err.Msg, "does not provide `write`") || !strings.Contains(err.Msg, "demo") {
		t.Fatalf("message = %q, want the narrowed-set diagnostic", err.Msg)
	}
	// A provided method still works.
	if _, err := cv.Cap.Call(nil, "exists", []Value{StringValue("/x")}, 1, 1); err != nil {
		t.Fatalf("provided method exists failed: %v", err)
	}
}

// TestProjectWorldTables pins a project-declared world: its provided set comes
// from the world declaration, and the declared interface resolves to its family.
func TestProjectWorldTables(t *testing.T) {
	prog := loadInWorld(t, `world staging {
  capability FsCapability: FsRead
}

fn main(fs: FsRead) -> Bool
{
  fs.exists("/x")
}
`, "staging")
	if got := prog.Capabilities["FsCapability"]; len(got) != 1 || got[0] != "FsRead" {
		t.Errorf("staging FsCapability = %v, want [FsRead]", got)
	}
	if got := prog.Kinds["FsRead"]; got != "fs" {
		t.Errorf("Kinds[FsRead] = %q, want fs", got)
	}
	// staging narrows fs to read; write is not in its method set.
	for _, m := range prog.Methods["FsCapability"] {
		if m == "write" {
			t.Errorf("staging should not provide write: %v", prog.Methods["FsCapability"])
		}
	}
}
