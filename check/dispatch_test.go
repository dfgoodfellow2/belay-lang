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
