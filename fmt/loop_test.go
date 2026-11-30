package fmt_test

import (
	"testing"

	belayfmt "github.com/belay-lang/belay/fmt"
	"github.com/belay-lang/belay/syntax"
)

// TestLoopCanonicalForm pins the canonical rendering of both loop forms: the
// collection loop (one binder), the map loop (two binders), and the counted
// loop with its `..` range and `at_most` header. Formatting is a fixed point.
func TestLoopCanonicalForm(t *testing.T) {
	src := `fn f(out: PrintCapability) -> Int
{
  let xs: List<Int> = [1, 2, 3]
  for x in xs {
    let _ = out.print(x)
  }
  let m: Map<String, Int> = ["a": 1]
  for k, v in m {
    let _ = out.print(k)
  }
  for i in 0..3 at_most(10) {
    let _ = out.print(i)
  }
  0
}
`
	want := `fn f(out: PrintCapability) -> Int
{
  let xs: List<Int> = [1, 2, 3]
  for x in xs {
    let _ = out.print(x)
  }
  let m: Map<String, Int> = ["a": 1]
  for k, v in m {
    let _ = out.print(k)
  }
  for i in 0..3 at_most(10) {
    let _ = out.print(i)
  }
  0
}
`
	got := formatSource(t, src)
	if got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
	again := string(belayfmt.Format(mustParse(t, got)))
	if again != want {
		t.Fatalf("format is not a fixed point:\nfirst:\n%s\nsecond:\n%s", want, again)
	}
}

func mustParse(t *testing.T, src string) *syntax.File {
	t.Helper()
	f, err := syntax.Parse("test.belay", []byte(src))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	return f
}
