package check_test

import (
	"testing"

	belayerr "github.com/belay-lang/belay/errors"
)

// TestNamedArgBaseVerb pins named arguments on Base condition verbs: the
// declared name is accepted, a miss is E_NAMED_ARG with a suggestion, and the
// positional form is unchanged.
func TestNamedArgBaseVerb(t *testing.T) {
	ok := checkSource(t, `fn f(n: Int) -> Int
  requires is_positive(value: n)
{
  n
}
`)
	if len(ok.Errors) != 0 {
		t.Fatalf("declared name errors = %v, want none", ok.Errors)
	}

	positional := checkSource(t, `fn f(n: Int) -> Int
  requires is_positive(n)
{
  n
}
`)
	if len(positional.Errors) != 0 {
		t.Fatalf("positional errors = %v, want none", positional.Errors)
	}

	bad := checkSource(t, `fn f(n: Int) -> Int
  requires is_positive(vale: n)
{
  n
}
`)
	errs := resultErrorsWithCode(bad, belayerr.ENamedArg)
	if len(errs) != 1 {
		t.Fatalf("E_NAMED_ARG = %v, want exactly one (all: %v)", errs, bad.Errors)
	}
	if !hasHint(errs[0], "did you mean `value`?") {
		t.Errorf("hints = %v, want the value suggestion", errs[0].Hints)
	}
}

// TestNamedArgComposite pins the same rule on a project composite: the
// declared parameter name is enforced, not merely recorded.
func TestNamedArgComposite(t *testing.T) {
	ok := checkSource(t, `verb positiveish(value: Int):
  ensures is_positive(value)

fn f(n: Int) -> Int
  requires positiveish(value: n)
{
  n
}
`)
	if len(ok.Errors) != 0 {
		t.Fatalf("composite declared name errors = %v, want none", ok.Errors)
	}

	bad := checkSource(t, `verb positiveish(value: Int):
  ensures is_positive(value)

fn f(n: Int) -> Int
  requires positiveish(vale: n)
{
  n
}
`)
	errs := resultErrorsWithCode(bad, belayerr.ENamedArg)
	if len(errs) != 1 {
		t.Fatalf("composite E_NAMED_ARG = %v, want exactly one (all: %v)", errs, bad.Errors)
	}
}

// TestNamedArgOpaqueExempt pins the exemption: a core opaque verb has no
// declared parameter names, so a label is not rejected.
func TestNamedArgOpaqueExempt(t *testing.T) {
	res := checkSource(t, `fn f(p: Int) -> Int
  requires live(by: p)
{
  p
}
`)
	for _, e := range res.Errors {
		if e.Code == belayerr.ENamedArg {
			t.Fatalf("opaque core verb should be exempt, got %v", e)
		}
	}
}
