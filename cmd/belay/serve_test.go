package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/belay-lang/belay/interp"
)

// RUN-2: the HTTP listener is INTEGRATION-tested. Sockets and timing are real;
// the deterministic surface stays `belay run --route` (RUN-1). These tests spin
// up a real loopback listener, use a cookie-jar client, and pin the ratified
// transport laws: governed deployment flag, loopback-only v1, opaque cookie
// minted by the harness, per-process sessions, and coarse outward errors.

const serveProgram = `role Student

route POST /login public
  (session: Session<Guest>, email: Tainted<String>, secret: Tainted<String>,
   identity: IdentityCapability) -> Result<Session<R>, AuthError>
{
  identity.login(session, email, secret)
}

route GET /student/:id/report
  (p: Principal<Student>, db: DbRead, id: Int) -> Result<Row, LookupError>
{
  db.row_for(p, id)
}
`

// newServeRuntime loads serveProgram from a temporary repository whose
// human-owned policy grants the requested flags, exactly as a deployment would.
func newServeRuntime(t *testing.T, grants ...string) *serveRuntime {
	t.Helper()
	path := writeRepoProgram(t, "serve.belay", serveProgram, grants...)
	var out, errText bytes.Buffer
	rt, code := loadServe(path, serveConfig{seed: 1, fuel: interp.DefaultFuel, world: "demo"}, strings.NewReader(""), &out, &errText)
	if rt == nil {
		t.Fatalf("loadServe = code %d, want a runtime (stderr %q)", code, errText.String())
	}
	return rt
}

// startHandler serves a runtime's handler on a real ephemeral loopback port.
func startHandler(t *testing.T, rt *serveRuntime) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	srv := &http.Server{Handler: rt.handler()}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close() })
	return "http://" + ln.Addr().String()
}

// jarClient is a browser-like client: cookies persist across requests.
func jarClient(t *testing.T) *http.Client {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatalf("cookie jar: %v", err)
	}
	return &http.Client{Jar: jar, Timeout: 5 * time.Second}
}

// login posts the seeded credential as a URL-encoded form and returns the
// response and body. The response is closed before return.
func login(t *testing.T, client *http.Client, base, email, secret string) (*http.Response, string) {
	t.Helper()
	resp, err := client.PostForm(base+"/login", url.Values{
		"email":  {email},
		"secret": {secret},
	})
	if err != nil {
		t.Fatalf("POST /login: %v", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read login body: %v", err)
	}
	return resp, string(body)
}

// sessionCookie selects the listener's cookie from a response.
func sessionCookie(t *testing.T, resp *http.Response) *http.Cookie {
	t.Helper()
	for _, c := range resp.Cookies() {
		if c.Name == serveCookieName {
			return c
		}
	}
	t.Fatalf("Set-Cookie has no %s: %v", serveCookieName, resp.Cookies())
	return nil
}

// TestServeLoginCookieAndAuthenticatedGet is the happy path: login mints an
// opaque cookie, and the cookie resolves to a live session whose Principal
// reads its own row (200). Another student's row is 404 (anti-oracle).
func TestServeLoginCookieAndAuthenticatedGet(t *testing.T) {
	rt := newServeRuntime(t, "--listen")
	base := startHandler(t, rt)
	client := jarClient(t)

	resp, body := login(t, client, base, "student@demo.belay", "demo-student")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("login status = %d, body %q", resp.StatusCode, body)
	}
	if !strings.Contains(body, "<session Student>") {
		t.Fatalf("login body = %q, want the authenticated session", body)
	}
	c := sessionCookie(t, resp)
	if c.HttpOnly != true || c.Path != "/" {
		t.Errorf("cookie attributes = %+v, want HttpOnly and Path=/", c)
	}
	if c.Value == "" {
		t.Fatal("cookie value is empty")
	}
	if _, err := strconv.Atoi(c.Value); err == nil {
		t.Fatalf("cookie value %q is the raw integer session id", c.Value)
	}
	raw, err := base64.RawURLEncoding.DecodeString(c.Value)
	if err != nil || len(raw) != 32 {
		t.Fatalf("cookie value %q is not a 32-byte opaque token (err %v)", c.Value, err)
	}

	// The same jar carries the cookie to the authenticated route.
	resp, err = client.Get(base + "/student/1/report")
	if err != nil {
		t.Fatalf("GET own row: %v", err)
	}
	own, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("own row status = %d, body %q", resp.StatusCode, own)
	}

	// s1 reading s2's row is the SAME answer as a missing row: 404, never a
	// distinct denial that would be an existence oracle.
	resp, err = client.Get(base + "/student/5/report")
	if err != nil {
		t.Fatalf("GET other row: %v", err)
	}
	other, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("other row status = %d, want 404 (body %q)", resp.StatusCode, other)
	}
	if !strings.Contains(string(other), "LookupError.missing") {
		t.Fatalf("other row body = %q, want the coarse missing outcome", other)
	}
}

