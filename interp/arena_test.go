package interp

import (
	"strings"
	"testing"

	belayerr "github.com/belay-lang/belay/errors"
)

// These tests exercise the interpreter's region registry directly (runSource
// does not run the checker), so they pin the runtime belt: quota refusal, loud
// double free, allocation after free, a dead value read, copy survival, and
// determinism. The check-time escape rules live in check/arena_test.go.

func TestArenaAllocCopyFreeGreen(t *testing.T) {
	src := `
fn main(mem: ArenaCapability) -> String {
  let a: Arena = mem.new(4096)
  let buf: RegionBuf = a.alloc(16)
  let doc: String = a.copy("hello")
  let out: String = doc ++ "!"
  a.free_region()
  out
}
`
	res := runSource(t, src, 1, Options{})
	if res.err != nil {
		t.Fatalf("run: %v", res.err)
	}
	if got, want := Render(res.val), `"hello!"`; got != want {
		t.Fatalf("value = %s, want %s", got, want)
	}
	if !strings.Contains(res.out, "region: arena_new quota 4096 bytes") {
		t.Fatalf("stdout = %q, want the region preamble line", res.out)
	}
	if !strings.Contains(res.out, "id 1") {
		t.Fatalf("stdout = %q, want the region id", res.out)
	}
}

func TestArenaQuotaRuntime(t *testing.T) {
	src := `
fn main(mem: ArenaCapability) -> Int {
  let a: Arena = mem.new(1024)
  let buf: RegionBuf = a.alloc(2048)
  0
}
`
	res := runSource(t, src, 1, Options{})
	if res.err == nil || res.err.Code != belayerr.ERegionQuota {
		t.Fatalf("err = %v, want E_REGION_QUOTA", res.err)
	}
}

// TestArenaQuotaBelowFloorRuntime pins P7-006's runtime half: a quota below the
// sealed 1 KiB floor is E_REGION_QUOTA even when it reaches the registry
// symbolically (the check-time fold covers literals; this is the belt).
func TestArenaQuotaBelowFloorRuntime(t *testing.T) {
	src := `
fn main(mem: ArenaCapability) -> Int {
  let a: Arena = mem.new(512)
  0
}
`
	res := runSource(t, src, 1, Options{})
	if res.err == nil || res.err.Code != belayerr.ERegionQuota {
		t.Fatalf("err = %v, want E_REGION_QUOTA", res.err)
	}
	if !strings.Contains(res.err.Msg, "floor") {
		t.Fatalf("msg = %q, want the floor wording", res.err.Msg)
	}
}

func TestArenaMaxAllocRuntime(t *testing.T) {
	src := `
fn main(mem: ArenaCapability) -> Int {
  let a: Arena = mem.new(67108864)
  let buf: RegionBuf = a.alloc(1048577)
  0
}
`
	res := runSource(t, src, 1, Options{})
	if res.err == nil || res.err.Code != belayerr.ERegionQuota {
		t.Fatalf("err = %v, want E_REGION_QUOTA", res.err)
	}
}

func TestArenaDoubleFreeRuntime(t *testing.T) {
	src := `
fn main(mem: ArenaCapability) -> Int {
  let a: Arena = mem.new(4096)
  a.free_region()
  a.free_region()
  0
}
`
	res := runSource(t, src, 1, Options{})
	if res.err == nil || res.err.Code != belayerr.ERegionDead {
		t.Fatalf("err = %v, want E_REGION_DEAD", res.err)
	}
	if !strings.Contains(res.err.Msg, "double free") {
		t.Fatalf("msg = %q, want the double-free wording", res.err.Msg)
	}
}

func TestArenaAllocAfterFreeRuntime(t *testing.T) {
	src := `
fn main(mem: ArenaCapability) -> Int {
  let a: Arena = mem.new(4096)
  a.free_region()
  let buf: RegionBuf = a.alloc(8)
  0
}
`
	res := runSource(t, src, 1, Options{})
	if res.err == nil || res.err.Code != belayerr.ERegionDead {
		t.Fatalf("err = %v, want E_REGION_DEAD", res.err)
	}
}

func TestArenaReadAfterFreeRuntime(t *testing.T) {
	// The checker refuses this statically; runSource skips the checker, so the
	// registry belt is what makes the read loud here.
	src := `
fn main(mem: ArenaCapability) -> String {
  let a: Arena = mem.new(4096)
  let s: String = a.copy("hi")
  a.free_region()
  s
}
`
	res := runSource(t, src, 1, Options{})
	if res.err == nil || res.err.Code != belayerr.ERegionDead {
		t.Fatalf("err = %v, want E_REGION_DEAD", res.err)
	}
}

// TestArenaCopySurvival proves M1's copy-on-boundary invariant at the arena
// level: a value copied out with an ordinary constructor before the free is a
// fresh GC value, so it survives `free_region`.
func TestArenaCopySurvival(t *testing.T) {
	src := `
fn main(mem: ArenaCapability) -> String {
  let a: Arena = mem.new(4096)
  let doc: String = a.copy("hello")
  let out: String = doc ++ " world"
  a.free_region()
  out
}
`
	res := runSource(t, src, 1, Options{})
	if res.err != nil {
		t.Fatalf("run: %v", res.err)
	}
	if got, want := Render(res.val), `"hello world"`; got != want {
		t.Fatalf("value = %s, want %s (the GC copy must survive free_region)", got, want)
	}
}

