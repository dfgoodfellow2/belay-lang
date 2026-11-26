package interp

import (
	"strings"
	"testing"

	belayerr "github.com/belay-lang/belay/errors"
)

// TestDivModGoSemantics pins Go truncation for all sign combinations and the
// INT64_MIN / -1 wrap. The C backend implements exactly these rules.
func TestDivModGoSemantics(t *testing.T) {
	cases := []struct {
		expr string
		want int64
	}{
		{"-7 / 2", -3},
		{"-7 % 2", -1},
		{"7 / -2", -3},
		{"7 % -2", 1},
		{"7 / 2", 3},
		{"7 % 2", 1},
		{"(-9223372036854775807 - 1) / -1", -9223372036854775808},
		{"(-9223372036854775807 - 1) % -1", 0},
	}
	for _, tc := range cases {
		src := "fn main() -> Int\n{\n  " + tc.expr + "\n}\n"
		res := runSource(t, src, 1, Options{})
		if res.err != nil {
			t.Fatalf("%s: %v", tc.expr, res.err)
		}
		if got, ok := res.val.(IntValue); !ok || int64(got) != tc.want {
			t.Errorf("%s = %v, want %d", tc.expr, res.val, tc.want)
		}
	}
}

// TestDivisionByZeroRuntime pins the interpreter's E_RUNTIME for both `/` and
// `%` with a symbolic zero divisor.
func TestDivisionByZeroRuntime(t *testing.T) {
	for _, op := range []string{"/", "%"} {
		src := "fn main() -> Int\n{\n  let z = 0\n  7 " + op + " z\n}\n"
		res := runSource(t, src, 1, Options{})
		if res.err == nil {
			t.Fatalf("7 %s 0 ran, want E_RUNTIME", op)
		}
		if res.err.Code != belayerr.ERuntime || !strings.Contains(res.err.Msg, "division by zero") {
			t.Errorf("7 %s 0 = %s %q, want E_RUNTIME division by zero", op, res.err.Code, res.err.Msg)
		}
	}
}

// TestDivisibleByCondition checks the Base verb's sign-independent remainder
// rule and its zero-divisor runtime error.
func TestDivisibleByCondition(t *testing.T) {
	// Condition arguments are citations, so a negative literal is bound first.
	cases := []struct {
		src  string
		want int64
	}{
		{"fn main() -> Int\n{\n  when divisible_by(6, 3) { 1 } else { 0 }\n}\n", 1},
		{"fn main() -> Int\n{\n  let neg = -6\n  when divisible_by(neg, 3) { 1 } else { 0 }\n}\n", 1},
		{"fn main() -> Int\n{\n  let neg = -7\n  when divisible_by(neg, 2) { 1 } else { 0 }\n}\n", 0},
		{"fn main() -> Int\n{\n  let neg = -2\n  when divisible_by(7, neg) { 1 } else { 0 }\n}\n", 0},
	}
	for _, tc := range cases {
		res := runSource(t, tc.src, 1, Options{})
		if res.err != nil {
			t.Fatalf("%q: %v", tc.src, res.err)
		}
		if got, ok := res.val.(IntValue); !ok || int64(got) != tc.want {
			t.Errorf("%q = %v, want %d", tc.src, res.val, tc.want)
		}
	}

	src := "fn main() -> Int\n{\n  let z = 0\n  when divisible_by(6, z) { 1 } else { 0 }\n}\n"
	res := runSource(t, src, 1, Options{})
	if res.err == nil || res.err.Code != belayerr.ERuntime ||
		!strings.Contains(res.err.Msg, "division by zero") {
		t.Fatalf("divisible_by with zero divisor = %v, want E_RUNTIME division by zero", res.err)
	}
}
