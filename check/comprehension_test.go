package check_test

import (
	"strings"
	"testing"

	belayerr "github.com/belay-lang/belay/errors"
)

// R3c: a Map source requires two binders (`for k, v in m`); one binder is
// E_TYPE naming the requirement.
func TestMapComprehensionNeedsTwoBinders(t *testing.T) {
	res := checkSource(t, `fn f(m: Map<String, Int>) -> List<String>
{
  [v for v in m]
}
`)
	found := false
	for _, e := range res.Errors {
		if e.Code == belayerr.EType && strings.Contains(strings.Join(e.Hints, "\n"), "binds both key and value") {
			found = true
		}
	}
	if !found {
		t.Fatalf("errors = %v, want an E_TYPE naming the two-binder requirement", res.Errors)
	}
}

// R3c: a List source takes exactly one binder; two is E_TYPE.
func TestListComprehensionRejectsTwoBinders(t *testing.T) {
	res := checkSource(t, `fn f(xs: List<Int>) -> List<Int>
{
  [v for k, v in xs]
}
`)
	found := false
	for _, e := range res.Errors {
		if e.Code == belayerr.EType {
			found = true
		}
	}
	if !found {
		t.Fatalf("errors = %v, want an E_TYPE for two binders over a List", res.Errors)
	}
}