// TestArenaRegionContainerBuildIterateFree proves M-arc④ phase (b) at the
// runtime: a container built through the arena holds same-region values, can be
// iterated, and dies wholesale when the region is freed.
func TestArenaRegionContainerBuildIterateFree(t *testing.T) {
	src := `
fn main(mem: ArenaCapability, out: PrintCapability) -> Int {
  let a: Arena = mem.new(4096)
  let x: Int = a.copy(1)
  let y: Int = a.copy(2)
  let xs: List<Int> = a.list([x, y])
  let m: Map<String, Int> = a.map(["k": x])
  for v in xs { let _ = out.print(v) }
  let total: Int = xs.sum() + m.len()
  a.free_region()
  total
}
`
	res := runSource(t, src, 1, Options{})
	if res.err != nil {
		t.Fatalf("run: %v", res.err)
	}
	if got, want := Render(res.val), "4"; got != want {
		t.Fatalf("value = %s, want %s (sum 3 + map len 1)", got, want)
	}
	if !strings.Contains(res.out, "1\n2\n") {
		t.Fatalf("stdout = %q, want the iterated elements", res.out)
	}
	if !strings.Contains(res.out, "region: arena_new quota 4096 bytes") {
		t.Fatalf("stdout = %q, want the region preamble", res.out)
	}
}

// TestArenaContainerElemCrossRefused pins the runtime belt at its actual seam.
// A cross-region *program* is refused by the CHECKER (E_REGION_CONTAINER), not
// the runtime: phase (c) deep tags are out of scope, so a region element is
// unwrapped by the evaluator's symbol reads before a container construction
// sees it. `containerElem` still refuses a RegionValue from a different region
// if one reaches it, and unwraps a same-region value for storage.
func TestArenaContainerElemCrossRefused(t *testing.T) {
	r := &region{id: 1}
	if _, err := containerElem(r, RegionValue{ID: 2, Inner: IntValue(1)}, 1, 1); err == nil || err.Code != belayerr.ERegionContainer {
		t.Fatalf("cross-region element err = %v, want E_REGION_CONTAINER", err)
	}
	v, err := containerElem(r, RegionValue{ID: 1, Inner: IntValue(9)}, 1, 1)
	if err != nil {
		t.Fatalf("same-region element: %v", err)
	}
	if got := Render(v); got != "9" {
		t.Fatalf("same-region element = %s, want 9", got)
	}
}

// TestArenaRegionContainerReadAfterFree proves the container's death is
// wholesale: after free_region the registry makes any read a loud E_REGION_DEAD.
func TestArenaRegionContainerReadAfterFree(t *testing.T) {
	src := `
fn main(mem: ArenaCapability) -> Int {
  let a: Arena = mem.new(4096)
  let x: Int = a.copy(1)
  let xs: List<Int> = a.list([x])
  a.free_region()
  xs.len()
}
`
	res := runSource(t, src, 1, Options{})
	if res.err == nil || res.err.Code != belayerr.ERegionDead {
		t.Fatalf("err = %v, want E_REGION_DEAD", res.err)
	}
}

// TestArenaRegionContainerDeterminism runs the container program twice with the
// same seed: value, output, and fuel must be identical.
func TestArenaRegionContainerDeterminism(t *testing.T) {
	src := `
fn main(mem: ArenaCapability, out: PrintCapability) -> Int {
  let a: Arena = mem.new(4096)
  let x: Int = a.copy(1)
  let y: Int = a.copy(2)
  let xs: List<Int> = a.list([x, y])
  for v in xs { let _ = out.print(v) }
  let total: Int = xs.sum()
  a.free_region()
  total
}
`
	first := runSource(t, src, 7, Options{})
	second := runSource(t, src, 7, Options{})
	if first.err != nil || second.err != nil {
		t.Fatalf("run errors: %v / %v", first.err, second.err)
	}
	if Render(first.val) != Render(second.val) {
		t.Fatalf("values differ: %s vs %s", Render(first.val), Render(second.val))
	}
	if first.out != second.out {
		t.Fatalf("stdout differs:\n%s\n---\n%s", first.out, second.out)
	}
	if first.steps != second.steps {
		t.Fatalf("fuel differs: %d vs %d", first.steps, second.steps)
	}
}

// TestArenaDeterminism runs the same program twice with the same seed and
// requires identical values and identical stdout (the region id and preamble
// are per-run deterministic).
func TestArenaDeterminism(t *testing.T) {
	src := `
fn main(mem: ArenaCapability) -> String {
  let a: Arena = mem.new(4096)
  let s: String = a.copy("x")
  let out: String = s ++ "y"
  a.free_region()
  out
}
`
	first := runSource(t, src, 7, Options{})
	second := runSource(t, src, 7, Options{})
	if first.err != nil || second.err != nil {
		t.Fatalf("run errors: %v / %v", first.err, second.err)
	}
	if Render(first.val) != Render(second.val) {
		t.Fatalf("values differ across runs: %s vs %s", Render(first.val), Render(second.val))
	}
	if first.out != second.out {
		t.Fatalf("stdout differs across runs:\n%s\n---\n%s", first.out, second.out)
	}
	if first.steps != second.steps {
		t.Fatalf("fuel differs across runs: %d vs %d", first.steps, second.steps)
	}
}
