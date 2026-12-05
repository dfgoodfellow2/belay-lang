package interp

import "testing"

// The Map semantic (sorted-key iteration): the same content yields the same
// canonical order regardless of construction history, per the key type's order.
func TestMapSortedOrder(t *testing.T) {
	cases := []struct{ name, src, want string }{
		{"int", `fn main() -> Map<Int, Int> { let m: Map<Int, Int> = [3: 30, -1: -10, 2: 20]
m }`, `[-1: -10, 2: 20, 3: 30]`},
		{"string", `fn main() -> Map<String, Int> { let m: Map<String, Int> = ["c": 3, "a": 1, "b": 2]
m }`, `["a": 1, "b": 2, "c": 3]`},
		{"bool", `fn main() -> Map<Bool, Int> { let m: Map<Bool, Int> = [true: 1, false: 0]
m }`, `[false: 0, true: 1]`},
		{"atom", `fn main() -> Map<Atom, Int> { let m: Map<Atom, Int> = [.b: 2, .a: 1]
m }`, `[.a: 1, .b: 2]`},
		{"duplicate-last-wins", `fn main() -> Map<String, Int> { let m: Map<String, Int> = ["b": 1, "a": 2, "b": 9]
m }`, `["a": 2, "b": 9]`},
		{"set-sorted", `fn main() -> Set<Int> { let xs: List<Int> = [3, 1, 3, 2]
set_from_list(xs) }`, `Set{1, 2, 3}`},
		{"comprehension-sorted", `fn main() -> List<Int> { let m: Map<String, Int> = ["b": 2, "a": 1, "c": 3]
[v for k, v in m] }`, `[1, 2, 3]`},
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
