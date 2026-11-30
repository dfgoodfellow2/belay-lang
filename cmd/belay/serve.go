package main

// RUN-2: `belay serve` is the HTTP listener. The listener is DEPLOYMENT
// transport, never a program capability (D-NET): the program never receives a
// socket, outbound network stays E_RUNTIME NONE, and opening a listening port
// is a governed flag the human pre-authorized in `.belay-policy` exactly like
// `--fs-real`.
//
// The adapter is deliberately thin. It maps method+path onto the RUN-1
// dispatch table, resolves the request cookie to a live per-process session,
// and calls the same binder and `MapRouteResponse`. There is no second route
// semantics. Sessions are harness-owned and in memory (D-SESS): a restart
// forgets every one, and a stateless-cookie design was rejected because it
// cannot be revoked before its TTL.

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/belay-lang/belay/check"
	"github.com/belay-lang/belay/interp"
)

const (
	// serveCookieName is the opaque session handle's cookie. The value is a
	// random token, never the gym's predictable integer session id.
	serveCookieName = "belay_session"

	// serveMaxFormBytes bounds a form body. The listener parses only
	// `application/x-www-form-urlencoded`; a larger body is refused rather
	// than buffered without a bound.
	serveMaxFormBytes = 1 << 20
)

// serveRuntime is one checked program plus its gym, ready to serve. The
// interpreter is SERIALIZED: the gym's session store, audit log, logical clock,
// and print sink are single-run state, and route execution is not internally
// concurrent. A fresh interp.New per request resets fuel without restarting the
// process, while the Gym (and therefore its session store) survives.
type serveRuntime struct {
	prog     *interp.Program
	gym      *interp.Gym
	project  *check.Project
	policy   check.Policy
	opts     interp.Options
	defaults map[string]string
	file     string

	mu      sync.Mutex
	cookies map[string]int64 // opaque cookie token -> gym session id
	log     io.Writer        // operator-side error log; never the response body
}

// runServe implements `belay serve`. It validates deployment transport
// configuration before it loads or binds anything, then blocks until a signal
// or a listener failure.
func runServe(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	fs.SetOutput(stderr)
	listen := fs.String("listen", "", "bind HOST:PORT; v1 accepts loopback addresses only, e.g. 127.0.0.1:8080")
	seed := fs.Int64("seed", 1, "gym seed: the same seed produces the same ScratchDb rows and random stream")
	fuel := fs.Int("fuel", interp.DefaultFuel, "maximum evaluation steps per request before E_FUEL")
	params := paramFlag{}
	fs.Var(params, "param", "deployment default route parameter: name=value (repeatable)")
	fs.Usage = func() {
		fmt.Fprint(fs.Output(), "usage: belay serve --listen HOST:PORT [--param name=value]... [--seed N] [--fuel N] [file]\n")
	}
	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	if *listen == "" {
		fmt.Fprintln(stderr, "belay serve: --listen HOST:PORT is required (the listener is deployment transport, and the policy grant does not choose an address)")
		return 2
	}
	if *fuel <= 0 {
		fmt.Fprintln(stderr, "belay serve: --fuel must be positive")
		return 2
	}
	addr, lerr := loopbackListenAddr(*listen)
	if lerr != nil {
		fmt.Fprintf(stderr, "belay serve: %v\n", lerr)
		return 2
	}
	paths := fs.Args()
	if len(paths) > 1 {
		fmt.Fprintln(stderr, "belay serve: expected at most one file")
		return 2
	}
	path := ""
	if len(paths) == 1 {
		path = paths[0]
	}

	rt, code := loadServe(path, params, *seed, *fuel, stdin, stdout, stderr)
	if rt == nil {
		return code
	}

	// Bind FIRST, so `:0` announces the real port and a bad address fails
	// before the consent banner claims the server is up.
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		fmt.Fprintf(stderr, "belay serve: listen %s: %v\n", addr, err)
		return 1
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return rt.serve(ctx, ln, stdout, stderr)
}

// loopbackListenAddr validates and normalizes --listen. RUN-2 v1 refuses a
// non-loopback bind loudly: exposing the gym is a deployment decision with a
// real network policy, TLS, and an operator, not a local flag's side effect.
func loopbackListenAddr(spec string) (string, error) {
	host, port, err := net.SplitHostPort(spec)
	if err != nil {
		return "", fmt.Errorf("--listen %q: want HOST:PORT (e.g. 127.0.0.1:8080): %v", spec, err)
	}
	if host == "" {
		return "", fmt.Errorf("--listen %q names every interface; v1 serves loopback only — bind 127.0.0.1 or ::1", spec)
	}
	if !isLoopbackHost(host) {
		return "", fmt.Errorf("--listen %q is not a loopback address; v1 refuses a public bind (a deployment decision for later, with its own network policy)", spec)
	}
	if port == "" {
		return "", fmt.Errorf("--listen %q has no port; give 127.0.0.1:8080 (or :0 for an ephemeral port)", spec)
	}
	if _, err := strconv.Atoi(port); err != nil {
		return "", fmt.Errorf("--listen %q: port %q is not numeric: %v", spec, port, err)
	}
	return net.JoinHostPort(host, port), nil
}

