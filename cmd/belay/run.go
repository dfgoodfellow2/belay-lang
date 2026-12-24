package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/belay-lang/belay/check"
	belayerr "github.com/belay-lang/belay/errors"
	"github.com/belay-lang/belay/interp"
	"github.com/belay-lang/belay/secretsstore"
	"github.com/belay-lang/belay/syntax"
	tel "github.com/belay-lang/belay/telemetry"
	"github.com/belay-lang/belay/tracepin"
)

// paramFlag collects repeatable `--param name=value` route parameters. A
// duplicate name is refused: route binding is by name, so a repeat is a typo,
// not a later override.
type paramFlag map[string]string

func (p paramFlag) String() string {
	if len(p) == 0 {
		return ""
	}
	names := make([]string, 0, len(p))
	for name := range p {
		names = append(names, name)
	}
	sort.Strings(names)
	parts := make([]string, 0, len(names))
	for _, name := range names {
		parts = append(parts, name+"="+p[name])
	}
	return strings.Join(parts, ",")
}

func (p paramFlag) Set(s string) error {
	name, value, ok := strings.Cut(s, "=")
	if !ok || name == "" {
		return fmt.Errorf("want name=value, got %q", s)
	}
	if _, dup := p[name]; dup {
		return fmt.Errorf("duplicate parameter %q", name)
	}
	p[name] = value
	return nil
}

// parseRouteSpec parses `METHOD /path`. Route paths match the declaration
// exactly; `:params` are bound by name through --param, not substituted into
// the path.
func parseRouteSpec(s string) (method, path string, err error) {
	fields := strings.Fields(s)
	if len(fields) != 2 {
		return "", "", fmt.Errorf("want 'METHOD /path', got %q", s)
	}
	method = strings.ToUpper(fields[0])
	switch method {
	case "GET", "POST", "PUT", "DELETE":
	default:
		return "", "", fmt.Errorf("want GET, POST, PUT, or DELETE, got %q", fields[0])
	}
	path = fields[1]
	if !strings.HasPrefix(path, "/") {
		return "", "", fmt.Errorf("route path starts with `/`, got %q", path)
	}
	return method, path, nil
}

// foreignFlag collects repeatable `--foreign NAME=path` mappings. A mapping
// binds one declared foreign to the binary the harness spawns for it.
type foreignFlag map[string]string

// mapped reports the mapping's names as a set, the shape the engine
// resolution reads (DBEngineDecl refuses a MAPPED db foreign with no
// `engine:` clause — ruling 6; an inert declaration never refuses).
func (f foreignFlag) mapped() map[string]bool {
	out := make(map[string]bool, len(f))
	for name := range f {
		out[name] = true
	}
	return out
}

func (f foreignFlag) String() string {
	if len(f) == 0 {
		return ""
	}
	names := make([]string, 0, len(f))
	for name := range f {
		names = append(names, name)
	}
	sort.Strings(names)
	parts := make([]string, 0, len(names))
	for _, name := range names {
		parts = append(parts, name+"="+f[name])
	}
	return strings.Join(parts, ",")
}

func (f foreignFlag) Set(s string) error {
	name, path, ok := strings.Cut(s, "=")
	if !ok || name == "" || path == "" {
		return fmt.Errorf("want NAME=path, got %q", s)
	}
	f[name] = path
	return nil
}

