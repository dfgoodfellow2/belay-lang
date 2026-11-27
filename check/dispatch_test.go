package check_test

import (
	"strings"
	"testing"

	"github.com/belay-lang/belay/check"
	belayerr "github.com/belay-lang/belay/errors"
	"github.com/belay-lang/belay/syntax"
)

const accountPartition = `type Account {
  balance: Int
}

law account:
  for u: Account
  is_active(u) or is_locked(u) or is_closed(u)
`

// dispatchErrors returns the E_DISPATCH diagnostics in a check result.
func dispatchErrors(res *check.Result) belayerr.List {
	var out belayerr.List
	for _, e := range res.Errors {
		if e.Code == belayerr.EDispatch {
			out = append(out, e)
		}
	}
	return out
}

// TestDispatchSubjectTypeMismatch pins Kimi #2 (M26): a partition law over
// String dispatched on an Int subject is E_DISPATCH at check time, not a
// check-green program that falls through at run time.
func TestDispatchSubjectTypeMismatch(t *testing.T) {
	res := checkFixture(t, "redteam/w2_kimi_partition_type.belay")
	errs := dispatchErrors(res)
	if len(errs) == 0 {
		t.Fatalf("want E_DISPATCH for a String partition dispatched on Int, got none (all: %v)", res.Errors)
	}
	joined := errs[0].Msg + "\n" + strings.Join(errs[0].Hints, "\n")
	for _, want := range []string{"Int", "String", "quantifier"} {
		if !strings.Contains(joined, want) {
			t.Errorf("diagnostic missing %q:\n%s", want, joined)
		}
	}
}

// TestDispatchExactPartitionClean: a case set equal to the law's verb set
// checks clean.
func TestDispatchExactPartitionClean(t *testing.T) {
	res := checkSource(t, accountPartition+`
fn f(u: Account) -> Int
{
  dispatch u on account {
    when is_active(u) {
      1
    }
    when is_locked(u) {
      2
    }
    when is_closed(u) {
      3
    }
  }
  0
}
`)
	if len(res.Errors) != 0 {
		t.Fatalf("errors = %v, want none", res.Errors)
	}
}

// TestDispatchMissingLaw pins the "declare the partition law first" diagnostic
// and its position at the partition name.
func TestDispatchMissingLaw(t *testing.T) {
	res := checkSource(t, `fn f(u: Account) -> Int
{
  dispatch u on account {
    when is_active(u) {
      1
    }
  }
  0
}
`)
	errs := dispatchErrors(res)
	if len(errs) != 1 {
		t.Fatalf("dispatch errors = %v, want exactly one", res.Errors)
	}
	e := errs[0]
	if !strings.Contains(e.Msg, "partition law `account` not found") {
		t.Errorf("message = %q", e.Msg)
	}
	joined := strings.Join(e.Hints, "\n")
	if !strings.Contains(joined, "declare the partition law first") {
		t.Errorf("hints missing the declaration prompt:\n%s", joined)
	}
	if e.Line != 3 || e.Col != 17 {
		t.Errorf("position = %d:%d, want 3:17 (the partition name)", e.Line, e.Col)
	}
}

// TestDispatchSetMismatchNamesMissingAndExtra pins set-equality reporting.
func TestDispatchSetMismatchNamesMissingAndExtra(t *testing.T) {
	res := checkSource(t, accountPartition+`
fn f(u: Account) -> Int
{
  dispatch u on account {
    when is_active(u) {
      1
    }
    when is_closed(u) {
      3
    }
    when is_admin(u) {
      4
    }
  }
  0
}
`)
	errs := dispatchErrors(res)
	if len(errs) != 1 {
		t.Fatalf("dispatch errors = %v, want exactly one", res.Errors)
	}
	joined := strings.Join(errs[0].Hints, "\n")
	if !strings.Contains(joined, "missing verb(s): is_locked") {
		t.Errorf("hints missing the uncovered verb:\n%s", joined)
	}
	if !strings.Contains(joined, "not in the partition: is_admin") {
		t.Errorf("hints missing the extra verb:\n%s", joined)
	}
}

// TestDispatchDuplicateCaseRejected checks the duplicate-case diagnostic.
func TestDispatchDuplicateCaseRejected(t *testing.T) {
	res := checkSource(t, accountPartition+`
fn f(u: Account) -> Int
{
  dispatch u on account {
    when is_active(u) {
      1
    }
    when is_active(u) {
      2
    }
    when is_locked(u) {
      3
    }
    when is_closed(u) {
      4
    }
  }
  0
}
`)
	errs := dispatchErrors(res)
	if len(errs) != 1 {
		t.Fatalf("dispatch errors = %v, want exactly one", res.Errors)
	}
	if !strings.Contains(errs[0].Msg, "more than once") {
		t.Errorf("message = %q, want duplicate-case diagnostic", errs[0].Msg)
	}
}

