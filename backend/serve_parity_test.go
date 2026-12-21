package backend

// C3-5 Step 1: the serve parity test.
//
// TestServeParity is the wire-level claim: the COMPILED serve (the C runtime's
// listener + route dispatch + response renderer) is indistinguishable from the
// interpreter's `belay serve` for the sequences both tiers answer. The test
// drives both through real loopback sockets and compares the canonicalized
// bytes of each response.
//
// The login route is now compiled (AP-2 closed the named limitation), but this
// parity test still compares each tier against its OWN token: it hand-builds the
// C side's /health and /me and mints that side's token directly, so the shared
// session-store primitive (bel_rt_session_mint) is the seam under comparison.
// The compiled login path itself is proven end-to-end by TestCompiledLoginServe
// (backend/identity_login_test.go), not here. Rotated-token parity is proven per
// tier at each tier's own harness.
//
// Wire canonicalization is deliberate and explicit: the status line is kept
// byte-identical; Date and Connection are dropped (Go adds Date, the C loop
// adds Connection: close, and neither is part of the program's contract); the
// surviving header lines are SORTED because Go and the C renderer order them
// differently; the body is kept byte-identical. Status line + sorted headers +
// body must match across tiers.
//
// Sequences (each run against both tiers):
//   1. GET /health                     -> 200 {"status":"ok"}
//   2. GET /me with the tier's token    -> 200 {"status":"ok"}
//   3. GET /me with a bogus token       -> 401 {"status":401,"error":"AuthError.denied"}
//
// The /health route is public; the /me route carries a Principal<Student>
// parameter, so binding it proves the auth preflight without projecting any
// identity field into the body (the compiled handler and the interpreted body
// both render Health{status:"ok"}).

import (
	"bytes"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"
)

// parityHarnessC is the C side. It opens the session store, mints the s1 /
// Student row, builds the two-route table (/health public and /me bound to
// BEL_PARAM_PRINCIPAL), binds port 0, announces token= and port= on stdout, and
// serves exactly the three parity requests before stopping gracefully.
const parityHarnessC = `#include "belay_rt.h"

#include <stdio.h>
#include <stdlib.h>
#include <string.h>

typedef struct parity_ctx {
    bel_gym *gym;
    const bel_route_table *table;
    bel_serve_server *srv;
    int served;
} parity_ctx;

static bel_val health_value(bel_gym *g) {
    const char *names[1] = {"status"};
    bel_val vals[1];
    (void)g;
    vals[0] = bel_string(NULL, "ok");
    return bel_record(NULL, "Health", names, vals, 1);
}

static bel_val health_handler(bel_gym *g, bel_val *params, int nparams) {
    (void)params;
    (void)nparams;
    /* Reply.ok(Health(status: "ok")) — the interpreter's /health body, so the
     * two doors answer the same value (a bare record would render text/plain
     * Render(v), the other branch of writeRouteResult). */
    return bel_enum(NULL, "Reply", "ok", 1, health_value(g));
}

static bel_val me_handler(bel_gym *g, bel_val *params, int nparams) {
    (void)params;
    (void)nparams;
    return bel_enum(NULL, "Reply", "ok", 1, health_value(g));
}

static const bel_route_param me_params[] = {
    {"who", BEL_PARAM_PRINCIPAL, "Student", 0, NULL, NULL},
};

static const bel_route_entry parity_entries[] = {
    {"GET", "/health", "health", NULL, 0, 0, 0, health_handler},
    {"GET", "/me", "me", me_params, 1, 1, 0, me_handler},
};

static int parity_dispatch(void *vctx, const bel_http_request *req,
                           bel_http_response *resp) {
    parity_ctx *c = (parity_ctx *)vctx;
    int rc = bel_rt_serve_route_dispatch(c->gym, req, c->table, resp);
    c->served++;
    if (c->served >= 3) {
        bel_rt_serve_stop(c->srv);
    }
    return rc;
}

int main(void) {
    bel_gym gym;
    bel_route_table table;
    bel_session_store *store;
    bel_session_row row;
    bel_serve_server *srv;
    parity_ctx ctx;
    char *token;
    int rc;

    bel_gym_init(&gym, 1);

    store = bel_rt_session_store_new();
    if (store == NULL) {
        fprintf(stderr, "parity: session store allocation failed\n");
        return 2;
    }
    memset(&row, 0, sizeof row);
    row.role = "Student";
    row.user = "s1";
    row.school = "";
    row.write = 0;
    row.expires_at = 0;
    token = bel_rt_session_mint(store, &row);
    if (token == NULL) {
        fprintf(stderr, "parity: session mint failed\n");
        return 2;
    }

    table.entries = parity_entries;
    table.nentries = (int)(sizeof parity_entries / sizeof parity_entries[0]);
    table.sessions = store;

    memset(&ctx, 0, sizeof ctx);
    ctx.gym = &gym;
    ctx.table = &table;

    srv = bel_rt_serve_open("127.0.0.1", 0, parity_dispatch, &ctx);
    if (srv == NULL) {
        fprintf(stderr, "parity: listen failed\n");
        return 2;
    }
    ctx.srv = srv;

    printf("token=%s\n", token);
    printf("port=%d\n", bel_rt_serve_port(srv));
    fflush(stdout);

    rc = bel_rt_serve_run(srv);
    bel_rt_serve_free(srv);
    free(token);
    bel_rt_session_store_free(store);
    return rc == 0 ? 0 : 2;
}
`

