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
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/belay-lang/belay/check"
	belayerr "github.com/belay-lang/belay/errors"
	"github.com/belay-lang/belay/interp"
	"github.com/belay-lang/belay/secretsstore"
	"github.com/belay-lang/belay/syntax"
	tel "github.com/belay-lang/belay/telemetry"
)

const (
	// serveCookieName is the opaque session handle's cookie. The value is a
	// random token, never the gym's predictable integer session id.
	serveCookieName = "belay_session"

	// serveMaxFormBytes bounds a form body. The listener parses only
	// `application/x-www-form-urlencoded`; a larger body is refused rather
	// than buffered without a bound.
	serveMaxFormBytes = 1 << 20

	// serveMaxCookieTokens bounds the opaque-token -> session-id map. At the
	// cap the OLDEST token is evicted loudly (operator log) rather than growing
	// the map without a stated limit. Rotation already removes a session's old
	// tokens when a fresh one is minted; this cap bounds many-session churn.
	serveMaxCookieTokens = 10_000

	// serveLoginAttemptBudget is the DEMO-TIER failed-login budget per client
	// address. It is hygiene, not a rate limiter: the serve adapter holds a
	// bounded map of consecutive failed logins per client IP and refuses
	// further attempts once the budget is spent. This is the demo gym's floor
	// only; a production deployment's budget belongs to the audited auth
	// foreign (`go.auth_core`), which owns credential verification, the Argon2
	// memory ceiling, and account-status policy.
	//
	// The budget adds no error surface: an over-budget attempt answers exactly
	// the same coarse 401 (`AuthError.denied`, no cookie) as a wrong
	// credential, so it is not an account-existence or attempt oracle.
	serveLoginAttemptBudget = 50

	// serveMaxLoginClients bounds the per-client login-budget map. Like the
	// cookie-token cap, exceeding it evicts the least-recently-attempted client
	// loudly (operator log) rather than growing without a stated maximum.
	serveMaxLoginClients = 1_000

	// serveMaxInFlight bounds how many route bodies execute at once (the
	// concurrency arc, design-concurrency §6 + the §9.9 owner resolution of
	// 2026-12-23). The rt.mu cutover releases the run lock before a body runs,
	// so the serve is NEVER unbounded: this many bodies run concurrently and
	// further requests queue at the admission gate. The per-request preflight
	// (cookie/session resolution, the login budget) and the response write sit
	// outside the bound — only the body counts. The default is a NAMED,
	// reviewable constant ("defaults never expose": bounded, never unbounded);
	// the `--max-in-flight` flag makes the bound tunable and `0`-means-
	// explicitly-unbounded is its opt-out, never a default (the concurrency
	// arc's ruling 2). The flag's default IS this constant, so the
	// out-of-the-box serve is exactly the bounded serve the cutover shipped.
	serveMaxInFlight = 64

	// IT5-3b: the durable stream reader's poll interval. The stream is an
	// append-only JSONL file a deployment writes; serve tails it by polling
	// because a file is the honest v1 durable input (no broker, no socket, no
	// new program capability). 200 ms is the deployment knob: it bounds the
	// tail latency and costs one open/seek/read per tick when idle.
	serveLoopPollInterval = 200 * time.Millisecond

	// serveLoopReadChunk bounds how much of a growing stream one poll consumes.
	// A 4 MiB chunk is the same per-line ceiling the run door's trace reader
	// applies, and it keeps one poll's allocation bounded on a large backlog.
	serveLoopReadChunk = 4 << 20

	// serveLoopSettleWait bounds the harness's wait for a served loop to fold
	// the shutdown drain. It is a liveness bound, not a program limit: a loop
	// still draining after it is named loudly and the process exits.
	serveLoopSettleWait = 30 * time.Second
)

// loginBudgetEntry is one client's consecutive failed-login count. seq is the
// last-attempt order for bounded-map eviction; it carries no identity meaning.
type loginBudgetEntry struct {
	failures int
	seq      uint64
}

// serveRuntime is one checked program plus its gym, ready to serve. The
// interpreter is PER-REQUEST: a fresh interp.New runs each route body while the
// Gym (its session store, audit log, logical clock, and print sink) survives
// across requests. Since the concurrency arc's I2 cutover the door is
// CONCURRENT, bounded by the serveMaxInFlight admission gate: rt.mu guards only
// the adapter's shared maps (cookies, the login budget) and the preflight
// section; bodies run outside it, each against the gym's named guards (the
// session store's one RWMutex, THE HOST-OWNS-MUTATION RULE).
type serveRuntime struct {
	prog     *interp.Program
	gym      *interp.Gym
	project  *check.Project
	policy   check.Policy
	opts     interp.Options
	defaults map[string]string
	file     string

	// RUN-4: the data grant's resolved pieces. roots are the world's declared
	// fs roots; dbMapped/dbPath/dbEngine name the persistent sqlite file and
	// the resolved engine declaration when the audited foreign is mapped.
	// governed records every flag this serve selected, so the policy preamble
	// is complete.
	roots    []string
	dbMapped bool
	dbPath   string
	dbEngine string
	governed []string
	authCore bool
	dataTier string

	mu         sync.Mutex
	cookies    map[string]int64             // opaque cookie token -> gym session id
	cookieBorn map[string]uint64            // token -> mint sequence (oldest eviction)
	cookieNext uint64                       // monotonic mint sequence
	cookieCap  int                          // max tokens; defaults to serveMaxCookieTokens
	loginFail  map[string]*loginBudgetEntry // client address -> failed-login budget
	loginSeq   uint64                       // monotonic attempt sequence (eviction)
	loginCap   int                          // max clients; defaults to serveMaxLoginClients
	log        io.Writer                    // operator-side error log; never the response body

	// The operator log's own guard. Since the I2 cutover the requests are
	// CONCURRENT (rt.mu releases before the body), and log lines land from
	// the preflight, the body's error exit, and the response write — different
	// goroutines, often simultaneously. One small mutex keeps every line
	// whole; this is the census's operator-log cell, made live by the same
	// cutover and first caught by the cutover's own -race pins.
	logMu sync.Mutex

	// The I2 cutover's admission gate: a buffered channel of serveMaxInFlight
	// tokens. A body acquires one token before interp.New and releases it as
	// soon as the body's value is computed, so at most serveMaxInFlight bodies
	// evaluate at once and further requests queue here (the response write and
	// the preflight sit outside the bound). The serve is never unbounded.
	inflight chan struct{}

	// I4 (design-concurrency §9.4, owner ruling 1: ADMISSION-ORDER-SEEDED).
	// admissionNext is the door's per-request ADMISSION SEQUENCE: the guarded
	// monotonic counter the preflight mints under rt.mu, one increment per
	// request that reaches the runtime (preflight-refused requests included —
	// the same requests reqSteps counts, so serial serving keeps
	// seq ≡ reqSteps−1 exactly). The sequence is delivered to the request's
	// Interp (SetAdmission) before its body runs, and from it the request's
	// `random` stream and harness clock base derive. The order requests are
	// admitted is therefore a defined, door-owned input: the program-observable
	// streams depend on that order and on nothing else about the schedule.
	// THE GUARD: rt.mu — minted in the same hold as the harness clock step,
	// never read or written outside it.
	admissionNext int64

	// M44: per-process outcome counters. Requests increment these in memory
	// under telMu; they are flushed once, as serve events, when the listener
	// stops. No request writes a telemetry file on the hot path, and the
	// counters hold outcome classes only — never a path, query, or identity.
	telMu     sync.Mutex
	telCounts map[string]int64
	telRunID  string

	// IT5-3b: the served loop. loop is the program's one declared runloop,
	// loopEvents the durable JSONL stream the harness tails, and loopGym the
	// loop's OWN deterministic runtime. The loop runtime is single-threaded
	// (one goroutine owns it), so it is never shared with the serialized
	// request runtime — see startServeLoop.
	loop       *interp.RunloopInfo
	loopEvents string
	loopGym    *interp.Gym

	// SE-2b: the unlocked secrets store, opened once in loadServe and shared
	// by reference with BOTH gyms. Close() zeroes the decrypted values; it
	// runs after the gym closes (loop-settle defers run first).
	secrets *secretsstore.Handle
}

// close releases both serve-tier runtimes. The request runtime and, when a
// runloop is served, the loop runtime each own a Gym (and any foreign children
// that Gym spawned). The secrets handle is zeroed last: the decrypted values
// must outlive every reader of them.
func (rt *serveRuntime) close() {
	if rt.loopGym != nil {
		rt.loopGym.Close()
	}
	if rt.gym != nil {
		rt.gym.Close()
	}
	if rt.secrets != nil {
		rt.secrets.Close()
	}
}