// TestServeDeniedLoginIs401 pins D-RESP over the socket: a bad credential is a
// 401 with the stable public outcome and no internal detail.
func TestServeDeniedLoginIs401(t *testing.T) {
	rt := newServeRuntime(t, "--listen")
	base := startHandler(t, rt)
	resp, body := login(t, jarClient(t), base, "student@demo.belay", "wrong")
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401 (body %q)", resp.StatusCode, body)
	}
	if !strings.Contains(body, "AuthError.denied") {
		t.Fatalf("body = %q, want the denied outcome", body)
	}
	if len(resp.Cookies()) != 0 {
		t.Errorf("a denied login set cookies: %v", resp.Cookies())
	}
}

// TestServeUnknownRouteIs404 pins the coarse transport: an undeclared
// method/path is 404, never a route inventory.
func TestServeUnknownRouteIs404(t *testing.T) {
	rt := newServeRuntime(t, "--listen")
	base := startHandler(t, rt)
	resp, err := http.Get(base + "/nope")
	if err != nil {
		t.Fatalf("GET /nope: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", resp.StatusCode)
	}
}

// TestServeLowercaseMethodIs404 pins the exact method match: the route law
// spells `GET`, and the transport invents nothing by folding case. A lowercase
// `get` is not the declared route, so it is the same coarse 404 as any other
// miss — even when the request carries a live session that would otherwise
// reach the body.
func TestServeLowercaseMethodIs404(t *testing.T) {
	rt := newServeRuntime(t, "--listen")
	base := startHandler(t, rt)
	client := jarClient(t)
	resp, body := login(t, client, base, "student@demo.belay", "demo-student")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("login status = %d, body %q", resp.StatusCode, body)
	}

	req, err := http.NewRequest("get", base+"/student/1/report", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err = client.Do(req)
	if err != nil {
		t.Fatalf("lowercase get: %v", err)
	}
	defer resp.Body.Close()
	got, _ := io.ReadAll(resp.Body)
	if resp.StatusCode == http.StatusOK {
		t.Fatalf("lowercase get status = 200, want a refusal (body %q)", got)
	}
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("lowercase get status = %d, want 404 (body %q)", resp.StatusCode, got)
	}
}

// TestServePrincipalRouteWithoutCookieIs401 pins the adapter preflight: a
// Principal route with no live cookie is denied BEFORE the body runs.
func TestServePrincipalRouteWithoutCookieIs401(t *testing.T) {
	rt := newServeRuntime(t, "--listen")
	base := startHandler(t, rt)
	resp, err := http.Get(base + "/student/1/report")
	if err != nil {
		t.Fatalf("GET without cookie: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", resp.StatusCode)
	}
}

// TestServeRestartForgetsSessions is the D-SESS pin: a fresh process has a
// fresh in-memory store, so the old opaque token resolves to nothing and the
// Principal route is 401. Restart means re-login.
func TestServeRestartForgetsSessions(t *testing.T) {
	path := writeRepoProgram(t, "serve.belay", serveProgram, "--listen")
	load := func() *serveRuntime {
		var out, errText bytes.Buffer
		rt, code := loadServe(path, serveConfig{seed: 1, fuel: interp.DefaultFuel, world: "demo"}, strings.NewReader(""), &out, &errText)
		if rt == nil {
			t.Fatalf("loadServe = code %d (stderr %q)", code, errText.String())
		}
		return rt
	}

	first := load()
	base := startHandler(t, first)
	resp, _ := login(t, jarClient(t), base, "student@demo.belay", "demo-student")
	token := sessionCookie(t, resp).Value

	// A second runtime is a second process: a new Gym with an empty store.
	second := load()
	secondBase := startHandler(t, second)
	req, err := http.NewRequest(http.MethodGet, secondBase+"/student/1/report", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.AddCookie(&http.Cookie{Name: serveCookieName, Value: token})
	resp2, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET restarted server: %v", err)
	}
	defer resp2.Body.Close()
	if resp2.StatusCode != http.StatusUnauthorized {
		t.Fatalf("restarted status = %d, want 401 (old session forgotten)", resp2.StatusCode)
	}
}

