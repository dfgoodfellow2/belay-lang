package main

import (
	"strings"
	"testing"
)

// RUN-1: routes execute without sockets. These tests pin the ratified binding
// law and the deterministic CLI surface.

// TestRunRouteLogin runs the login_gym fixture's POST /login through --route.
// The seeded credential succeeds and the mapped body is the authenticated
// session. The preamble names the route as checked and dispatchable.
func TestRunRouteLogin(t *testing.T) {
	code, stdout, stderr := runCLI(t, "",
		"run", "--route", "POST /login",
		"--param", "email=student@demo.belay",
		"--param", "secret=demo-student",
		fixture("identity/login_gym.belay"))
	if code != 0 {
		t.Fatalf("exit = %d, want 0 (stderr %q)", code, stderr)
	}
	if stderr != "" {
		t.Fatalf("stderr = %q, want empty", stderr)
	}
	wantPreamble := "routes: 1 checked and dispatchable [POST /login]\n"
	if !strings.HasPrefix(stdout, wantPreamble) {
		t.Fatalf("stdout = %q, want preamble %q", stdout, wantPreamble)
	}
	if !strings.HasSuffix(stdout, "<session Student>\n") {
		t.Fatalf("stdout = %q, want the authenticated session", stdout)
	}
}

// TestRunRouteLoginDenied pins D-RESP: AuthError.denied maps to a 401-shaped
// structured response with no internal detail.
func TestRunRouteLoginDenied(t *testing.T) {
	code, stdout, stderr := runCLI(t, "",
		"run", "--route", "POST /login",
		"--param", "email=student@demo.belay",
		"--param", "secret=wrong",
		fixture("identity/login_gym.belay"))
	if code != 0 {
		t.Fatalf("exit = %d, want 0 (stderr %q)", code, stderr)
	}
	if !strings.Contains(stdout, `{"status":401,"error":"AuthError.denied"}`) {
		t.Fatalf("stdout = %q, want the 401 mapping", stdout)
	}
}

// TestRunRouteTaintedBinding binds a `Tainted<String>` request parameter as a
// string; the declared type carries the taint into the body.
func TestRunRouteTaintedBinding(t *testing.T) {
	path := writeTemp(t, "echo.belay", `route GET /echo public (name: Tainted<String>) -> Tainted<String>
{
  name
}
`)
	code, stdout, stderr := runCLI(t, "", "run", "--route", "GET /echo", "--param", "name=ada", path)
	if code != 0 {
		t.Fatalf("exit = %d, want 0 (stderr %q)", code, stderr)
	}
	if !strings.HasSuffix(stdout, "\"ada\"\n") {
		t.Fatalf("stdout = %q, want the bound tainted string", stdout)
	}
}

// TestRunRouteIntParseFailure names the route and the parameter when a typed
// request value does not parse.
func TestRunRouteIntParseFailure(t *testing.T) {
	path := writeTemp(t, "n.belay", `route GET /n public (id: Int) -> Int
{
  id
}
`)
	code, _, stderr := runCLI(t, "", "run", "--route", "GET /n", "--param", "id=abc", path)
	if code != 4 {
		t.Fatalf("exit = %d, want 4 (stderr %q)", code, stderr)
	}
	err := decodeErr(t, stderr)
	if err.Code != "E_RUNTIME" {
		t.Fatalf("code = %s, want E_RUNTIME", err.Code)
	}
	if !strings.Contains(err.Msg, "GET /n") || !strings.Contains(err.Msg, "`id`") {
		t.Fatalf("message = %q, want the route and parameter", err.Msg)
	}
	if !strings.Contains(err.Msg, "not an Int") {
		t.Fatalf("message = %q, want an Int parse failure", err.Msg)
	}
}

// TestRunRouteCleanStringRefusedAtCheck pins the RUN-1 taint rule: a
// request-bound String must be declared Tainted<String>, so a clean String is
// refused at check time, naming the route and parameter.
func TestRunRouteCleanStringRefusedAtCheck(t *testing.T) {
	path := writeTemp(t, "clean.belay", `route GET /hello public (name: String) -> String
{
  name
}
`)
	code, _, stderr := runCLI(t, "", "check", path)
	if code != 2 {
		t.Fatalf("exit = %d, want 2 (stderr %q)", code, stderr)
	}
	errs := decodeErrList(t, stderr)
	if len(errs) != 1 {
		t.Fatalf("diagnostics = %s, want exactly one", stderr)
	}
	if errs[0].Code != "E_TAINT" {
		t.Fatalf("code = %s, want E_TAINT", errs[0].Code)
	}
	if !strings.Contains(errs[0].Msg, "GET /hello") || !strings.Contains(errs[0].Msg, "`name`") {
		t.Fatalf("message = %q, want the route and parameter", errs[0].Msg)
	}
	if !strings.Contains(strings.Join(errs[0].Hints, " "), "Tainted<String>") {
		t.Fatalf("hints = %v, want the Tainted<String> repair", errs[0].Hints)
	}
}

