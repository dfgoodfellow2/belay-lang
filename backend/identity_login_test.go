package backend

// AP-2b-ii: the compiled identity dispatch. Two nets prove the named limitation
// closed — `identity.login` now lowers and mints — without ever putting the
// token into the value model (the anti-oracle holds: the Session is tokenless,
// the token travels only through the request-scoped side channel to the serve
// adapter).
//
//   1. TestIdentityLoginDispatch — a hand-built C harness drives the real
//      bel_dispatch: verify -> login -> a resolvable store record (dual TTL +
//      lineage/created), double-login last-wins, principal(session), logout
//      self-revoke, verify_csrf promote-in-place; and the wrong-secret denial.
//   2. TestCompiledLoginServe — an emitted+build route program is driven over a
//      real loopback socket: POST /login/:email/:secret returns 200 with a
//      `Set-Cookie: belay_session=...; HttpOnly`, the cookie then reaches the
//      Principal<Student> route, and wrong-secret / bogus-cookie / missing-
//      cookie all fail closed as 401 AuthError.denied.
//   3. TestASanIdentityLoginDispatch — the same C harness under ASan/UBSan (the
//      pass-10 rule: new C surface ships its ASan harness in the same
//      increment).

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// identityLoginHarnessC drives bel_dispatch directly. It asserts the side
// channel (g->login_token) and the store record, not just the returned values:
// the token is kernel-owned and never app-visible, so the harness — trusted
// runtime test code — is the only place allowed to observe it.
const identityLoginHarnessC = `#include "belay_rt.h"

#include <inttypes.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

static int failures;

static void check(int cond, const char *what) {
    printf("%s %s\n", cond ? "ok" : "FAIL", what);
    if (!cond) {
        failures++;
    }
}

static char *dupstr(const char *s) {
    size_t n = strlen(s == NULL ? "" : s) + 1;
    char *p = (char *)malloc(n);
    if (p != NULL) {
        memcpy(p, s == NULL ? "" : s, n);
    }
    return p;
}

static int is_case(bel_val v, const char *c) {
    return v.tag == BEL_ENUM && v.case_name != NULL && strcmp(v.case_name, c) == 0;
}

static bel_val err_case(bel_val v) {
    /* Result.err(AuthError.<case>) — the payload is items[0]. */
    return v.items[0];
}

static bel_val cap_identity(void) {
    return bel_cap(NULL, "identity", "id");
}

static bel_val do_verify(bel_gym *g, const char *email, const char *secret) {
    bel_val args[2];
    args[0] = bel_string(NULL, email);
    args[1] = bel_string(NULL, secret);
    return bel_dispatch(g, cap_identity(), "verify", args, 2, 1, 1);
}

static bel_val do_login(bel_gym *g, bel_val p) {
    bel_val args[1];
    args[0] = p;
    return bel_dispatch(g, cap_identity(), "login", args, 1, 1, 1);
}

static bel_val do_one(bel_gym *g, const char *m, bel_val a0) {
    bel_val args[1];
    args[0] = a0;
    return bel_dispatch(g, cap_identity(), m, args, 1, 1, 1);
}

static bel_val do_two(bel_gym *g, const char *m, bel_val a0, bel_val a1) {
    bel_val args[2];
    args[0] = a0;
    args[1] = a1;
    return bel_dispatch(g, cap_identity(), m, args, 2, 1, 1);
}

static int mode_dispatch(void) {
    bel_gym G;
    bel_session_store *st = bel_rt_session_store_new();
    bel_val v, r, p, s;
    char *tok1;
    char *tok2;
    char *tok3;
    bel_session_row row;

    bel_gym_init(&G, 1);
    G.sessions = st;
    check(st != NULL, "store new");

    /* The negative control: verify denies a wrong secret before any mint. */
    v = do_verify(&G, "student@demo.belay", "wrong");
    check(is_case(v, "err") && strcmp(err_case(v).case_name, "denied") == 0,
          "verify(wrong) -> err denied");
    check(G.login_token == NULL, "a denied verify mints nothing");

    /* verify -> login -> a resolvable, dual-TTL record. */
    v = do_verify(&G, "student@demo.belay", "demo-student");
    check(is_case(v, "ok") && v.items[0].tag == BEL_PRINCIPAL,
          "verify(good) -> ok Principal");
    p = v.items[0];
    r = do_login(&G, p);
    check(is_case(r, "ok") && r.items[0].tag == BEL_SESSION,
          "login(principal) -> ok Session");
    check(G.login_token != NULL, "login set the side-channel token");
    tok1 = dupstr(G.login_token == NULL ? "" : G.login_token);
    s = r.items[0];
    check(strcmp(s.s == NULL ? "" : s.s, "Student") == 0, "session state is Student");
    check(strcmp(s.label == NULL ? "" : s.label, "s1") == 0, "session user is s1");
    check(s.i > 0, "session carries an absolute expiry");

    check(strcmp(bel_rt_session_resolve(st, tok1, G.clock_at, &row), "") == 0,
          "the minted token resolves");
    check(row.idle_ttl > 0 && row.idle_expires_at > 0,
          "record carries idle TTL (AP-1 deviation closed)");
    check(row.expires_at > 0, "record carries absolute TTL");
    check(row.lineage != 0 && row.created == bel_now_millis(&G),
          "record carries lineage + created (millis instant)");

    /* Double login: last-mint-wins. */
    p = do_verify(&G, "teacher@demo.belay", "demo-teacher").items[0];
    r = do_login(&G, p);
    check(is_case(r, "ok"), "second login ok");
    tok2 = dupstr(G.login_token == NULL ? "" : G.login_token);
    check(strcmp(tok1, tok2) != 0, "second login minted a distinct token");
    check(strcmp(G.login_token == NULL ? "" : G.login_token, tok2) == 0,
          "side channel holds the LAST token");
    check(strcmp(bel_rt_session_resolve(st, tok1, G.clock_at, &row), "") == 0,
          "first token is still live (last-mint-wins replaces the slot, not the store)");

    /* principal(session) resolves the presented session. */
    G.request_token = tok2;
    s = r.items[0];
    v = do_one(&G, "principal", s);
    check(is_case(v, "ok") && v.items[0].tag == BEL_PRINCIPAL,
          "principal(session) -> ok Principal");
    {
        bel_principal pp;
        pp.idx = (uint32_t)v.items[0].i;
        check(strcmp(bel_rt_principal_role_name(&G, pp, 0, 0), "Teacher") == 0,
              "principal role is Teacher");
    }

    /* logout self-revoke. */
    v = do_one(&G, "logout", s);
    check(is_case(v, "ok"), "logout -> ok");
    check(strcmp(bel_rt_session_resolve(st, tok2, G.clock_at, &row), "denied") == 0,
          "logout revoked the presented token");
    v = do_one(&G, "principal", s);
    check(is_case(v, "err") && strcmp(err_case(v).case_name, "denied") == 0,
          "principal after logout -> denied");

    /* verify_csrf promotes the write bit in place. */
    p = do_verify(&G, "student@demo.belay", "demo-student").items[0];
    r = do_login(&G, p);
    tok3 = dupstr(G.login_token == NULL ? "" : G.login_token);
    G.request_token = tok3;
    s = r.items[0];
    v = do_two(&G, "verify_csrf", s, bel_string(NULL, "demo-csrf-s1"));
    check(is_case(v, "ok") && v.items[0].b == 1,
          "verify_csrf -> ok Session<Write>");
    check(strcmp(bel_rt_session_resolve(st, tok3, G.clock_at, &row), "") == 0 &&
              row.write == 1,
          "verify_csrf promoted the stored write bit in place");
    v = do_two(&G, "verify_csrf", s, bel_string(NULL, "bad"));
    check(is_case(v, "err") && strcmp(err_case(v).case_name, "csrf") == 0,
          "verify_csrf(wrong token) -> csrf");

    free(tok1);
    free(tok2);
    free(tok3);
    bel_rt_session_store_free(st);
    return failures;
}

int main(void) {
    if (mode_dispatch() != 0) {
        printf("FAILURES %d\n", failures);
        return 1;
    }
    printf("OK identity\n");
    return 0;
}
`

