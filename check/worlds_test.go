package check_test

import (
	"strings"
	"testing"

	"github.com/belay-lang/belay/check"
	belayerr "github.com/belay-lang/belay/errors"
)

// worldProject loads inline sources targeting one world.
func worldProject(world string, srcs ...string) *check.Project {
	sources := make([]check.Source, 0, len(srcs))
	for i, src := range srcs {
		sources = append(sources, check.Source{Name: "f" + string(rune('a'+i)) + ".belay", Src: []byte(src)})
	}
	return check.LoadProjectInWorld(sources, world)
}

const apsisWorld = `world apsis {
  capability DbCapability: DbRead, DbWrite
  capability NetCapability: NetSend
  capability PrintCapability: Print
}
`

func TestWorldRegistration(t *testing.T) {
	p := worldProject("apsis", apsisWorld+`
fn main(net: NetCapability) -> Int
{
  0
}
`)
	if errs := p.AllErrors(); len(errs) != 0 {
		t.Fatalf("world registration errors = %v, want none", errs)
	}
	if p.World != "apsis" {
		t.Errorf("project world = %q, want apsis", p.World)
	}
	if got := p.Worlds.Provided("apsis"); len(got) != 3 {
		t.Errorf("provided = %v, want three capabilities", got)
	}
}

// TestWorldDeploymentTier pins the TR-5 declaration: the world carries its
// operator-owned data tier, and an unknown value is E_DEPLOYMENT (a
// declaration defect), never a silent local default.
func TestWorldDeploymentTier(t *testing.T) {
	src := `world apsis {
  deployment: shared
}

fn main() -> Int
{
  7
}
`
	p := worldProject("apsis", src)
	if errs := p.AllErrors(); len(errs) != 0 {
		t.Fatalf("deployment declaration errors = %v, want none", errs)
	}
	info, ok := p.Worlds.Get("apsis")
	if !ok || info.Deployment != "shared" {
		t.Fatalf("world info = %#v, want deployment shared", info)
	}

	bad := strings.Replace(src, "deployment: shared", "deployment: staging", 1)
	errs := requireCode(t, worldProject("apsis", bad).AllErrors(), belayerr.EDeployment, 1)
	if !strings.Contains(strings.Join(errs[0].Hints, "\n"), "local, ci, shared") {
		t.Fatalf("hints = %v, want the declared tier set", errs[0].Hints)
	}
}

// provides the read-only ScratchDb and no network.
func TestWorldDemoIsDefault(t *testing.T) {
	if errs := worldProject("demo", `role Student

fn main(p: Principal<Student>, db: DbCapability) -> Int
{
  db.count_for(p)
}
`).AllErrors(); len(errs) != 0 {
		t.Fatalf("demo db errors = %v, want none", errs)
	}

	p := worldProject("demo", `fn main(net: NetCapability) -> Int
{
  0
}
`)
	errs := requireCode(t, p.AllErrors(), belayerr.EWorld, 1)
	joined := errs[0].Msg + "\n" + strings.Join(errs[0].Hints, "\n")
	for _, want := range []string{"NetCapability", "demo", "DbCapability"} {
		if !strings.Contains(joined, want) {
			t.Errorf("diagnostic missing %q:\n%s", want, joined)
		}
	}

	// The same source is clean under the production profile.
	if errs := worldProject("apsis", apsisWorld+`fn main(net: NetCapability) -> Int
{
  0
}
`).AllErrors(); len(errs) != 0 {
		t.Fatalf("apsis net errors = %v, want none", errs)
	}
}

// TestOrderedIsValueNotAuthority pins M24's split: Ordered is a Base
// VALUE-TYPE interface, so an Ordered-typed parameter is an ordinary value,
// not capability authority — the demo world neither provides nor governs it.
// A capability-typed parameter stays world-governed (E_WORLD when absent).
func TestOrderedIsValueNotAuthority(t *testing.T) {
	if errs := worldProject("demo", `fn main(x: Ordered) -> Int
{
  0
}
`).AllErrors(); len(errs) != 0 {
		t.Fatalf("Ordered parameter errors = %v, want none (Ordered is not authority)", errs)
	}

	p := worldProject("demo", `fn main(net: NetCapability) -> Int
{
  0
}
`)
	requireCode(t, p.AllErrors(), belayerr.EWorld, 1)
}

// TestWorldMissingDeclaredCapability pins that a declared capability the world
// does not provide is refused, while an UNDECLARED head is the legacy boundary
// and is not governed by worlds.
func TestWorldMissingDeclaredCapability(t *testing.T) {
	p := worldProject("demo", `capability Vault: DbRead

fn open(v: Vault) -> Int
{
  v.count()
}
`)
	errs := requireCode(t, p.AllErrors(), belayerr.EWorld, 1)
	if !strings.Contains(errs[0].Msg, "Vault") {
		t.Errorf("message = %q, want the missing capability named", errs[0].Msg)
	}

	// M26: an undeclared capability head is no longer a world-exempt legacy
	// boundary; it is a declaration-time E_UNKNOWN_TYPE.
	legacy := worldProject("demo", `fn open(v: AuthCapability) -> Int
{
  0
}
`)
	if errs := errorsWithCode(legacy.AllErrors(), belayerr.EUnknownType); len(errs) == 0 {
		t.Fatalf("undeclared capability head: want E_UNKNOWN_TYPE, got %v", legacy.AllErrors())
	}
}