// TestDispatchCrossFilePartition resolves a partition law declared in another
// file of the same project.
func TestDispatchCrossFilePartition(t *testing.T) {
	lawSrc := []byte(accountPartition)
	fnSrc := []byte(`fn f(u: Account) -> Int
{
  dispatch u on account {
    when is_active(u) {
      1
    }
    when is_locked(u) {
      2
    }
    when is_closed(u) {
      3
    }
  }
  0
}
`)
	project := check.LoadProject([]check.Source{
		{Name: "laws.belay", Src: lawSrc},
		{Name: "fn.belay", Src: fnSrc},
	})
	if errs := project.AllErrors(); len(errs) != 0 {
		t.Fatalf("project errors = %v, want none", errs)
	}
	f, err := syntax.Parse("fn.belay", fnSrc)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if _, ok := f.Decls[0].(*syntax.FnDecl); !ok {
		t.Fatal("expected a function declaration")
	}
}

// ---- M31: dispatch as an expression ----
//
// Value mode runs the identical exhaustiveness check and then agrees the case
// body types. Statement mode keeps discarding branch values, which is what
// makes every pre-M31 program unchanged.

// TestDispatchValueLetBoundClean pins the M31 centerpiece: a let-bound
// dispatch is an expression and checks clean.
func TestDispatchValueLetBoundClean(t *testing.T) {
	res := checkSource(t, accountPartition+`
fn f(u: Account) -> Int
{
  let x = dispatch u on account {
    when is_active(u) {
      1
    }
    when is_locked(u) {
      2
    }
    when is_closed(u) {
      3
    }
  }
  x
}
`)
	if len(res.Errors) != 0 {
		t.Fatalf("errors = %v, want none", res.Errors)
	}
}

// TestDispatchValueReturnedClean pins the returned form: a top-level trailing
// dispatch is the body's value, with no sentinel return.
func TestDispatchValueReturnedClean(t *testing.T) {
	res := checkSource(t, accountPartition+`
fn f(u: Account) -> Int
{
  dispatch u on account {
    when is_active(u) {
      1
    }
    when is_locked(u) {
      2
    }
    when is_closed(u) {
      3
    }
  }
}
`)
	if len(res.Errors) != 0 {
		t.Fatalf("errors = %v, want none", res.Errors)
	}
}

// TestDispatchValueBranchTypeMismatch pins the honest E_TYPE: branches that
// disagree never silently pick a type.
func TestDispatchValueBranchTypeMismatch(t *testing.T) {
	res := checkSource(t, accountPartition+`
fn f(u: Account) -> Int
{
  dispatch u on account {
    when is_active(u) {
      1
    }
    when is_locked(u) {
      "locked"
    }
    when is_closed(u) {
      3
    }
  }
}
`)
	var typeErrs belayerr.List
	for _, e := range res.Errors {
		if e.Code == belayerr.EType {
			typeErrs = append(typeErrs, e)
		}
	}
	if len(typeErrs) != 1 {
		t.Fatalf("E_TYPE errors = %v, want exactly one (all: %v)", typeErrs, res.Errors)
	}
	joined := typeErrs[0].Msg + "\n" + strings.Join(typeErrs[0].Hints, "\n")
	for _, want := range []string{
		"dispatch expression's branches must produce the same type",
		"branches disagree",
		"is_active(u)",
		"is_locked(u)",
		"String",
		"Int",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("diagnostic missing %q:\n%s", want, joined)
		}
	}
}

// TestDispatchValueMissingCase pins fail-closed value mode: a returned
// dispatch must not skip the exhaustiveness check.
func TestDispatchValueMissingCase(t *testing.T) {
	res := checkSource(t, accountPartition+`
fn f(u: Account) -> Int
{
  dispatch u on account {
    when is_active(u) {
      1
    }
    when is_locked(u) {
      2
    }
  }
}
`)
	errs := dispatchErrors(res)
	if len(errs) != 1 {
		t.Fatalf("dispatch errors = %v, want exactly one (all: %v)", errs, res.Errors)
	}
	joined := strings.Join(errs[0].Hints, "\n")
	if !strings.Contains(joined, "missing verb(s): is_closed") {
		t.Errorf("hints missing the uncovered verb:\n%s", joined)
	}
}

// TestDispatchValueEnumPayload pins value-mode enum dispatch: the payload
// binding is in scope and the branch values agree.
func TestDispatchValueEnumPayload(t *testing.T) {
	res := checkSource(t, `enum Opt {
  some(n: Int)
  none
}

fn unwrap(o: Opt) -> Int
{
  let x = dispatch o on Opt {
    when some(n) {
      n
    }
    when none {
      0
    }
  }
  x
}
`)
	if len(res.Errors) != 0 {
		t.Fatalf("errors = %v, want none", res.Errors)
	}
}

// TestDispatchStatementFormBackCompat pins the unchanged statement form: a
// statement dispatch still discards branch values, so an Int branch and two
// effect-only (Unit) branches remain legal exactly as before M31.
func TestDispatchStatementFormBackCompat(t *testing.T) {
	res := checkSource(t, accountPartition+`
fn f(u: Account, out: PrintCapability) -> Int
{
  dispatch u on account {
    when is_active(u) {
      out.print("active")
    }
    when is_locked(u) {
      1
    }
    when is_closed(u) {
      out.print("closed")
    }
  }
  0
}
`)
	if len(res.Errors) != 0 {
		t.Fatalf("errors = %v, want none: a statement dispatch discards branch values", res.Errors)
	}
}
