package check_test

// F-C: the freshness window must be a positive Int64 literal; an overflow is a
// check refusal, never a silent "no claim".

import (
	"testing"

	"github.com/belay-lang/belay/check"
)

func checkFresh(t *testing.T, window string) []interface{ Error() string } {
	t.Helper()
	src := `module app exposing ()

role Student

route GET /x
  (p: Principal<Student>) -> Int
  requires fresh(p, ` + window + `)
{
  1
}`
	p := check.LoadProjectInWorld([]check.Source{{Name: "app.belay", Src: []byte(src)}}, "demo")
	errs := p.AllErrors()
	out := make([]interface{ Error() string }, len(errs))
	for i, e := range errs {
		out[i] = e
	}
	return out
}

func TestFreshWindowOverflowRefused(t *testing.T) {
	if errs := checkFresh(t, "99999999999999999999"); len(errs) == 0 {
		t.Fatal("overflow freshness window was accepted; want a check refusal")
	}
}

func TestFreshWindowValidGreen(t *testing.T) {
	if errs := checkFresh(t, "2000"); len(errs) != 0 {
		t.Fatalf("a valid freshness window should be green, got %v", errs)
	}
}