// runRun parses, checks, and interprets one file in the gym (the demo
// capability profile). Parse and check failures exit 2, exactly as `belay
// check`; runtime failures (E_FUEL, a runtime E_HOLE, E_FOREIGN, E_NO_MAIN, or
// E_RUNTIME) exit 4, so a driver can tell "the program is wrong" from "the
// program stopped". Proof obligations are not re-run here: the M3 gate remains
// a separate step, and running a program should not depend on z3.
//
// A runloop run whose loop refused at least one event exits 1: the run
// COMPLETED, but its recorded outcome is a failure (the same class as a failing
// `belay test` record). Exit 4 would falsely claim the program stopped, and
// exit 2 would falsely claim the program is wrong; the per-event `err` lines
// and the final state are the evidence, and the exit code now matches them.
// The serve door deliberately does not mirror this: a served loop's process
// stays up across Shutdown, so its signal is the same outcome rendering on
// stderr, not an exit code (see startServeLoop in serve.go).
//
// Foreigns run out of process through the harness when `--foreign NAME=path`
// maps them to a binary. The harness writes its audit-facing plan (tier,
// bounds, accepted risks, enforcement warnings) to stdout before any body
// effect, so the enforcement story is visible in the run's output.
func runRun(args []string, stdin io.Reader, stdout, stderr io.Writer) (code int) {
	// M44/T10: one run-door event per invocation. The outcome is the exit
	// class, with E_FUEL promoted to its own class so fuel exhaustion is
	// measurable without recording anything about the program. No path, no
	// text, no program identity: just run, outcome, and a coarse duration.
	start := time.Now()
	runID := tel.NewRunID()
	fuelExhausted := false
	defer func() {
		outcome := tel.OutcomeForExit(code)
		if code == 4 && fuelExhausted {
			outcome = tel.OutcomeFuel
		}
		_ = tel.Emit(tel.Event{
			RunID:      runID,
			Event:      tel.ClassRun,
			Outcome:    outcome,
			DurationMS: coarseGateMillis(time.Since(start)),
		})
	}()

	fs := flag.NewFlagSet("run", flag.ContinueOnError)
	fs.SetOutput(stderr)
	seed := fs.Int64("seed", 1, "gym seed: the same seed produces the same ScratchDb rows and random stream")
	fuel := fs.Int("fuel", interp.DefaultFuel, "maximum evaluation steps before E_FUEL")
	foreigns := foreignFlag{}
	fs.Var(foreigns, "foreign", "map a declared foreign to its binary: NAME=path (repeatable)")
	noEnforce := fs.Bool("no-enforce", false, "skip OS isolation for sandboxed foreigns (degraded mode, recorded in the run output)")
	allowUnaudited := fs.Bool("allow-unaudited-trusted", false, "accept `foreign trusted` without a `.belay-audit` grant (deliberate escape; M22)")
	foreignTimeout := fs.Duration("foreign-timeout", interp.DefaultForeignTimeout, "per-call foreign timeout; a foreign that exceeds it is killed")
	var foreignEnv stringList
	fs.Var(&foreignEnv, "foreign-env", "forward one environment variable to TRUSTED foreigns by name (repeatable; values are never recorded)")
	world := fs.String("world", "demo", "capability world to run in (M18b); `demo` always runs, a project world runs when it declares fs roots")
	as := fs.String("as", "", "test-harness identity: student|teacher|admin; demo world only, loudly printed and audited")
	fsReal := fs.Bool("fs-real", false, "grant real-filesystem I/O confined to the world's declared fs_root directories (M28b)")
	dbPathFlag := fs.String("db-path", "", "database file for the go.sqlite foreign, resolved inside a declared fs_root (default: belay.sqlite in the primary root)")
	deployment := fs.String("deployment", defaultDeployment(), "declared data tier: local (trusted consumer, v1) | ci | shared (attested v2 scope)")
	keyFD := fs.Int("key-fd", defaultKeyFD(), "supervisor signing-key descriptor for an attested tier; -1 means unconfigured")
	keyMount := fs.String("key-mount", defaultKeyMount(), "read-only signing-key mount for an attested tier; empty means unconfigured")
	routeSpec := fs.String("route", "", "execute one declared route: 'METHOD /path' (RUN-1, no sockets)")
	params := paramFlag{}
	fs.Var(params, "param", "route parameter: name=value (repeatable)")
	jsonBodyFlag := fs.String("json-body", "", "JSON body for a route declaring `body Schema` (raw JSON object, e.g. '{\"name\":\"ada\"}')")
	eventsPath := fs.String("events", "", "the gym's event input for runloops — the trace is replayed deterministically; Shutdown is injected at the end if absent")
	secretsKeyFile := fs.String("secrets-key-file", "", secretsKeyFileHelp)
	fs.Usage = func() {
		fmt.Fprint(fs.Output(), "usage: belay run [--world NAME] [--fs-real] [--seed N] [--fuel N] [--foreign NAME=path]... [--db-path PATH] [--no-enforce] [--foreign-timeout 5s] [--events FILE] [--secrets-key-file FILE] [--route 'METHOD /path' [--param name=value]... [--json-body JSON]] <source>  (- names stdin)\n")
	}
	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	if *fuel <= 0 {
		fmt.Fprintln(stderr, "belay run: --fuel must be positive")
		return 2
	}
	var routeMethod, routePath string
	if *routeSpec != "" {
		var rerr error
		routeMethod, routePath, rerr = parseRouteSpec(*routeSpec)
		if rerr != nil {
			fmt.Fprintf(stderr, "belay run: --route %v\n", rerr)
			return 2
		}
	} else if len(params) > 0 {
		fmt.Fprintln(stderr, "belay run: --param needs --route 'METHOD /path'")
		return 2
	} else if *jsonBodyFlag != "" {
		fmt.Fprintln(stderr, "belay run: --json-body needs --route 'METHOD /path'")
		return 2
	}
	if *foreignTimeout <= 0 {
		fmt.Fprintln(stderr, "belay run: --foreign-timeout must be positive")
		return 2
	}
	// A named environment variable that is not set is a configuration defect:
	// the trusted foreign would fail closed later with a confusing
	// AuthError.unavailable. Report it before the run.
	for _, name := range foreignEnv {
		if _, ok := os.LookupEnv(name); !ok {
			fmt.Fprintf(stderr, "belay run: --foreign-env %s: not set in the environment\n", name)
			return 2
		}
	}
	// M36a: `--as` is a TEST HARNESS affordance. It records the delegation and
	// is refused outside the demo world, so a production profile can never
	// quietly inherit a fake identity.
	asRole, asUser := "", ""
	if *as != "" {
		if *world != "demo" {
			writeDiagnostics(stderr, belayerr.List{belayerr.WorldDefect(1, 1,
				"`--as` is a demo test-harness identity, not a production login",
				"the flag is E_WORLD outside the demo world",
				"run in `--world demo`, or log in through the Identity capability")})
			return 2
		}
		role, ok := interp.RoleForAs(*as)
		if !ok {
			fmt.Fprintf(stderr, "belay run: --as %s: want student, teacher, or admin\n", *as)
			return 2
		}
		user, _ := interp.SeededUserForRole(role)
		asRole, asUser = role, user.ID
	}
	paths := fs.Args()
	if len(paths) == 0 {
		return noSource("run", stderr)
	}
	sources, rerr := readSources(paths, stdin)
	if rerr != nil {
		fmt.Fprintf(stderr, "belay run: %v\n", rerr)
		return 1
	}
	path := ""
	if len(paths) > 0 {
		path = paths[0]
	}
	baseDir := "."
	if len(sources) > 0 {
		baseDir = filepath.Dir(sources[0].Name)
	}

	// M39/S2: a governed flag only SELECTS among the grants a human
	// pre-authorized in `.belay-policy`. Resolve the canonical file from the
	// source (upward, exactly like `.belay-audit`) before any authority-granting
	// decision. A flag without its grant is E_POLICY; the repair is the human's.
	// The `--as` selector and its demo-only E_WORLD check ran above, so a usage
	// error keeps its local diagnosis.
	var governed []string
	if *allowUnaudited {
		governed = append(governed, "--allow-unaudited-trusted")
	}
	if *fsReal {
		governed = append(governed, "--fs-real")
	}
	if len(foreignEnv) > 0 {
		governed = append(governed, "--foreign-env")
	}
	if asRole != "" {
		governed = append(governed, "--as")
	}
	if *noEnforce {
		governed = append(governed, "--no-enforce")
	}
	// TR-5: the world's declared deployment is the PRIMARY tier source; an
	// explicit --deployment/BELAY_DEPLOYMENT is an override, printed loudly on
	// a contradiction. Read the source first so the declaration is available;
	// the gate below still owns parse diagnostics.
	flagExplicit := false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "deployment" {
			flagExplicit = true
		}
	})
	choice := chooseTier(*world,
		declaredWorldDeployment(sources, *world),
		*deployment, flagExplicit, strings.TrimSpace(os.Getenv("BELAY_DEPLOYMENT")) != "", stderr)
	// TR-3/TR-4: the effective tier and its key provenance come first, because
	// the key verifies signed BELAY_GRANTS tokens. `local` is the keyless
	// trusted-consumer default; ci/shared require an attested key.
	// An unsigned grant in an attested tier is refused by the parser below.
	trust, ok := resolveDataTier(choice.Tier, *keyFD, *keyMount, stderr)
	if !ok {
		return 2
	}
	policy := check.ResolvePolicyWithGrants(path, grantConfigFor(trust))
	if !enforcePolicy(policy, governed, stderr) {
		return 2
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
	// The Argon2 ceiling is policy authority, not ambient environment. A run
	// that forwards BELAY_ARGON_MAX_MIB by name must declare `argon_max_mib`
	// in the policy; otherwise the shell value would be the authority.
	if stringListContains(foreignEnv, "BELAY_ARGON_MAX_MIB") && policy.ArgonMaxMiB == 0 {
		writeDiagnostics(stderr, belayerr.List{belayerr.PolicyUnauthorized(1, 1, "argon_max_mib", policy.Root, policy.RefusedSibling, policy.NoRepo, check.GovernedFlags)})
		return 2
	}

	// M30: `run` consumes the SAME obligation surface as `check` before it
	// executes. A program `check` rejects exits 2 here and never reaches
	// LoadInWorld, so the execute surface cannot be weaker than the static
	// gate (declaration collisions, GET-safety, reserved worlds, call and
	// spawn requirements, refuted contracts).
	project := gateProject(sources, *world, check.ProjectOptions{
		// M30: resolve the canonical, human-owned `.belay-audit` upward from
		// the source file, not from the caller's working directory.
		AuditAnchor:           path,
		AllowUnauditedTrusted: *allowUnaudited,
		GrantTokens:           policy.Tokens,
	})
	if errs := project.AllErrors(); len(errs) > 0 {
		writeDiagnostics(stderr, errs)
		return 2
	}
	// IT5-2b-iii: `run` now executes a runloop, so the shared gate is the last
	// stop for a check defect. The loop is the entry when one is declared
	// (below, after the program loads); build and serve keep their own honest
	// refusals in build.go and serve.go.
	for _, line := range unusedGrantLines(project, policy, governed) {
		fmt.Fprintln(stderr, line)
	}
	prog, lerr := interp.LoadProgram(project.Program)
	if lerr != nil {
		writeDiagnostics(stderr, lerr)
		return 2
	}
	prog.SetFieldObligations(projectFieldObligations(project))

	// M28b: a world that declares fs roots is runtime-backed by the gym (its
	// sandbox tier is the M18b virtual filesystem). A world with no roots stays
	// check-time only, exactly as before, so `--world apsis` still refuses to
	// run. The roots are content-checked here, in BOTH tiers: a declared
	// deployment root that does not exist is a configuration defect.
	if *world != "demo" && len(prog.FSRoots) == 0 {
		writeDiagnostics(stderr, belayerr.List{belayerr.WorldDefect(1, 1,
			"world `"+*world+"` has no runtime in the gym",
			"a project world runs when it declares at least one `fs_root` (M28b)",
			"check a production world with `belay check --world "+*world+"`",
			"the demo world and declared-root worlds are the runtime-backed profiles")})
		return 2
	}
	roots, fserr := prog.ResolveFSRoots(baseDir)
	if fserr != nil {
		writeDiagnostics(stderr, fserr)
		return 2
	}
	if *fsReal && len(roots) == 0 {
		writeDiagnostics(stderr, belayerr.WorldDefect(1, 1,
			"`--fs-real` needs a world that declares `fs_root`",
			"the flag is the human grant; the world's declared roots are the confinement",
			"declare a root: `world local { fs_root: \"./data\" ... }`",
			"or run without `--fs-real` to use the virtual scratch filesystem"))
		return 2
	}

	// RUN-3: the engine selection reads the declaration (pack-ization
	// increment 2; storage-generalization ruling 6). The foreign whose
	// `engine:` clause names the db engine is resolved, and its file is
	// confined BEFORE the child spawns, exactly as before. There is no default
	// engine: a mapped db foreign with no `engine:` clause refuses with
	// E_ENGINE_UNDECLARED (DBEngineDecl), naming the foreign and the engines.
	engineDecl, eerr := prog.DBEngineDecl(foreigns.mapped())
	if eerr != nil {
		writeDiagnostics(stderr, belayerr.List{eerr})
		return 4
	}
	dbMapped := false
	var dbPath string
	if engineDecl != nil {
		if _, mapped := foreigns[engineDecl.Name]; mapped {
			dbMapped = true
			p, derr := prog.ResolveDBPath(*dbPathFlag, roots)
			if derr != nil {
				writeDiagnostics(stderr, derr)
				return 4
			}
			dbPath = p
		}
	}

	// A mapping for an undeclared foreign is a typo, not a plan: reject it
	// before the run instead of silently ignoring it.
	for _, mapped := range sortedKeys(foreigns) {
		if _, ok := prog.Foreigns[mapped]; !ok {
			fmt.Fprintf(stderr, "belay run: --foreign %s: no foreign declaration named %q\n", mapped, mapped)
			return 2
		}
	}

	gym := interp.NewGymInWorld(*seed, stdout, *world)
	gym.SetDataTrust(trust)
	defer gym.Close()
	gym.SetFSRoots(roots)
	gym.SetRealFS(*fsReal)
	gym.SetAsRole(asRole, asUser)
	// T7/R4: a policy-owned session_ttl_seconds is the gym tier's lifetime as
	// well as the auth foreign's. The gym's 12 h default applies only when no
	// policy sets one.
	if policy.SessionTTLSeconds > 0 {
		gym.SetSessionTTL(int64(policy.SessionTTLSeconds) * 1000)
	}
	if werr := gym.VerifyWorld(prog); werr != nil {
		writeDiagnostics(stderr, werr)
		return 2
	}

	// SE-2b: the declared secrets meet the real store here, before any
	// preamble line prints, so a refusal is the first thing the operator sees.
	// A nil handle (no store on disk) is fail-closed: it replaces the gym's
	// scripted store, and the interp door refuses the run with a loud
	// E_SECRET_MISSING naming the human repair. An unlock error (unreadable
	// key file, wrong passphrase, corrupt store) refuses the whole run —
	// never a silent pass.
	var secrets *secretsstore.Handle
	var secretsPass string
	if len(prog.Secrets) > 0 {
		handle, pass, uerr := unlockSecrets(prog, baseDir, *secretsKeyFile)
		if uerr != nil {
			fmt.Fprintf(stderr, "belay run: %v\n", uerr)
			return 1
		}
		gym.SetSecrets(handle)
		if handle != nil {
			defer handle.Close()
		}
		secrets, secretsPass = handle, pass
	}
	// Pack-ization increment 4 (design-sqlite-postgres-spec §2): the run door
	// unlocks too, and when the resolved engine connects through a
	// store-sourced DSN it opens the store even for a world that declares no
	// body-facing secrets — the DSN is provisioned as `postgres.dsn` (ruling
	// 4.2) and read below, before the child spawns. Sealed-at-rest I6 (§9)
	// adds the second store-sourced need: a mapped engine seals its fields at
	// rest unless the declaration said `plain`, so `db.key` (auto-generated
	// on first sealed use, §9.2.1) resolves here too. The refusals are honest
	// and name the exact repair; a missing store or secret is never a silent
	// fallback to plaintext or another engine. The values are handed to
	// SetDBForeign and into the child's env; they are never logged, recorded,
	// or placed in a preamble line.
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
		handle, pass, uerr := unlockSecretsForDB(prog, baseDir, *secretsKeyFile)
		if uerr != nil {
			fmt.Fprintf(stderr, "belay run: %v\n", uerr)
			return 1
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
			writeDiagnostics(stderr, rerr)
			return 1
		}
		dbDSN = dsn
	}
	dbSeal := interp.DBSeal{}
	if sealNeeded {
		key, prev, rerr := resolveDBKey(secrets, secretsPass, baseDir)
		if rerr != nil {
			writeDiagnostics(stderr, rerr)
			return 1
		}
		dbSeal = interp.DBSeal{Key: key, Prev: prev}
	}

	env := envAllowlist(foreignEnv)
	// T7: the ambient auth TTL is inert. The policy-owned value is the
	// authority, forwarded under the same foreign-facing name; the deprecation
	// line above says so when the shell still sets it.
	if env != nil {
		delete(env, "BELAY_AUTH_TTL_SECONDS")
	}
	if policy.ArgonMaxMiB > 0 {
		// The policy value wins over an ambient name; the ceiling is the
		// human's reviewed number, not whatever the shell happens to hold.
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
		Binaries:           map[string]string(foreigns),
		Enforce:            !*noEnforce,
		Timeout:            *foreignTimeout,
		Env:                env,
		ExpectedBinaryHash: project.AuditBinaryPins(),
	}
	gym.SetForeignHarness(harness)
	// M36c: the audited production identity foreign, when declared and mapped,
	// replaces the seeded gym tier. The audit gate has already run in
	// gateProject above; an unaudited trusted declaration never reaches here
	// without --allow-unaudited-trusted.
	authCore := false
	if decl, ok := prog.Foreigns["go.auth_core"]; ok {
		if _, mapped := foreigns[decl.Name]; mapped {
			authCore = true
			gym.SetIdentityCore(decl)
		}
	}
	// RUN-3: the persistent data child. Spawned once, before any body effect,
	// so a missing binary, failed audit pin, or unopenable database is loud at
	// startup rather than a silent missing row later.
	if dbMapped {
		// The declared rows schema is the run's table surface (§3.2): the gym
		// sees the program before the db child spawns, so SetDBForeign can
		// derive the table selector and the declare op's metadata from the
		// schema. interp.New's own SetProgram call sets the same value and
		// stays idempotent.
		gym.SetProgram(prog)
		if derr := gym.SetDBForeign(engineDecl, dbPath, dbDSN, dbSeal); derr != nil {
			writeDiagnostics(stderr, derr)
			return 4
		}
	}

	// Record the enforcement plan before the body runs. Only mapped foreigns
	// produce lines, so a run without --foreign is byte-identical to M4.
	for _, foreignName := range sortedKeys(foreigns) {
		for _, line := range harness.Records(prog.Foreigns[foreignName]) {
			if _, err := fmt.Fprintln(stdout, line); err != nil {
				fmt.Fprintf(stderr, "belay run: write stdout: %v\n", err)
				return 1
			}
		}
	}

	// RUN-3: name the active data backend and its confinement before any body
	// effect. ScratchDB emits nothing here, so an unmapped run is unchanged.
	// The at-rest mode is named (sealed-at-rest I6, §9): the honest deployment
	// story is one line — the seal state of the store the child writes.
	if dbMapped {
		if _, err := fmt.Fprintf(stdout, "db: %s backend sqlite, file %s, confinement %s, at rest %s\n",
			gym.DBBackend(), dbPath, gym.DBConfinement(), dbAtRestLine(engineDecl)); err != nil {
			fmt.Fprintf(stderr, "belay run: write stdout: %v\n", err)
			return 1
		}
	}
	// TR-5: the tier line is printed whenever a data foreign or grants are in
	// play (and always in an attested tier), naming the tier SOURCE and key
	// SOURCE. The scope protects the served path; the file is the real
	// boundary.
	if dbMapped || len(policy.Tokens) > 0 || strings.TrimSpace(os.Getenv(check.GrantEnvVar)) != "" || trust.Tier.Attested() {
		if _, err := fmt.Fprintln(stdout, dataTierLine(choice, trust)); err != nil {
			fmt.Fprintf(stderr, "belay run: write stdout: %v\n", err)
			return 1
		}
	}

	// M42 batch 2: a run that exercises a governed authority also emits the
	// claim headline before the grant lines. The human (or the online-chat
	// permission prompt) sees what the program will do before it does it.
	if len(governed) > 0 {
		for _, line := range check.RenderHeadline(check.HeadlineForProject(project, policy, *fsReal)) {
			if _, err := fmt.Fprintln(stdout, line); err != nil {
				fmt.Fprintf(stderr, "belay run: write headline: %v\n", err)
				return 1
			}
		}
	}

	// M39/S2: every governed grant is recorded with the human-owned file that
	// pre-authorized it. The lines precede any body effect, so the executing
	// artifact's authority is auditable from its own output.
	for _, line := range policyPreambleLines(policy, governed, authCore) {
		if _, err := fmt.Fprintln(stdout, line); err != nil {
			fmt.Fprintf(stderr, "belay run: write stdout: %v\n", err)
			return 1
		}
	}

	// A run granted real host-filesystem I/O must also say what confines it:
	// the world's resolved roots. The sandbox tier emits no such line, so the
	// two tiers are no longer indistinguishable in their output.
	if *fsReal {
		if _, err := fmt.Fprintf(stdout, "fs: real host I/O confined to declared roots [%s]\n", strings.Join(roots, ", ")); err != nil {
			fmt.Fprintf(stderr, "belay run: write stdout: %v\n", err)
			return 1
		}
	}

	if asRole != "" {
		// The loud identity banner: the demo is never ambiguous about who is
		// running, and the value names the role and scope, never a token.
		if _, werr := fmt.Fprintln(stdout, gym.IdentityBanner(asRole)); werr != nil {
			fmt.Fprintf(stderr, "belay run: write stdout: %v\n", werr)
			return 1
		}
	}
	// RUN-1/D-DISPATCH: the preamble accounts every route as checked and
	// dispatchable. The table is the checker's own derivation, so this line is
	// the run's proof that no route can execute without being enumerated.
	if len(prog.Routes) > 0 {
		if _, err := fmt.Fprintf(stdout, "routes: %d checked and dispatchable [%s]\n",
			len(prog.Routes), strings.Join(prog.RouteNames(), ", ")); err != nil {
			fmt.Fprintf(stderr, "belay run: write stdout: %v\n", err)
			return 1
		}
	}

	in := interp.New(prog, gym, interp.Options{Fuel: *fuel})

	// IT5-2b-iii: a declared runloop is the program's entry. Route and main
	// selection yield to the loop when one exists — a program with BOTH a
	// runloop and routes runs the loop, because v1 is one loop per program and
	// the loop's inbox is the only admitted input. The trace is replayed
	// deterministically, so the same file yields the same outcome twice.
	if len(prog.Runloops) > 0 {
		code, exhausted := runRunloopTrace(in, prog, baseDir, *eventsPath, stdout, stderr)
		if exhausted {
			fuelExhausted = true
		}
		// F5 (onboarding-2026-12-19): `--route` on a loop-declaring program
		// used to be unreachable — this branch returned unconditionally, so
		// the flag silently did nothing and the door exited 0. The composed
		// semantics are the compiled door's: the replay runs, the gym settles,
		// and then the requested route dispatches against the settled state.
		// The dispatch gets a fresh interpreter over the SAME gym — the gym
		// survives the replay (it is the capability profile the loop ran
		// against), and the fresh interp resets fuel per dispatch, exactly
		// serve's per-dispatch model. A replay that failed (exit 2/4) or
		// refused at least one event (exit 1) keeps its honest partial
		// outcome: no dispatch is layered on top of a failed run.
		if code == 0 && *routeSpec != "" {
			rcode, rexhausted := dispatchRunRoute(interp.New(prog, gym, interp.Options{Fuel: *fuel}),
				prog, routeMethod, routePath, params, *jsonBodyFlag, stdout, stderr)
			if rexhausted {
				fuelExhausted = true
			}
			return rcode
		}
		return code
	}
	// `--events` without a loop has nothing to drive. Refuse rather than
	// silently ignore the flag: a trace supplied to a plain entry is a
	// mistaken invocation, not a no-op.
	if *eventsPath != "" {
		writeDiagnostics(stderr, belayerr.Runtime(1, 1,
			"--events needs a declared runloop",
			"a runloop's `on inbox(...)` is the event input; this program declares none",
			"add a `runloop` declaration, or drop `--events` to run the entry"))
		return 2
	}

	if *routeSpec != "" {
		rcode, rexhausted := dispatchRunRoute(in, prog, routeMethod, routePath, params, *jsonBodyFlag, stdout, stderr)
		if rexhausted {
			fuelExhausted = true
		}
		return rcode
	}

	value, runErr := in.RunEntry()
	if runErr != nil {
		if runErr.Code == belayerr.EFuel {
			fuelExhausted = true
		}
		writeDiagnostics(stderr, runErr)
		return 4
	}
	if _, err := fmt.Fprintln(stdout, interp.Render(value)); err != nil {
		fmt.Fprintf(stderr, "belay run: write stdout: %v\n", err)
		return 1
	}
	return 0
}