func runIdentityLoginHarness(t *testing.T, sanitize bool) {
	t.Helper()
	bin := buildServeBinary(t, identityLoginHarnessC, "identity_login", sanitize)
	cmd := exec.Command(bin)
	if sanitize {
		cmd.Env = asanRunEnv()
	}
	var out strings.Builder
	cmd.Stdout = &out
	cmd.Stderr = &out
	if err := cmd.Run(); err != nil {
		t.Fatalf("identity harness failed: %v\n%s", err, out.String())
	}
	if !strings.Contains(out.String(), "OK identity") {
		t.Fatalf("identity harness did not report success:\n%s", out.String())
	}
	if strings.Contains(out.String(), "FAIL") {
		t.Fatalf("identity harness reported a failure:\n%s", out.String())
	}
}

func TestIdentityLoginDispatch(t *testing.T) {
	runIdentityLoginHarness(t, false)
}

func TestASanIdentityLoginDispatch(t *testing.T) {
	requireASan(t)
	runIdentityLoginHarness(t, true)
}

// compiledLoginProgram is the emitted e2e shape: credentials are PATH params
// (the fixture predates the body binder — which has since landed, so a
// `body`-declaring route compiles too; the path-param shape is unchanged), the
// public login route does verify-then-login, and /me requires a Student.
const compiledLoginProgram = `module login_e2e exposing ()
role Student

route POST /login/:email/:secret public
  (session: Session<Guest>, email: Tainted<String>, secret: Tainted<String>,
   identity: IdentityCapability) -> Result<Session<R>, AuthError>
{
  let checked = identity.verify(email, secret)
  dispatch checked on Result {
    when ok(p) { identity.login(p) }
    when err(e) { Result.err(e) }
  }
}

route GET /me
  (p: Principal<Student>) -> Int
{
  1
}
`