// TestRunRoutePrincipalFromRequestRefused pins the IDOR invariant: request data
// can never construct a Principal. A --param aimed at a Principal parameter is
// a loud refusal, even though the harness could mint one.
func TestRunRoutePrincipalFromRequestRefused(t *testing.T) {
	path := writeTemp(t, "report.belay", `role Student

route GET /report (p: Principal<Student>, id: Int) -> Int
{
  id
}
`)
	code, _, stderr := runCLI(t, "", "run", "--route", "GET /report",
		"--param", "p=admin", "--param", "id=1", path)
	if code != 4 {
		t.Fatalf("exit = %d, want 4 (stderr %q)", code, stderr)
	}
	err := decodeErr(t, stderr)
	if err.Code != "E_RUNTIME" {
		t.Fatalf("code = %s, want E_RUNTIME", err.Code)
	}
	if !strings.Contains(err.Msg, "`p`") || !strings.Contains(err.Msg, "never from request data") {
		t.Fatalf("message = %q, want the Principal-from-request refusal", err.Msg)
	}
}

// TestRunRouteMismatchListsRoutes refuses an undeclared method/path and names
// every declared route (the A1 pattern).
func TestRunRouteMismatchListsRoutes(t *testing.T) {
	code, _, stderr := runCLI(t, "", "run", "--route", "GET /login",
		fixture("identity/login_gym.belay"))
	if code != 2 {
		t.Fatalf("exit = %d, want 2 (stderr %q)", code, stderr)
	}
	err := decodeErr(t, stderr)
	if err.Code != "E_RUNTIME" {
		t.Fatalf("code = %s, want E_RUNTIME", err.Code)
	}
	if !strings.Contains(strings.Join(err.Hints, " "), "declared routes: POST /login") {
		t.Fatalf("hints = %v, want the declared route list", err.Hints)
	}
}

// TestRunRouteOnlyProgramNeedsRoute updates the old E_NO_MAIN story honestly:
// a route-only program is not entryless, it is addressed with --route.
func TestRunRouteOnlyProgramNeedsRoute(t *testing.T) {
	code, _, stderr := runCLI(t, "", "run", fixture("identity/login_gym.belay"))
	if code != 4 {
		t.Fatalf("exit = %d, want 4 (stderr %q)", code, stderr)
	}
	err := decodeErr(t, stderr)
	if err.Code != "E_NO_MAIN" {
		t.Fatalf("code = %s, want E_NO_MAIN", err.Code)
	}
	if !strings.Contains(strings.Join(err.Hints, " "), "--route") ||
		!strings.Contains(strings.Join(err.Hints, " "), "POST /login") {
		t.Fatalf("hints = %v, want --route and the declared route", err.Hints)
	}
}

// TestRunRouteDeterministic: same program, same route/params, same seed =>
// byte-identical output. This is the gym thesis surviving route execution and
// the deterministic test surface that RUN-2's listener builds on.
func TestRunRouteDeterministic(t *testing.T) {
	args := []string{"run", "--route", "POST /login",
		"--param", "email=student@demo.belay",
		"--param", "secret=demo-student",
		fixture("identity/login_gym.belay")}
	code1, out1, err1 := runCLI(t, "", args...)
	code2, out2, err2 := runCLI(t, "", args...)
	if code1 != 0 || code2 != 0 {
		t.Fatalf("exits = %d, %d (stderr %q / %q)", code1, code2, err1, err2)
	}
	if out1 != out2 || err1 != err2 {
		t.Fatalf("same route diverged:\nfirst stdout=%q stderr=%q\nsecond stdout=%q stderr=%q",
			out1, err1, out2, err2)
	}
}

// TestRunRouteMissingParam is the local binding diagnostic: the route and the
// missing parameter are named, with the --param repair.
func TestRunRouteMissingParam(t *testing.T) {
	path := writeTemp(t, "n.belay", `route GET /n public (id: Int) -> Int
{
  id
}
`)
	code, _, stderr := runCLI(t, "", "run", "--route", "GET /n", path)
	if code != 4 {
		t.Fatalf("exit = %d, want 4 (stderr %q)", code, stderr)
	}
	err := decodeErr(t, stderr)
	if !strings.Contains(err.Msg, "`id`") || !strings.Contains(err.Msg, "was not supplied") {
		t.Fatalf("message = %q, want the missing parameter", err.Msg)
	}
}