// dbAtRestLine names the at-rest seal state of the db child's store for the
// run-door backend line (sealed-at-rest I6, §9): the honest deployment story
// is one line. Sealed is the default for mapped engines — the key is
// `db.key`, auto-generated into the unlocked store on first sealed use
// (§9.2.1) — and `plain` is the declaration's explicit opt-out (§9.2.2).
func dbAtRestLine(engineDecl *syntax.ForeignDecl) string {
	if engineDecl.Plain {
		return "plaintext (the declaration opted out with `plain`)"
	}
	return "sealed (key `db.key`, auto-generated on first sealed use)"
}

// runRunloopTrace executes the program's one runloop over the gym's event
// trace and renders the per-event accounting. It reports whether a fuel
// exhaustion caused the failure, so the run-door telemetry keeps E_FUEL in its
// own outcome class exactly like a plain entry.
//
// v1 permits one loop per program: a second declaration has no defined
// interleaving, so the door names every loop and refuses instead of picking
// one. The events file is optional; an empty list runs init and the immediate
// (empty) drain, which is the documented no-trace behavior.
//
// THE TRACE PIN (design-concurrency §9.6): this gym-mode replay is the
// SERIAL leg that commits records; a served loop fed the same events
// CONCURRENTLY commits the byte-identical record (the inbox's serialized push
// makes admission order = trace order). The equivalence is pinned by
// TestRunloopTraceAdmissionOrderEqualsTraceOrderUnderConcurrency in
// runloop_gate_test.go — a divergence here would mean an untraced choice
// entered the loop runtime.
func runRunloopTrace(in *interp.Interp, prog *interp.Program, baseDir, eventsPath string, stdout, stderr io.Writer) (code int, fuelExhausted bool) {
	if len(prog.Runloops) > 1 {
		names := make([]string, len(prog.Runloops))
		for i, rl := range prog.Runloops {
			names[i] = "`" + rl.Name + "`"
		}
		writeDiagnostics(stderr, belayerr.Runtime(1, 1,
			"the program declares "+strconv.Itoa(len(prog.Runloops))+" runloops; v1 runs one loop per program",
			"declared runloops: "+strings.Join(names, ", "),
			"split them into separate programs; a program's entry is its one runloop",
			"the gym replays one deterministic trace against one loop"))
		return 2, false
	}
	rl := prog.Runloops[0]

	// A pinned loop owns its trace: the committed record is verified against
	// the replay, and when no --events trace is supplied the record itself is
	// replayed. `run` never rewrites it; regeneration is a distinct verb.
	var recordPath string
	var record *tracepin.Record
	if rl.Decl != nil && rl.Decl.Pin != "" {
		var perr *belayerr.Err
		recordPath, record, perr = loadPinForRun(rl, baseDir)
		if perr != nil {
			writeDiagnostics(stderr, perr)
			return 2, false
		}
	}
	var events []interp.RawLoopEvent
	if eventsPath != "" {
		var eerr *belayerr.Err
		events, eerr = readRunloopEvents(eventsPath, rl)
		if eerr != nil {
			writeDiagnostics(stderr, eerr)
			return 2, false
		}
	} else if record != nil {
		var eerr *belayerr.Err
		events, eerr = pinEventsFromRecord(record, rl, recordPath)
		if eerr != nil {
			writeDiagnostics(stderr, eerr)
			return 2, false
		}
	}

	outcome, rerr := in.RunLoop(prog, rl, events)
	if rerr != nil {
		if be, ok := rerr.(*belayerr.Err); ok && be.Code == belayerr.EFuel {
			fuelExhausted = true
		}
		writeDiagnostics(stderr, rerr)
		return 4, fuelExhausted
	}
	for _, line := range renderRunloopOutcome(rl.Name, outcome) {
		if _, werr := fmt.Fprintln(stdout, line); werr != nil {
			fmt.Fprintf(stderr, "belay run: write stdout: %v\n", werr)
			return 1, false
		}
	}
	// The pin comparison runs after the outcome is rendered, so a divergence
	// is reviewed against the replay that produced it. The record is read only;
	// `run` has no write path to it.
	if record != nil {
		if derr := verifyPinReplay(rl, recordPath, record, events, outcome); derr != nil {
			writeDiagnostics(stderr, derr)
			return 2, false
		}
		if eerr := verifyPinEnsures(rl, outcome); eerr != nil {
			writeDiagnostics(stderr, eerr)
			return 4, false
		}
	}
	// A run whose loop refused at least one event COMPLETED, but its recorded
	// outcome failed: exit 1 is that class (a failing `belay test` record),
	// distinct from exit 4 (the program stopped) and exit 2 (the program is
	// wrong). The per-event `err` lines and the final state are the evidence.
	for _, ev := range outcome.Events {
		if !ev.OK {
			return 1, false
		}
	}
	return 0, false
}

