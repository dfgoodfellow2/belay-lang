package main

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/belay-lang/belay/interp"
)

// T-2 wire tests: the Reply surface over a real loopback socket. The status is
// chosen only by a declared case; Content-Type is derived; every response is
// nosniff; a 201 Location is validated; and a 409/422 reason never enters the
// body (the anti-oracle rule).

const replyServeProgram = `enum Conflict {
  duplicate
}

type Account {
  id: Int
}

route GET /ok public -> Reply<Int, Conflict>
{
  Reply.ok(7)
}

route POST /created public_write
  (n: Int)
  -> Reply<Account, Conflict>
  requires at_most(10, n)
{
  Reply.created(value: Account(id: n), location: "/accounts/" ++ n.to_str())
}

route GET /gone public -> Reply<Int, Conflict>
{
  Reply.no_content
}

route GET /conflict public -> Reply<Int, Conflict>
{
  Reply.conflict(Conflict.duplicate)
}

route GET /unprocessable public -> Reply<Int, Conflict>
{
  Reply.unprocessable(Conflict.duplicate)
}

route GET /boom public -> Reply<Int, Conflict>
{
  Reply.err(Conflict.duplicate)
}

route GET /plain public (x: Int) -> Int
{
  x
}

body Claim {
  value: Int
}

route POST /json public_write
  (n: Int)
  body Claim
  -> Reply<Int, Conflict>
  requires at_most(10, n)
{
  Reply.ok(body.value)
}
`

func newReplyServeRuntime(t *testing.T) *serveRuntime {
	t.Helper()
	path := writeRepoProgram(t, "reply.belay", replyServeProgram, "--listen")
	var out, errText bytes.Buffer
	rt, code := loadServe(path, serveConfig{seed: 1, fuel: interp.DefaultFuel, world: "demo"}, strings.NewReader(""), &out, &errText)
	if rt == nil {
		t.Fatalf("loadServe = code %d, want a runtime (stderr %q)", code, errText.String())
	}
	return rt
}

func getReply(t *testing.T, base, path string) (*http.Response, string) {
	t.Helper()
	resp, err := (&http.Client{}).Get(base + path)
	if err != nil {
		t.Fatalf("GET %s: %v", path, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return resp, string(raw)
}

// TestServeReplyStatuses pins every declared Reply case over the socket, plus
// the form-route Content-Type and the unconditional nosniff header.
func TestServeReplyStatuses(t *testing.T) {
	base := startHandler(t, newReplyServeRuntime(t))

	ok, body := getReply(t, base, "/ok")
	if ok.StatusCode != http.StatusOK {
		t.Fatalf("GET /ok = %d, want 200 (body %q)", ok.StatusCode, body)
	}
	if strings.TrimSpace(body) != "7" {
		t.Fatalf("GET /ok body = %q, want 7", body)
	}
	if got := ok.Header.Get("Content-Type"); got != "application/json" {
		t.Fatalf("GET /ok Content-Type = %q, want application/json (a Reply)", got)
	}

	// A plain form-route 200 keeps text/plain.
	plain, plainBody := getReply(t, base, "/plain?x=3")
	if plain.StatusCode != http.StatusOK || strings.TrimSpace(plainBody) != "3" {
		t.Fatalf("GET /plain = %d %q, want 200/3", plain.StatusCode, plainBody)
	}
	if got := plain.Header.Get("Content-Type"); got != "text/plain; charset=utf-8" {
		t.Fatalf("GET /plain Content-Type = %q, want text/plain; charset=utf-8", got)
	}

	created, createdBody := postReply(t, base, "/created?n=9", "", "")
	if created.StatusCode != http.StatusCreated {
		t.Fatalf("POST /created = %d, want 201 (body %q)", created.StatusCode, createdBody)
	}
	if got := created.Header.Get("Location"); got != "/accounts/9" {
		t.Fatalf("Location = %q, want /accounts/9", got)
	}
	if got := created.Header.Get("Content-Type"); got != "application/json" {
		t.Fatalf("201 Content-Type = %q, want application/json", got)
	}
	if strings.TrimSpace(createdBody) != `{"id":9}` {
		t.Fatalf("201 body = %q, want {\"id\":9}", createdBody)
	}

	gone, goneBody := doReply(t, http.MethodGet, base+"/gone", "", "")
	if gone.StatusCode != http.StatusNoContent {
		t.Fatalf("GET /gone = %d, want 204", gone.StatusCode)
	}
	if goneBody != "" {
		t.Fatalf("204 body = %q, want empty", goneBody)
	}
	if got := gone.Header.Get("Content-Type"); got != "" {
		t.Fatalf("204 Content-Type = %q, want none", got)
	}

	conflict, conflictBody := getReply(t, base, "/conflict")
	if conflict.StatusCode != http.StatusConflict {
		t.Fatalf("GET /conflict = %d, want 409", conflict.StatusCode)
	}
	if !strings.Contains(conflictBody, `"status":409`) || !strings.Contains(conflictBody, `"error":"Conflict"`) {
		t.Fatalf("409 body = %q, want the coarse Conflict envelope", conflictBody)
	}
	if strings.Contains(conflictBody, "duplicate") {
		t.Fatalf("409 body leaked the reason: %q", conflictBody)
	}

	unprocessable, unBody := getReply(t, base, "/unprocessable")
	if unprocessable.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("GET /unprocessable = %d, want 422", unprocessable.StatusCode)
	}
	if !strings.Contains(unBody, `"error":"Unprocessable"`) || strings.Contains(unBody, "duplicate") {
		t.Fatalf("422 body = %q, want coarse Unprocessable without the reason", unBody)
	}

	boom, boomBody := getReply(t, base, "/boom")
	if boom.StatusCode != http.StatusInternalServerError {
		t.Fatalf("GET /boom = %d, want 500", boom.StatusCode)
	}
	if strings.TrimSpace(boomBody) != `{"status":500,"error":"internal"}` {
		t.Fatalf("500 body = %q, want the opaque envelope", boomBody)
	}

	// nosniff is on EVERY response above; also on a transport miss.
	for name, resp := range map[string]*http.Response{
		"ok": ok, "plain": plain, "created": created, "gone": gone,
		"conflict": conflict, "unprocessable": unprocessable, "boom": boom,
	} {
		if got := resp.Header.Get("X-Content-Type-Options"); got != "nosniff" {
			t.Errorf("%s: X-Content-Type-Options = %q, want nosniff", name, got)
		}
	}
	missing, _ := getReply(t, base, "/absent")
	if missing.StatusCode != http.StatusNotFound {
		t.Fatalf("GET /absent = %d, want 404", missing.StatusCode)
	}
	if got := missing.Header.Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatalf("404 X-Content-Type-Options = %q, want nosniff", got)
	}
}

