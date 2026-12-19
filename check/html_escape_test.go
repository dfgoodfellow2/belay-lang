package check_test

import (
	"testing"

	belayerr "github.com/belay-lang/belay/errors"
)

// TestHxHtmlEscapeConsumesTaint pins the increment-3 promise: the `html` verb
// is the taint-consuming escape. A Tainted<String> flows through `.html()` and
// the clean result reaches the Hx.fragment render sink without the increment-1
// refusal.
func TestHxHtmlEscapeConsumesTaint(t *testing.T) {
	res := checkSource(t, `fn render(t: Tainted<String>) -> Hx
{
  Hx.fragment(html: t.html())
}
`)
	if len(res.Errors) != 0 {
		t.Fatalf("Tainted.html() into Hx.fragment: %v", res.Errors)
	}
}

// TestHxHtmlEscapeCleanStringIdempotent pins the clean-receiver spelling: a
// clean String escapes idempotently and still flows into the sink.
func TestHxHtmlEscapeCleanStringIdempotent(t *testing.T) {
	res := checkSource(t, `fn render(s: String) -> Hx
{
  Hx.fragment(html: s.html())
}
`)
	if len(res.Errors) != 0 {
		t.Fatalf("String.html() into Hx.fragment: %v", res.Errors)
	}
}

// TestHxHtmlEscapeArity pins the arity refusal: `html` takes no arguments.
func TestHxHtmlEscapeArity(t *testing.T) {
	res := checkSource(t, `fn render(t: Tainted<String>) -> Hx
{
  Hx.fragment(html: t.html(1))
}
`)
	if !hasCode(res.Errors, belayerr.EType) {
		t.Fatalf("html(1) errors = %v, want E_TYPE", res.Errors)
	}
}