// dispatchRunRoute is the shared route-dispatch body of the run door: the
// route lookup, the --json-body decode, the authenticated dispatch, and the
// mapped-response rendering with its exit codes. The plain path and the
// composed runloop path (a route dispatched after the loop's replay settles)
// both go through it, so the two surfaces cannot drift. It reports whether a
// fuel exhaustion caused the failure, matching the loop path's telemetry.
func dispatchRunRoute(in *interp.Interp, prog *interp.Program, routeMethod, routePath string, params map[string]string, jsonBodyFlag string, stdout, stderr io.Writer) (code int, fuelExhausted bool) {
	rt := prog.Route(routeMethod, routePath)
	if rt == nil {
		hints := []string{"pass `--route 'METHOD /path'` naming a declared route"}
		if names := prog.RouteNames(); len(names) > 0 {
			hints = append([]string{"declared routes: " + strings.Join(names, ", ")}, hints...)
		} else {
			hints = append([]string{"this program declares no routes"}, hints...)
		}
		writeDiagnostics(stderr, belayerr.Runtime(1, 1,
			"no declared route matches `"+routeMethod+" "+routePath+"`", hints...))
		return 2, false
	}
	var jsonBody *interp.JSONValue
	if jsonBodyFlag != "" {
		if rt.BodyType == nil {
			fmt.Fprintf(stderr, "belay run: route %s does not declare a `body`; --json-body is only for JSON routes\n", rt.Label())
			return 2, false
		}
		body, derr := decodeJSONBodyBytes([]byte(jsonBodyFlag))
		if derr != nil {
			fmt.Fprintf(stderr, "belay run: --json-body: %v\n", derr)
			return 2, false
		}
		jsonBody = &body
	}
	value, rerr := in.RunRouteAuthJSON(routeMethod, routePath, params, nil, jsonBody)
	if rerr != nil {
		if rerr.Code == belayerr.EFuel {
			fuelExhausted = true
		}
		writeDiagnostics(stderr, rerr)
		return 4, fuelExhausted
	}
	resp := interp.MapRouteResponse(value)
	switch resp.Status {
	case interp.RouteStatusOK, interp.RouteStatusCreated:
		// The non-socket form prints the body value. A 201's Location is a
		// transport header and has no stdout rendering; the socket is the
		// surface that sends it. An Hx fragment (htmx-door chain, increment 4)
		// prints its HTML body instead of a value: the fragment is the payload,
		// and the non-socket surface renders it byte-for-byte, mirroring
		// writeRouteResult's Hx branch. A non-Hx value is unchanged.
		body := interp.Render(resp.Value)
		if resp.HTML != "" {
			body = resp.HTML
		}
		if _, err := fmt.Fprintln(stdout, body); err != nil {
			fmt.Fprintf(stderr, "belay run: write stdout: %v\n", err)
			return 1, false
		}
		return 0, false
	case interp.RouteStatusNoContent:
		// 204 has no body by definition.
		return 0, false
	}
	// D-RESP non-socket form: a mapped failure is structured output with
	// no internal detail. RUN-2's listener reuses the same mapping.
	if _, err := fmt.Fprintf(stdout, "{\"status\":%d,\"error\":\"%s\"}\n", resp.Status, resp.Error); err != nil {
		fmt.Fprintf(stderr, "belay run: write stdout: %v\n", err)
		return 1, false
	}
	return 0, false
}

