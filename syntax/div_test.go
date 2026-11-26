package syntax_test

import (
	"strings"
	"testing"

	belayerr "github.com/belay-lang/belay/errors"
	"github.com/belay-lang/belay/syntax"
)

// TestDivModParseAndPrecedence pins `/` and `%` at the multiplicative tier and
// checks canonical rendering (single spaces, minimal parentheses).
func TestDivModParseAndPrecedence(t *testing.T) {
	cases := []struct{ in, want string }{
		{"7 / 2", "7 / 2"},
		{"7 % 2", "7 % 2"},
		{"a + b * c / d % e", "a + b * c / d % e"},
		{"a / (b * c)", "a / (b * c)"},
		{"(a + b) / c", "(a + b) / c"},
	}
	for _, tc := range cases {
		b := mustParseBody(t, tc.in, 1, 1)
		if got := syntax.RenderBodyExpr(b.Result); got != tc.want {
			t.Errorf("RenderBodyExpr(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

// TestDivisionByLiteralZeroBody rejects a literal zero divisor in a body with
// the E_PARSE-level "division by zero" diagnostic.
func TestDivisionByLiteralZeroBody(t *testing.T) {
	for _, src := range []string{"n / 0", "n % 0", "n / -0"} {
		_, err := syntax.ParseBody(src, 3, 5)
		if err == nil {
			t.Fatalf("ParseBody(%q) succeeded, want division-by-zero", src)
		}
		if err.Code != belayerr.EParse || !strings.Contains(err.Msg, "division by zero") {
			t.Errorf("ParseBody(%q) = %s %q, want E_PARSE division by zero", src, err.Code, err.Msg)
		}
	}
	// A symbolic divisor is legal at parse time; zero is a runtime matter.
	if _, err := syntax.ParseBody("n / 2", 1, 1); err != nil {
		t.Fatalf("ParseBody(n / 2): %v", err)
	}
}

// TestDivisionByLiteralZeroLaw rejects a literal zero divisor in a law term.
func TestDivisionByLiteralZeroLaw(t *testing.T) {
	src := `law bad:
  for n: Int
  n / 0 == 0
`
	_, err := syntax.Parse("test.belay", []byte(src))
	if err == nil {
		t.Fatal("law with n / 0 parsed, want division-by-zero")
	}
	e, ok := err.(*belayerr.Err)
	if !ok {
		t.Fatalf("error = %T, want *belayerr.Err", err)
	}
	if e.Code != belayerr.EParse || !strings.Contains(e.Msg, "division by zero") {
		t.Fatalf("error = %s %q, want E_PARSE division by zero", e.Code, e.Msg)
	}
}
