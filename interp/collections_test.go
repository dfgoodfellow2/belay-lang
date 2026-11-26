package interp

import (
	"strings"
	"testing"

	belayerr "github.com/belay-lang/belay/errors"
)

// TestCollectionRuntime pins list/map values, insertion order, immutable
// push/set, and the aggregation methods.
func TestCollectionRuntime(t *testing.T) {
	r := runSource(t, `fn main() -> List<Int>
{
  let xs: List<Int> = [3, 1, 2]
  let ys = xs.push(9)
  ys
}
`, 1, Options{})
	if r.err != nil {
		t.Fatalf("run: %v", r.err)
	}
	if got := Render(r.val); got != "[3, 1, 2, 9]" {
		t.Fatalf("push result = %s, want [3, 1, 2, 9]", got)
	}

	m := runSource(t, `fn main() -> Map<String, Int>
{
  let m: Map<String, Int> = ["b": 2, "a": 1]
  m.set("c", 3)
}
`, 1, Options{})
	if m.err != nil {
		t.Fatalf("run map: %v", m.err)
	}
	if got := Render(m.val); got != `["b": 2, "a": 1, "c": 3]` {
		t.Fatalf("map = %s, want insertion order [\"b\": 2, \"a\": 1, \"c\": 3]", got)
	}

	agg := runSource(t, `fn main() -> Int
{
  let xs: List<Int> = [3, 1, 2]
  xs.sum() + xs.count() + xs.get(1) + xs.first()
}
`, 1, Options{})
	if agg.err != nil {
		t.Fatalf("run agg: %v", agg.err)
	}
	if agg.val != IntValue(6+3+1+3) {
		t.Fatalf("aggregates = %v, want 13", agg.val)
	}
}

// TestComprehensionRuntime pins map/filter in one pass and the self-inferred
// result.
func TestComprehensionRuntime(t *testing.T) {
	r := runSource(t, `fn main() -> List<Int>
{
  let xs: List<Int> = [1, 2, 3, 4]
  [x * 2 for x in xs where 1 < x]
}
`, 1, Options{})
	if r.err != nil {
		t.Fatalf("run: %v", r.err)
	}
	if got := Render(r.val); got != "[4, 6, 8]" {
		t.Fatalf("comprehension = %s, want [4, 6, 8]", got)
	}

	ident := runSource(t, `fn main() -> List<Int>
{
  let xs: List<Int> = [1, 2]
  [x for x in xs]
}
`, 1, Options{})
	if ident.err != nil {
		t.Fatalf("run identity: %v", ident.err)
	}
	if got := Render(ident.val); got != "[1, 2]" {
		t.Fatalf("identity comprehension = %s, want [1, 2]", got)
	}
}

// TestCollectionRuntimeErrors pins the policy's runtime half with the exact
// diagnostics the checker leaves to execution.
func TestCollectionRuntimeErrors(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want string
	}{
		{
			name: "index out of bounds",
			src: `fn main() -> Int
{
  let xs: List<Int> = [1, 2]
  xs.get(2)
}
`,
			want: "index out of bounds",
		},
		{
			name: "key not found",
			src: `fn main() -> Int
{
  let m: Map<String, Int> = ["a": 1]
  m.get("b")
}
`,
			want: "key not found",
		},
		{
			name: "first empty",
			src: `fn main() -> Int
{
  let xs: List<Int> = []
  xs.first()
}
`,
			want: "empty list",
		},
		{
			name: "sum non-int",
			src: `fn main() -> Int
{
  let ss: List<String> = ["a"]
  ss.sum()
}
`,
			want: "sum requires Int elements",
		},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			r := runSource(t, tt.src, 1, Options{})
			if r.err == nil {
				t.Fatalf("run succeeded; want %s", tt.want)
			}
			if r.err.Code != belayerr.ERuntime {
				t.Fatalf("code = %s, want E_RUNTIME", r.err.Code)
			}
			if !strings.Contains(r.err.Msg, tt.want) {
				t.Fatalf("message = %q, want it to contain %q", r.err.Msg, tt.want)
			}
		})
	}
}

// TestComprehensionFuel pins per-element fuel accounting: a comprehension over a
// list exhausts a tight budget rather than running unbounded.
func TestComprehensionFuel(t *testing.T) {
	r := runSource(t, `fn main() -> Int
{
  let xs: List<Int> = [1, 2, 3]
  let ys = [x for x in xs]
  ys.len()
}
`, 1, Options{Fuel: 8})
	if r.err == nil || r.err.Code != belayerr.EFuel {
		t.Fatalf("err = %v, want E_FUEL", r.err)
	}
}
