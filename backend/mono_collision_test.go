package backend

import (
	"strings"
	"testing"

	"github.com/belay-lang/belay/check"
	"github.com/belay-lang/belay/interp"
)

// The program shape from finding C-P3-1: a record whose name folds to the
// same sanitized fragment as a generic enum applied to Int, and a generic
// instantiated at both. Before the fix, both instantiations of `same`
// emitted the one C symbol `fn_same__A_Int` and the program failed to build
// with E_BUILD-1: redefinition — check-green, build-red.
const monoCollisionSrc = `module monocollide exposing ()
type A_Int { n: Int }
enum A<T> { wrap(v: T) }
fn same<T>(x: T) -> T { x }
fn wrapInt(v: Int) -> A<Int> { A.wrap(v) }
fn main() -> Int {
  let r: A_Int = same(A_Int(n: 1))
  let e: A<Int> = same(wrapInt(2))
  1
}
`

// TestMonomorphNameCollisionDistinct pins the fix: the record `A_Int` and the
// application `A<Int>` are distinct type texts, so the two instantiations of
// `same` must plan two distinct C names even though both sanitize to the
// fragment `A_Int`.
func TestMonomorphNameCollisionDistinct(t *testing.T) {
	names := planMonoCollisionNames(t)
	if len(names) != 2 {
		t.Fatalf("planned copies for `same` = %d, want 2 (one per distinct type text)", len(names))
	}
	if names[0] == names[1] {
		t.Fatalf("both instantiations collapsed onto one C symbol %q (the C-P3-1 collision)", names[0])
	}
	for _, n := range names {
		if !strings.HasPrefix(n, "fn_same__") {
			t.Errorf("copy name %q does not start with fn_same__", n)
		}
	}
	// The record's fragment is a plain identifier, so it stays identity:
	// one of the two names is the untouched `fn_same__A_Int`.
	if names[0] != "fn_same__A_Int" && names[1] != "fn_same__A_Int" {
		t.Errorf("no copy keeps the plain-identifier fragment: %v", names)
	}
}

// TestMonomorphNameCollisionBuildsAndRuns is the behavioral half of the pin:
// the check-green, build-red program from the finding must now build through
// the real build path, and each instantiation must return its own argument
// shape — the record instance carries the record, the enum instance carries
// the enum wrapper.
func TestMonomorphNameCollisionBuildsAndRuns(t *testing.T) {
	src := `module monocollide exposing ()
type A_Int { n: Int }
enum A<T> { wrap(v: T) }
fn same<T>(x: T) -> T { x }
fn wrapInt(v: Int) -> A<Int> { A.wrap(v) }
fn rectag(x: A_Int) -> Int { x.n }
fn main(out: PrintCapability) -> Int {
  let r: A_Int = same(A_Int(n: 7))
  let e: A<Int> = same(wrapInt(11))
  let rn = rectag(r)
  let _ = out.print("r=")
  let _ = out.print(rn)
  dispatch e on A {
    when wrap(v) {
      let _ = out.print(" e=")
      let _ = out.print(v)
    }
  }
  0
}
`
	got := runCompiled(t, src, 1)
	want := "r=\n7\n e=\n11\n0\n"
	if got != want {
		t.Fatalf("compiled output = %q, want %q", got, want)
	}
	if ri := runInterpreted(t, src, 1); ri != got {
		t.Fatalf("divergence:\n--- interpreted ---\n%s\n--- compiled ---\n%s", ri, got)
	}
}

// TestMonoTypeIdentPlainStable asserts the byte-stability half of the design:
// pure identifiers pass through unchanged, so the differential corpus pins
// (`fn_same__Int(`, `fn_same__String(`) do not drift.
func TestMonoTypeIdentPlainStable(t *testing.T) {
	for _, s := range []string{"Int", "String", "Bool", "A_Int", "School"} {
		if got := monoTypeIdent(s); got != s {
			t.Errorf("monoTypeIdent(%q) = %q, want identity", s, got)
		}
	}
}

// TestMonoTypeIdentDeterministic asserts same input -> same fragment, twice,
// and that the discriminated fragments for distinct applications differ.
func TestMonoTypeIdentDeterministic(t *testing.T) {
	texts := []string{
		"A<Int>",
		"List<Int>",
		"Result<Int, String>",
		`DbCapability<School("apsis")>`,
		"List<List<Int>>",
		"A_Int", // collides under sanitize alone; must not under the hash tail
	}
	for _, s := range texts {
		a, b := monoTypeIdent(s), monoTypeIdent(s)
		if a != b {
			t.Errorf("monoTypeIdent(%q) not deterministic: %q vs %q", s, a, b)
		}
		if strings.ContainsAny(a, "<>()\")") {
			t.Errorf("fragment %q for %q carries bytes a C identifier cannot", a, s)
		}
	}
	frag := map[string]string{}
	for _, s := range texts {
		f := monoTypeIdent(s)
		if prev, dup := frag[f]; dup && prev != s {
			t.Errorf("distinct type texts %q and %q both fragment to %q", prev, s, f)
		}
		frag[f] = s
	}
	if monoTypeIdent("A<Int>") == monoTypeIdent("A_Int") {
		t.Error("A<Int> and A_Int still collide (the C-P3-1 mechanism)")
	}
}

// planMonoCollisionNames plans monomorphization for the finding's program and
// returns the C names of the `same` copies in plan order.
func planMonoCollisionNames(t *testing.T) []string {
	t.Helper()
	f := parseFile(t, monoCollisionSrc)
	res := check.CheckWithExternals([]byte(monoCollisionSrc), f, nil)
	if len(res.Errors) != 0 {
		t.Fatalf("check: %v", res.Errors)
	}
	prog, lerr := interp.Load([]byte(monoCollisionSrc), f)
	if lerr != nil {
		t.Fatalf("load: %v", lerr)
	}
	_, copies := planMonomorphization(prog, instantiationsFromResult(res))
	var names []string
	for _, c := range copies["same"] {
		names = append(names, c.cname)
	}
	return names
}