// isLoopbackHost accepts the loopback literal or the `localhost` name. It does
// not resolve arbitrary names: a name that resolves to a loopback address today
// can resolve elsewhere tomorrow, so v1 accepts only the explicit loopback
// spellings.
func isLoopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// loadServe runs the SAME gate `belay run` runs — parse, project check, world
// load, root resolution, world verification — then builds the demo gym. The
// policy gate is the listener's authority: `--listen` is a selection among the
// human's grants, never the grant itself.
func loadServe(path string, params map[string]string, seed int64, fuel int, stdin io.Reader, stdout, stderr io.Writer) (*serveRuntime, int) {
	name, src, err := readInput(path, stdin)
	if err != nil {
		fmt.Fprintf(stderr, "belay serve: read %s: %v\n", name, err)
		return nil, 1
	}

	// RUN-2/D-NET: the listener is a governed deployment flag. Without the
	// human-owned grant this is E_POLICY and no socket is opened.
	governed := []string{"--listen"}
	policy := check.ResolvePolicy(path)
	if !enforcePolicy(policy, governed, stderr) {
		return nil, 2
	}
	if line := policyArgonInvalidLine(policy); line != "" {
		fmt.Fprintln(stderr, line)
	}
	if line := policyArgonDuplicateLine(policy); line != "" {
		fmt.Fprintln(stderr, line)
	}
	for _, line := range policySessionTTLLines(policy) {
		fmt.Fprintln(stderr, line)
	}
	if line := authTTLDeprecationLine(); line != "" {
		fmt.Fprintln(stderr, line)
	}

	project := gateProject([]check.Source{{Name: name, Src: src}}, "demo", check.ProjectOptions{
		AuditAnchor: path,
		GrantTokens: policy.Tokens,
	})
	if errs := project.AllErrors(); len(errs) > 0 {
		writeDiagnostics(stderr, errs)
		return nil, 2
	}
	for _, line := range unusedGrantLines(project, policy, governed) {
		fmt.Fprintln(stderr, line)
	}
	pf := project.Files[0]
	f := pf.AST

	prog, lerr := interp.LoadInWorld(src, f, "demo")
	if lerr != nil {
		writeDiagnostics(stderr, lerr)
		return nil, 2
	}
	prog.SetFieldObligations(fieldObligations(pf.Result))

	roots, rerr := prog.ResolveFSRoots(filepath.Dir(path))
	if rerr != nil {
		writeDiagnostics(stderr, rerr)
		return nil, 2
	}
	gym := interp.NewGymInWorld(seed, stdout, "demo")
	gym.SetFSRoots(roots)
	if werr := gym.VerifyWorld(prog); werr != nil {
		writeDiagnostics(stderr, werr)
		return nil, 2
	}

	defaults := make(map[string]string, len(params))
	for k, v := range params {
		defaults[k] = v
	}
	return &serveRuntime{
		prog:     prog,
		gym:      gym,
		project:  project,
		policy:   policy,
		opts:     interp.Options{Fuel: fuel},
		defaults: defaults,
		file:     name,
		cookies:  make(map[string]int64),
		log:      stderr,
	}, 0
}

// bannerLines is the startup consent surface. The M42 headline is printed
// UNCONDITIONALLY: running the server IS the consent, so the operator sees what
// the program will do before any request arrives. The listen address is part of
// the headline because the socket is the deployment decision being made.
func (rt *serveRuntime) bannerLines(addr string) []string {
	base := check.RenderHeadline(check.HeadlineForProject(rt.project, rt.policy, false))
	out := make([]string, 0, len(base)+4)
	if len(base) > 0 {
		out = append(out, base[0])
		out = append(out, "  listen: "+addr+" — loopback only in v1 (deployment transport, D-NET)")
		out = append(out, base[1:]...)
	} else {
		out = append(out, "headline: "+rt.file)
		out = append(out, "  listen: "+addr+" — loopback only in v1 (deployment transport, D-NET)")
	}
	out = append(out,
		"  transport: deployment-owned HTTP; the program never receives a socket, outbound net stays NONE",
		"  sessions: per-process, in-memory — restart = re-login (D-SESS)")
	return out
}

