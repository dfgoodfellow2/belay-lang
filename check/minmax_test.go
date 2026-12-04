package check_test

import (
	"strings"
	"testing"

	"github.com/belay-lang/belay/check"
	belayerr "github.com/belay-lang/belay/errors"
)

const eg3Program = `module minmax exposing (use_all)

fn use_all(xs: List<Int>, ys: List<String>) -> Result<Int, LookupError>
{
  let _ = min(3, 7)
  let _ = max(3, 7)
  let _ = min("pear", "apple")
  let _ = max("pear", "apple")
  let _ = xs.min()
  let _ = xs.max()
  let _ = ys.min()
  let _ = ys.max()
  xs.min()
}
`

// TestEG3SummaryClaims pins the at_most-pattern provenance: each scalar family
// records the three identities, and the z3-free case split decides all three.
func TestEG3SummaryClaims(t *testing.T) {
	p := loadProject([]check.Source{{Name: "minmax.belay", Src: []byte(eg3Program)}})
	if errs := p.AllErrors(); len(errs) != 0 {
		t.Fatalf("eg3 program errors = %v, want none", errs)
	}
	claims := p.Files[0].Result.Claims
	byFamily := map[string][]check.ContractClaim{}
	for _, c := range claims {
		if c.Function == "min" || c.Function == "max" {
			byFamily[c.Function] = append(byFamily[c.Function], c)
		}
	}
	for _, family := range []string{"min", "max"} {
		got := byFamily[family]
		if len(got) != 3 {
			t.Fatalf("%s claims = %d, want 3 (%+v)", family, len(got), got)
		}
		for _, c := range got {
			if c.Status != check.ClaimProven {
				t.Errorf("%s claim %q = %s (%s), want proven", family, c.Claim, c.Status, c.Reason)
			}
			if !strings.Contains(c.Reason, "two-case total-order split") {
				t.Errorf("%s claim reason = %q, want the case-split receipt", family, c.Reason)
			}
		}
	}
}

func TestEG3ListMinMaxRejectsNonOrdered(t *testing.T) {
	cases := []struct {
		name string
		src  string
	}{
		{
			name: "bool elements",
			src: `module mm exposing (f)

fn f(xs: List<Bool>) -> Result<Bool, LookupError>
{
  xs.min()
}
`,
		},
		{
			name: "user ordered impl is not runtime-comparable",
			src: `module mm exposing (f)

type Foo {
  n: Int
}

impl Ordered for Foo {
  fn less(a: Foo, b: Foo) -> Bool {
    a.n < b.n
  }
}

fn f(xs: List<Foo>) -> Result<Foo, LookupError>
{
  xs.min()
}
`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := loadProject([]check.Source{{Name: "mm.belay", Src: []byte(tc.src)}})
			if len(p.AllErrors()) == 0 {
				t.Fatal("want an E_TYPE refusal, got none")
			}
			found := false
			for _, e := range p.AllErrors() {
				if e.Code == belayerr.EType && strings.Contains(e.Msg, "List<Int> or List<String>") {
					found = true
				}
			}
			if !found {
				t.Errorf("errors = %v, want an E_TYPE naming the Ordered list fragment", p.AllErrors())
			}
		})
	}
}

func TestEG3ScalarRequiresSameOrderedType(t *testing.T) {
	src := `module mm exposing (f)

fn f() -> Int
{
  min(1, "two")
}
`
	p := loadProject([]check.Source{{Name: "mm.belay", Src: []byte(src)}})
	if len(p.AllErrors()) == 0 {
		t.Fatal("min(Int, String) passed check, want E_TYPE")
	}
}
