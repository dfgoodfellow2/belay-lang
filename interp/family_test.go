package interp

import "testing"

// The family arc: List.concat/sort, Map.merge (right-wins), Set.union.
func TestCollectionFamily(t *testing.T) {
	cases := []struct{ name, src, want string }{
		{"concat", `fn main() -> List<Int> { let a: List<Int> = [1, 2]
let b: List<Int> = [3]
a.concat(b) }`, `[1, 2, 3]`},
		{"concat-empty", `fn main() -> List<Int> { let a: List<Int> = []
let b: List<Int> = [3]
a.concat(b) }`, `[3]`},
		{"sort", `fn main() -> List<Int> { let a: List<Int> = [3, 1, 2]
a.sort() }`, `[1, 2, 3]`},
		{"sort-strings", `fn main() -> List<String> { let a: List<String> = ["b", "a", "c"]
a.sort() }`, `["a", "b", "c"]`},
		{"merge-right-wins", `fn main() -> Map<String, Int> { let a: Map<String, Int> = ["a": 1, "b": 2]
let b: Map<String, Int> = ["b": 20, "c": 30]
a.merge(b) }`, `["a": 1, "b": 20, "c": 30]`},
		{"union", `fn main() -> Set<Int> { let a: List<Int> = [1, 2]
let b: List<Int> = [2, 3]
set_from_list(a).union(set_from_list(b)) }`, `Set{1, 2, 3}`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := runSource(t, c.src, 1, Options{})
			if r.err != nil {
				t.Fatalf("run: %v", r.err)
			}
			if got := Render(r.val); got != c.want {
				t.Fatalf("%s = %s, want %s", c.name, got, c.want)
			}
		})
	}
}

// Immutability: concat/sort/merge/union leave their operands unchanged.
func TestCollectionFamilyImmutability(t *testing.T) {
	src := `fn main(out: PrintCapability) -> Int
{
  let a: List<Int> = [3, 1, 2]
  let _ = out.print(a.concat([9]))
  let _ = out.print(a.sort())
  let _ = out.print(a)
  let m: Map<String, Int> = ["a": 1, "b": 2]
  let _ = out.print(m.merge(["b": 9]))
  let _ = out.print(m)
  a.len()
}`
	r := runSource(t, src, 1, Options{})
	if r.err != nil {
		t.Fatalf("run: %v", r.err)
	}
	want := "[3, 1, 2, 9]\n[1, 2, 3]\n[3, 1, 2]\n[\"a\": 1, \"b\": 9]\n[\"a\": 1, \"b\": 2]\n"
	if r.out != want {
		t.Fatalf("stdout = %q, want %q", r.out, want)
	}
}