// TestServeBannerAlwaysPrinted pins the unconditional consent surface: even a
// program with no governed selection beyond the listener itself prints the
// headline, the listen address, and the D-NET/D-SESS lines before serving.
func TestServeBannerAlwaysPrinted(t *testing.T) {
	rt := newServeRuntime(t, "--listen")
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	var banner, errText bytes.Buffer
	done := make(chan int, 1)
	go func() {
		done <- rt.serve(ctx, ln, interp.SelfConfinement{Applied: true, ABI: 4, PortRuled: true, Mechanism: "landlock"}, &banner, &errText)
	}()

	// Wait for the listener to accept, then shut it down.
	base := "http://" + ln.Addr().String()
	deadline := time.Now().Add(3 * time.Second)
	for {
		resp, err := http.Get(base + "/nope")
		if err == nil {
			resp.Body.Close()
			break
		}
		if time.Now().After(deadline) {
			cancel()
			t.Fatalf("listener did not accept: %v (stderr %q)", err, errText.String())
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	if code := <-done; code != 0 {
		t.Fatalf("serve exit = %d, want 0 (stderr %q)", code, errText.String())
	}

	got := banner.String()
	if !strings.HasPrefix(got, "headline: ") {
		t.Errorf("banner does not start with the headline:\n%s", got)
	}
	if !strings.Contains(got, "listen: "+ln.Addr().String()) {
		t.Errorf("banner does not name the listen address:\n%s", got)
	}
	if !strings.Contains(got, "serve: listening on http://"+ln.Addr().String()) {
		t.Errorf("banner does not announce the serving address:\n%s", got)
	}
	if !strings.Contains(got, "D-NET") || !strings.Contains(got, "deployment-owned HTTP") {
		t.Errorf("banner does not state the transport boundary:\n%s", got)
	}
	if !strings.Contains(got, "per-process") || !strings.Contains(got, "restart = re-login") {
		t.Errorf("banner does not state the per-process session rule:\n%s", got)
	}
	if !strings.Contains(got, "policy: grant --listen pre-authorized by ") {
		t.Errorf("banner does not record the governed grant:\n%s", got)
	}
}

// TestServeUngrantedListenIsEPolicy pins fail-closed deployment authority: the
// same source runs with the grant, and is E_POLICY without it. No socket opens.
func TestServeUngrantedListenIsEPolicy(t *testing.T) {
	path := writeRepoProgram(t, "serve.belay", serveProgram) // no grants
	code, _, stderr := runCLI(t, "", "serve", "--listen", "127.0.0.1:0", path)
	if code != 2 {
		t.Fatalf("exit = %d, want 2 (stderr %q)", code, stderr)
	}
	errs := decodeErrList(t, stderr)
	if len(errs) == 0 || errs[0].Code != "E_POLICY" {
		t.Fatalf("diagnostic = %s, want E_POLICY", stderr)
	}
	if !strings.Contains(strings.Join(errs[0].Hints, "\n"), "grant --listen") {
		t.Fatalf("hints = %v, want the grant --listen repair", errs[0].Hints)
	}
}

// TestServeNonLoopbackRefused pins the v1 transport boundary: a public bind is
// a later deployment decision, not a local flag's side effect.
func TestServeNonLoopbackRefused(t *testing.T) {
	path := writeRepoProgram(t, "serve.belay", serveProgram, "--listen")
	for _, spec := range []string{"0.0.0.0:0", ":0", "192.0.2.1:8080"} {
		code, _, stderr := runCLI(t, "", "serve", "--listen", spec, path)
		if code != 2 {
			t.Fatalf("--listen %q exit = %d, want 2 (stderr %q)", spec, code, stderr)
		}
		if !strings.Contains(stderr, "loopback") {
			t.Fatalf("--listen %q stderr = %q, want the loopback refusal", spec, stderr)
		}
	}
}

// TestLoopbackListenAddr pins the accepted spellings.
func TestLoopbackListenAddr(t *testing.T) {
	ok := []string{"127.0.0.1:8080", "127.0.0.1:0", "localhost:0", "[::1]:8080"}
	for _, spec := range ok {
		if _, err := loopbackListenAddr(spec); err != nil {
			t.Errorf("loopbackListenAddr(%q) = %v, want ok", spec, err)
		}
	}
	bad := []string{"0.0.0.0:80", ":80", "example.com:80", "127.0.0.1", "127.0.0.1:", "127.0.0.1:http"}
	for _, spec := range bad {
		if got, err := loopbackListenAddr(spec); err == nil {
			t.Errorf("loopbackListenAddr(%q) = %q, want an error", spec, got)
		}
	}
}
