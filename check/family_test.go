package check_test

import (
	"strings"
	"testing"

	belayerr "github.com/belay-lang/belay/errors"
)

// The family arc: sort is restricted to the Ordered domain; record-element
// sorting (sort_by) is a named future.
func TestSortOnRecordsRefused(t *testing.T) {
	res := checkSource(t, `
type P {
  x: Int
}

fn f(xs: List<P>) -> List<P>
{
  xs.sort()
}
`)
	found := false
	for _, e := range res.Errors {
		if e.Code == belayerr.EType && strings.Contains(strings.Join(e.Hints, "\n"), "sort_by") {
			found = true
		}
	}
	if !found {
		t.Fatalf("errors = %v, want an E_TYPE naming the Ordered sort domain", res.Errors)
	}
}