// startCompiledServe emits+builds the program, starts it on an ephemeral port,
// and returns the host:port. Cleanup kills the process.
func startCompiledServe(t *testing.T, src, name string) string {
	t.Helper()
	requireCC(t)
	csrc, err := emitRouteOnly(t, src)
	if err != nil {
		t.Fatalf("emit: %v", err)
	}
	out := t.TempDir() + "/" + name
	if err := Build(csrc, out); err != nil {
		t.Fatalf("Build: %v\nC source:\n%s", err, csrc)
	}
	cmd := exec.Command(out, "--port", "0")
	stderr, err := cmd.StderrPipe()
	if err != nil {
		t.Fatalf("stderr pipe: %v", err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatalf("start: %v", err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})

	type announce struct {
		addr string
		err  error
	}
	ch := make(chan announce, 1)
	go func() {
		sc := bufio.NewScanner(stderr)
		const prefix = "serve: listening on http://"
		for sc.Scan() {
			line := sc.Text()
			if i := strings.Index(line, prefix); i >= 0 {
				rest := line[i+len(prefix):]
				if sp := strings.IndexByte(rest, ' '); sp >= 0 {
					rest = rest[:sp]
				}
				ch <- announce{addr: rest}
				return
			}
		}
		if err := sc.Err(); err != nil {
			ch <- announce{err: err}
			return
		}
		ch <- announce{err: fmt.Errorf("stderr closed before the listen announcement")}
	}()
	select {
	case a := <-ch:
		if a.err != nil {
			t.Fatalf("waiting for listen: %v", a.err)
		}
		return a.addr
	case <-time.After(10 * time.Second):
		t.Fatal("timed out waiting for the listen announcement")
		return ""
	}
}

// httpOnce sends one raw request and returns the full wire response.
func httpOnce(t *testing.T, addr, raw string) string {
	t.Helper()
	conn, err := net.DialTimeout("tcp", addr, 5*time.Second)
	if err != nil {
		t.Fatalf("dial %s: %v", addr, err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
	if _, err := io.WriteString(conn, raw); err != nil {
		t.Fatalf("write: %v", err)
	}
	resp, err := io.ReadAll(conn)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	return string(resp)
}

// cookieFromResponse extracts the belay_session token from a Set-Cookie line.
func cookieFromResponse(t *testing.T, wire string) string {
	t.Helper()
	const prefix = "Set-Cookie: belay_session="
	i := strings.Index(wire, prefix)
	if i < 0 {
		t.Fatalf("no Set-Cookie belay_session header:\n%s", wire)
	}
	rest := wire[i+len(prefix):]
	if j := strings.IndexAny(rest, ";\r\n"); j >= 0 {
		rest = rest[:j]
	}
	if rest == "" {
		t.Fatalf("empty session token in Set-Cookie:\n%s", wire)
	}
	if !strings.Contains(wire, "HttpOnly") {
		t.Fatalf("session cookie is not HttpOnly:\n%s", wire)
	}
	return rest
}

func TestCompiledLoginServe(t *testing.T) {
	addr := startCompiledServe(t, compiledLoginProgram, "login_e2e")

	// 1. The right credentials: 200 + a session cookie.
	wire := httpOnce(t, addr,
		"POST /login/student@demo.belay/demo-student HTTP/1.1\r\nHost: "+addr+"\r\n\r\n")
	if !strings.HasPrefix(wire, "HTTP/1.1 200 OK") {
		t.Fatalf("login response is not 200:\n%s", wire)
	}
	token := cookieFromResponse(t, wire)

	// 2. The cookie reaches the Principal<Student> route.
	wire = httpOnce(t, addr,
		"GET /me HTTP/1.1\r\nHost: "+addr+"\r\nCookie: belay_session="+token+"\r\n\r\n")
	if !strings.HasPrefix(wire, "HTTP/1.1 200 OK") {
		t.Fatalf("authenticated /me is not 200:\n%s", wire)
	}

	// 3. A wrong secret fails closed: 401 AuthError.denied, no cookie.
	wire = httpOnce(t, addr,
		"POST /login/student@demo.belay/wrong HTTP/1.1\r\nHost: "+addr+"\r\n\r\n")
	if !strings.HasPrefix(wire, "HTTP/1.1 401") {
		t.Fatalf("wrong secret is not 401:\n%s", wire)
	}
	if !strings.Contains(wire, `AuthError.denied`) {
		t.Fatalf("wrong secret body is not AuthError.denied:\n%s", wire)
	}
	if strings.Contains(wire, "Set-Cookie") {
		t.Fatalf("wrong secret must not set a cookie:\n%s", wire)
	}

	// 4. A bogus cookie fails closed.
	wire = httpOnce(t, addr,
		"GET /me HTTP/1.1\r\nHost: "+addr+"\r\nCookie: belay_session=deadbeef\r\n\r\n")
	if !strings.HasPrefix(wire, "HTTP/1.1 401") ||
		!strings.Contains(wire, `AuthError.denied`) {
		t.Fatalf("bogus cookie is not 401 denied:\n%s", wire)
	}

	// 5. No cookie fails closed.
	wire = httpOnce(t, addr, "GET /me HTTP/1.1\r\nHost: "+addr+"\r\n\r\n")
	if !strings.HasPrefix(wire, "HTTP/1.1 401") {
		t.Fatalf("missing cookie is not 401:\n%s", wire)
	}
}
