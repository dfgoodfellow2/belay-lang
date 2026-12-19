package interp

import "testing"

// TestMapRouteResponseHx pins the htmx response vocabulary case by case: the
// fragment carries the html body, headers adds the declared HX-* channel with
// empty strings omitted, and the status lives in the case, never in an integer.
func TestMapRouteResponseHx(t *testing.T) {
	frag := MapRouteResponse(EnumValue{
		Type:     baseHxType,
		Case:     "fragment",
		Payload:  StringValue("<p>hi</p>"),
		Payloads: []Value{StringValue("<p>hi</p>")},
	})
	if frag.Status != RouteStatusOK || frag.HTML != "<p>hi</p>" {
		t.Fatalf("Hx.fragment = %+v, want 200 with html body", frag)
	}
	if frag.Value != nil || frag.JSON {
		t.Fatalf("Hx.fragment carried a value/JSON flag: %+v", frag)
	}
	if len(frag.Headers) != 0 {
		t.Fatalf("Hx.fragment carried headers: %+v", frag.Headers)
	}

	headers := MapRouteResponse(EnumValue{
		Type:    baseHxType,
		Case:    "headers",
		Payload: StringValue("<p>hi</p>"),
		Payloads: []Value{
			StringValue("<p>hi</p>"),
			StringValue("todo:new"),
			StringValue(""),
			StringValue("/todos"),
			StringValue(""),
		},
	})
	if headers.Status != RouteStatusOK || headers.HTML != "<p>hi</p>" {
		t.Fatalf("Hx.headers = %+v, want 200 with html body", headers)
	}
	if got := headers.Headers["HX-Trigger"]; got != "todo:new" {
		t.Fatalf("HX-Trigger = %q, want todo:new", got)
	}
	if got := headers.Headers["HX-Push-Url"]; got != "/todos" {
		t.Fatalf("HX-Push-Url = %q, want /todos", got)
	}
	// Empty strings are omitted, never emitted as empty headers.
	if _, ok := headers.Headers["HX-Redirect"]; ok {
		t.Fatalf("HX-Redirect should be omitted, got %q", headers.Headers["HX-Redirect"])
	}
	if _, ok := headers.Headers["HX-Retarget"]; ok {
		t.Fatalf("HX-Retarget should be omitted, got %q", headers.Headers["HX-Retarget"])
	}
}

// TestMapRouteResponseHxBadHeader pins the defense-in-depth re-validation: a
// hand-built control byte in a header value is a server bug, mapped to the
// coarse 500 with an operator-only reason, never emitted as a header.
func TestMapRouteResponseHxBadHeader(t *testing.T) {
	resp := MapRouteResponse(EnumValue{
		Type:    baseHxType,
		Case:    "headers",
		Payload: StringValue("<p>hi</p>"),
		Payloads: []Value{
			StringValue("<p>hi</p>"),
			StringValue("bad\rtrigger"),
			StringValue(""),
			StringValue(""),
			StringValue(""),
		},
	})
	if resp.Status != RouteStatusInternal || resp.Error != "internal" {
		t.Fatalf("bad header = %+v, want coarse 500", resp)
	}
	if resp.LogReason == "" {
		t.Fatalf("bad header lost its operator-only reason")
	}
	if resp.HTML != "" {
		t.Fatalf("bad header should not carry an html body: %+v", resp)
	}
}

// TestValidHeaderValue pins the header-value validator: no CR/LF or control
// byte may pass, and ordinary values pass.
func TestValidHeaderValue(t *testing.T) {
	for _, v := range []string{"", "todo:new", "/todos", "myEvent", "#list", "a b"} {
		if !ValidHeaderValue(v) {
			t.Fatalf("ValidHeaderValue(%q) = false, want true", v)
		}
	}
	for _, v := range []string{"a\rb", "a\nb", "a\tb", "a\x00b", "a\x1fb", "a\x7fb"} {
		if ValidHeaderValue(v) {
			t.Fatalf("ValidHeaderValue(%q) = true, want false", v)
		}
	}
}