// TestServeAtMostOverCapIs400 pins the T-3 pagination bound over the socket:
// the route's `requires at_most(10, n)` is a fail-closed runtime client guard,
// not a clamp. n=10 (the cap) passes; n=11 is refused with the coarse 400
// envelope and nosniff, and no bound detail reaches the client.
func TestServeAtMostOverCapIs400(t *testing.T) {
	base := startHandler(t, newReplyServeRuntime(t))
	atCap, atCapBody := postReply(t, base, "/created?n=10", "", "")
	if atCap.StatusCode != http.StatusCreated {
		t.Fatalf("POST /created?n=10 = %d, want 201 (body %q)", atCap.StatusCode, atCapBody)
	}
	over, overBody := postReply(t, base, "/created?n=11", "", "")
	if over.StatusCode != http.StatusBadRequest {
		t.Fatalf("POST /created?n=11 = %d, want 400 (body %q)", over.StatusCode, overBody)
	}
	if !strings.Contains(overBody, "BadRequest.parameter") {
		t.Fatalf("over-cap body = %q, want the coarse BadRequest.parameter envelope", overBody)
	}
	if strings.Contains(overBody, "at_most") || strings.Contains(overBody, "= 11") {
		t.Fatalf("over-cap body leaked the bound detail: %q", overBody)
	}
	if got := over.Header.Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatalf("over-cap X-Content-Type-Options = %q, want nosniff", got)
	}
}

// TestServeReplyJSONBodyRoute pins Content-Type derivation from the route kind:
// a declared body makes the 200 application/json, and the bound Int is valid
// JSON.
func TestServeReplyJSONBodyRoute(t *testing.T) {
	base := startHandler(t, newReplyServeRuntime(t))
	resp, body := postReply(t, base, "/json?n=1", "application/json", `{"value":5}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("POST /json = %d, want 200 (body %q)", resp.StatusCode, body)
	}
	if got := resp.Header.Get("Content-Type"); got != "application/json" {
		t.Fatalf("POST /json Content-Type = %q, want application/json", got)
	}
	if strings.TrimSpace(body) != "5" {
		t.Fatalf("POST /json body = %q, want 5", body)
	}
}

// TestServeReplyDeterministic: the same request sequence yields byte-identical
// bodies.
func TestServeReplyDeterministic(t *testing.T) {
	base := startHandler(t, newReplyServeRuntime(t))
	for i := 0; i < 3; i++ {
		resp, body := getReply(t, base, "/ok")
		if resp.StatusCode != http.StatusOK || strings.TrimSpace(body) != "7" {
			t.Fatalf("run %d: %d %q, want 200/7", i, resp.StatusCode, body)
		}
	}
}

// TestServeReplyInvalidLocationRefused pins the sink validation: a
// protocol-relative or CRLF-bearing Location is a server bug and becomes a loud
// 500, never a sanitized header.
func TestServeReplyInvalidLocationRefused(t *testing.T) {
	rt := newReplyServeRuntime(t)
	for _, loc := range []string{"//evil.example/x", "/ok\r\nX-Injected: 1", "relative", ""} {
		rec := httptest.NewRecorder()
		rt.writeRouteResult(rec, nil, interp.RouteResponse{
			Status:   interp.RouteStatusCreated,
			Value:    interp.IntValue(1),
			Location: loc,
			JSON:     true,
		})
		if rec.Code != http.StatusInternalServerError {
			t.Fatalf("Location %q status = %d, want 500", loc, rec.Code)
		}
		if got := rec.Header().Get("Location"); got != "" {
			t.Fatalf("Location %q emitted header %q, want none", loc, got)
		}
		if strings.Contains(rec.Body.String(), "X-Injected") {
			t.Fatalf("Location %q leaked into the body: %q", loc, rec.Body.String())
		}
	}
}

func postReply(t *testing.T, base, path, contentType, body string) (*http.Response, string) {
	t.Helper()
	return doReply(t, http.MethodPost, base+path, contentType, body)
}

func doReply(t *testing.T, method, url, contentType, body string) (*http.Response, string) {
	t.Helper()
	req, err := http.NewRequest(method, url, strings.NewReader(body))
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	resp, err := (&http.Client{}).Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, url, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	return resp, string(raw)
}
