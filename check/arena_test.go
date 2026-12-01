package check_test

import (
	"strings"
	"testing"

	"github.com/belay-lang/belay/check"
	belayerr "github.com/belay-lang/belay/errors"
)

// arenaCheck compiles one source as a project in the demo world and returns its
// diagnostics. It is the check-time half of the M-arc② fixtures.
func arenaCheck(t *testing.T, src string) belayerr.List {
	t.Helper()
	p := check.LoadProject([]check.Source{{Name: "arena.belay", Src: []byte(src)}})
	return p.AllErrors()
}

func wantCode(t *testing.T, errs belayerr.List, code belayerr.Code) {
	t.Helper()
	for _, e := range errs {
		if e.Code == code {
			return
		}
	}
	var got []string
	for _, e := range errs {
		got = append(got, string(e.Code))
	}
	t.Fatalf("want %s, got %v (%s)", code, got, errs.Error())
}

func wantClean(t *testing.T, errs belayerr.List) {
	t.Helper()
	if len(errs) != 0 {
		t.Fatalf("want a clean check, got %s", errs.Error())
	}
}

// The positive program: mint a region, copy a string in, copy out with an
// ordinary constructor, free, return the GC copy. This must check clean.
const arenaPositive = `
fn main(mem: ArenaCapability) -> String {
  let a: Arena = mem.new(4096)
  let doc: String = a.copy("hello")
  let out: String = doc ++ "!"
  a.free_region()
  out
}
`

func TestArenaPositiveChecksClean(t *testing.T) {
	wantClean(t, arenaCheck(t, arenaPositive))
}

func TestArenaEscapeOnReturn(t *testing.T) {
	src := `
fn main(mem: ArenaCapability) -> String {
  let a: Arena = mem.new(4096)
  let doc: String = a.copy("hello")
  doc
}
`
	wantCode(t, arenaCheck(t, src), belayerr.ERegionEscape)
}

func TestArenaEscapeOnField(t *testing.T) {
	src := `
type Cache {
  name: String
}

fn main(mem: ArenaCapability) -> Cache {
  let a: Arena = mem.new(4096)
  let s: String = a.copy("hi")
  Cache(name: s)
}
`
	wantCode(t, arenaCheck(t, src), belayerr.ERegionEscape)
}

func TestArenaContainerRefused(t *testing.T) {
	src := `
fn main(mem: ArenaCapability) -> Int {
  let a: Arena = mem.new(4096)
  let s: String = a.copy("hi")
  let xs: List<String> = [s]
  a.free_region()
  0
}
`
	wantCode(t, arenaCheck(t, src), belayerr.ERegionContainer)
}

func TestArenaQuotaLiteral(t *testing.T) {
	src := `
fn main(mem: ArenaCapability) -> Int {
  let a: Arena = mem.new(1024)
  let b: RegionBuf = a.alloc(2048)
  a.free_region()
  0
}
`
	wantCode(t, arenaCheck(t, src), belayerr.ERegionQuota)
}

// TestArenaAllocNonPositive pins P7-006: a negative or zero literal allocation
// is refused at check, before the runtime belt. `-1` is a UnaryExpr, so this
// also pins that intLiteralValue folds unary negation.
func TestArenaAllocNonPositive(t *testing.T) {
	for _, size := range []string{"-1", "0"} {
		src := `
fn main(mem: ArenaCapability) -> Int {
  let a: Arena = mem.new(4096)
  let b: RegionBuf = a.alloc(` + size + `)
  a.free_region()
  0
}
`
		wantCode(t, arenaCheck(t, src), belayerr.ERegionQuota)
	}
}

// TestArenaQuotaBelowFloor pins P7-006's sealed floor: the smallest viable
// region is 1 KiB, so a literal quota below it is E_REGION_QUOTA at check. The
// boundary (exactly 1024) is accepted.
func TestArenaQuotaBelowFloor(t *testing.T) {
	for _, quota := range []string{"0", "-1", "1023"} {
		src := `
fn main(mem: ArenaCapability) -> Int {
  let a: Arena = mem.new(` + quota + `)
  0
}
`
		wantCode(t, arenaCheck(t, src), belayerr.ERegionQuota)
	}
	ok := `
fn main(mem: ArenaCapability) -> Int {
  let a: Arena = mem.new(1024)
  0
}
`
	wantClean(t, arenaCheck(t, ok))
}

func TestArenaQuotaCeiling(t *testing.T) {
	src := `
fn main(mem: ArenaCapability) -> Int {
  let a: Arena = mem.new(100000000)
  0
}
`
	wantCode(t, arenaCheck(t, src), belayerr.ERegionQuota)
}

func TestArenaMaxAlloc(t *testing.T) {
	src := `
fn main(mem: ArenaCapability) -> Int {
  let a: Arena = mem.new(67108864)
  let b: RegionBuf = a.alloc(1048577)
  0
}
`
	wantCode(t, arenaCheck(t, src), belayerr.ERegionQuota)
}