// TestWorldInterfaceClosure pins interface-typed parameters: the world's union
// closure must include the interface the parameter asks for.
func TestWorldInterfaceClosure(t *testing.T) {
	if errs := worldProject("demo", `role Student

fn main(p: Principal<Student>, db: DbRead) -> Int
{
  db.count_for(p)
}
`).AllErrors(); len(errs) != 0 {
		t.Fatalf("DbRead in demo errors = %v, want none", errs)
	}

	p := worldProject("demo", `fn main(send: NetSend) -> Int
{
  0
}
`)
	errs := requireCode(t, p.AllErrors(), belayerr.EWorld, 1)
	if !strings.Contains(errs[0].Msg, "NetSend") {
		t.Errorf("message = %q, want the missing interface named", errs[0].Msg)
	}
}

func TestWorldReservedAndDuplicate(t *testing.T) {
	reserved := worldProject("demo", `world demo {
  capability DbCapability: DbRead
}
`)
	errs := requireCode(t, reserved.AllErrors(), belayerr.ECollision, 1)
	if !strings.Contains(errs[0].Msg, "reserved Base name") {
		t.Errorf("message = %q, want the reservation", errs[0].Msg)
	}

	dup := worldProject("x", `world staging {
  capability DbCapability: DbRead
}

world staging {
  capability FsCapability: FsRead
}
`)
	errs = requireCode(t, dup.AllErrors(), belayerr.ECollision, 1)
	if !strings.Contains(errs[0].Msg, "world `staging`") {
		t.Errorf("message = %q, want the duplicate world", errs[0].Msg)
	}
}

func TestWorldWideningRejected(t *testing.T) {
	p := worldProject("careless", `world careless {
  capability DbCapability: DbRead, DbWrite, NetSend
}
`)
	errs := requireCode(t, p.AllErrors(), belayerr.EWorld, 1)
	joined := errs[0].Msg + "\n" + strings.Join(errs[0].Hints, "\n")
	for _, want := range []string{"widens", "NetSend", "DbRead, DbWrite"} {
		if !strings.Contains(joined, want) {
			t.Errorf("diagnostic missing %q:\n%s", want, joined)
		}
	}
}

// TestWorldNarrowingByClosure pins structural narrowing: a world may provide
// a SUB-interface of a capability's declared set. `DbRead` is inside
// `DbWrite`'s closure (DbWrite extends DbRead), so `Store: DbWrite` narrowed
// to `Store: DbRead` is legal even though the names differ. A genuine
// widening (or an unrelated interface) is still E_WORLD.
func TestWorldNarrowingByClosure(t *testing.T) {
	p := worldProject("narrow", `capability Store: DbWrite

world narrow {
  capability Store: DbRead
}
`)
	if errs := p.AllErrors(); len(errs) != 0 {
		t.Fatalf("subinterface narrowing errors = %v, want none", errs)
	}

	widening := worldProject("wide", `capability Store: DbRead

world wide {
  capability Store: DbWrite
}
`)
	errs := requireCode(t, widening.AllErrors(), belayerr.EWorld, 1)
	joined := errs[0].Msg + "\n" + strings.Join(errs[0].Hints, "\n")
	if !strings.Contains(joined, "widens") || !strings.Contains(joined, "DbWrite") {
		t.Errorf("widening diagnostic missing DbWrite:\n%s", joined)
	}

	unrelated := worldProject("odd", `capability Store: DbRead

world odd {
  capability Store: FsRead
}
`)
	requireCode(t, unrelated.AllErrors(), belayerr.EWorld, 1)
}

func TestWorldUnknownInterface(t *testing.T) {
	p := worldProject("broken", `world broken {
  capability DbCapability: NotAnInterface
}
`)
	requireCode(t, p.AllErrors(), belayerr.EInterface, 1)
	// The unknown interface is reported once; widening must not repeat it.
	requireCode(t, p.AllErrors(), belayerr.EWorld, 0)
}

func TestWorldUnknownSelection(t *testing.T) {
	p := worldProject("nowhere", `fn main() -> Int
{
  0
}
`)
	errs := requireCode(t, p.AllErrors(), belayerr.EWorld, 1)
	joined := errs[0].Msg + "\n" + strings.Join(errs[0].Hints, "\n")
	if !strings.Contains(joined, "unknown world `nowhere`") || !strings.Contains(joined, "demo") {
		t.Errorf("diagnostic = %q / %v, want the unknown world and the declared list", errs[0].Msg, errs[0].Hints)
	}
}