// readRunloopEvents parses the gym's JSONL trace. Each non-blank line is one
// event object `{"variant":"Placed","fields":{...}}`; `fields` is optional.
// `Shutdown` is the reserved harness control event: a trace that does not end
// with one gets it appended, so the bounded drain always runs.
//
// Every rejection names the trace line: a malformed object is an invocation
// defect, not a program defect, and a variant the loop cannot handle would
// otherwise surface as an internal interpreter error.
func readRunloopEvents(path string, rl *interp.RunloopInfo) ([]interp.RawLoopEvent, *belayerr.Err) {
	if path == "" {
		return nil, nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, belayerr.Runtime(1, 1,
			"cannot read --events trace: "+err.Error(),
			"the trace is JSONL: one event per line, {\"variant\":\"Placed\",\"fields\":{\"p\":1}}",
			"`fields` is optional; `{\"variant\":\"Shutdown\"}` is the reserved control event",
			"Shutdown is injected at the end when the trace does not end with it")
	}
	defer f.Close()

	var events []interp.RawLoopEvent
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	lineNo := 0
	for sc.Scan() {
		lineNo++
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var raw struct {
			Variant string         `json:"variant"`
			Fields  map[string]any `json:"fields"`
		}
		if derr := json.Unmarshal([]byte(line), &raw); derr != nil {
			return nil, belayerr.Runtime(lineNo, 1,
				"event trace line "+strconv.Itoa(lineNo)+": "+derr.Error(),
				"each line is one JSON object: {\"variant\":\"Placed\",\"fields\":{\"p\":1}}",
				"`fields` is optional; a blank line is ignored",
				"`{\"variant\":\"Shutdown\"}` is the reserved harness control event")
		}
		if raw.Variant == "" {
			return nil, belayerr.Runtime(lineNo, 1,
				"event trace line "+strconv.Itoa(lineNo)+": missing `variant`",
				"each event names a declared inbox variant, e.g. {\"variant\":\"Placed\"}",
				"`{\"variant\":\"Shutdown\"}` is the reserved harness control event")
		}
		if raw.Variant != "Shutdown" {
			if _, ok := rl.Arms[raw.Variant]; !ok {
				declared := make([]string, 0, len(rl.Arms))
				for name := range rl.Arms {
					declared = append(declared, name)
				}
				sort.Strings(declared)
				return nil, belayerr.Runtime(lineNo, 1,
					"event trace line "+strconv.Itoa(lineNo)+": variant `"+raw.Variant+"` is not a `"+rl.Name+"` event",
					"declared events: "+strings.Join(declared, ", "),
					"`Shutdown` is the reserved harness control event, not an app event",
					"a trace is replayed against one loop's declared inbox arms")
			}
		}
		events = append(events, interp.RawLoopEvent{Variant: raw.Variant, Fields: raw.Fields})
	}
	if serr := sc.Err(); serr != nil {
		return nil, belayerr.Runtime(lineNo, 1,
			"event trace line "+strconv.Itoa(lineNo)+": "+serr.Error(),
			"the trace is read line by line; a line longer than 4 MiB is refused",
			"split the event payload into a smaller object")
	}
	if len(events) == 0 || events[len(events)-1].Variant != "Shutdown" {
		events = append(events, interp.RawLoopEvent{Variant: "Shutdown"})
	}
	return events, nil
}