// serve announces the consent banner, then serves until ctx is cancelled or the
// listener fails. A clean signal shutdown is exit 0; a serving fault is exit 1.
func (rt *serveRuntime) serve(ctx context.Context, ln net.Listener, stdout, stderr io.Writer) int {
	for _, line := range rt.bannerLines(ln.Addr().String()) {
		if _, err := fmt.Fprintln(stdout, line); err != nil {
			fmt.Fprintf(stderr, "belay serve: write banner: %v\n", err)
			_ = ln.Close()
			return 1
		}
	}
	for _, line := range policyPreambleLines(rt.policy, []string{"--listen"}, false) {
		fmt.Fprintln(stdout, line)
	}
	fmt.Fprintf(stdout, "routes: %d checked and dispatchable [%s]\n",
		len(rt.prog.Routes), strings.Join(rt.prog.RouteNames(), ", "))
	fmt.Fprintf(stdout, "serve: listening on http://%s (loopback only; sessions are per-process)\n", ln.Addr())

	srv := &http.Server{
		Handler:           rt.handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	errCh := make(chan error, 1)
	go func() { errCh <- srv.Serve(ln) }()
	select {
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := srv.Shutdown(shutdownCtx); err != nil {
			fmt.Fprintf(stderr, "belay serve: shutdown: %v\n", err)
			return 1
		}
		return 0
	case err := <-errCh:
		if err == nil || errors.Is(err, http.ErrServerClosed) {
			return 0
		}
		fmt.Fprintf(stderr, "belay serve: %v\n", err)
		return 1
	}
}

// handler is the net/http adapter. Every request runs under one mutex: the gym
// is a deterministic single-run runtime, not a concurrent server. That is the
// honest v1 trade-off; throughput is not the thesis, determinism and a small
// auditable surface are.
func (rt *serveRuntime) handler() http.Handler {
	return http.HandlerFunc(rt.handle)
}

func (rt *serveRuntime) handle(w http.ResponseWriter, r *http.Request) {
	rt.mu.Lock()
	defer rt.mu.Unlock()

	route, bound, ok := rt.match(r)
	if !ok {
		// Coarse outward: an unknown method/path is a 404, never a route
		// inventory or a method list.
		writeRouteError(w, interp.RouteStatusNotFound, "LookupError.missing")
		return
	}
	params, ok := rt.requestParams(w, r, bound)
	if !ok {
		writeRouteError(w, interp.RouteStatusInternal, "internal")
		return
	}

	session := rt.resolveCookie(r)
	if !principalSatisfied(route, session) {
		// Preflight BEFORE the body runs: no live cookie, a role mismatch, or
		// a missing CSRF write bit is a 401 with no existence leak. The
		// binder repeats this check as a fail-closed backstop.
		writeRouteError(w, interp.RouteStatusUnauthorized, "AuthError.denied")
		return
	}

	// Fresh fuel per request; the Gym (and its session store) is shared.
	in := interp.New(rt.prog, rt.gym, rt.opts)
	value, rerr := in.RunRouteAuth(route.Method, route.Path, params, &interp.RouteAuth{Session: session})
	if rerr != nil {
		// The client sees a coarse 500 with no internal detail. The operator
		// log records only the stable code and the declared route — never the
		// request's values.
		fmt.Fprintf(rt.log, "belay serve: %s %s: %s (client saw 500)\n", route.Method, route.Path, rerr.Code)
		writeRouteError(w, interp.RouteStatusInternal, "internal")
		return
	}

	resp := interp.MapRouteResponse(value)
	if resp.Status == interp.RouteStatusOK {
		if s, ok := resp.Value.(interp.SessionValue); ok {
			// D-SESS: a session-bearing result sets the cookie. The cookie
			// carries an opaque random token, never the predictable integer.
			token, terr := rt.mintCookie(s)
			if terr != nil {
				fmt.Fprintf(rt.log, "belay serve: mint session cookie: %v\n", terr)
				writeRouteError(w, interp.RouteStatusInternal, "internal")
				return
			}
			http.SetCookie(w, &http.Cookie{
				Name:     serveCookieName,
				Value:    token,
				Path:     "/",
				HttpOnly: true,
				SameSite: http.SameSiteLaxMode,
			})
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(interp.RouteStatusOK)
		if _, err := fmt.Fprintln(w, interp.Render(resp.Value)); err != nil {
			fmt.Fprintf(rt.log, "belay serve: write response: %v\n", err)
		}
		return
	}
	writeRouteError(w, resp.Status, resp.Error)
}

// match maps the request's method and path onto a declared route. It iterates
// the dispatch table in declaration order and binds `:name` segments. The
// DECLARED pattern is what reaches RunRouteAuth: matching is transport, and no
// new route semantics are invented here.
func (rt *serveRuntime) match(r *http.Request) (*interp.Route, map[string]string, bool) {
	actual := requestSegments(r)
	for _, route := range rt.prog.Routes {
		if !strings.EqualFold(route.Method, r.Method) {
			continue
		}
		bound, ok := matchRoutePath(route.Path, actual)
		if !ok {
			continue
		}
		return route, bound, true
	}
	return nil, nil, false
}

// requestParams composes the request's parameter surface: deployment defaults
// (`--param`), then the query string, then a URL-encoded form body, then the
// path segments (which win, because they are the route's address). Every source
// feeds the SAME RUN-1 binder, so taint and type rules are unchanged.
func (rt *serveRuntime) requestParams(w http.ResponseWriter, r *http.Request, bound map[string]string) (map[string]string, bool) {
	params := make(map[string]string, len(rt.defaults)+len(bound))
	for k, v := range rt.defaults {
		params[k] = v
	}
	for k, vs := range r.URL.Query() {
		if len(vs) > 0 {
			params[k] = vs[0]
		}
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		r.Body = http.MaxBytesReader(w, r.Body, serveMaxFormBytes)
		if err := r.ParseForm(); err != nil {
			fmt.Fprintf(rt.log, "belay serve: parse form: %v\n", err)
			return nil, false
		}
		for k, vs := range r.PostForm {
			if len(vs) > 0 {
				params[k] = vs[0]
			}
		}
	}
	for k, v := range bound {
		params[k] = v
	}
	return params, true
}

// requestSegments splits the escaped request path into decoded segments, so an
// encoded `%2F` stays inside one segment instead of forging a new one.
func requestSegments(r *http.Request) []string {
	raw := strings.TrimPrefix(r.URL.EscapedPath(), "/")
	if raw == "" {
		return nil
	}
	parts := strings.Split(raw, "/")
	out := make([]string, len(parts))
	for i, p := range parts {
		if v, err := url.PathUnescape(p); err == nil {
			out[i] = v
		} else {
			out[i] = p
		}
	}
	return out
}

// matchRoutePath matches one declared pattern against decoded request segments.
// A `:name` segment binds exactly one non-empty segment; every other segment is
// literal. No globbing, no optional segments.
func matchRoutePath(pattern string, actual []string) (map[string]string, bool) {
	raw := strings.TrimPrefix(pattern, "/")
	var pat []string
	if raw != "" {
		pat = strings.Split(raw, "/")
	}
	if len(pat) != len(actual) {
		return nil, false
	}
	bound := make(map[string]string)
	for i, seg := range pat {
		if strings.HasPrefix(seg, ":") && len(seg) > 1 {
			if actual[i] == "" {
				return nil, false
			}
			bound[seg[1:]] = actual[i]
			continue
		}
		if seg != actual[i] {
			return nil, false
		}
	}
	return bound, true
}

// resolveCookie turns the request's opaque cookie token into a live session.
// An absent, unknown, logged-out, or expired handle is exactly no session: the
// adapter does not distinguish those cases to the client (D-RESP coarse).
func (rt *serveRuntime) resolveCookie(r *http.Request) *interp.SessionValue {
	c, err := r.Cookie(serveCookieName)
	if err != nil || c.Value == "" {
		return nil
	}
	id, ok := rt.cookies[c.Value]
	if !ok {
		return nil
	}
	s, ok := rt.gym.ResolveSession(id)
	if !ok {
		delete(rt.cookies, c.Value)
		return nil
	}
	return &s
}

// mintCookie assigns a fresh opaque token to a live session. The token is
// independent of the session's integer id, so the id is never a bearer
// credential and cannot be guessed by incrementing. A cookie is only minted for
// a session the per-process store can resolve (a route cannot fabricate one).
func (rt *serveRuntime) mintCookie(s interp.SessionValue) (string, error) {
	if _, ok := rt.gym.ResolveSession(s.ID); !ok {
		return "", fmt.Errorf("session %d is not live in the per-process store", s.ID)
	}
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	token := base64.RawURLEncoding.EncodeToString(buf)
	rt.cookies[token] = s.ID
	return token, nil
}

// principalSatisfied is the transport preflight for a route's Principal
// parameters. It requires a live session with the declared role and, for a
// write principal, the CSRF-verified write bit. A route with no Principal needs
// nothing here.
func principalSatisfied(route *interp.Route, s *interp.SessionValue) bool {
	for _, need := range interp.RoutePrincipalNeeds(route) {
		if s == nil || s.Role != need.Role {
			return false
		}
		if need.Write && !s.Write {
			return false
		}
	}
	return true
}

// writeRouteError writes the D-RESP coarse failure shape. The body carries the
// stable public outcome only: no scope existence, no parameter names, no
// internal detail.
func writeRouteError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	// msg is a fixed literal from MapRouteResponse or this file, never
	// request data.
	fmt.Fprintf(w, "{\"status\":%d,\"error\":%q}\n", status, msg)
}