// serveConfig is the parsed deployment surface loadServe consumes. It mirrors
// the db-relevant part of `belay run` so the two commands resolve a database
// path, audit pin, and foreign mapping through exactly the same code.
type serveConfig struct {
	params         paramFlag
	seed           int64
	fuel           int
	world          string
	foreigns       foreignFlag
	dbPath         string
	allowUnaudited bool
	foreignTimeout time.Duration
	foreignEnv     stringList
	noEnforce      bool
	deployment     string
	deploymentSet  bool
	keyFD          int
	keyMount       string
	// loopEvents is the durable event stream that feeds a declared runloop.
	// It is REQUIRED when the program declares a runloop and refused when it
	// declares none (the stream would have no consumer).
	loopEvents string
	// secretsKeyFile is the passphrase source for the `.belay-secrets` store
	// (SE-2b). Empty means the interactive prompt; a headless host passes the
	// systemd-creds-decrypted credential path.
	secretsKeyFile string
	// maxInFlight is the operator's `--max-in-flight`: N ≥ 1 bounds how many
	// route bodies run at once (the I2 admission gate's capacity). The zero
	// value means "the named default" — serveMaxInFlight — because a test or
	// harness that never touches the flag must get exactly the bounded
	// out-of-the-box serve.
	maxInFlight int
	// unboundedInFlight is the `--max-in-flight 0` opt-out (the concurrency
	// arc's ruling 2): an int cannot carry "explicitly unbounded" through a
	// zero value without colliding with "the named default", so the operator's
	// deliberate choice is its own bit. It is never set by a default — only a
	// stated `0` on the command line lands here.
	unboundedInFlight bool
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
	world := fs.String("world", "demo", "capability world to serve (M18b); `demo` always runs, a project world runs when it declares fs roots")
	foreigns := foreignFlag{}
	fs.Var(foreigns, "foreign", "map a declared foreign to its binary: NAME=path (repeatable)")
	dbPath := fs.String("db-path", "", "database file for the go.sqlite foreign, resolved inside a declared fs_root (default: belay.sqlite in the primary root)")
	allowUnaudited := fs.Bool("allow-unaudited-trusted", false, "accept `foreign trusted` without a `.belay-audit` grant (deliberate escape; M22)")
	noEnforce := fs.Bool("no-enforce", false, "skip OS isolation for sandboxed foreigns (degraded mode, recorded in the run output)")
	foreignTimeout := fs.Duration("foreign-timeout", interp.DefaultForeignTimeout, "per-call foreign timeout; a foreign that exceeds it is killed")
	var foreignEnv stringList
	fs.Var(&foreignEnv, "foreign-env", "forward one environment variable to TRUSTED foreigns by name (repeatable; values are never recorded)")
	deployment := fs.String("deployment", defaultDeployment(), "declared data tier: local (trusted consumer, v1) | ci | shared (attested v2 scope)")
	keyFD := fs.Int("key-fd", defaultKeyFD(), "supervisor signing-key descriptor for an attested tier; -1 means unconfigured")
	keyMount := fs.String("key-mount", defaultKeyMount(), "read-only signing-key mount for an attested tier; empty means unconfigured")
	loopEvents := fs.String("loop-events", "", "append-only JSONL event stream that feeds a declared runloop (required when the program declares one)")
	maxInFlight := fs.Int("max-in-flight", serveMaxInFlight, "maximum route bodies evaluated concurrently; the bounded default is 64 (named constant serveMaxInFlight); 0 runs explicitly unbounded — the operator's deliberate opt-out")
	secretsKeyFile := fs.String("secrets-key-file", "", secretsKeyFileHelp)
	params := paramFlag{}
	fs.Var(params, "param", "deployment default route parameter: name=value (repeatable)")
	fs.Usage = func() {
		fmt.Fprint(fs.Output(), "usage: belay serve --listen HOST:PORT [--loop-events FILE] [--world NAME] [--foreign NAME=path]... [--db-path PATH] [--param name=value]... [--seed N] [--fuel N] [--secrets-key-file FILE] <source>  (- names stdin)\n")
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
	if *foreignTimeout <= 0 {
		fmt.Fprintln(stderr, "belay serve: --foreign-timeout must be positive")
		return 2
	}
	// The concurrency arc's ruling 2: the bound is tunable, never silent. A
	// negative count is a typo, not a bound; `0` is the explicit unbounded
	// opt-out and is recorded as the operator's own choice (the banner names
	// it, so an explicitly unbounded serve is never a surprise).
	if *maxInFlight < 0 {
		fmt.Fprintln(stderr, "belay serve: --max-in-flight must be 0 (explicit unbounded) or a positive count")
		return 2
	}
	for _, name := range foreignEnv {
		if _, ok := os.LookupEnv(name); !ok {
			fmt.Fprintf(stderr, "belay serve: --foreign-env %s: not set in the environment\n", name)
			return 2
		}
	}
	addr, lerr := loopbackListenAddr(*listen)
	if lerr != nil {
		fmt.Fprintf(stderr, "belay serve: %v\n", lerr)
		return 2
	}
	paths := fs.Args()
	if len(paths) == 0 {
		return noSource("serve", stderr)
	}
	sources, rerr := readSources(paths, stdin)
	if rerr != nil {
		fmt.Fprintf(stderr, "belay serve: %v\n", rerr)
		return 1
	}
	path := ""
	if len(paths) > 0 {
		path = paths[0]
	}

	cfg := serveConfig{
		params:         params,
		seed:           *seed,
		fuel:           *fuel,
		world:          *world,
		foreigns:       foreigns,
		dbPath:         *dbPath,
		allowUnaudited: *allowUnaudited,
		foreignTimeout: *foreignTimeout,
		foreignEnv:     foreignEnv,
		noEnforce:      *noEnforce,
		deployment:     *deployment,
		keyFD:          *keyFD,
		keyMount:       *keyMount,
		loopEvents:     *loopEvents,
		secretsKeyFile: *secretsKeyFile,
		maxInFlight:    *maxInFlight,
	}
	cfg.unboundedInFlight = *maxInFlight == 0
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "deployment" {
			cfg.deploymentSet = true
		}
	})
	rt, code := loadServe(sources, path, cfg, stdout, stderr)
	if rt == nil {
		return code
	}
	// The persistent data child is spawned once; it is closed when serving
	// ends, exactly like `belay run`.
	defer rt.close()

	// Bind FIRST, so `:0` announces the real port and a bad address fails
	// before the consent banner claims the server is up.
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		fmt.Fprintf(stderr, "belay serve: listen %s: %v\n", addr, err)
		return 1
	}
	// Fail closed on the BOUND address, not just the requested spelling: a
	// resolver or platform that maps the request elsewhere must never leave a
	// public socket open while the banner claims "loopback only".
	if !boundAddrIsLoopback(ln.Addr()) {
		bound := ln.Addr().String()
		_ = ln.Close()
		fmt.Fprintf(stderr, "belay serve: refusing to serve non-loopback bound address %s (fail-closed; v1 is loopback only)\n", bound)
		return 1
	}

	// RUN-4/D-CONFINE: the socket is open, so the real port is known. The
	// server now confines ITSELF with Landlock to the world's declared roots,
	// the database file, and (ABI >= 4) this one bind port. A capable kernel
	// that refuses the ruleset is fatal: never serve unconfined while claiming
	// confinement. An unavailable/older mechanism degrades loudly.
	port := listenerPort(ln.Addr())
	conf, cerr := interp.SelfConfine(interp.SelfConfineOptions{
		Roots:  rt.roots,
		DBPath: rt.dbFilePath(),
		Port:   port,
	})
	if cerr != nil {
		_ = ln.Close()
		fmt.Fprintf(stderr, "belay serve: self-confinement failed: %v\n", cerr)
		return 1
	}
	if conf.Note != "" {
		fmt.Fprintln(stderr, conf.Note)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return rt.serve(ctx, ln, conf, stdout, stderr)
}

// listenerPort extracts the bound port from a listener address. `:0` is
// replaced by the kernel's real port, which is the port the Landlock rule
// grants.
func listenerPort(addr net.Addr) int {
	if addr == nil {
		return 0
	}
	_, port, err := net.SplitHostPort(addr.String())
	if err != nil {
		return 0
	}
	n, err := strconv.Atoi(port)
	if err != nil {
		return 0
	}
	return n
}

// dbFilePath is the resolved database file when the audited foreign is mapped,
// or "" on the ScratchDB tier.
func (rt *serveRuntime) dbFilePath() string {
	if rt.dbMapped {
		return rt.dbPath
	}
	return ""
}

// loopbackListenAddr validates and normalizes --listen. RUN-2 v1 refuses a
// non-loopback bind loudly: exposing the gym is a deployment decision with a
// real network policy, TLS, and an operator, not a local flag's side effect.
//
// The host is resolved ONCE here and the literal loopback IP is returned, so
// net.Listen cannot re-resolve a poisoned name between validation and bind.
// EVERY resolved address must be loopback; a name with one public answer is
// refused rather than guessed at.
func loopbackListenAddr(spec string) (string, error) {
	host, port, err := net.SplitHostPort(spec)
	if err != nil {
		return "", fmt.Errorf("--listen %q: want HOST:PORT (e.g. 127.0.0.1:8080): %v", spec, err)
	}
	if host == "" {
		return "", fmt.Errorf("--listen %q names every interface; v1 serves loopback only — bind 127.0.0.1 or ::1", spec)
	}
	resolved, rerr := resolveLoopbackHost(host)
	if rerr != nil {
		return "", fmt.Errorf("--listen %q %v", spec, rerr)
	}
	if port == "" {
		return "", fmt.Errorf("--listen %q has no port; give 127.0.0.1:8080 (or :0 for an ephemeral port)", spec)
	}
	if _, err := strconv.Atoi(port); err != nil {
		return "", fmt.Errorf("--listen %q: port %q is not numeric: %v", spec, port, err)
	}
	return net.JoinHostPort(resolved, port), nil
}

// lookupIP is a variable so tests can inject a poisoned resolver without root.
var lookupIP = net.LookupIP

// resolveLoopbackHost turns a host spelling into one literal loopback IP. A
// literal is checked directly; a name is resolved once and every answer must
// be loopback. The return is the literal IP, never the name, so a later
// Listen call cannot pick a different answer.
func resolveLoopbackHost(host string) (string, error) {
	if ip := net.ParseIP(host); ip != nil {
		if !ip.IsLoopback() {
			return "", fmt.Errorf("is not a loopback address; v1 refuses a public bind (a deployment decision for later, with its own network policy)")
		}
		return ip.String(), nil
	}
	addrs, err := lookupIP(host)
	if err != nil {
		return "", fmt.Errorf("cannot be resolved: %v", err)
	}
	if len(addrs) == 0 {
		return "", fmt.Errorf("resolves to no addresses; v1 serves loopback only")
	}
	for _, ip := range addrs {
		if ip == nil || !ip.IsLoopback() {
			return "", fmt.Errorf("resolves to %s, which is not loopback; a name that can resolve off-host is not a loopback guarantee — bind 127.0.0.1 or ::1", ip)
		}
	}
	return addrs[0].String(), nil
}