func TestArenaDeadRead(t *testing.T) {
	src := `
fn main(mem: ArenaCapability, out: PrintCapability) -> Int {
  let a: Arena = mem.new(4096)
  let s: String = a.copy("hi")
  a.free_region()
  let _ = out.print(s)
  0
}
`
	// `out.print` is a capability method call; the dead read is reported by
	// checkSym before the argument is typed.
	wantCode(t, arenaCheck(t, src), belayerr.ERegionDead)
}

func TestArenaDoubleFree(t *testing.T) {
	src := `
fn main(mem: ArenaCapability) -> Int {
  let a: Arena = mem.new(4096)
  a.free_region()
  a.free_region()
  0
}
`
	wantCode(t, arenaCheck(t, src), belayerr.ERegionDead)
}

func TestArenaAllocAfterFree(t *testing.T) {
	src := `
fn main(mem: ArenaCapability) -> Int {
  let a: Arena = mem.new(4096)
  a.free_region()
  let b: RegionBuf = a.alloc(8)
  0
}
`
	wantCode(t, arenaCheck(t, src), belayerr.ERegionDead)
}

// TestArenaRegionContainerPositive pins M-arc④ phase (b): a monomorphic region
// container is built through the arena, holds same-region values, iterates, and
// dies wholesale with free_region.
func TestArenaRegionContainerPositive(t *testing.T) {
	src := `
fn main(mem: ArenaCapability, out: PrintCapability) -> Int {
  let a: Arena = mem.new(4096)
  let x: Int = a.copy(1)
  let y: Int = a.copy(2)
  let xs: List<Int> = a.list([x, y])
  let m: Map<String, Int> = a.map(["k": x])
  for v in xs { let _ = out.print(v.to_str()) }
  let total: Int = xs.sum() + m.len()
  a.free_region()
  total
}
`
	wantClean(t, arenaCheck(t, src))
}

// TestArenaRegionContainerCrossRefused proves the container is monomorphic: a
// value from region `a` cannot enter a container of region `b`, whether the
// argument is a literal or a whole region container.
func TestArenaRegionContainerCrossRefused(t *testing.T) {
	src := `
fn main(mem: ArenaCapability) -> Int {
  let a: Arena = mem.new(4096)
  let b: Arena = mem.new(4096)
  let x: Int = a.copy(1)
  let xs: List<Int> = a.list([x])
  let ys: List<Int> = b.list(xs)
  a.free_region()
  b.free_region()
  0
}
`
	wantCode(t, arenaCheck(t, src), belayerr.ERegionContainer)
}

// TestArenaRegionContainerElementEscape proves the binder inherits the
// container's region: a loop element cannot cross a call boundary.
func TestArenaRegionContainerElementEscape(t *testing.T) {
	src := `
fn takes(n: Int) -> Int { n }

fn main(mem: ArenaCapability) -> Int {
  let a: Arena = mem.new(4096)
  let x: Int = a.copy(1)
  let xs: List<Int> = a.list([x])
  for v in xs { let _ = takes(v) }
  a.free_region()
  0
}
`
	wantCode(t, arenaCheck(t, src), belayerr.ERegionEscape)
}

// TestArenaRegionContainerNeedsType proves `a.list`/`a.map` follow the
// collection-literal rule: the annotation supplies the element type, because a
// region container has no self-inferred type.
func TestArenaRegionContainerNeedsType(t *testing.T) {
	src := `
fn main(mem: ArenaCapability) -> Int {
  let a: Arena = mem.new(4096)
  let x: Int = a.copy(1)
  let xs = a.list([x])
  a.free_region()
  0
}
`
	wantCode(t, arenaCheck(t, src), belayerr.EType)
}

func hasArenaCode(errs belayerr.List, code belayerr.Code) bool {
	for _, e := range errs {
		if e.Code == code {
			return true
		}
	}
	return false
}

func codesOf(errs belayerr.List) []string {
	out := make([]string, len(errs))
	for i, e := range errs {
		out[i] = string(e.Code)
	}
	return out
}

// TestArenaFreeThenCopyOutIsNotDead proves the allowed direction: copying out
// with an ordinary constructor before the free leaves a GC value that is legal
// to return.
func TestArenaFreeThenCopyOutIsNotDead(t *testing.T) {
	src := `
fn main(mem: ArenaCapability) -> String {
  let a: Arena = mem.new(4096)
  let s: String = a.copy("hi")
  let out: String = s ++ "!"
  a.free_region()
  out
}
`
	errs := arenaCheck(t, src)
	for _, e := range errs {
		if strings.Contains(string(e.Code), "REGION") {
			t.Fatalf("unexpected region diagnostic on the copy-out positive: %s", errs.Error())
		}
	}
}
