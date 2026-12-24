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
	"os"
	"strconv"
	"strings"
	"sync"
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

# I3 declare-first: the CRUD route's shape is a declared table; the seeded demo
# permutation rides it (row 1 owned by s1).
rows Students {
  name: String
}

route POST /login public
  (session: Session<Guest>, email: Tainted<String>, secret: Tainted<String>,
   identity: IdentityCapability) -> Result<Session<R>, AuthError>
{
  let checked = identity.verify(email, secret)
  dispatch checked on Result {
    when ok(p) { identity.login(p) }
    when err(e) { Result.err(e) }
  }
}

route GET /student/:id/report
  (p: Principal<Student>, db: DbRead, id: Int) -> Result<Row, LookupError>
{
  db.row_for(p, id)
}

route GET /tick public
  (clock: ClockCapability, x: Tainted<String>) -> Int
{
  clock.now()
}

route GET /now public
  (t: TimeCapability) -> Int
{
  t.now()
}

route POST /student/:id/write
  (p: Principal<Student, Write>, id: Int) -> Result<Int, AuthError>
{
  Result.ok(id)
}
`

// newServeRuntime loads serveProgram from a temporary repository whose
// human-owned policy grants the requested flags, exactly as a deployment would.
func newServeRuntime(t *testing.T, grants ...string) *serveRuntime {
	t.Helper()
	path := writeRepoProgram(t, "serve.belay", serveProgram, grants...)
	var out, errText bytes.Buffer
	rt, code := loadServe(oneSourceFile(path), path, serveConfig{seed: 1, fuel: interp.DefaultFuel, world: "demo"}, &out, &errText)
	if rt == nil {
		t.Fatalf("loadServe = code %d, want a runtime (stderr %q)", code, errText.String())
	}
	return rt
}

// newServeRuntimeWithPolicy is newServeRuntime plus raw policy lines (for
// example `session_ttl_seconds 1`) in the same human-owned file. The grants
// become ordinary `grant` lines, exactly as a deployment would write them.
func newServeRuntimeWithPolicy(t *testing.T, policyLines []string, grants ...string) *serveRuntime {
	t.Helper()
	path := writeRepoProgram(t, "serve.belay", serveProgram, grants...)
	var policy strings.Builder
	policy.WriteString("# .belay-policy — human-owned (test fixture)\n")
	for _, grant := range grants {
		policy.WriteString("grant " + grant + "\n")
	}
	for _, line := range policyLines {
		policy.WriteString(line + "\n")
	}
	if err := os.WriteFile(policyPathFor(path), []byte(policy.String()), 0o644); err != nil {
		t.Fatalf("rewrite policy: %v", err)
	}
	var out, errText bytes.Buffer
	rt, code := loadServe(oneSourceFile(path), path, serveConfig{seed: 1, fuel: interp.DefaultFuel, world: "demo"}, &out, &errText)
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
	srv := &http.Server{
		Handler:           rt.handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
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

// TestServeLoginAttemptBudget pins P6-B1d's demo-tier floor: a per-client
// failed-login budget that refuses over-budget attempts with the SAME coarse
// 401 as a wrong credential, adds no account/attempt oracle, and leaves a
// correct credential working below the budget.
func TestServeLoginAttemptBudget(t *testing.T) {
	t.Run("correct credential below budget", func(t *testing.T) {
		rt := newServeRuntime(t, "--listen")
		base := startHandler(t, rt)
		for i := 0; i < serveLoginAttemptBudget-1; i++ {
			resp, body := login(t, jarClient(t), base, "student@demo.belay", "wrong")
			if resp.StatusCode != http.StatusUnauthorized {
				t.Fatalf("failure %d status = %d, want 401 (body %q)", i, resp.StatusCode, body)
			}
		}
		resp, body := login(t, jarClient(t), base, "student@demo.belay", "demo-student")
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("login after %d failures = %d, want 200 below the budget (body %q)", serveLoginAttemptBudget-1, resp.StatusCode, body)
		}
	})

	t.Run("over budget is the uniform 401", func(t *testing.T) {
		rt := newServeRuntime(t, "--listen")
		var log bytes.Buffer
		rt.log = &log
		base := startHandler(t, rt)

		wrongBody := ""
		for i := 0; i < serveLoginAttemptBudget; i++ {
			resp, body := login(t, jarClient(t), base, "student@demo.belay", "wrong")
			if resp.StatusCode != http.StatusUnauthorized {
				t.Fatalf("failure %d status = %d, want 401 (body %q)", i, resp.StatusCode, body)
			}
			if len(resp.Cookies()) != 0 {
				t.Fatalf("failure %d set a cookie: %v", i, resp.Cookies())
			}
			wrongBody = body
		}

		// Correct credentials after the budget are refused exactly like a
		// wrong credential: same status, same bytes, no cookie, no oracle.
		resp, body := login(t, jarClient(t), base, "student@demo.belay", "demo-student")
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("over-budget correct login = %d, want the uniform 401 (body %q)", resp.StatusCode, body)
		}
		if body != wrongBody {
			t.Fatalf("over-budget body = %q, wrong-credential body = %q (an oracle)", body, wrongBody)
		}
		if len(resp.Cookies()) != 0 {
			t.Fatalf("over-budget login set a cookie: %v", resp.Cookies())
		}
		want := "login attempt budget " + strconv.Itoa(serveLoginAttemptBudget)
		if !strings.Contains(log.String(), want) {
			t.Fatalf("operator log does not name the budget %q: %q", want, log.String())
		}
	})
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
		rt, code := loadServe(oneSourceFile(path), path, serveConfig{seed: 1, fuel: interp.DefaultFuel, world: "demo"}, &out, &errText)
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
	var progOut, banner bytes.Buffer
	done := make(chan int, 1)
	go func() {
		done <- rt.serve(ctx, ln, interp.SelfConfinement{Applied: true, ABI: 4, PortRuled: true, Mechanism: "landlock"}, &progOut, &banner)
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
			t.Fatalf("listener did not accept: %v (stderr %q)", err, banner.String())
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	if code := <-done; code != 0 {
		t.Fatalf("serve exit = %d, want 0 (stderr %q)", code, banner.String())
	}
	if progOut.Len() != 0 {
		t.Errorf("stdout is not pure program output; the banner leaked onto it:\n%s", progOut.String())
	}

	got := banner.String()
	if !strings.HasPrefix(got, "headline: ") {
		t.Errorf("banner does not start with the headline:\n%s", got)
	}
	if !strings.Contains(got, "listen: "+ln.Addr().String()) {
		t.Errorf("banner does not name the listen address:\n%s", got)
	}
	if !strings.Contains(got, "time: deployment wall clock") {
		t.Errorf("banner does not state the time tier:\n%s", got)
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

// TestServeCookieTokenCapAndEviction pins the bounded token map: at the cap the
// oldest token is evicted loudly, and the map never exceeds its stated limit.
func TestServeCookieTokenCapAndEviction(t *testing.T) {
	rt := newServeRuntime(t, "--listen")
	var log bytes.Buffer
	rt.log = &log
	rt.cookieCap = 3
	base := startHandler(t, rt)

	tokens := make([]string, 0, 5)
	for i := 0; i < 5; i++ {
		resp, body := login(t, jarClient(t), base, "student@demo.belay", "demo-student")
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("login %d status = %d, body %q", i, resp.StatusCode, body)
		}
		tokens = append(tokens, sessionCookie(t, resp).Value)
	}

	rt.mu.Lock()
	defer rt.mu.Unlock()
	if len(rt.cookies) != 3 {
		t.Fatalf("token map size = %d, want the cap 3", len(rt.cookies))
	}
	for i, token := range tokens {
		_, present := rt.cookies[token]
		wantPresent := i >= 2
		if present != wantPresent {
			t.Errorf("token %d present = %v, want %v (oldest evicted first)", i, present, wantPresent)
		}
	}
	if !strings.Contains(log.String(), "evicted the oldest token") {
		t.Errorf("eviction was not logged loudly; log = %q", log.String())
	}
}

// TestServeCookieRotationInvalidatesOldToken pins rotation: minting a fresh
// token for the same session invalidates every earlier token for it.
func TestServeCookieRotationInvalidatesOldToken(t *testing.T) {
	rt := newServeRuntime(t, "--listen")
	base := startHandler(t, rt)
	resp, body := login(t, jarClient(t), base, "student@demo.belay", "demo-student")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("login status = %d, body %q", resp.StatusCode, body)
	}
	first := sessionCookie(t, resp).Value

	rt.mu.Lock()
	id, ok := rt.cookies[first]
	rt.mu.Unlock()
	if !ok {
		t.Fatal("first token is not in the map")
	}
	s, ok := rt.gym.ResolveSession(id)
	if !ok {
		t.Fatal("session for the first token is not live")
	}

	rt.mu.Lock()
	second, err := rt.mintCookie(s)
	live := 0
	for token, gotID := range rt.cookies {
		if gotID == id {
			live++
			if token != second {
				t.Errorf("stale token survives rotation: %q", token)
			}
		}
	}
	rt.mu.Unlock()
	if err != nil {
		t.Fatalf("mintCookie: %v", err)
	}
	if live != 1 {
		t.Fatalf("tokens for session %d = %d, want exactly 1 after rotation", id, live)
	}
	rt.mu.Lock()
	_, oldPresent := rt.cookies[first]
	_, newPresent := rt.cookies[second]
	rt.mu.Unlock()
	if oldPresent {
		t.Error("old token still resolves after rotation")
	}
	if !newPresent {
		t.Error("new token is not in the map after rotation")
	}
}

// TestServeExpiredSessionCleansUp pins TTL-expiry cleanup: an expired handle is
// a 401 AuthError.expired (the documented body, reachable live), and both the
// cookie token and the gym session record are removed when observed.
func TestServeExpiredSessionCleansUp(t *testing.T) {
	rt := newServeRuntime(t, "--listen")
	rt.gym.SetSessionTTL(500) // 0.5 s of logical clock
	base := startHandler(t, rt)
	client := jarClient(t)

	resp, body := login(t, client, base, "student@demo.belay", "demo-student")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("login status = %d, body %q", resp.StatusCode, body)
	}
	token := sessionCookie(t, resp).Value
	rt.mu.Lock()
	id := rt.cookies[token]
	rt.mu.Unlock()

	// R4: the logical clock advances one step per request served, so the 500 ms
	// TTL is already inside its expiry window by the next authenticated request.
	// The session revalidation in the serialized run is what observes it, and
	// the stale handle is removed on that observation.
	resp, err := client.Get(base + "/student/1/report")
	if err != nil {
		t.Fatalf("GET expired session: %v", err)
	}
	defer resp.Body.Close()
	got, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expired status = %d, want 401 (body %q)", resp.StatusCode, got)
	}
	if !strings.Contains(string(got), "AuthError.expired") {
		t.Fatalf("expired body = %q, want the documented AuthError.expired", got)
	}
	rt.mu.Lock()
	_, tokenPresent := rt.cookies[token]
	rt.mu.Unlock()
	if tokenPresent {
		t.Error("expired cookie token was not removed from the token map")
	}
	if _, live := rt.gym.ResolveSession(id); live {
		t.Error("expired session record was not removed from the store")
	}
}

// TestServePolicySessionTTLExpiresOnRequests pins R4's first half: the demo
// tier honors the policy's session_ttl_seconds, and because the gym clock
// advances one step per request served, a small TTL actually expires on serve
// (a real listener, no test-only SetSessionTTL call). The outward body is the
// documented AuthError.expired, and the expired record and token are removed.
func TestServePolicySessionTTLExpiresOnRequests(t *testing.T) {
	rt := newServeRuntimeWithPolicy(t, []string{"session_ttl_seconds 1"}, "--listen")
	base := startHandler(t, rt)
	client := jarClient(t)

	resp, body := login(t, client, base, "student@demo.belay", "demo-student")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("login status = %d, body %q", resp.StatusCode, body)
	}
	token := sessionCookie(t, resp).Value
	rt.mu.Lock()
	id := rt.cookies[token]
	rt.mu.Unlock()

	// Each served request is one logical second (the same step clock.now uses);
	// within a small number of requests the 1 s policy TTL must expire.
	var expired bool
	var lastStatus int
	var lastBody string
	for i := 0; i < 5; i++ {
		r, err := client.Get(base + "/student/1/report")
		if err != nil {
			t.Fatalf("GET report (request %d): %v", i+1, err)
		}
		b, _ := io.ReadAll(r.Body)
		r.Body.Close()
		lastStatus, lastBody = r.StatusCode, string(b)
		if r.StatusCode == http.StatusOK {
			continue
		}
		if r.StatusCode != http.StatusUnauthorized || !strings.Contains(lastBody, "AuthError.expired") {
			t.Fatalf("request %d = %d %q, want 401 AuthError.expired", i+1, r.StatusCode, lastBody)
		}
		expired = true
		break
	}
	if !expired {
		t.Fatalf("session never expired under a 1 s policy TTL; last = %d %q", lastStatus, lastBody)
	}

	rt.mu.Lock()
	_, tokenPresent := rt.cookies[token]
	rt.mu.Unlock()
	if tokenPresent {
		t.Error("expired cookie token was not removed from the token map")
	}
	if _, live := rt.gym.ResolveSession(id); live {
		t.Error("expired session record was not removed from the store")
	}
}

// TestServeClockStepsPerRequestDeterministic pins R4's second half: the gym's
// logical clock is a function of the request COUNT (the same unit clock.now
// uses), not wall-clock time. Two fresh runtimes served the same request
// sequence observe identical timestamps.
func TestServeClockStepsPerRequestDeterministic(t *testing.T) {
	baseA := startHandler(t, newServeRuntime(t, "--listen"))
	clientA := jarClient(t)
	firstA := tickMillis(t, clientA, baseA)
	secondA := tickMillis(t, clientA, baseA)
	if secondA <= firstA {
		t.Fatalf("clock did not advance across requests: %d then %d", firstA, secondA)
	}

	baseB := startHandler(t, newServeRuntime(t, "--listen"))
	clientB := jarClient(t)
	firstB := tickMillis(t, clientB, baseB)
	secondB := tickMillis(t, clientB, baseB)

	if firstA != firstB || secondA != secondB {
		t.Fatalf("same request count gave different clocks: A=(%d,%d) B=(%d,%d)", firstA, secondA, firstB, secondB)
	}
}

// TestServeTimeIsWallClock pins the serve tier of the time capability: the
// harness injects the deployment wall clock at construction, so `time.now`
// returns a live wall instant (not the gym's logical epoch) and is monotonic.
// It also pins that the source is readable as the "wall" tier.
func TestServeTimeIsWallClock(t *testing.T) {
	rt := newServeRuntime(t, "--listen")
	if got := rt.gym.TimeTier(); got != "wall" {
		t.Fatalf("serve TimeTier = %q, want wall", got)
	}
	base := startHandler(t, rt)
	client := &http.Client{Timeout: 5 * time.Second}

	before := time.Now().UnixMilli()
	first := nowMillis(t, client, base)
	if first < before {
		t.Fatalf("serve time.now = %d, want >= wall %d (logical epoch would be stale)", first, before)
	}

	time.Sleep(5 * time.Millisecond)
	second := nowMillis(t, client, base)
	if second < first {
		t.Fatalf("serve time.now ran backwards: %d then %d", first, second)
	}
	if second == first {
		t.Fatalf("serve time.now did not advance across 5ms of wall time: %d", first)
	}
}

// nowMillis performs one GET /now and returns the observed wall millis.
func nowMillis(t *testing.T, client *http.Client, base string) int64 {
	t.Helper()
	resp, err := client.Get(base + "/now")
	if err != nil {
		t.Fatalf("GET /now: %v", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("now status = %d, body %q", resp.StatusCode, body)
	}
	n, err := strconv.ParseInt(strings.TrimSpace(string(body)), 10, 64)
	if err != nil {
		t.Fatalf("now body %q is not an integer: %v", body, err)
	}
	return n
}

func tickMillis(t *testing.T, client *http.Client, base string) int64 {
	t.Helper()
	resp, err := client.Get(base + "/tick?x=1")
	if err != nil {
		t.Fatalf("GET /tick: %v", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("tick status = %d, body %q", resp.StatusCode, body)
	}
	n, err := strconv.ParseInt(strings.TrimSpace(string(body)), 10, 64)
	if err != nil {
		t.Fatalf("tick body %q is not an integer: %v", body, err)
	}
	return n
}

// TestServeWriteBitMissingIs403Csrf pins preflight/mapping parity: a live
// session without the CSRF write bit reaches the documented 403 AuthError.csrf
// body over the socket, not a conflated 401 denied.
func TestServeWriteBitMissingIs403Csrf(t *testing.T) {
	rt := newServeRuntime(t, "--listen")
	base := startHandler(t, rt)
	client := jarClient(t)
	resp, body := login(t, client, base, "student@demo.belay", "demo-student")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("login status = %d, body %q", resp.StatusCode, body)
	}
	resp, err := client.Post(base+"/student/1/write", "application/x-www-form-urlencoded", strings.NewReader("id=1"))
	if err != nil {
		t.Fatalf("POST write route: %v", err)
	}
	defer resp.Body.Close()
	got, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("write-bit-missing status = %d, want 403 (body %q)", resp.StatusCode, got)
	}
	if !strings.Contains(string(got), "AuthError.csrf") {
		t.Fatalf("write-bit-missing body = %q, want AuthError.csrf", got)
	}
}

// TestServePreAuthOracleCollapsesToTwoWay pins the uniform pre-auth answer: a
// matched private route answers one 401 body whether the request has no body,
// a malformed form, or an unknown query param; only a transport miss is 404.
// The body is never parsed before the preflight, so there is no credential-free
// 500.
func TestServePreAuthOracleCollapsesToTwoWay(t *testing.T) {
	rt := newServeRuntime(t, "--listen")
	base := startHandler(t, rt)

	get, err := http.Get(base + "/student/1/report")
	if err != nil {
		t.Fatalf("GET private: %v", err)
	}
	getBody, _ := io.ReadAll(get.Body)
	get.Body.Close()
	if get.StatusCode != http.StatusUnauthorized {
		t.Fatalf("private GET status = %d, want 401 (body %q)", get.StatusCode, getBody)
	}

	send := func(path, body string) (int, string) {
		resp, err := http.Post(base+path, "application/x-www-form-urlencoded", strings.NewReader(body))
		if err != nil {
			t.Fatalf("POST %s: %v", path, err)
		}
		defer resp.Body.Close()
		got, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(got)
	}
	status, malformed := send("/student/1/write", "a=%zz")
	if status != http.StatusUnauthorized {
		t.Fatalf("matched private POST with malformed body = %d, want the uniform 401 (body %q)", status, malformed)
	}
	if malformed != string(getBody) {
		t.Fatalf("pre-auth bodies differ: GET %q vs POST %q (an oracle)", getBody, malformed)
	}
	status, miss := send("/nope", "a=%zz")
	if status != http.StatusNotFound {
		t.Fatalf("transport miss = %d, want 404 (body %q)", status, miss)
	}
	resp, err := http.Get(base + "/student/1/report?bogus=1")
	if err != nil {
		t.Fatalf("GET private with unknown param: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("pre-auth unknown param status = %d, want 401 (params are composed after the preflight)", resp.StatusCode)
	}

	// A public route may parse its body: an oversized form is a client fault
	// (400), never the old credential-free 500.
	big := strings.Repeat("a", serveMaxFormBytes+1024)
	resp, err = http.Post(base+"/login", "application/x-www-form-urlencoded", strings.NewReader(big))
	if err != nil {
		t.Fatalf("POST oversized login: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("oversized form status = %d, want 400", resp.StatusCode)
	}
}

// preAuthUniformProgram carries one private route of each transport kind:
// a JSON-body route, a form-body route, and a query route. The pre-auth
// regression below proves every kind refuses before parsing.
const preAuthUniformProgram = `role Student

