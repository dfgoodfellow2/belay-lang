package interp

import (
	"strings"
	"testing"

	belayerr "github.com/belay-lang/belay/errors"
)

// TestResultConstructionAndDispatch runs M16 end to end: a function returns a
// typed Result, the Base enum constructs it, and dispatch handles both cases
// with the payload bound.
func TestResultConstructionAndDispatch(t *testing.T) {
	src := `enum AuthError {
  denied
  expired
}

fn load(n: Int) -> Result<Int, AuthError>
{
  when is_positive(n) {
    Result.ok(n)
  } else {
    Result.err(AuthError.denied)
  }
}

fn main(out: PrintCapability) -> Int
{
  let good = load(5)
  let bad = load(0 - 5)
  let _ = out.print(good)
  let _ = out.print(bad)
  dispatch good on Result {
    when ok(v) {
      let _ = out.print(v)
    }
    when err(e) {
      let _ = out.print(e)
    }
  }
  dispatch bad on Result {
    when ok(v) {
      let _ = out.print(v)
    }
    when err(e) {
      let _ = out.print(e)
    }
  }
  0
}
`
	res := runSource(t, src, 1, Options{})
	if res.err != nil {
		t.Fatalf("run: %v", res.err)
	}
	want := "Result.ok(5)\nResult.err(AuthError.denied)\n5\nAuthError.denied\n"
	if res.out != want {
		t.Fatalf("stdout = %q, want %q", res.out, want)
	}
}

// TestResultLookupOutcomeHandledByDispatch pins the one handling idiom: a
// collection lookup miss is an err value, and dispatch over the Result handles
// it with the LookupError payload bound.
func TestResultLookupOutcomeHandledByDispatch(t *testing.T) {
	res := runSource(t, `fn main(out: PrintCapability) -> Int
{
  let xs: List<Int> = [1]
  let r: Result<Int, LookupError> = xs.get(4)
  dispatch r on Result {
    when ok(v) {
      let _ = out.print(v)
    }
    when err(e) {
      let _ = out.print(e)
    }
  }
  0
}
`, 1, Options{})
	if res.err != nil {
		t.Fatalf("run: %v", res.err)
	}
	if res.out != "LookupError.out_of_bounds\n" {
		t.Fatalf("stdout = %q, want the out_of_bounds payload", res.out)
	}
}

// TestCrashSetIsLawBreakage audits the remaining E_RUNTIME crash set after the
// M16 conversion sweep. These are INVARIANT VIOLATIONS — a law was broken or
// the checker was bypassed — so each stays a crash, never a value. The list is
// deliberately explicit: it is the crash-set audit the design note records.
func TestCrashSetIsLawBreakage(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want string
	}{
		{
			name: "division by zero (divisor != 0 invariant)",
			src: `fn main() -> Int
{
  let n = 0
  7 / n
}
`,
			want: "division by zero",
		},
		{
			name: "field claim violated (type invariant)",
			src: `type Account {
  owner: String
  balance: Int where balance >= 0
}

fn main() -> Account
{
  Account(owner: "ada", balance: 0 - 1)
}
`,
			want: "field claim violated",
		},
		{
			name: "when fell through (branch totality)",
			src: `fn main() -> Int
{
  let n = 1
  when is_negative(n) {
    let _ = n
  }
  0
}
`,
			want: "when fell through",
		},
		{
			name: "enum dispatch fell through (case totality)",
			src: `fn main() -> Int
{
  let xs: List<Int> = [1]
  let r: Result<Int, LookupError> = xs.get(4)
  dispatch r on Result {
    when ok(v) {
      let _ = v
    }
  }
  0
}
`,
			want: "dispatch fell through — enum violated?",
		},
		{
			name: "partition dispatch fell through (law totality)",
			src: `fn main() -> Int
{
  let n = 5
  dispatch n on sign {
    when is_negative(n) {
      let _ = n
    }
  }
  0
}
`,
			want: "dispatch fell through — partition violated?",
		},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			res := runSource(t, tt.src, 1, Options{})
			if res.err == nil {
				t.Fatal("run succeeded; an invariant violation must crash")
			}
			if res.err.Code != belayerr.ERuntime {
				t.Fatalf("code = %s, want E_RUNTIME", res.err.Code)
			}
			if !strings.Contains(res.err.Msg, tt.want) {
				t.Fatalf("message = %q, want it to contain %q", res.err.Msg, tt.want)
			}
		})
	}
}
