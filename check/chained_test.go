package check_test

import (
	"strings"
	"testing"

	belayerr "github.com/belay-lang/belay/errors"
)

// TestChainedFieldMethodCheck pins the dotted-call fix at check time:
// `r.xs.len()` resolves the intermediate field against the declared record and
// stays green, while a typo in that field is a loud E_UNMATCHED_WORD naming
// the declared `Type.field` before the program ever runs.
func TestChainedFieldMethodCheck(t *testing.T) {
	const prelude = `type Bag {
  label: String
  xs: List<Int>
}

fn main(out: PrintCapability) -> Int
{
  let r = Bag(label: "box", xs: [3, 1, 4])
`
	t.Run("resolved field stays green", func(t *testing.T) {
		res := checkSource(t, prelude+`  let _ = out.print(r.xs.len())
  r.xs.len()
}
`)
		if len(res.Errors) != 0 {
			t.Fatalf("r.xs.len() rejected: %v", res.Errors)
		}
	})

	t.Run("field typo is unmatched word", func(t *testing.T) {
		res := checkSource(t, prelude+`  r.nosuch.len()
}
`)
		matches := errorsWithCode(res.Errors, belayerr.EUnmatchedWord)
		if len(matches) != 1 {
			t.Fatalf("E_UNMATCHED_WORD count = %d, want 1: %v", len(matches), res.Errors)
		}
		if !strings.Contains(matches[0].Msg, "Bag.nosuch") {
			t.Errorf("message = %q, want the declared Bag.nosuch named", matches[0].Msg)
		}
	})
}

// TestChainedFieldMethodOpaquePreserved pins the opaque-receiver preservation:
// testdata/laws.belay's `e.by.has_provenance()` chains a field then a method on
// an audit event whose `by` is not a declared Builtin receiver. The chained
// resolver must leave that existing opaque handling untouched, so the fixture
// stays green.
func TestChainedFieldMethodOpaquePreserved(t *testing.T) {
	res := checkFixture(t, "laws.belay")
	if len(res.Errors) != 0 {
		t.Fatalf("laws.belay rejected after the chained-call change: %v", res.Errors)
	}
}