// parityProgram is the interpreter tier. It is the same shape the C harness
// hand-builds: a public /health and a Principal<Student> /me, both rendering
// Reply.ok(Health(status:"ok")). The login route exists so the Go driver can
// mint the interpreter tier's own token; the compiled login path is proven by
// TestCompiledLoginServe, so this test compares each tier against its own token.
const parityProgram = `module parity exposing ()
role Student

enum ParityErr {
  bad
}

type Health {
  status: String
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

route GET /health public
  -> Reply<Health, ParityErr>
{
  Reply.ok(Health(status: "ok"))
}

route GET /me
  (p: Principal<Student>) -> Reply<Health, ParityErr>
{
  Reply.ok(Health(status: "ok"))
}
`

// parityBuffer is a race-free sink for a child process's captured streams.
type parityBuffer struct {
	mu sync.Mutex
	b  strings.Builder
}

func (p *parityBuffer) Write(b []byte) (int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.b.Write(b)
}

func (p *parityBuffer) String() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.b.String()
}

// writeParityRepo lays out a fake repository (a .git marker and a human-owned
// .belay-policy at the root) with the program in src/, exactly the fixture
// cmd/belay's writeRepoProgram builds. The policy grants the listener.
func writeParityRepo(t *testing.T, name, content string, grants ...string) string {
	t.Helper()
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	var policy strings.Builder
	policy.WriteString("# .belay-policy — human-owned (test fixture)\n")
	for _, grant := range grants {
		policy.WriteString("grant " + grant + "\n")
	}
	if err := os.WriteFile(filepath.Join(root, ".belay-policy"), []byte(policy.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "src")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// waitForParityText polls a child's captured stream until every fragment has
// appeared, or fails with the full output.
func waitForParityText(t *testing.T, buf *parityBuffer, want []string, d time.Duration, label string) string {
	t.Helper()
	deadline := time.Now().Add(d)
	for {
		text := buf.String()
		ok := true
		for _, w := range want {
			if !strings.Contains(text, w) {
				ok = false
				break
			}
		}
		if ok {
			return text
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s did not print %v within %s; output:\n%s", label, want, d, text)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// parityField returns the value after prefix on the first line that carries it.
func parityField(t *testing.T, text, prefix string) string {
	t.Helper()
	for _, line := range strings.Split(text, "\n") {
		if strings.HasPrefix(line, prefix) {
			return strings.TrimSpace(strings.TrimPrefix(line, prefix))
		}
	}
	t.Fatalf("output has no %q line:\n%s", prefix, text)
	return ""
}

// stopParityProcess asks a child to exit (SIGINT is the graceful stop for the
// interpreter) and reaps it, killing only if it does not leave in time.
func stopParityProcess(cmd *exec.Cmd) {
	if cmd.Process == nil {
		return
	}
	_ = cmd.Process.Signal(os.Interrupt)
	done := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		_ = cmd.Process.Kill()
		<-done
	}
}

// startParityCompiled builds nothing; it runs the already-compiled C harness and
// returns its minted token and the loopback address it bound.
func startParityCompiled(t *testing.T, bin string) (token, addr string) {
	t.Helper()
	cmd := exec.Command(bin)
	var stdout, stderr parityBuffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatalf("start compiled parity harness: %v", err)
	}
	t.Cleanup(func() { stopParityProcess(cmd) })

	text := waitForParityText(t, &stdout, []string{"token=", "port="}, 10*time.Second, "compiled parity harness")
	token = parityField(t, text, "token=")
	port := parityField(t, text, "port=")
	if token == "" || port == "" {
		t.Fatalf("compiled harness printed an empty token/port (stderr: %s)", stderr.String())
	}
	return token, "127.0.0.1:" + port
}

// startParityInterpreter runs the real `belay serve --listen 127.0.0.1:0 <src>`
// and returns the bound loopback address parsed from its stderr banner.
func startParityInterpreter(t *testing.T, cli, src string) string {
	t.Helper()
	cmd := exec.Command(cli, "serve", "--listen", "127.0.0.1:0", src)
	var stdout, stderr parityBuffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatalf("start belay serve: %v", err)
	}
	t.Cleanup(func() { stopParityProcess(cmd) })

	const marker = "serve: listening on http://"
	text := waitForParityText(t, &stderr, []string{marker}, 20*time.Second, "belay serve")
	rest := text[strings.Index(text, marker)+len(marker):]
	end := strings.IndexAny(rest, " \r\n")
	if end < 0 {
		end = len(rest)
	}
	addr := rest[:end]
	if addr == "" {
		t.Fatalf("belay serve announced an empty address:\n%s", text)
	}
	return addr
}

// parityRequest builds one raw HTTP/1.1 request. Connection: close makes the
// response delimited by EOF on both tiers, so the reader needs no framing
// agreement beyond the bytes themselves.
func parityRequest(path, token string) []byte {
	var b strings.Builder
	b.WriteString("GET ")
	b.WriteString(path)
	b.WriteString(" HTTP/1.1\r\nHost: parity\r\n")
	if token != "" {
		b.WriteString("Cookie: belay_session=")
		b.WriteString(token)
		b.WriteString("\r\n")
	}
	b.WriteString("Connection: close\r\n\r\n")
	return []byte(b.String())
}

// parityPostRequest builds one raw POST with a body. An empty contentType
// sends NO Content-Type header at all — the doors treat an absent header as
// JSON (the ratified T-1 rule); an explicit non-JSON type is the 415 cell's
// input.
func parityPostRequest(path, body, contentType string) []byte {
	var b strings.Builder
	b.WriteString("POST ")
	b.WriteString(path)
	b.WriteString(" HTTP/1.1\r\nHost: parity\r\n")
	if contentType != "" {
		b.WriteString("Content-Type: ")
		b.WriteString(contentType)
		b.WriteString("\r\n")
	}
	fmt.Fprintf(&b, "Content-Length: %d\r\n", len(body))
	b.WriteString("Connection: close\r\n\r\n")
	b.WriteString(body)
	return []byte(b.String())
}

// parityExchangeTolerant is parityExchange for a request a door refuses
// before reading all of it (the oversized-body 413 cell): the server can
// answer and close while the client is still writing, so the write side
// tolerates a mid-flight failure and the read side takes whatever arrived
// before the close. The response prefix is the observable; a RST after it is
// the door's transport choice, not a divergence.
func parityExchangeTolerant(t *testing.T, addr string, raw []byte) []byte {
	t.Helper()
	conn, err := net.DialTimeout("tcp", addr, 5*time.Second)
	if err != nil {
		t.Fatalf("dial %s: %v", addr, err)
	}
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(10 * time.Second))
	_, _ = conn.Write(raw) // a refused request may be cut off mid-write: the case under test
	data := make([]byte, 0, 4096)
	buf := make([]byte, 4096)
	for {
		n, rerr := conn.Read(buf)
		if n > 0 {
			data = append(data, buf[:n]...)
		}
		if rerr != nil {
			break // EOF, a reset, or the deadline: the response is what arrived
		}
	}
	return data
}

// parityExchange writes one raw request and reads the response to EOF.
func parityExchange(t *testing.T, addr string, raw []byte) []byte {
	t.Helper()
	conn, err := net.DialTimeout("tcp", addr, 5*time.Second)
	if err != nil {
		t.Fatalf("dial %s: %v", addr, err)
	}
	defer conn.Close()
	if _, err := conn.Write(raw); err != nil {
		t.Fatalf("write %s: %v", addr, err)
	}
	_ = conn.SetReadDeadline(time.Now().Add(10 * time.Second))
	data, err := io.ReadAll(conn)
	if err != nil {
		t.Fatalf("read %s: %v", addr, err)
	}
	return data
}

// parityLogin posts the seeded credential to the interpreter tier's /login route
// and returns the minted opaque token from Set-Cookie.
func parityLogin(t *testing.T, addr string) string {
	t.Helper()
	body := "email=student%40demo.belay&secret=demo-student"
	request := fmt.Sprintf(
		"POST /login HTTP/1.1\r\nHost: parity\r\n"+
			"Content-Type: application/x-www-form-urlencoded\r\n"+
			"Content-Length: %d\r\nConnection: close\r\n\r\n%s",
		len(body), body)
	raw := parityExchange(t, addr, []byte(request))
	status, _ := parityResponseParts(t, raw)
	if !strings.Contains(status, " 200 ") {
		t.Fatalf("interpreter login status = %q, want 200:\n%s", status, raw)
	}

	const prefix = "belay_session="
	i := strings.Index(string(raw), prefix)
	if i < 0 {
		t.Fatalf("interpreter login set no session cookie:\n%s", raw)
	}
	rest := string(raw)[i+len(prefix):]
	end := strings.IndexAny(rest, ";\r\n")
	if end < 0 {
		end = len(rest)
	}
	token := rest[:end]
	if token == "" {
		t.Fatalf("interpreter login minted an empty token:\n%s", raw)
	}
	return token
}

// parityResponseParts splits a raw response into its status line and its body.
func parityResponseParts(t *testing.T, raw []byte) (status, body string) {
	t.Helper()
	i := bytes.Index(raw, []byte("\r\n\r\n"))
	if i < 0 {
		t.Fatalf("response has no header terminator:\n%q", raw)
	}
	head := string(raw[:i])
	status = strings.SplitN(head, "\r\n", 2)[0]
	body = string(raw[i+4:])
	return status, body
}

// canonicalWire is the comparison form. The status line is kept; Date and
// Connection are dropped; the surviving header lines are sorted; the body is
// kept. Go and C order headers differently and add different transport headers,
// so this is the only stable, honest equality test for the program's contract.
func canonicalWire(raw []byte) string {
	i := bytes.Index(raw, []byte("\r\n\r\n"))
	if i < 0 {
		return string(raw)
	}
	lines := strings.Split(string(raw[:i]), "\r\n")
	if len(lines) == 0 {
		return string(raw)
	}
	status := lines[0]
	headers := make([]string, 0, len(lines)-1)
	for _, line := range lines[1:] {
		name, _, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		switch strings.ToLower(strings.TrimSpace(name)) {
		case "date", "connection":
			continue
		}
		headers = append(headers, line)
	}
	sort.Strings(headers)

	var b strings.Builder
	b.WriteString(status)
	b.WriteString("\r\n")
	b.WriteString(strings.Join(headers, "\r\n"))
	b.WriteString("\r\n\r\n")
	b.Write(raw[i+4:])
	return b.String()
}

// TestServeParity is the C3-5 Step 1 gate.
func TestServeParity(t *testing.T) {
	// The compiled tier: build the C harness through the production runtime and
	// vendored TCB (sanitize=false, the ordinary -O2 shape).
	compiledBin := buildServeBinary(t, parityHarnessC, "serve_parity", false)
	compiledToken, compiledAddr := startParityCompiled(t, compiledBin)

	// The interpreter tier: the real CLI, a repository whose human-owned policy
	// grants the listener, and a real serve process.
	cli := buildBelayCLI(t)
	src := writeParityRepo(t, "parity.belay", parityProgram, "--listen")
	interpAddr := startParityInterpreter(t, cli, src)
	interpToken := parityLogin(t, interpAddr)

	if compiledToken == "" || interpToken == "" {
		t.Fatalf("a tier minted an empty token")
	}
	if compiledToken == interpToken {
		t.Fatalf("the two tiers minted the same token; each store must be per-process")
	}

	bogus := strings.Repeat("0", 64)

	type sequence struct {
		label      string
		path       string
		token      string
		wantStatus string
		wantBody   string
	}
	sequences := func(token string) []sequence {
		return []sequence{
			{"health", "/health", "", "HTTP/1.1 200 OK", "{\"status\":\"ok\"}\n"},
			{"me-valid", "/me", token, "HTTP/1.1 200 OK", "{\"status\":\"ok\"}\n"},
			{"me-bogus", "/me", bogus, "HTTP/1.1 401 Unauthorized", "{\"status\":401,\"error\":\"AuthError.denied\"}\n"},
		}
	}

	tiers := []struct {
		name  string
		addr  string
		token string
	}{
		{"compiled", compiledAddr, compiledToken},
		{"interpreter", interpAddr, interpToken},
	}

	canonical := map[string][3]string{}
	for _, tier := range tiers {
		var wires [3]string
		for i, seq := range sequences(tier.token) {
			raw := parityExchange(t, tier.addr, parityRequest(seq.path, seq.token))
			status, body := parityResponseParts(t, raw)
			if status != seq.wantStatus {
				t.Fatalf("%s/%s status = %q, want %q\nraw:\n%s", tier.name, seq.label, status, seq.wantStatus, raw)
			}
			if body != seq.wantBody {
				t.Fatalf("%s/%s body = %q, want %q\nraw:\n%s", tier.name, seq.label, body, seq.wantBody, raw)
			}
			wires[i] = canonicalWire(raw)
		}
		canonical[tier.name] = wires
	}

	for i, seq := range sequences("token") {
		gotC := canonical["compiled"][i]
		gotGo := canonical["interpreter"][i]
		if gotC != gotGo {
			t.Fatalf("%s: canonical wire diverged\n--- compiled ---\n%q\n--- interpreter ---\n%q", seq.label, gotC, gotGo)
		}
	}
}
