package check_test

import (
	"testing"

	belayerr "github.com/belay-lang/belay/errors"
)

// TestHxFragmentClean pins the htmx response enum's happy path: a clean string
// constructs an Hx fragment with no error. The `html` payload position is a
// render sink, so a clean literal passes.
func TestHxFragmentClean(t *testing.T) {
	res := checkSource(t, `fn render() -> Hx
{
  Hx.fragment(html: "<p>hello</p>")
}
`)
	if len(res.Errors) != 0 {
		t.Fatalf("clean Hx.fragment: %v", res.Errors)
	}
}

// TestHxFragmentValidatedHtmlIsClean pins the other half of the sink rule: a
// Validated value is clean and flows into the html payload without tripping the
// sink. The taint boundary is the wrapper, not the value.
func TestHxFragmentValidatedHtmlIsClean(t *testing.T) {
	res := checkSource(t, `fn render(v: Validated<String>) -> Hx
{
  Hx.fragment(html: v)
}
`)
	if len(res.Errors) != 0 {
		t.Fatalf("Validated html: %v", res.Errors)
	}
}

// TestHxFragmentTaintedHtmlIsSink pins the increment-1 taint rule: a
// Tainted<String> reaching the html payload without passing the (coming)
// escape is E_TAINT, and the hint names the render sink and the escape path.
func TestHxFragmentTaintedHtmlIsSink(t *testing.T) {
	res := checkSource(t, `fn render(t: Tainted<String>) -> Hx
{
  Hx.fragment(html: t)
}
`)
	if len(res.Errors) != 1 {
		t.Fatalf("errors = %d, want 1: %v", len(res.Errors), res.Errors)
	}
	if res.Errors[0].Code != belayerr.ETaint {
		t.Fatalf("code = %s, want E_TAINT", res.Errors[0].Code)
	}
	if !hasHintContains(res.Errors[0], "an Hx fragment is a render sink") {
		t.Errorf("hints missing the render-sink rule: %v", res.Errors[0].Hints)
	}
}

// TestHxHeadersClean pins the headers case's happy path: all five payloads
// clean, no header refusal.
func TestHxHeadersClean(t *testing.T) {
	res := checkSource(t, `fn render() -> Hx
{
  Hx.headers(html: "<p>hello</p>", trigger: "todo:new", redirect: "/todos", push_url: "/todos", retarget: "#list")
}
`)
	if len(res.Errors) != 0 {
		t.Fatalf("clean Hx.headers: %v", res.Errors)
	}
}

// TestHxHeadersRefuseControlByte pins the header-injection rule: a CR in a
// header payload is refused at check (E_HEADER_INJECTION), mirroring the 201
// Location validation's spirit — a control byte can split or forge a header.
func TestHxHeadersRefuseControlByte(t *testing.T) {
	res := checkSource(t, `fn render() -> Hx
{
  Hx.headers(html: "<p>hello</p>", trigger: "bad\rtrigger", redirect: "", push_url: "", retarget: "")
}
`)
	if len(res.Errors) != 1 {
		t.Fatalf("errors = %d, want 1: %v", len(res.Errors), res.Errors)
	}
	if res.Errors[0].Code != belayerr.EHeaderInjection {
		t.Fatalf("code = %s, want E_HEADER_INJECTION", res.Errors[0].Code)
	}
	if !hasHintContains(res.Errors[0], "control byte") {
		t.Errorf("hints missing the header-injection rule: %v", res.Errors[0].Hints)
	}
}

// TestHxRouteReturn pins the response-surface shape at the route boundary: a
// route may declare `-> Hx` and construct a fragment, exactly as a route may
// declare `-> Reply<...>` today. The runtime mapping (text/html body, HX-*
// headers) lands in increment 2; the check side only owns the type.
func TestHxRouteReturn(t *testing.T) {
	res := checkSource(t, `role Student

route GET /fragment public () -> Hx
{
  Hx.fragment(html: "<p>ok</p>")
}
`)
	if len(res.Errors) != 0 {
		t.Fatalf("route returning Hx: %v", res.Errors)
	}
}