body Payload {
  name: Tainted<String>
  value: Int
}

route POST /secure/json
  (p: Principal<Student, Write>)
  body Payload
  -> Int
{
  body.value
}

route POST /secure/form
  (p: Principal<Student, Write>, id: Int) -> Int
{
  id
}

route GET /secure/query
  (p: Principal<Student>, id: Int) -> Int
{
  id
}
`

// TestPreAuthUniformEverywhere closes R-13: on EVERY route kind the principal
// preflight runs before any body or query parse, so a malformed body/param
// without a live session is the one uniform 401 body, never a credential-free
// 400/415/500. A transport miss stays 404. This is the regression pin for the
// pass-6 JSON ordering and the pass-7 form/query audit.
func TestPreAuthUniformEverywhere(t *testing.T) {
	path := writeRepoProgram(t, "preauth.belay", preAuthUniformProgram, "--listen")
	var out, errText bytes.Buffer
	rt, code := loadServe(oneSourceFile(path), path, serveConfig{seed: 1, fuel: interp.DefaultFuel, world: "demo"}, &out, &errText)
	if rt == nil {
		t.Fatalf("loadServe = code %d, want a runtime (stderr %q)", code, errText.String())
	}
	base := startHandler(t, rt)

	// The baseline: a well-formed private request with no session.
	baseResp, err := http.Get(base + "/secure/query?id=1")
	if err != nil {
		t.Fatalf("baseline GET: %v", err)
	}
	baseBody, _ := io.ReadAll(baseResp.Body)
	baseResp.Body.Close()
	if baseResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("baseline status = %d, want 401 (body %q)", baseResp.StatusCode, baseBody)
	}

	send := func(kind, path, contentType, body string) (int, string) {
		t.Helper()
		req, err := http.NewRequest(http.MethodPost, base+path, strings.NewReader(body))
		if err != nil {
			t.Fatalf("%s: new request: %v", kind, err)
		}
		if contentType != "" {
			req.Header.Set("Content-Type", contentType)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("%s: do: %v", kind, err)
		}
		defer resp.Body.Close()
		got, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(got)
	}

	// A malformed body on an existing private route of each kind must answer
	// the baseline 401 byte-for-byte, never a parser diagnostic.
	cases := []struct {
		kind        string
		path        string
		contentType string
		body        string
	}{
		{"json", "/secure/json", "application/json", `{"name":`},
		{"json-wrong-content-type", "/secure/json", "text/plain", `{"name":`},
		{"form", "/secure/form", "application/x-www-form-urlencoded", "id=%zz"},
		{"form-oversized", "/secure/form", "application/x-www-form-urlencoded", strings.Repeat("a", serveMaxFormBytes+1024)},
	}
	for _, c := range cases {
		status, got := send(c.kind, c.path, c.contentType, c.body)
		if status != http.StatusUnauthorized {
			t.Fatalf("%s: status = %d, want the uniform 401 (body %q)", c.kind, status, got)
		}
		if got != string(baseBody) {
			t.Fatalf("%s: pre-auth body %q differs from baseline %q (an oracle)", c.kind, got, baseBody)
		}
	}

	// The query kind: a malformed query param is still parsed after preflight.
	resp, err := http.Get(base + "/secure/query?id=%zz")
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	got, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized || string(got) != string(baseBody) {
		t.Fatalf("query: status %d body %q, want the uniform 401 %q", resp.StatusCode, got, baseBody)
	}

	// A transport miss is the only 404, and it is not the pre-auth body.
	missStatus, miss := send("miss", "/nope", "application/json", `{"name":`)
	if missStatus != http.StatusNotFound {
		t.Fatalf("transport miss status = %d, want 404 (body %q)", missStatus, miss)
	}
	if miss == string(baseBody) {
		t.Fatalf("transport miss body equals the pre-auth 401 body (an oracle)")
	}
}

// TestServeUnknownParamIs400 pins P6-014: an undeclared parameter from an
// authenticated client is a client fault (400), not a 500, and the operator log
// names the offending parameter while the client body stays fixed-literal.
func TestServeUnknownParamIs400(t *testing.T) {
	rt := newServeRuntime(t, "--listen")
	var log bytes.Buffer
	rt.log = &log
	base := startHandler(t, rt)
	client := jarClient(t)
	resp, body := login(t, client, base, "student@demo.belay", "demo-student")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("login status = %d, body %q", resp.StatusCode, body)
	}
	resp, err := client.Get(base + "/student/1/report?bogus=1")
	if err != nil {
		t.Fatalf("GET unknown param: %v", err)
	}
	defer resp.Body.Close()
	got, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("unknown param status = %d, want 400 (body %q)", resp.StatusCode, got)
	}
	if !strings.Contains(string(got), "BadRequest.parameter") {
		t.Fatalf("unknown param body = %q, want the fixed BadRequest.parameter literal", got)
	}
	if strings.Contains(string(got), "bogus") {
		t.Fatalf("client body names the parameter: %q", got)
	}
	if !strings.Contains(log.String(), "bogus") {
		t.Fatalf("operator log does not name the offending parameter: %q", log.String())
	}

	// A missing required parameter is the same client-fault class (P6-B1e):
	// 400 with the fixed literal, never the old credential-free 500. The
	// operator log names the parameter; the client body does not.
	log.Reset()
	mresp, merr := client.Get(base + "/tick")
	if merr != nil {
		t.Fatalf("GET missing param: %v", merr)
	}
	defer mresp.Body.Close()
	missing, _ := io.ReadAll(mresp.Body)
	if mresp.StatusCode != http.StatusBadRequest {
		t.Fatalf("missing param status = %d, want 400 (body %q)", mresp.StatusCode, missing)
	}
	if !strings.Contains(string(missing), "BadRequest.parameter") {
		t.Fatalf("missing param body = %q, want the fixed BadRequest.parameter literal", missing)
	}
	if strings.Contains(string(missing), "`x`") || strings.Contains(string(missing), `"x"`) {
		t.Fatalf("client body names the missing parameter: %q", missing)
	}
	if !strings.Contains(log.String(), "was not supplied") || !strings.Contains(log.String(), "`x`") {
		t.Fatalf("operator log does not name the missing parameter: %q", log.String())
	}
}

// TestServeBannerEscapesControlBytes pins the banner hardening: a program
// route path carrying ESC renders as an escape (`\u001b`), never raw bytes.
func TestServeBannerEscapesControlBytes(t *testing.T) {
	rt := newServeRuntime(t, "--listen")
	rt.prog.Routes = append(rt.prog.Routes, &interp.Route{Method: "GET", Path: "/evil\x1b[31m"})

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	var progOut, banner bytes.Buffer
	done := make(chan int, 1)
	go func() {
		done <- rt.serve(ctx, ln, interp.SelfConfinement{Applied: true, ABI: 4, PortRuled: true, Mechanism: "landlock"}, &progOut, &banner)
	}()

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
			t.Fatalf("listener did not accept: %v (stderr %q)", err, banner.String())
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	if code := <-done; code != 0 {
		t.Fatalf("serve exit = %d, want 0 (stderr %q)", code, banner.String())
	}

	got := banner.String()
	if strings.ContainsRune(got, '\x1b') {
		t.Fatalf("banner carries a raw ESC byte:\n%q", got)
	}
	if !strings.Contains(got, `\u001b`) {
		t.Fatalf("banner does not escape the control byte as \\u001b:\n%s", got)
	}
}

// TestServeConsentOnStderr pins the P7-B4b consent channel: the banner (and the
// time tier) is operator-facing and must arrive on stderr, while stdout carries
// ONLY the program's own print output. A stdout-only capture can no longer
// conflate consent with program data.
func TestServeConsentOnStderr(t *testing.T) {
	const program = `role Student

route GET /hello public
  (out: PrintCapability) -> Int
{
  let _ = out.print("hello-from-program")
  0
}
`
	path := writeRepoProgram(t, "consent.belay", program, "--listen")
	var progOut, loadErr bytes.Buffer
	rt, code := loadServe(oneSourceFile(path), path, serveConfig{seed: 1, fuel: interp.DefaultFuel, world: "demo"}, &progOut, &loadErr)
	if rt == nil {
		t.Fatalf("loadServe = code %d, want a runtime (stderr %q)", code, loadErr.String())
	}
	t.Cleanup(rt.gym.Close)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	var banner bytes.Buffer
	done := make(chan int, 1)
	// stdout (the serve channel) is a discard: any consent text that leaked
	// there would be missing from the stderr assertions below.
	go func() {
		done <- rt.serve(ctx, ln, interp.SelfConfinement{Applied: true, ABI: 4, PortRuled: true, Mechanism: "landlock"}, io.Discard, &banner)
	}()

	base := "http://" + ln.Addr().String()
	deadline := time.Now().Add(3 * time.Second)
	for {
		resp, err := http.Get(base + "/hello")
		if err == nil {
			resp.Body.Close()
			break
		}
		if time.Now().After(deadline) {
			cancel()
			t.Fatalf("listener did not accept: %v (stderr %q)", err, banner.String())
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	if code := <-done; code != 0 {
		t.Fatalf("serve exit = %d, want 0 (stderr %q)", code, banner.String())
	}

	consent := banner.String()
	for _, want := range []string{
		"headline: ",
		"listen: ",
		"time: deployment wall clock",
		"transport: deployment-owned HTTP",
		"sessions: per-process",
	} {
		if !strings.Contains(consent, want) {
			t.Errorf("stderr consent is missing %q:\n%s", want, consent)
		}
	}

	programOutput := progOut.String()
	if strings.Contains(programOutput, "headline: ") || strings.Contains(programOutput, "listening on http://") {
		t.Errorf("stdout carries consent text, want program output only:\n%s", programOutput)
	}
	if !strings.Contains(programOutput, "hello-from-program") {
		t.Errorf("stdout is missing the program's print output:\n%s", programOutput)
	}
}

// TestLoopbackResolvesOnceAndRequiresAllLoopback pins the loopback hardening: a
// name is resolved once, every answer must be loopback, and the returned bind
// address is a literal IP (no re-resolution at Listen). The injected resolver
// stands in for the root-only /etc/hosts poison.
func TestLoopbackResolvesOnceAndRequiresAllLoopback(t *testing.T) {
	old := lookupIP
	defer func() { lookupIP = old }()

	lookupIP = func(host string) ([]net.IP, error) {
		return []net.IP{net.ParseIP("192.0.2.7")}, nil
	}
	if _, err := loopbackListenAddr("poison.test:0"); err == nil {
		t.Error("poisoned resolver resolved to a public address but was accepted")
	}

	lookupIP = func(host string) ([]net.IP, error) {
		return []net.IP{net.ParseIP("127.0.0.1"), net.ParseIP("192.0.2.7")}, nil
	}
	if _, err := loopbackListenAddr("mixed.test:0"); err == nil {
		t.Error("a name with one public answer was accepted; every answer must be loopback")
	}

	lookupIP = func(host string) ([]net.IP, error) {
		return []net.IP{net.ParseIP("127.0.0.1")}, nil
	}
	got, err := loopbackListenAddr("safe.test:0")
	if err != nil {
		t.Fatalf("safe.test:0 = %v, want ok", err)
	}
	if !strings.HasPrefix(got, "127.0.0.1:") {
		t.Fatalf("resolved bind address = %q, want the literal 127.0.0.1 (never the name)", got)
	}
	if !boundAddrIsLoopback(&net.TCPAddr{IP: net.ParseIP("127.0.0.1"), Port: 1}) {
		t.Error("bound 127.0.0.1 was not recognized as loopback")
	}
	if boundAddrIsLoopback(&net.TCPAddr{IP: net.ParseIP("192.0.2.7"), Port: 1}) {
		t.Error("bound 192.0.2.7 was accepted as loopback")
	}
}

// TestServeSlowBodyDoesNotBlockOtherRequests pins the lock-scope fix: a client
// that sends headers and stalls its body holds no runtime lock, so a concurrent
// GET completes promptly instead of waiting out ReadTimeout.
func TestServeSlowBodyDoesNotBlockOtherRequests(t *testing.T) {
	rt := newServeRuntime(t, "--listen")
	base := startHandler(t, rt)
	u, err := url.Parse(base)
	if err != nil {
		t.Fatalf("parse base: %v", err)
	}
	slow, err := net.Dial("tcp", u.Host)
	if err != nil {
		t.Fatalf("dial slow: %v", err)
	}
	defer slow.Close()
	req := "POST /login HTTP/1.1\r\nHost: " + u.Host +
		"\r\nContent-Type: application/x-www-form-urlencoded\r\nContent-Length: 100000\r\n\r\nemail=st"
	if _, err := io.WriteString(slow, req); err != nil {
		t.Fatalf("write slow request: %v", err)
	}
	// Give the handler time to enter ParseForm (which used to be under the lock).
	time.Sleep(200 * time.Millisecond)

	client := &http.Client{Timeout: time.Second}
	start := time.Now()
	resp, err := client.Get(base + "/student/1/report")
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("concurrent GET was blocked by the slow body (%v after %v)", err, elapsed)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("concurrent GET status = %d, want 401", resp.StatusCode)
	}
	if elapsed >= time.Second {
		t.Fatalf("concurrent GET took %v, want <1s (the slow body still holds the lock)", elapsed)
	}
}

// THE I6 FLAG (design-concurrency §9.6, ruling 2): --max-in-flight exposes the
// I2 admission gate's capacity to the operator. The default IS the named
// constant serveMaxInFlight (64) — "defaults never expose" holds continuously
// from the I2 cutover through the flag's arrival; a positive N bounds route
// bodies; `0` is the operator's EXPLICIT unbounded opt-out, never a default;
// a negative count is a refused typo. The banner names the bound in both
// shapes, so the consent surface always states the concurrency posture.

// TestServeMaxInFlightBoundsBodies pins N ≥ 1: with --max-in-flight 1 exactly
// one slot exists, a second request's body WAITS at the admission gate while
// the slot is held, and releasing the slot admits it. The gate is the same
// rt.inflight channel the I2 cutover shipped — the flag only tunes its
// capacity.
func TestServeMaxInFlightBoundsBodies(t *testing.T) {
	rt := newConcurrencyRuntimeCfg(t, func(cfg *serveConfig) { cfg.maxInFlight = 1 }, "--listen")
	if cap(rt.inflight) != 1 {
		t.Fatalf("gate capacity = %d, want 1 (--max-in-flight 1)", cap(rt.inflight))
	}
	base := startHandler(t, rt)

	rt.inflight <- struct{}{} // the one slot is held

	done := make(chan outcome, 1)
	go func() {
		resp, err := http.Get(base + "/echo/1")
		if err != nil {
			done <- outcome{}
			return
		}
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		done <- outcome{status: resp.StatusCode, body: string(b)}
	}()

	select {
	case o := <-done:
		t.Fatalf("a request completed while the single slot was held (status %d body %q) — the bound is not 1", o.status, o.body)
	case <-time.After(250 * time.Millisecond):
	}

	<-rt.inflight
	select {
	case o := <-done:
		if o.status != http.StatusOK || strings.TrimSpace(o.body) != "1" {
			t.Fatalf("released request = %d %q, want 200 \"1\"", o.status, o.body)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("releasing the slot did not admit the queued request")
	}
}

// TestServeMaxInFlightZeroIsExplicitUnbounded pins the opt-out: --max-in-flight
// 0 leaves NO gate (a nil channel — admit is a no-op), and more than the named
// default's worth of concurrent requests all complete with identical
// responses. Unbounded is the operator's stated choice: the banner says so.
func TestServeMaxInFlightZeroIsExplicitUnbounded(t *testing.T) {
	rt := newConcurrencyRuntimeCfg(t, func(cfg *serveConfig) { cfg.unboundedInFlight = true }, "--listen")
	if rt.inflight != nil {
		t.Fatalf("gate is a %d-slot channel, want nil (the explicit unbounded opt-out)", cap(rt.inflight))
	}
	bannerStated := false
	for _, line := range rt.bannerLines("127.0.0.1:8080", interp.SelfConfinement{}) {
		if strings.Contains(line, "route bodies") {
			if !strings.Contains(line, "UNBOUNDED") || !strings.Contains(line, "--max-in-flight 0") {
				t.Fatalf("unbounded banner line = %q, want the operator's own choice named", line)
			}
			bannerStated = true
			break
		}
	}
	if !bannerStated {
		t.Fatal("the banner does not state the concurrency bound")
	}

	base := startHandler(t, rt)
	ref := get(t, base, "/echo/1")
	if ref.status != http.StatusOK {
		t.Fatalf("serial /echo/1 = %d, want 200", ref.status)
	}

	// Far past the named 64 default: with no gate every request proceeds.
	const n = serveMaxInFlight + 6
	results := make([]outcome, n)
	var start, wg sync.WaitGroup
	start.Add(n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			start.Done()
			start.Wait()
			results[i] = get(t, base, "/echo/1")
		}(i)
	}
	wg.Wait()
	for i, r := range results {
		if r.status != ref.status || r.body != ref.body {
			t.Fatalf("unbounded request %d = %d %q, want the serial %d %q", i, r.status, r.body, ref.status, ref.body)
		}
	}
}

// TestServeMaxInFlightBannerNamesTheBound pins the default's consent surface:
// the out-of-the-box runtime's banner states the named 64 bound, so the
// bounded default is visible to the operator without reading the source.
func TestServeMaxInFlightBannerNamesTheBound(t *testing.T) {
	// The zero-value config IS the named default (the flag's own default too).
	rt := newConcurrencyRuntime(t, "--listen")
	for _, line := range rt.bannerLines("127.0.0.1:8080", interp.SelfConfinement{}) {
		if strings.Contains(line, "route bodies") {
			if !strings.Contains(line, "at most "+strconv.Itoa(serveMaxInFlight)) ||
				!strings.Contains(line, "--max-in-flight") {
				t.Fatalf("default banner line = %q, want the named %d bound", line, serveMaxInFlight)
			}
			return
		}
	}
	t.Fatal("the banner does not state the concurrency bound")
}

// TestServeMaxInFlightNegativeRefused pins the honest refusal: a negative count
// is a typo, not a bound, so the door refuses at parse time before anything
// loads or binds.
func TestServeMaxInFlightNegativeRefused(t *testing.T) {
	path := writeRepoProgram(t, "consent.belay", serveProgram, "--listen")
	code, stdout, stderr := runCLI(t, "", "serve", "--listen", "127.0.0.1:0", "--max-in-flight", "-3", path)
	if code != 2 {
		t.Fatalf("serve exit = %d, want 2 (stdout %q stderr %q)", code, stdout, stderr)
	}
	if stdout != "" {
		t.Errorf("serve stdout = %q, want empty (a refusal is not a result)", stdout)
	}
	if !strings.Contains(stderr, "--max-in-flight") || !strings.Contains(stderr, "explicit unbounded") {
		t.Errorf("stderr = %q, want the 0-or-positive rule", stderr)
	}
}