// boundAddrIsLoopback reports whether a listener's actual bound address is a
// loopback IP. It is the post-Listen re-check: the spelling was validated
// before bind, and the kernel's answer is validated after.
func boundAddrIsLoopback(addr net.Addr) bool {
	if addr == nil {
		return false
	}
	host, _, err := net.SplitHostPort(addr.String())
	if err != nil {
		return false
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// inflightGate builds the admission gate from the operator's --max-in-flight.
// The capacity is cfg.maxInFlight when the flag stated a positive count, the
// named serveMaxInFlight default otherwise (the zero value IS the default, so
// a harness that never touches the flag gets the bounded out-of-the-box
// serve). The explicit unbounded opt-out is a NIL channel: rt.run's admit
// step no-ops on it, no token is ever held, and the banner states the choice
// loudly. A negative count cannot reach this helper — runServe refuses it at
// parse time.
func inflightGate(cfg serveConfig) chan struct{} {
	if cfg.unboundedInFlight {
		return nil
	}
	bound := cfg.maxInFlight
	if bound == 0 {
		bound = serveMaxInFlight
	}
	return make(chan struct{}, bound)
}

// loadServe runs the SAME gate `belay run` runs — parse, project check, world
// load, root resolution, world verification — then builds the demo gym. The
// inflightGate helper below builds the admission gate from the operator's
// --max-in-flight: the capacity is cfg.maxInFlight when the flag stated a
// positive count, the named serveMaxInFlight default otherwise (the zero
// value IS the default, so a harness that never touches the flag gets the
// bounded out-of-the-box serve). The explicit unbounded opt-out is a NIL
// channel: rt.run's admit step no-ops on it, no token is ever held, and the
// banner states the choice loudly. A negative count cannot reach this helper
// — runServe refuses it at parse time.
func loadServe(sources []check.Source, path string, cfg serveConfig, stdout, stderr io.Writer) (*serveRuntime, int) {
	baseDir := "."
	displayName := path
	if len(sources) > 0 {
		baseDir = filepath.Dir(sources[0].Name)
		if displayName == "" {
			displayName = sources[0].Name
		}
	}

	// RUN-2/D-NET: the listener is a governed deployment flag. RUN-4 adds the
	// db-relevant governed flags so `serve` selects them exactly like `run`:
	// the flag SELECTS among the human's grants, never creates authority.
	governed := []string{"--listen"}
	if cfg.allowUnaudited {
		governed = append(governed, "--allow-unaudited-trusted")
	}
	if len(cfg.foreignEnv) > 0 {
		governed = append(governed, "--foreign-env")
	}
	if cfg.noEnforce {
		governed = append(governed, "--no-enforce")
	}
	// TR-5: the world's declared deployment is the PRIMARY tier source; an
	// explicit --deployment/BELAY_DEPLOYMENT is an override, printed loudly on
	// a contradiction.
	choice := chooseTier(cfg.world,
		declaredWorldDeployment(sources, cfg.world),
		cfg.deployment, cfg.deploymentSet, strings.TrimSpace(os.Getenv("BELAY_DEPLOYMENT")) != "", stderr)
	// TR-3/TR-4: the effective tier and its key provenance come first, because
	// the key verifies signed BELAY_GRANTS tokens. `local` is the keyless
	// trusted-consumer default; ci/shared require an attested key.
	// An unsigned grant in an attested tier is refused by the parser below.
	trust, tok := resolveDataTier(choice.Tier, cfg.keyFD, cfg.keyMount, stderr)
	if !tok {
		return nil, 2
	}
	policy := check.ResolvePolicyWithGrants(path, grantConfigFor(trust))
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
	// The Argon2 ceiling is policy authority, not ambient environment. A serve
	// that forwards BELAY_ARGON_MAX_MIB by name must declare it in the policy.
	if stringListContains(cfg.foreignEnv, "BELAY_ARGON_MAX_MIB") && policy.ArgonMaxMiB == 0 {
		writeDiagnostics(stderr, belayerr.List{belayerr.PolicyUnauthorized(1, 1, "argon_max_mib", policy.Root, policy.RefusedSibling, policy.NoRepo, check.GovernedFlags)})
		return nil, 2
	}

	project := gateProject(sources, cfg.world, check.ProjectOptions{
		AuditAnchor:           path,
		AllowUnauditedTrusted: cfg.allowUnaudited,
		GrantTokens:           policy.Tokens,
		// Pins are gym artifacts: serve never loads the committed record and
		// pays nothing for it. The live stream is the only input.
		SkipPin: true,
	})
	if errs := project.AllErrors(); len(errs) > 0 {
		writeDiagnostics(stderr, errs)
		return nil, 2
	}
	for _, line := range unusedGrantLines(project, policy, governed) {
		fmt.Fprintln(stderr, line)
	}
	prog, lerr := interp.LoadProgram(project.Program)
	if lerr != nil {
		writeDiagnostics(stderr, lerr)
		return nil, 2
	}
	prog.SetFieldObligations(projectFieldObligations(project))

	// M28b: a world that declares fs roots is runtime-backed by the gym. A
	// world with no roots stays check-time only, exactly as `run` refuses it,
	// so serve cannot silently run a profile that has no runtime.
	if cfg.world != "demo" && len(prog.FSRoots) == 0 {
		writeDiagnostics(stderr, belayerr.List{belayerr.WorldDefect(1, 1,
			"world `"+cfg.world+"` has no runtime in the gym",
			"a project world runs when it declares at least one `fs_root` (M28b)",
			"check a production world with `belay check --world "+cfg.world+"`",
			"the demo world and declared-root worlds are the runtime-backed profiles")})
		return nil, 2
	}
	roots, rerr := prog.ResolveFSRoots(baseDir)
	if rerr != nil {
		writeDiagnostics(stderr, rerr)
		return nil, 2
	}

	// RUN-4/D-DBGRANT: the database grant is a CONJUNCTION, not a flag: the
	// foreign must be declared (the engine selection reads the declaration —
	// pack-ization increment 2; ruling 6 refuses a mapped db foreign with no
	// `engine:` clause), mapped, hash-pinned by `.belay-audit` (the
	// gate above), and its file must resolve beneath a declared fs_root. A
	// missing element refuses loudly and names itself.
	engineDecl, eerr := prog.DBEngineDecl(cfg.foreigns.mapped())
	if eerr != nil {
		writeDiagnostics(stderr, belayerr.List{eerr})
		return nil, 4
	}
	dbMapped := false
	dbPath := ""
	dbEngine := ""
	if engineDecl != nil {
		dbEngine = engineDecl.Name
		if _, mapped := cfg.foreigns[engineDecl.Name]; mapped {
			dbMapped = true
			p, derr := prog.ResolveDBPath(cfg.dbPath, roots)
			if derr != nil {
				writeDiagnostics(stderr, derr)
				return nil, 4
			}
			dbPath = p
		}
	}
	// A mapping for an undeclared foreign is a typo, not a plan.
	for _, mapped := range sortedKeys(cfg.foreigns) {
		if _, ok := prog.Foreigns[mapped]; !ok {
			fmt.Fprintf(stderr, "belay serve: --foreign %s: no foreign declaration named %q\n", mapped, mapped)
			return nil, 2
		}
	}

	authCore := false
	if decl, ok := prog.Foreigns["go.auth_core"]; ok {
		if _, mapped := cfg.foreigns[decl.Name]; mapped {
			authCore = true
		}
	}
	// SE-2b: the declared secrets meet the real store here, before any gym is
	// built or banner line prints, so a refusal is the first thing the
	// operator sees. An unlock error (unreadable key file, wrong passphrase,
	// corrupt store) refuses the whole serve — never a silent pass. A nil
	// handle (no store on disk) is fail-closed: the gyms below install it in
	// place of the scripted store, and the interp door refuses the first run
	// with a loud E_SECRET_MISSING naming the human repair. A program that
	// declares no secrets never opens the store: unlockSecrets short-circuits
	// and the gyms keep ScriptedSecrets.
	var secrets *secretsstore.Handle
	var secretsPass string
	if len(prog.Secrets) > 0 {
		handle, pass, uerr := unlockSecrets(prog, baseDir, cfg.secretsKeyFile)
		if uerr != nil {
			fmt.Fprintf(stderr, "belay serve: %v\n", uerr)
			return nil, 1
		}
		secrets, secretsPass = handle, pass
	}
	// Pack-ization increment 4 (design-sqlite-postgres-spec §2): when the
	// resolved engine connects through a store-sourced DSN, the store must be
	// unlocked even when the world declares no body-facing secrets — the DSN
	// is provisioned as `postgres.dsn` (ruling 4.2) and read here, before the
	// child spawns. Sealed-at-rest I6 (§9) adds the second store-sourced need:
	// a mapped engine seals its fields at rest unless the declaration said
	// `plain`, so `db.key` (auto-generated on first sealed use, §9.2.1)
	// resolves here too. The refusals are honest and name the exact repair; a
	// missing store or secret — a LOCKED store chief among them — is never a
	// silent fallback to plaintext: the serve loop reports the specific
	// refusal and the serve refuses to start. The values are handed to
	// SetDBForeign and into the child's env; they are never logged, recorded,
	// or placed in a banner.
	dsnNeeded := dbMapped && interp.DBEngineNeedsDSN(engineDecl)
	// The I7 field layer extends the key need to the fields-only mode: a
	// `plain` engine declaration whose rows schema declares a Secret<String>
	// field still needs the db key (the field envelope must be writable on
	// insert and openable on read-back — `plain` with no key is legal only
	// for a schema with no Secret field, the children's declare gate
	// enforces it). DBEngineNeedsFieldKey reads the construct's secrecy map,
	// so the answer is exactly the schema the declare op will carry.
	sealNeeded := dbMapped && (interp.DBEngineNeedsSealKey(engineDecl) || (engineDecl != nil && interp.DBEngineNeedsFieldKey(prog)))
	if (dsnNeeded || sealNeeded) && len(prog.Secrets) == 0 {
		handle, pass, uerr := unlockSecretsForDB(prog, baseDir, cfg.secretsKeyFile)
		if uerr != nil {
			fmt.Fprintf(stderr, "belay serve: %v\n", uerr)
			return nil, 1
		}
		secrets, secretsPass = handle, pass
	}
	dbDSN := ""
	if dsnNeeded {
		// The DSN resolves BEFORE the seal key: the corpus record
		// pg_dsn_missing_refusal pins its refusal as the first repair a
		// fresh postgres deployment sees, and the key's auto-generation
		// (a store write) must not preempt a pinned verdict.
		dsn, rerr := resolveDBDSN(secrets)
		if rerr != nil {
			if secrets != nil {
				secrets.Close()
			}
			writeDiagnostics(stderr, rerr)
			return nil, 1
		}
		dbDSN = dsn
	}
	dbSeal := interp.DBSeal{}
	if sealNeeded {
		key, prev, rerr := resolveDBKey(secrets, secretsPass, baseDir)
		if rerr != nil {
			if secrets != nil {
				secrets.Close()
			}
			writeDiagnostics(stderr, rerr)
			return nil, 1
		}
		dbSeal = interp.DBSeal{Key: key, Prev: prev}
	}
	gym, gcode := buildServeGym(prog, project, cfg, policy, trust, roots, authCore, dbMapped, dbPath, engineDecl, dbDSN, dbSeal, secrets, stdout, stderr)
	if gym == nil {
		if secrets != nil {
			secrets.Close()
		}
		return nil, gcode
	}
	// IT5-3b: a declared runloop is hosted by this serve process. The plan
	// validates the v1 rules (one loop, a named stream) and builds the loop's
	// own runtime; a failure closes the request runtime before returning.
	loop, loopGym, lcode := serveLoopPlan(prog, project, cfg, policy, trust, roots, authCore, dbMapped, dbPath, engineDecl, dbDSN, dbSeal, secrets, stdout, stderr)
	if lcode != 0 {
		gym.Close()
		if secrets != nil {
			secrets.Close()
		}
		return nil, lcode
	}

	defaults := make(map[string]string, len(cfg.params))
	for k, v := range cfg.params {
		defaults[k] = v
	}
	return &serveRuntime{
		prog:       prog,
		gym:        gym,
		project:    project,
		policy:     policy,
		opts:       interp.Options{Fuel: cfg.fuel},
		defaults:   defaults,
		file:       displayName,
		roots:      roots,
		dbMapped:   dbMapped,
		dbPath:     dbPath,
		dbEngine:   dbEngine,
		secrets:    secrets,
		governed:   governed,
		authCore:   authCore,
		dataTier:   dataTierLine(choice, trust),
		loop:       loop,
		loopEvents: cfg.loopEvents,
		loopGym:    loopGym,
		cookies:    make(map[string]int64),
		cookieBorn: make(map[string]uint64),
		cookieCap:  serveMaxCookieTokens,
		loginFail:  make(map[string]*loginBudgetEntry),
		loginCap:   serveMaxLoginClients,
		inflight:   inflightGate(cfg),
		log:        stderr,
		telCounts:  make(map[string]int64),
		telRunID:   tel.NewRunID(),
	}, 0
}

// buildServeGym constructs one serve-tier Gym: the deterministic runtime that
// executes a program's handlers. serve builds TWO when the program declares a
// runloop — one for the serialized request runtime and one owned solely by the
// loop goroutine (see startServeLoop) — so construction lives here rather than
// inline in loadServe.
//
// The setup is otherwise identical for both runtimes: the same seed, world,
// data trust, wall clock, fs roots, session TTL, foreign harness, identity core,
// and (when mapped) database foreign. Each Gym owns its own state, which is what
// lets the loop run concurrently with requests without sharing unsynchronized
// harness state.
// buildServeGym takes the run's secret store (SE-2b): the handle loadServe
// unlocked from the human's `.belay-secrets`, or nil when the store is
// absent. It is installed ONLY when the program declares secrets, so a
// program that declares none keeps the gym's deterministic ScriptedSecrets
// and reproducibility is untouched (same rule as `belay test` and the gym).
// A nil store with declared secrets is the fail-closed shape: the interp
// door refuses with E_SECRET_MISSING instead of a fake credential.
//
// The dbDSN parameter is pack-ization increment 4's seam value: the
// `postgres.dsn` secret resolveDBDSN read from the unlocked store ("" for
// sqlite and every file-path engine), carried to SetDBForeign and into the
// child's spawn env. It is never logged, recorded, or placed in a banner.
// The dbSeal parameter is sealed-at-rest I6's seam value (§9): the
// era-prefixed keys resolveDBKey read from the unlocked store (the zero
// value for the DECLARED `plain` opt-out), the same channel contract.
func buildServeGym(prog *interp.Program, project *check.Project, cfg serveConfig, policy check.Policy, trust interp.DataTrust, roots []string, authCore, dbMapped bool, dbPath string, engineDecl *syntax.ForeignDecl, dbDSN string, dbSeal interp.DBSeal, secrets interp.SecretStore, stdout, stderr io.Writer) (*interp.Gym, int) {
	gym := interp.NewGymInWorld(cfg.seed, stdout, cfg.world)
	gym.SetDataTrust(trust)
	// T-4: serve is the deployment tier for the `time` family. The harness
	// injects the deployment's wall clock at construction; the program only
	// reads it and can never set or choose the source (D-T-b). In an attested
	// data tier this same clock is the authority TR-3 anchors scope liveness
	// to (v2 scopes omit `now`; the foreign stamps its own clock).
	gym.SetWallClock(func() int64 { return time.Now().UnixMilli() })
	gym.SetFSRoots(roots)
	// T7/R4: the policy's session_ttl_seconds is the gym tier's session
	// lifetime too, not only the auth foreign's. The logical clock advances one
	// step per request served, so a small policy TTL can expire on serve. With
	// no policy value the gym's own 12 h default stays in force.
	if policy.SessionTTLSeconds > 0 {
		gym.SetSessionTTL(int64(policy.SessionTTLSeconds) * 1000)
	}
	if werr := gym.VerifyWorld(prog); werr != nil {
		gym.Close()
		writeDiagnostics(stderr, werr)
		return nil, 2
	}
	// SE-2b: the declared secrets meet the unlocked store here. Gated on the
	// declaration so an undeclaring program keeps ScriptedSecrets; a declared
	// program gets the real handle, or nil (fail-closed) when no store exists.
	if len(prog.Secrets) > 0 {
		gym.SetSecrets(secrets)
	}
	env := envAllowlist(cfg.foreignEnv)
	if env != nil {
		delete(env, "BELAY_AUTH_TTL_SECONDS")
	}
	if policy.ArgonMaxMiB > 0 {
		if env == nil {
			env = map[string]string{}
		}
		env["BELAY_ARGON_MAX_MIB"] = strconv.Itoa(policy.ArgonMaxMiB)
	}
	if policy.SessionTTLSeconds > 0 {
		if env == nil {
			env = map[string]string{}
		}
		env["BELAY_AUTH_TTL_SECONDS"] = strconv.Itoa(policy.SessionTTLSeconds)
	}
	harness := &interp.Harness{
		Binaries:           map[string]string(cfg.foreigns),
		Enforce:            !cfg.noEnforce,
		Timeout:            cfg.foreignTimeout,
		Env:                env,
		ExpectedBinaryHash: project.AuditBinaryPins(),
	}
	gym.SetForeignHarness(harness)
	if authCore {
		gym.SetIdentityCore(prog.Foreigns["go.auth_core"])
	}
	// The load-immutable spine installs ONCE, before the socket opens (the
	// concurrency arc's I2 cutover). Each request's interp.New finds the gym
	// already holding exactly this program and skips the install (the
	// idempotent-install rule), so a concurrent serve never has one request
	// writing `gym.prog` and the capability tables while every other request
	// reads them — the cutover's own -race pins caught exactly that race when
	// the install was left to the first request. The install is the WHOLE
	// spine: the declared world tables AND the program (a program the gym
	// holds without its tables would dispatch nothing).
	gym.SetCapabilityTables(prog.Capabilities, prog.Kinds, prog.Methods, prog.NetConfig)
	gym.SetProgram(prog)
	// The persistent data child is spawned once, before the socket opens, so a
	// missing binary, failed audit pin, or unopenable database is loud at
	// startup rather than a silent missing row later.
	if dbMapped {
		// The declared rows schema is the run's table surface (§3.2): the gym
		// holds the program above, before the db child spawns, so SetDBForeign
		// can derive the table selector and the declare op's metadata from the
		// schema. Each request's interp.New finds the install already done.
		if derr := gym.SetDBForeign(engineDecl, dbPath, dbDSN, dbSeal); derr != nil {
			gym.Close()
			writeDiagnostics(stderr, derr)
			return nil, 4
		}
	}
	return gym, 0
}

// serveLoopPlan validates the serve door's runloop requirements and, when the
// program declares one loop, builds the loop's own deterministic runtime.
//
// The v1 rules are refusals, never guesses:
//   - one loop per program: v1 defines no interleaving between two loops, and a
//     served process hosts one durable stream;
//   - a declared loop REQUIRES --loop-events: a served loop with no stream
//     would never receive an event, and no default input is invented;
//   - --loop-events with no declared loop names a stream with no consumer;
//   - a mapped go.sqlite foreign is refused with a served loop: the loop's
//     runtime is its own Gym (so it never shares unsynchronized harness state
//     with requests), and each Gym opens its own db client. The served-loop
//     tier is therefore the ScratchDB demo tier; a persistent db plus a live
//     loop is a later wiring, not a silently double-opened file.
//
// The `secrets` parameter is the handle loadServe unlocked (SE-2b); the loop's
// gym carries the same store the request gym does, so a body inside the loop
// resolves secrets identically.
func serveLoopPlan(prog *interp.Program, project *check.Project, cfg serveConfig, policy check.Policy, trust interp.DataTrust, roots []string, authCore, dbMapped bool, dbPath string, engineDecl *syntax.ForeignDecl, dbDSN string, dbSeal interp.DBSeal, secrets interp.SecretStore, stdout, stderr io.Writer) (*interp.RunloopInfo, *interp.Gym, int) {
	if len(prog.Runloops) > 1 {
		names := make([]string, len(prog.Runloops))
		for i, rl := range prog.Runloops {
			names[i] = "`" + rl.Name + "`"
		}
		writeDiagnostics(stderr, belayerr.Runtime(1, 1,
			"the program declares "+strconv.Itoa(len(prog.Runloops))+" runloops; v1 serves one loop per program",
			"declared runloops: "+strings.Join(names, ", "),
			"split them into separate programs; a served process hosts one durable stream",
			"one stream, one loop, one file-order admission"))
		return nil, nil, 2
	}
	if len(prog.Runloops) == 0 {
		if cfg.loopEvents != "" {
			writeDiagnostics(stderr, belayerr.Runtime(1, 1,
				"--loop-events "+cfg.loopEvents+": the program declares no runloop",
				"a stream feeds a declared `runloop`; this program has no consumer for it",
				"omit --loop-events for a route-only program"))
			return nil, nil, 2
		}
		return nil, nil, 0
	}
	rl := prog.Runloops[0]
	if cfg.loopEvents == "" {
		writeDiagnostics(stderr, &belayerr.Err{
			Code: belayerr.ERunloopRuntime,
			Line: rl.Line,
			Col:  rl.Col,
			Msg:  "runloop `" + rl.Name + "`: serve needs a durable input stream, but --loop-events was not given",
			Hints: []string{
				"`belay serve --listen HOST:PORT --loop-events <file>` tails an append-only JSONL stream",
				"each line is one event: {\"variant\":\"Placed\",\"fields\":{\"p\":1}}; `fields` is optional",
				"`{\"variant\":\"Shutdown\"}` is the reserved control line: the loop drains and settles",
				"`belay run --events <file>` replays a finite trace instead",
			},
		})
		return nil, nil, 2
	}
	if dbMapped {
		writeDiagnostics(stderr, &belayerr.Err{
			Code: belayerr.ERunloopRuntime,
			Line: rl.Line,
			Col:  rl.Col,
			Msg:  "runloop `" + rl.Name + "`: cannot serve a live loop with a mapped database yet",
			Hints: []string{
				"the loop's runtime is its own deterministic Gym, so it would open a second db client on the same file",
				"the served-loop tier is the ScratchDB demo tier in v1",
				"`belay run --events <file>` replays a trace on the db tier",
			},
		})
		return nil, nil, 2
	}
	loopGym, code := buildServeGym(prog, project, cfg, policy, trust, roots, authCore, dbMapped, dbPath, engineDecl, dbDSN, dbSeal, secrets, stdout, stderr)
	if loopGym == nil {
		return nil, nil, code
	}
	return rl, loopGym, 0
}

// bannerLines is the startup consent surface. The M42 headline is printed
// UNCONDITIONALLY: running the server IS the consent, so the operator sees what
// the program will do before any request arrives. The listen address is part of
// the headline because the socket is the deployment decision being made.
func (rt *serveRuntime) bannerLines(addr string, conf interp.SelfConfinement) []string {
	base := check.RenderHeadline(check.HeadlineForProject(rt.project, rt.policy, false))
	port := listenerPortString(addr)
	head := []string{
		"  listen: " + addr + " — loopback only in v1 (deployment transport, D-NET)",
		"  time: " + rt.gym.TimeSource(),
		escapeBanner(rt.dataBannerLine()),
		"  " + rt.dataTier,
		rt.confinementBannerLine(conf, port),
	}
	// IT5-3b: a served loop is consent surface too. The stream file is the
	// durable input the harness tails; naming it (and its poll interval) tells
	// the operator exactly where events enter and how they leave.
	if rt.loop != nil {
		head = append(head, "  loop: "+escapeBanner(rt.loop.Name)+" — stream "+escapeBanner(rt.loopEvents)+
			" (tail "+serveLoopPollInterval.String()+"; `{\"variant\":\"Shutdown\"}` settles it)")
	}
	out := make([]string, 0, len(base)+len(head)+3)
	if len(base) > 0 {
		out = append(out, escapeBanner(base[0]))
		out = append(out, head...)
		for _, line := range base[1:] {
			out = append(out, escapeBanner(line))
		}
	} else {
		out = append(out, "headline: "+escapeBanner(rt.file))
		out = append(out, head...)
	}
	out = append(out,
		"  transport: deployment-owned HTTP; the program never receives a socket, outbound net stays NONE",
		"  sessions: per-process, in-memory — restart = re-login (D-SESS); at most "+
			strconv.Itoa(rt.cookieCapOrDefault())+" cookie tokens, oldest evicted",
		rt.inFlightBannerLine())
	return out
}

// inFlightBannerLine states the concurrency bound in the consent surface. The
// default names the named constant it comes from (the bounded-default rule:
// an operator reading the banner sees the serve is never unbounded); the
// explicit `--max-in-flight 0` opt-out states ITS choice just as loudly, so
// an unbounded serve is always something the operator's own command line
// asked for.
func (rt *serveRuntime) inFlightBannerLine() string {
	if rt.inflight == nil {
		return "  concurrency: route bodies run UNBOUNDED — the operator's explicit --max-in-flight 0 (the default is " +
			strconv.Itoa(serveMaxInFlight) + " in flight)"
	}
	return "  concurrency: at most " + strconv.Itoa(cap(rt.inflight)) + " route bodies in flight (--max-in-flight; " +
		strconv.Itoa(serveMaxInFlight) + " is the bounded default)"
}

// escapeBanner renders program-derived banner text with control bytes escaped.
// The checker's own diagnostics already escape (a JSON body shows ESC as
// `\u001b`); the consent surface must not be the one place a route path or fs
// root can inject raw terminal control bytes. Printable text is unchanged.
func escapeBanner(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch r {
		case '\\':
			b.WriteString(`\\`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		default:
			if r < 0x20 || r == 0x7f {
				fmt.Fprintf(&b, `\u%04x`, r)
			} else {
				b.WriteRune(r)
			}
		}
	}
	return b.String()
}

// cookieCapOrDefault reports the effective token cap for the banner.
func (rt *serveRuntime) cookieCapOrDefault() int {
	if rt.cookieCap > 0 {
		return rt.cookieCap
	}
	return serveMaxCookieTokens
}

// dataBannerLine renders the db file in plain language: which file the server
// will read/write, and beneath which declared root. The ScratchDB tier says so
// instead of pretending there is a file.
func (rt *serveRuntime) dataBannerLine() string {
	if !rt.dbMapped {
		return "  data: ScratchDB — deterministic in-memory rows; no database file"
	}
	where := "no declared fs root (demo test surface)"
	if root := rootForPath(rt.dbPath, rt.roots); root != "" {
		where = "fs root " + root
	}
	return "  data: reads/writes " + rt.dbPath + " via " + rt.dbEngine + " (under " + where + ") — real SQL, persistent"
}

// confinementBannerLine states the effective tier in the consent surface. A
// full tier names the ABI and the port pin; a degraded tier says plainly that
// only path checks are active, and the loud Note is printed to stderr too.
func (rt *serveRuntime) confinementBannerLine(conf interp.SelfConfinement, port int) string {
	if !conf.Applied {
		return "  confinement: path-check only — not kernel-enforced (see the degradation line)"
	}
	detail := fmt.Sprintf("kernel-enforced by Landlock ABI %d — fs read/write only beneath %d declared root(s)", conf.ABI, len(rt.roots))
	if rt.dbMapped {
		detail += " + the db file"
	}
	if conf.PortRuled && port > 0 {
		detail += fmt.Sprintf("; bind TCP port %d only", port)
	} else {
		detail += "; bindable TCP ports unrestricted (ABI<4)"
	}
	return "  confinement: " + detail
}

// rootForPath returns the declared root containing path, or "" when the path
// is outside every root (the demo test surface).
func rootForPath(path string, roots []string) string {
	for _, root := range roots {
		if pathUnderRoot(path, root) {
			return root
		}
	}
	return ""
}

// pathUnderRoot reports whether path lies beneath root without traversing out.
func pathUnderRoot(path, root string) bool {
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

// listenerPortString parses the port out of a listener address string.
func listenerPortString(addr string) int {
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		return 0
	}
	n, err := strconv.Atoi(port)
	if err != nil {
		return 0
	}
	return n
}

// escapedRouteNames is RouteNames with banner escaping applied, so a route
// path carrying a control byte cannot forge terminal output in the consent
// surface.
func escapedRouteNames(prog *interp.Program) []string {
	names := prog.RouteNames()
	for i := range names {
		names[i] = escapeBanner(names[i])
	}
	return names
}

// noteTelemetry increments one per-process outcome counter. It is cheap and
// never blocks on I/O: the record is flushed when the listener stops.
func (rt *serveRuntime) noteTelemetry(outcome string) {
	if rt == nil || outcome == "" {
		return
	}
	rt.telMu.Lock()
	if rt.telCounts == nil {
		rt.telCounts = make(map[string]int64)
	}
	rt.telCounts[outcome]++
	rt.telMu.Unlock()
}

// flushTelemetry emits the aggregated serve counters as serve events, one per
// outcome class, with the process's random run id. It is called once on
// shutdown. Emission is best-effort: a telemetry failure never changes the
// server's exit code.
func (rt *serveRuntime) flushTelemetry() {
	rt.telMu.Lock()
	if len(rt.telCounts) == 0 {
		rt.telMu.Unlock()
		return
	}
	outcomes := make([]string, 0, len(rt.telCounts))
	for outcome := range rt.telCounts {
		outcomes = append(outcomes, outcome)
	}
	sort.Strings(outcomes)
	events := make([]tel.Event, 0, len(outcomes))
	for _, outcome := range outcomes {
		events = append(events, tel.Event{
			RunID:   rt.telRunID,
			Event:   tel.ClassServe,
			Outcome: outcome,
			Count:   rt.telCounts[outcome],
		})
	}
	rt.telCounts = make(map[string]int64)
	rt.telMu.Unlock()
	_ = tel.EmitAll(events)
}

// serve announces the consent banner, then serves until ctx is cancelled or the
// listener fails. A clean signal shutdown is exit 0; a serving fault is exit 1.
//
// P7-B4b: the consent channel is stderr. The banner, the policy preamble, and
// the routes/listening lines are operator-facing consent, so they are written
// to stderr; stdout is reserved for the program's own `print` output. One
// capture of stderr therefore shows the complete consent story (including the
// tier-override WARNING, which datatier.go already writes to stderr).
func (rt *serveRuntime) serve(ctx context.Context, ln net.Listener, conf interp.SelfConfinement, stdout, stderr io.Writer) int {
	// M44: the per-process counters are flushed exactly once, on shutdown.
	defer rt.flushTelemetry()
	for _, line := range rt.bannerLines(ln.Addr().String(), conf) {
		if _, err := fmt.Fprintln(stderr, line); err != nil {
			fmt.Fprintf(stderr, "belay serve: write banner: %v\n", err)
			_ = ln.Close()
			return 1
		}
	}
	for _, line := range policyPreambleLines(rt.policy, rt.governed, rt.authCore) {
		fmt.Fprintln(stderr, line)
	}
	fmt.Fprintf(stderr, "routes: %d checked and dispatchable [%s]\n",
		len(rt.prog.Routes), strings.Join(escapedRouteNames(rt.prog), ", "))
	fmt.Fprintf(stderr, "serve: listening on http://%s (loopback only; sessions are per-process)\n", ln.Addr())

	srv := &http.Server{
		Handler:           rt.handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	// IT5-3b: the serve process hosts the declared loop. The loop runtime runs
	// on its own goroutine against its own Gym; the stream reader tails the
	// durable file and admits events FIFO into the program's LoopInbox. Both
	// stop on shutdown: closing the stop channel is ServeLoop's recorded
	// Shutdown (the same bounded drain and settle), and the reader exits with
	// the loop.
	var loop *serveLoopRun
	if rt.loop != nil {
		loop = rt.startServeLoop(ctx, stderr)
		defer func() {
			loop.shutdown()
			if !loop.wait(serveLoopSettleWait) {
				fmt.Fprintf(stderr, "belay serve: runloop `%s` did not settle within %s\n", rt.loop.Name, serveLoopSettleWait)
			}
		}()
	}
	errCh := make(chan error, 1)
	go func() { errCh <- srv.Serve(ln) }()
	select {
	case <-ctx.Done():
		// Inject Shutdown BEFORE the HTTP shutdown so the loop begins its
		// bounded drain while in-flight requests finish. The defer above is
		// the safety net (idempotent) for every other exit path.
		if loop != nil {
			loop.shutdown()
		}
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

// serveLoopRun is the harness handle on a served loop: stop injects Shutdown
// (closing the inbox ServeLoop waits on) and done closes when the loop has
// drained and settled.
type serveLoopRun struct {
	stop chan struct{}
	done chan struct{}
	once sync.Once
}

// shutdown injects the harness Shutdown exactly once. It is the recorded control
// event (IT-5 §3): closing the inbox wakes the blocked pop, refuses further
// admission, and leaves queued events for the same bounded drain a stream
// `{"variant":"Shutdown"}` line produces.
func (r *serveLoopRun) shutdown() {
	if r == nil {
		return
	}
	r.once.Do(func() { close(r.stop) })
}

// wait blocks until the loop goroutine has drained and settled, or the bound
// expires (a liveness bound, reported loudly by the caller).
func (r *serveLoopRun) wait(limit time.Duration) bool {
	if r == nil {
		return true
	}
	if limit <= 0 {
		<-r.done
		return true
	}
	select {
	case <-r.done:
		return true
	case <-time.After(limit):
		return false
	}
}

// startServeLoop boots the one declared runloop in serve mode and the stream
// reader that feeds it, returning the shutdown handle.
//
// Serialization: the loop runtime is a dedicated Interp over a dedicated Gym,
// owned by this one goroutine. It never shares mutable harness state with the
// serialized request runtime (rt.mu and rt.gym), so no lock ordering exists
// between them; the two meet only at the program's LoopInbox, which is
// internally synchronized. Requests therefore cannot stall the loop's wait for
// events, and the loop's dispatch cannot stall a request.
//
// Observability: the loop's handling is internal, so serve renders the SAME
// per-event/drain/settle accounting `belay run` prints, on shutdown. That is the
// harness surface the operator and the gate test observe.
func (rt *serveRuntime) startServeLoop(ctx context.Context, stderr io.Writer) *serveLoopRun {
	run := &serveLoopRun{stop: make(chan struct{}), done: make(chan struct{})}
	in := interp.New(rt.prog, rt.loopGym, rt.opts)
	go func() {
		defer close(run.done)
		out, err := in.ServeLoop(rt.prog, rt.loop, rt.loop.InboxQueue, run.stop)
		if err != nil {
			fmt.Fprintf(stderr, "belay serve: runloop `%s` stopped on error: %v\n", rt.loop.Name, err)
			return
		}
		for _, line := range renderRunloopOutcome(rt.loop.Name, out) {
			fmt.Fprintln(stderr, line)
		}
	}()
	go rt.readLoopStream(ctx, run.done, stderr)
	return run
}

// readLoopStream tails the durable stream until the loop settles, the process
// shuts down, or the stream's Shutdown line is admitted. Polling a file is the
// honest v1 durable input: file order is admission order, a missing file is
// simply "no events yet" (the stream may appear or grow later), and a partial
// trailing line waits for its newline so a mid-write append is never mis-parsed.
func (rt *serveRuntime) readLoopStream(ctx context.Context, done <-chan struct{}, stderr io.Writer) {
	r := &loopStreamReader{
		path:  rt.loopEvents,
		loop:  rt.loop,
		inbox: rt.loop.InboxQueue,
		log:   stderr,
	}
	ticker := time.NewTicker(serveLoopPollInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-done:
			return
		case <-ticker.C:
		}
		stop, err := r.poll(ctx, done)
		if err != nil {
			fmt.Fprintf(stderr, "belay serve: --loop-events %s: %v\n", r.path, err)
		}
		if stop {
			return
		}
	}
}

// loopStreamReader is the harness-side tail state: the byte offset of consumed
// complete lines and the bytes of a not-yet-terminated trailing line.
type loopStreamReader struct {
	path   string
	loop   *interp.RunloopInfo
	inbox  *interp.LoopInbox
	log    io.Writer
	offset int64
	rest   []byte
	lineNo int
}

// poll consumes every newly completed line, in file order. It reports stop when
// the stream is finished (the Shutdown control line was admitted, or the inbox
// already stopped) so the reader goroutine can exit.
func (r *loopStreamReader) poll(ctx context.Context, done <-chan struct{}) (stop bool, err error) {
	f, err := os.Open(r.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, nil // the stream may appear: an absent file is not EOF-forever
		}
		return false, err
	}
	defer f.Close()
	if _, err := f.Seek(r.offset+int64(len(r.rest)), io.SeekStart); err != nil {
		return false, err
	}
	chunk, rerr := io.ReadAll(io.LimitReader(f, serveLoopReadChunk))
	if rerr != nil {
		return false, rerr
	}
	candidate := append(r.rest, chunk...)
	last := bytes.LastIndexByte(candidate, '\n')
	if last < 0 {
		r.rest = candidate
		return false, nil
	}
	// Only complete lines are events; the remainder is the partial tail and is
	// re-read on the next poll (rest has no newline, so `last` never precedes
	// it).
	for _, raw := range strings.Split(string(candidate[:last]), "\n") {
		r.lineNo++
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		if stop := r.admitLine(ctx, done, line); stop {
			r.offset += int64(last + 1)
			r.rest = append([]byte(nil), candidate[last+1:]...)
			return true, nil
		}
	}
	r.offset += int64(last + 1)
	r.rest = append([]byte(nil), candidate[last+1:]...)
	return false, nil
}

// admitLine parses and admits one stream line. Its shape is exactly the run
// door's trace shape: {"variant": ..., "fields": {...}}, with `Shutdown` the
// reserved harness control event. A malformed or undeclared line is logged with
// its line number and skipped, so one bad line cannot stall the stream forever;
// an admission wait is the harness blocking (the program seam never sees it).
func (r *loopStreamReader) admitLine(ctx context.Context, done <-chan struct{}, line string) bool {
	var raw struct {
		Variant string         `json:"variant"`
		Fields  map[string]any `json:"fields"`
	}
	if derr := json.Unmarshal([]byte(line), &raw); derr != nil {
		fmt.Fprintf(r.log, "belay serve: --loop-events %s line %d: %v (line skipped)\n", r.path, r.lineNo, derr)
		return false
	}
	if raw.Variant == "" {
		fmt.Fprintf(r.log, "belay serve: --loop-events %s line %d: missing `variant` (line skipped)\n", r.path, r.lineNo)
		return false
	}
	if raw.Variant == "Shutdown" {
		// The reserved control line: the marker is admitted like an event, and
		// the loop's pop turns it into the same close the process stop uses.
		r.admit(ctx, done, interp.RawLoopEvent{Variant: "Shutdown"})
		return true
	}
	if _, ok := r.loop.Arms[raw.Variant]; !ok {
		declared := make([]string, 0, len(r.loop.Arms))
		for name := range r.loop.Arms {
			declared = append(declared, name)
		}
		sort.Strings(declared)
		fmt.Fprintf(r.log, "belay serve: --loop-events %s line %d: variant %q is not an `%s` event (declared: %s; line skipped)\n",
			r.path, r.lineNo, raw.Variant, r.loop.Name, strings.Join(declared, ", "))
		return false
	}
	r.admit(ctx, done, interp.RawLoopEvent{Variant: raw.Variant, Fields: raw.Fields})
	return false
}

// admit offers one event to the loop's inbox, blocking while the inbox is at
// capacity. This wait is the harness blocking: the loop keeps draining, the
// program seam's `send` still reports `full` immediately, and shutdown ends
// the wait. It reports false only when the inbox has stopped.
func (r *loopStreamReader) admit(ctx context.Context, done <-chan struct{}, ev interp.RawLoopEvent) bool {
	for {
		switch r.inbox.Offer(ev) {
		case interp.AdmissionAdmitted:
			return true
		case interp.AdmissionStopped:
			return false
		}
		select {
		case <-ctx.Done():
			return false
		case <-done:
			return false
		case <-time.After(serveLoopPollInterval):
		}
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
	// T-2: every response, including 404/400/415/500 and 204, refuses MIME
	// sniffing. The header is set before any path can write.
	w.Header().Set("X-Content-Type-Options", "nosniff")

	// Matching reads only the immutable dispatch table, so it needs no lock.
	route, bound, ok := rt.match(r)
	if !ok {
		// Coarse outward: an unknown method/path is a 404, never a route
		// inventory or a method list.
		rt.noteTelemetry(tel.ServeNotFound)
		writeRouteError(w, interp.RouteStatusNotFound, "LookupError.missing")
		return
	}

	// Preflight BEFORE any body or query composition. Only the cookie map and
	// the gym's session store are touched here; the lock covers exactly that
	// shared state and is released before the (potentially slow) body read. A
	// matched route that cannot satisfy its Principal requirement answers one
	// coarse refusal and never reads the attacker's body.
	rt.mu.Lock()
	session, authCase := rt.resolveCookie(r)
	failResp, failed := principalFailure(route, session, authCase)
	rt.mu.Unlock()
	if failed {
		rt.noteTelemetry(strconv.Itoa(failResp.Status))
		writeRouteResponse(w, failResp)
		return
	}

	// T-1: decode a declared JSON body AFTER the preflight, in the same slot
	// the form body occupies. An unauthenticated request never reaches the
	// parser (pass-6), and a slow/oversized body never holds the run lock.
	var jsonBody *interp.JSONValue
	if route.BodyType != nil {
		if !jsonRequestContentTypeOK(r) {
			rt.noteTelemetry(tel.ServeUnsupportedMediaType)
			rt.noteTelemetry(tel.ServeClientFault)
			writeRouteError(w, interp.RouteStatusUnsupportedMediaType, "UnsupportedMediaType")
			return
		}
		body, status, code, derr := rt.readJSONBody(w, r)
		if status != 0 {
			if derr != nil {
				rt.logf("belay serve: %s %s: %v\n", route.Method, route.Path, derr)
			}
			rt.noteTelemetry(strconv.Itoa(status))
			rt.noteTelemetry(tel.ServeFrameRejection)
			rt.noteTelemetry(tel.ServeClientFault)
			writeRouteError(w, status, code)
			return
		}
		jsonBody = &body
	}

	// Compose parameters (defaults, query, then form body) AFTER the preflight.
	// A slow or oversized body cannot reach an unauthenticated route and never
	// holds the run lock. A parse/bound failure is a client fault, never a 500.
	// A JSON route reads no form body: one route is one body kind.
	params, ok := rt.requestParams(w, r, bound, route.BodyType != nil)
	if !ok {
		// A frame the adapter refuses (an oversized or malformed form) is a
		// client fault with a bounded cap, so it is counted in both classes.
		rt.noteTelemetry(tel.ServeBadRequest)
		rt.noteTelemetry(tel.ServeFrameRejection)
		rt.noteTelemetry(tel.ServeClientFault)
		writeRouteError(w, interp.RouteStatusBadRequest, "BadRequest.form")
		return
	}

	// The RUN is serialized: the gym is a single-run runtime. Everything that
	// mutates shared runtime state (sessions, audit, clock, print, db) and the
	// cookie mint happens under the lock; the response write happens after it
	// is released, so a slow client cannot stall every other request.
	resp, cookie := rt.run(route, params, jsonBody, session, clientAddress(r))
	rt.noteTelemetry(strconv.Itoa(resp.Status))
	if resp.Status == interp.RouteStatusBadRequest {
		rt.noteTelemetry(tel.ServeClientFault)
	}
	// T-2: a conflict/unprocessable reason is operator-only. It is written to
	// the log here and NEVER enters the network body (the anti-oracle rule).
	if resp.LogReason != "" {
		rt.logf("belay serve: %s %s: %s\n", route.Method, route.Path, resp.LogReason)
	}
	if cookie != nil {
		http.SetCookie(w, cookie)
	}
	rt.writeRouteResult(w, route, resp)
}

// writeRouteResult writes one mapped response. Content-Type is derived, never
// chosen by the route: a JSON-body route or any Reply outcome is
// `application/json`; a form route's 200 stays `text/plain`. A 204 carries no
// body and no Content-Type. A 201's Location is validated here (defense in
// depth): it must be a rooted relative path with no CR/LF or other control
// byte. A bad value is a server bug, refused loud with a logged 500.
func (rt *serveRuntime) writeRouteResult(w http.ResponseWriter, route *interp.Route, resp interp.RouteResponse) {
	switch {
	case resp.Status == interp.RouteStatusNoContent:
		// No body, no Content-Type (RFC 9110).
		w.WriteHeader(resp.Status)
	case resp.Status == interp.RouteStatusCreated:
		if !validLocation(resp.Location) {
			label := "<unknown route>"
			if route != nil {
				label = route.Method + " " + route.Path
			}
			rt.logf("belay serve: %s: refusing invalid Location %q\n", label, resp.Location)
			writeRouteError(w, interp.RouteStatusInternal, "internal")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Location", resp.Location)
		w.WriteHeader(resp.Status)
		if _, err := fmt.Fprintln(w, interp.RenderJSON(resp.Value)); err != nil {
			rt.logf("belay serve: write response: %v\n", err)
		}
	case resp.HTML != "":
		// Hx fragment (htmx-door chain, increment 2): a text/html body with the
		// declared HX-* header channel. Each header value is re-validated here
		// as belt-and-suspenders with the mapping's validation (a bad value is
		// a server bug, refused loud like a bad 201 Location).
		for k, v := range resp.Headers {
			if !interp.ValidHeaderValue(v) {
				label := "<unknown route>"
				if route != nil {
					label = route.Method + " " + route.Path
				}
				rt.logf("belay serve: %s: refusing invalid Hx header %s\n", label, k)
				writeRouteError(w, interp.RouteStatusInternal, "internal")
				return
			}
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		for k, v := range resp.Headers {
			w.Header().Set(k, v)
		}
		w.WriteHeader(resp.Status)
		if _, err := fmt.Fprintln(w, resp.HTML); err != nil {
			rt.logf("belay serve: write response: %v\n", err)
		}
	case resp.Status == interp.RouteStatusOK:
		jsonBody := (route != nil && route.BodyType != nil) || resp.JSON
		if jsonBody {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(resp.Status)
			if _, err := fmt.Fprintln(w, interp.RenderJSON(resp.Value)); err != nil {
				rt.logf("belay serve: write response: %v\n", err)
			}
			return
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(resp.Status)
		if _, err := fmt.Fprintln(w, interp.Render(resp.Value)); err != nil {
			rt.logf("belay serve: write response: %v\n", err)
		}
	default:
		writeRouteError(w, resp.Status, resp.Error)
	}
}

// validLocation enforces the 201 Location shape: a rooted relative path
// (`/...`), never protocol-relative (`//...`), with no CR/LF or other control
// byte that could split a header. It is deliberately strict; a bad value is a
// server bug, not a client fault.
func validLocation(loc string) bool {
	if loc == "" || loc[0] != '/' || strings.HasPrefix(loc, "//") {
		return false
	}
	for _, r := range loc {
		if r == '\r' || r == '\n' || r < 0x20 || r == 0x7f {
			return false
		}
	}
	return true
}

// run executes one route. Since the I2 cutover it is structured in three
// sections:
//
//  1. THE PREFLIGHT under rt.mu: the harness clock step, the demo-tier login
//     budget check, and the session re-validation — a session may have expired
//     or been logged out between the door's preflight and this run, and the
//     run must not proceed on a stale identity (the stale-identity rule). The
//     lock guards exactly the adapter's shared maps (cookies, budget) plus
//     these two gym touches, and releases before the body.
//  2. THE ADMISSION under the --max-in-flight gate: the body (interp.New +
//     RunRouteAuthJSON) runs OUTSIDE rt.mu, bounded by the named
//     serveMaxInFlight default or the operator's stated count — the serve is
//     never unbounded unless the operator explicitly opted out with `0`. N bodies evaluate concurrently, each
//     against the gym's named guards.
//  3. THE SETTLE: the response mapping, then the adapter bookkeeping — the
//     cookie mint and the login-budget update — each back under rt.mu.
//
// For a login-shaped route (a `Session<Guest>` parameter, P6-B1d) the run also
// owns the demo-tier attempt budget: before the credential is checked, an
// over-budget client is refused with the SAME coarse AuthError.denied 401 a
// wrong credential produces. A failed login increments the client's count
// (saturating at the budget); a successful one clears it. Each recording is
// brief and rt.mu-guarded, so concurrent attempts see a consistent counter.
// logf writes one operator-log line under the log's guard. Since the I2
// cutover the requests are concurrent, so the log is written from many
// goroutines at once; the guard keeps each line whole. Callers already
// holding rt.mu may call this freely: the lock order is always
// rt.mu → logMu, never the reverse, so no site deadlocks.
func (rt *serveRuntime) logf(format string, args ...any) {
	rt.logMu.Lock()
	defer rt.logMu.Unlock()
	fmt.Fprintf(rt.log, format, args...)
}

// admitInflight acquires one admission slot and returns the release. A nil
// gate is the operator's explicit `--max-in-flight 0`: no token is taken and
// the release is a no-op, so bodies run unbounded exactly as the flag's
// semantics state — never by accident, never by a default.
func (rt *serveRuntime) admitInflight() func() {
	if rt.inflight == nil {
		return func() {}
	}
	rt.inflight <- struct{}{}
	return func() { <-rt.inflight }
}

func (rt *serveRuntime) run(route *interp.Route, params map[string]string, jsonBody *interp.JSONValue, session *interp.SessionValue, client string) (resp interp.RouteResponse, cookie *http.Cookie) {
	// The budget update runs on every exit path: any 401 from a login-shaped
	// route records a failure (saturating), any 200 clears the count. Each
	// recording is its own brief rt.mu hold, so the check-then-update never
	// spans the body.
	login := interp.RouteAcceptsGuestSession(route)
	defer func() {
		if login {
			rt.mu.Lock()
			switch resp.Status {
			case interp.RouteStatusUnauthorized:
				rt.noteLoginFailureLocked(client)
			case interp.RouteStatusOK:
				delete(rt.loginFail, client)
			}
			rt.mu.Unlock()
		}
	}()

	// R4: the gym's logical clock advances exactly one step per request that
	// reaches the runtime. The step is per-request-COUNT (the same unit
	// clock.now uses), never wall-clock time, so an identical request sequence
	// observes identical timestamps. It runs before the session revalidation
	// below, which is what lets a policy-owned TTL fire on serve. A request
	// refused at preflight never runs a body and never advances the clock.
	rt.mu.Lock()
	// I4: mint the request's ADMISSION SEQUENCE in the same guarded hold as
	// the harness clock step. Serial serving admits in execution order, so
	// request k carries seq k and its harness base is k+1 — exactly the
	// reqSteps position the preflight's own bump produces, which is what keeps
	// the serial door's observable streams the pinned deterministic sequence.
	seq := rt.admissionNext
	rt.admissionNext++
	rt.gym.AdvanceRequestClock()
	if login && rt.loginBudgetExceededLocked(client) {
		rt.mu.Unlock()
		rt.noteTelemetry(tel.ServeLoginBudgetTrip)
		rt.logf("belay serve: login attempt budget %d reached for client %s; refusing with the uniform 401\n", serveLoginAttemptBudget, client)
		resp = interp.MapAuthError("denied")
		return resp, nil
	}
	if session != nil {
		live, authCase := rt.gym.ResolveSessionAuth(session.ID)
		if authCase != "" {
			// R4: with a per-request clock step, a session can cross its TTL
			// between the door's preflight and this run. Clean the stale
			// handle on the same observation, so the token map cannot retain a
			// handle whose record the store already dropped.
			rt.deleteSessionTokens(session.ID)
			rt.mu.Unlock()
			resp = interp.MapAuthError(authCase)
			return resp, nil
		}
		session = &live
	}
	rt.mu.Unlock()

	// The ADMISSION gate: the operator's --max-in-flight bound (the named
	// serveMaxInFlight default). The token is released the moment the body's
	// value exists — the response write and everything after are outside the
	// bound, so a slow client cannot occupy a body slot. The explicit
	// `--max-in-flight 0` opt-out is a nil gate: the release no-ops and the
	// serve runs unbounded by the operator's own stated choice.
	release := rt.admitInflight()
	value, rerr := func() (interp.Value, *belayerr.Err) {
		defer release()
		// Fresh fuel per request; the Gym's shared state is guarded by name.
		in := interp.New(rt.prog, rt.gym, rt.opts)
		// I4: arm the request's program-observable streams from its admission
		// sequence — the `random` stream and the harness clock base derive
		// from (gym seed, seq), never from the interleaving (owner ruling 1).
		// The fresh Interp is this goroutine's alone, so arming needs no lock.
		in.SetAdmission(seq)
		// NET-1c: install the adapter JSON decoder as the response-decode hook.
		// The interpreter core gains no JSON library; this adapter owns the parser.
		in.SetJSONDecoder(func(text string) (interp.JSONValue, bool) {
			v, err := decodeJSONBodyBytes([]byte(text))
			if err != nil {
				return interp.JSONValue{}, false
			}
			return v, true
		})
		return in.RunRouteAuthJSON(route.Method, route.Path, params, &interp.RouteAuth{Session: session}, jsonBody)
	}()
	if rerr != nil {
		// The client sees a coarse error with no internal detail. The operator
		// log records the stable code and, for a client-input fault, the
		// diagnostic that names the offending parameter.
		rt.logf("belay serve: %s %s: %s\n", route.Method, route.Path, rerr.Code)
		if rerr.IsJSONBodyFault() {
			rt.logf("belay serve: %s\n", rerr.Msg)
			resp = interp.RouteResponse{Status: interp.RouteStatusBadRequest, Error: "BadRequest.json"}
			return resp, nil
		}
		if rerr.IsClientFault() {
			rt.logf("belay serve: %s\n", rerr.Msg)
			resp = interp.RouteResponse{Status: interp.RouteStatusBadRequest, Error: "BadRequest.parameter"}
			return resp, nil
		}
		rt.logf("belay serve: client saw 500\n")
		resp = interp.RouteResponse{Status: interp.RouteStatusInternal, Error: "internal"}
		return resp, nil
	}

	resp = interp.MapRouteResponse(value)
	if resp.Status != interp.RouteStatusOK {
		return resp, nil
	}
	if s, ok := resp.Value.(interp.SessionValue); ok {
		// D-SESS: a session-bearing result sets the cookie. The cookie carries
		// an opaque random token, never the predictable integer.
		rt.mu.Lock()
		token, terr := rt.mintCookie(s)
		rt.mu.Unlock()
		if terr != nil {
			rt.logf("belay serve: mint session cookie: %v\n", terr)
			resp = interp.RouteResponse{Status: interp.RouteStatusInternal, Error: "internal"}
			return resp, nil
		}
		cookie = &http.Cookie{
			Name:     serveCookieName,
			Value:    token,
			Path:     "/",
			HttpOnly: true,
			SameSite: http.SameSiteLaxMode,
		}
	}
	return resp, cookie
}

// match maps the request's method and path onto a declared route. It iterates
// the dispatch table in declaration order and binds `:name` segments. The
// DECLARED pattern is what reaches RunRouteAuth: matching is transport, and no
// new route semantics are invented here. The method is compared exactly, the
// same way the route law spells it: the transport does not fold case, so a
// lowercase `get` is not the declared `GET` and must miss.
func (rt *serveRuntime) match(r *http.Request) (*interp.Route, map[string]string, bool) {
	actual := requestSegments(r)
	for _, route := range rt.prog.Routes {
		if route.Method != r.Method {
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

// jsonRequestContentTypeOK applies the ratified T-1 Content-Type rule: an
// absent header is treated as JSON (many clients omit it), and an explicit
// `application/json` with optional parameters is accepted. Any other explicit
// type is refused with 415 rather than guessed.
func jsonRequestContentTypeOK(r *http.Request) bool {
	ct := strings.TrimSpace(r.Header.Get("Content-Type"))
	if ct == "" {
		return true
	}
	mt, _, err := mime.ParseMediaType(ct)
	if err != nil {
		return false
	}
	return strings.EqualFold(mt, "application/json")
}

// readJSONBody bounds and decodes a declared JSON body. The byte cap is the
// form bound (1 MiB); the depth and array caps are enforced while parsing. The
// returned status is 0 on success, 413 for an oversized body, and 400 for a
// malformed or over-cap tree. The error carries the operator-only detail.
func (rt *serveRuntime) readJSONBody(w http.ResponseWriter, r *http.Request) (interp.JSONValue, int, string, error) {
	r.Body = http.MaxBytesReader(w, r.Body, serveMaxJSONBytes)
	data, err := io.ReadAll(r.Body)
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			return interp.JSONValue{}, interp.RouteStatusPayloadTooLarge, "PayloadTooLarge", err
		}
		return interp.JSONValue{}, interp.RouteStatusBadRequest, "BadRequest.json", err
	}
	v, derr := decodeJSONBodyBytes(data)
	if derr != nil {
		return interp.JSONValue{}, interp.RouteStatusBadRequest, "BadRequest.json", derr
	}
	return v, 0, "", nil
}

// requestParams composes the request's parameter surface: deployment defaults
// (`--param`), then the query string, then a URL-encoded form body, then the
// path segments (which win, because they are the route's address). Every source
// feeds the SAME RUN-1 binder, so taint and type rules are unchanged.
func (rt *serveRuntime) requestParams(w http.ResponseWriter, r *http.Request, bound map[string]string, jsonRoute bool) (map[string]string, bool) {
	params := make(map[string]string, len(rt.defaults)+len(bound))
	for k, v := range rt.defaults {
		params[k] = v
	}
	for k, vs := range r.URL.Query() {
		if len(vs) > 0 {
			params[k] = vs[0]
		}
	}
	// A JSON route reads only the JSON body; parsing a form as well would be a
	// second source for the same request and an ambiguity (T-1). Path/query
	// parameters still bind for fields that are not body fields.
	if !jsonRoute && r.Method != http.MethodGet && r.Method != http.MethodHead {
		r.Body = http.MaxBytesReader(w, r.Body, serveMaxFormBytes)
		if err := r.ParseForm(); err != nil {
			rt.logf("belay serve: parse form: %v\n", err)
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

// resolveCookie turns the request's opaque cookie token into a live session and
// the reason a present handle did not resolve. An absent cookie is exactly no
// session with no reason; an unknown token is "denied"; a token naming a
// TTL-expired session is "expired" (and its session + token entries are
// removed on observation). The adapter keeps the coarse outward shape while
// still reaching the documented AuthError bodies.
func (rt *serveRuntime) resolveCookie(r *http.Request) (*interp.SessionValue, string) {
	c, err := r.Cookie(serveCookieName)
	if err != nil || c.Value == "" {
		return nil, ""
	}
	id, ok := rt.cookies[c.Value]
	if !ok {
		return nil, "denied"
	}
	s, authCase := rt.gym.ResolveSessionAuth(id)
	if authCase != "" {
		rt.deleteCookieToken(c.Value)
		return nil, authCase
	}
	return &s, ""
}

// deleteCookieToken removes one token from both token maps. The caller holds
// rt.mu (or is otherwise single-threaded).
func (rt *serveRuntime) deleteCookieToken(token string) {
	delete(rt.cookies, token)
	delete(rt.cookieBorn, token)
}

// deleteSessionTokens removes every handle bound to one session id. Called when
// a serialized run revalidates a handle whose session expired between preflight
// and run (R4: the per-request clock step can cross the TTL inside the run), so
// a stale handle is cleaned up on the same observation that expired its record.
// The caller holds rt.mu.
func (rt *serveRuntime) deleteSessionTokens(id int64) {
	for token, gotID := range rt.cookies {
		if gotID == id {
			rt.deleteCookieToken(token)
		}
	}
}

// mintCookie assigns a fresh opaque token to a live session. Minting ROTATES:
// every earlier token for the same session id is invalidated first, so a
// session has at most one live handle. The token is independent of the
// session's integer id, so the id is never a bearer credential and cannot be
// guessed by incrementing. A cookie is only minted for a session the
// per-process store can resolve (a route cannot fabricate one).
func (rt *serveRuntime) mintCookie(s interp.SessionValue) (string, error) {
	if _, ok := rt.gym.ResolveSession(s.ID); !ok {
		return "", fmt.Errorf("session %d is not live in the per-process store", s.ID)
	}
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	token := base64.RawURLEncoding.EncodeToString(buf)
	// Rotation: the new handle replaces every old handle for this session.
	for old, id := range rt.cookies {
		if id == s.ID {
			rt.deleteCookieToken(old)
		}
	}
	rt.cookieNext++
	rt.cookies[token] = s.ID
	rt.cookieBorn[token] = rt.cookieNext
	rt.evictCookiesOverCap()
	return token, nil
}

// evictCookiesOverCap bounds the token map. At the cap the OLDEST token (lowest
// mint sequence) is evicted with a loud operator log, so the map has a stated
// maximum and eviction is observable, never silent.
func (rt *serveRuntime) evictCookiesOverCap() {
	limit := rt.cookieCapOrDefault()
	for len(rt.cookies) > limit {
		oldest := ""
		var oldestBorn uint64
		for token := range rt.cookies {
			born := rt.cookieBorn[token]
			if oldest == "" || born < oldestBorn {
				oldest, oldestBorn = token, born
			}
		}
		if oldest == "" {
			return
		}
		id := rt.cookies[oldest]
		rt.deleteCookieToken(oldest)
		rt.noteTelemetry(tel.ServeTokenEviction)
		rt.logf("belay serve: cookie token cap %d reached: evicted the oldest token (session %d)\n", limit, id)
	}
}

// loginCapOrDefault reports the effective per-client budget-map cap.
func (rt *serveRuntime) loginCapOrDefault() int {
	if rt.loginCap > 0 {
		return rt.loginCap
	}
	return serveMaxLoginClients
}

// loginBudgetExceededLocked reports whether client has spent the demo-tier
// failed-login budget. The caller holds rt.mu.
func (rt *serveRuntime) loginBudgetExceededLocked(client string) bool {
	e := rt.loginFail[client]
	return e != nil && e.failures >= serveLoginAttemptBudget
}

// noteLoginFailureLocked records one failed login for client. The counter
// SATURATES at the budget: once a client is over it, further attempts change
// nothing but recency, so the map's values stay bounded as well as its size.
// The caller holds rt.mu.
func (rt *serveRuntime) noteLoginFailureLocked(client string) {
	rt.loginSeq++
	e := rt.loginFail[client]
	if e == nil {
		e = &loginBudgetEntry{}
		rt.loginFail[client] = e
	}
	if e.failures < serveLoginAttemptBudget {
		e.failures++
	}
	e.seq = rt.loginSeq
	rt.evictLoginClientsOverCap()
}

// evictLoginClientsOverCap bounds the per-client budget map. Like the cookie
// cap, eviction is loud: the least-recently-attempted client is dropped and the
// operator sees it. A dropped client starts with a fresh budget, which is the
// honest demo-tier trade (the production tier's rate limit is durable).
func (rt *serveRuntime) evictLoginClientsOverCap() {
	limit := rt.loginCapOrDefault()
	for len(rt.loginFail) > limit {
		oldest := ""
		var oldestSeq uint64
		for client, e := range rt.loginFail {
			if oldest == "" || e.seq < oldestSeq {
				oldest, oldestSeq = client, e.seq
			}
		}
		if oldest == "" {
			return
		}
		delete(rt.loginFail, oldest)
		rt.noteTelemetry(tel.ServeLoginEviction)
		rt.logf("belay serve: login budget map cap %d reached: evicted least-recent client %s\n", limit, oldest)
	}
}

// clientAddress is the login budget's per-client key. It uses RemoteAddr ONLY:
// X-Forwarded-For and its siblings are attacker-controlled at this tier, and
// trusting one would let a single client rotate identities and bypass the
// budget. Behind a trusted reverse proxy the proxy's address is the key until a
// production-tier deployment opts into a trusted-proxy configuration.
func clientAddress(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err == nil && host != "" {
		return host
	}
	if r.RemoteAddr != "" {
		return r.RemoteAddr
	}
	return "unknown"
}

// principalFailure is the transport preflight for a route's Principal
// parameters. A route with no Principal needs nothing; otherwise a missing or
// wrong-role session is AuthError.denied (401), an expired handle is
// AuthError.expired (401), and a live session missing the CSRF write bit is
// AuthError.csrf (403). The status/body come from interp.MapAuthError, the
// SAME mapping a route body uses, so the documented bodies are reachable over
// the socket and preflight cannot drift from MapRouteResponse.
func principalFailure(route *interp.Route, s *interp.SessionValue, authCase string) (interp.RouteResponse, bool) {
	needs := interp.RoutePrincipalNeeds(route)
	if len(needs) == 0 {
		return interp.RouteResponse{}, false
	}
	if s == nil {
		if authCase == "" {
			authCase = "denied"
		}
		resp := interp.MapAuthError(authCase)
		if resp.Status == interp.RouteStatusInternal {
			resp = interp.MapAuthError("denied")
		}
		return resp, true
	}
	for _, need := range needs {
		if s.Role != need.Role {
			return interp.MapAuthError("denied"), true
		}
		if need.Write && !s.Write {
			return interp.MapAuthError("csrf"), true
		}
	}
	return interp.RouteResponse{}, false
}

// writeRouteResponse writes a non-200 mapped response with the D-RESP coarse
// shape.
func writeRouteResponse(w http.ResponseWriter, resp interp.RouteResponse) {
	writeRouteError(w, resp.Status, resp.Error)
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