// renderRunloopOutcome is the deterministic printer for a loop run: one line
// per handled event (variant, ok/err, per-handler fuel, minted principal role),
// then the bounded-drain and child-settlement counts. The loop itself has no
// Principal, so `-` is the honest role for a handler that takes none.
func renderRunloopOutcome(name string, out interp.LoopOutcome) []string {
	lines := []string{"runloop: " + name}
	for _, ev := range out.Events {
		status := "ok"
		if !ev.OK {
			status = "err"
		}
		role := ev.PrincipalRole
		if role == "" {
			role = "-"
		}
		lines = append(lines, fmt.Sprintf("event: %s %s fuel %d principal %s", ev.Variant, status, ev.FuelUsed, role))
	}
	lines = append(lines,
		"drained: "+strconv.Itoa(out.Drained),
		"settled: "+strconv.Itoa(out.Settled),
		"state: "+interp.Render(out.State))
	return lines
}

// sortedKeys returns a map's keys in sorted order for deterministic output.
func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// stringList collects a repeatable string flag.
type stringList []string

func (s *stringList) String() string { return strings.Join(*s, ",") }

func (s *stringList) Set(v string) error {
	if v == "" {
		return fmt.Errorf("empty value")
	}
	*s = append(*s, v)
	return nil
}

// envAllowlist builds the trusted-tier environment map from --foreign-env
// names. Values are read from the parent process at run start; the harness
// records the names only.
func envAllowlist(names []string) map[string]string {
	if len(names) == 0 {
		return nil
	}
	out := make(map[string]string, len(names))
	for _, name := range names {
		if v, ok := os.LookupEnv(name); ok {
			out[name] = v
		}
	}
	return out
}
