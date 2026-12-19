package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/belay-lang/belay/interp"
)

// TestServeHxFragment pins the serve-side write: an Hx fragment response is
// text/html with the declared HX-* headers and the body verbatim.
func TestServeHxFragment(t *testing.T) {
	rt := &serveRuntime{log: &bytes.Buffer{}}
	rec := httptest.NewRecorder()
	rt.writeRouteResult(rec, nil, interp.RouteResponse{
		Status: interp.RouteStatusOK,
		HTML:   "<p>hello</p>",
		Headers: map[string]string{
			"HX-Trigger":  "todo:new",
			"HX-Redirect": "/todos",
		},
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if got := rec.Header().Get("Content-Type"); got != "text/html; charset=utf-8" {
		t.Fatalf("Content-Type = %q, want text/html; charset=utf-8", got)
	}
	if got := rec.Header().Get("HX-Trigger"); got != "todo:new" {
		t.Fatalf("HX-Trigger = %q, want todo:new", got)
	}
	if got := rec.Header().Get("HX-Redirect"); got != "/todos" {
		t.Fatalf("HX-Redirect = %q, want /todos", got)
	}
	if got := strings.TrimSpace(rec.Body.String()); got != "<p>hello</p>" {
		t.Fatalf("body = %q, want <p>hello</p>", got)
	}
}

// TestServeHxFragmentBadHeaderRefused pins the serve-side belt-and-suspenders:
// a hand-built bad header value is refused as a coarse 500, never emitted.
func TestServeHxFragmentBadHeaderRefused(t *testing.T) {
	rt := &serveRuntime{log: &bytes.Buffer{}}
	rec := httptest.NewRecorder()
	rt.writeRouteResult(rec, nil, interp.RouteResponse{
		Status: interp.RouteStatusOK,
		HTML:   "<p>hello</p>",
		Headers: map[string]string{
			"HX-Trigger": "bad\rtrigger",
		},
	})
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", rec.Code)
	}
	if got := rec.Header().Get("HX-Trigger"); got != "" {
		t.Fatalf("HX-Trigger = %q, want none (refused)", got)
	}
	if strings.Contains(rec.Body.String(), "bad") {
		t.Fatalf("bad header leaked into the body: %q", rec.Body.String())
	}
}
