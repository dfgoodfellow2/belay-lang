// Command belay is the Belay compiler driver.
//
// The driver wires the syntax, fmt, errors, check, proof, interpreter, backend,
// and foreign harness libraries into these subcommands:
//
//	belay fmt [-w] <file>...   canonical formatting
//	belay parse <file>...      parse and print a JSON summary per file
//	belay check <file>...      parse, declaration checks, and body checking
//	belay proof [flags] <file>...  generate VCs and decide them with z3
//	belay run [flags] <file>    execute in the gym, with mapped foreigns out of process
//	belay pin --update [--events FILE] <source>  regenerate a runloop's committed replay record
//	belay serve --listen ADDR [flags] <file>  serve routes over HTTP (deployment transport, RUN-2)
//	belay test [flags] [file ...]  laws and contract claims as tests, plus the red-team corpus
//	belay build [flags] <file> ... -o out  lower to C and compile a native binary
//	belay migrate [-w] <file>...  rewrite legacy if/else into when/dispatch
//	belay packs install|lock|verify  install bytes, write the pin, verify the closure
//	belay verbs [--json | --markdown]  the machine-derived reference for every
//	                            built-in verb and primitive
//	belay refs [--stdout | --check]  regenerate docs/REFERENCES.md, the index of
//	                            rule and milestone citations in comments and docs
//	belay map [--stdout | --check]  regenerate docs/REPO-MAP.md, the ranked,
//	                            door-seeded map of the module's Go packages
//	                            (a pure function of the tree; deterministic)
//	belay diagnostics [--markdown | --check]  regenerate docs/DIAGNOSTICS.md, the
//	                            generated E-code reference derived from the
//	                            errors registry (codes, message templates,
//	                            exit classes, hints)
//
// Parse, name, type, hole, proof, registry, runtime, and build diagnostics are
// written as structured JSON to stderr so an agent can consume them directly.
// The exit codes are 0 for success, 1 for I/O failures or any failing `belay
// test` record, 2 for program errors (parse errors, name collisions, type
// mismatches, unknown symbols, typed holes, a violated claim with a
// counterexample, an unsupported C-backend construct, or a failing C
// compiler), 3 for a proof the M3 gate cannot decide, and 4 for a runtime
// failure in the gym (E_FUEL, a runtime E_HOLE, E_FOREIGN, E_NO_MAIN, or E_RUNTIME). Unknown is not a proof: exit 3 is deliberately
// distinct from exit 2. A stopped program is not a wrong program: exit 4 is
// deliberately distinct from exit 2.
package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/belay-lang/belay/check"
	belayerr "github.com/belay-lang/belay/errors"
	belayfmt "github.com/belay-lang/belay/fmt"
	"github.com/belay-lang/belay/interp"
	"github.com/belay-lang/belay/syntax"
	tel "github.com/belay-lang/belay/telemetry"
)

const usage = `belay — the Belay language compiler (M44)

Usage:
  belay <command> [flags] [file ...]

Commands:
  fmt [-w] <file>...    format Belay source canonically
  parse <file>...       parse and print a JSON summary per file
  check <file>...       parse, declaration checks, body checking, and
                        single-file call-requirement violations
  proof [flags] <file>...  generate verification conditions and decide them
                        with z3; nonlinear/div/mod UNKNOWNs are retried over
                        BV64 unless --bitblast=false
  run [flags] <file>    parse, check, then execute in the gym (the demo
                        capability profile: virtual fs, seeded ScratchDb,
                        logical clock, seeded random, print, audit; no net),
                        with mapped foreigns in the out-of-process harness:
                        --foreign NAME=path (repeatable), --no-enforce,
                        --foreign-timeout 5s
  pin --update [--events FILE] <source>
                        regenerate the committed replay record a runloop's
                        pin clause names; replays the supplied trace (first
                        generation) or the committed record; writes ONLY the
                        record, prints a source/record/events/final manifest
  serve --listen HOST:PORT [--param name=value]... <file>
                        serve declared routes over HTTP (RUN-2); loopback
                        only in v1, and --listen is a governed flag that
                        requires a .belay-policy grant. The program never
                        receives a socket (D-NET). Sessions are per-process,
                        in memory: restart = re-login (D-SESS)
  test [--seed N] [--corpus DIR] [file ...]  run laws-as-tests (bounded,
                        deterministic concrete sampling), contract claims, and
                        the red-team corpus; structured JSON verdicts on stdout,
                        exit 1 on any failure; with no sources the default
                        corpus runs
  migrate [-w] <file>...  rewrite legacy if/else into when/dispatch; prints a
                        diff by default, rewrites with -w
  new <name>            create <name>/ with the golden-path skeleton (a pinned
                        runloop + scoped CRUD + badge-checked routes), generate
                        its replay pin, and check it; nonzero if it is not green
  packs install [--root DIR] [--force] <owner/ident> --from <source>
                        copy a local pack directory into ` + "`<root>/packs/`" + ` and
                        print the content hash it recomputed; no pin is written,
                        so the tree is inert until locked (install → lock → use)
  packs lock [--root DIR] <source>...  write the project's ` + "`use pack`" + ` closure
                        to ` + "`.belay-audit`" + ` (the lockfile IS the audit file)
  packs verify [--root DIR] <source>...  re-resolve the closure strictly against
                        the pins; never fetches, never updates
  verbs [--json | --markdown]  the machine-derived reference for every built-in
                        verb and primitive, derived from the dispatch tables
                        and Base registries; --markdown emits docs/BUILTINS.md
  refs [--stdout | --check]  regenerate docs/REFERENCES.md, the index of rule
                        and milestone citations in Go comments and docs/*.md;
                        --check verifies the committed file, --stdout prints it
  map [--stdout | --check] [--root DIR]
                        regenerate docs/REPO-MAP.md, the ranked, token-budgeted
                        map of the module's Go packages: personalized PageRank
                        over the import graph seeded by the mechanical door
                        rule (every main package is a door); a pure function
                        of the tree, deterministic by construction
  diagnostics [--markdown | --stdout | --check] [--root DIR]
                        regenerate docs/DIAGNOSTICS.md, the E-code reference
                        derived from the errors registry: every stable code
                        with its message template, exit class (0/1/2/3/4),
                        and hints; a code without an exit-class row fails
                        generation, so the reference cannot silently omit one
  build [--seed N] [--events FILE] [--foreign NAME=path]... <file> ... -o out
                        parse, check, lower to C, and compile a native binary
                        with cc/gcc/clang; the binary's output is
                        byte-identical to ` + "`belay run --seed N`" + ` for the
                        supported fragment (body operators, when, and one
                        declared runloop; --events bakes its trace). Declared
                        foreigns run through the compiled harness, but the C
                        tier still serves no routes/net)
  telemetry [--json]    local summary of measured feedback: gate verdicts,
                        run-door outcomes, budget/cap events; zero egress, so
                        nothing is ever uploaded
  secrets init|set|list|get|generate
                        the human's local secret store, sealed at rest;
                        the store is the human's; agents must never invoke
                        ` + "`secrets`" + ` commands

A source-taking command names its sources explicitly; the argument - names
standard input, deliberately — stdin is never read implicitly, so an
invocation with no source is refused with exit 2 instead of a silent wait on
a terminal. fmt -w rewrites the named files in place; it requires at least
one file. belay test with no sources runs the default red-team corpus.
Diagnostics are written as structured JSON to standard error. Exit 2 means a program error
(including a claim violated with a counterexample); among those, E_HOLE means
the program is incomplete. Exit 3 means the proof gate could not decide a
claim; unknown is never reported as proven. Exit 4 means the program stopped
at run time (E_FUEL, a runtime E_HOLE, E_FOREIGN, E_NO_MAIN, or E_RUNTIME).
A missing C compiler makes ` + "`belay build`" + ` exit 1, not 2.
`

func main() {
	// M32: the foreign filesystem sandbox re-execs this binary as a shim. The
	// shim applies Landlock to itself and execs the foreign, so the long-lived
	// interpreter never confines itself. Dispatch before any CLI parsing.
	if len(os.Args) >= 2 && os.Args[1] == interp.ForeignSandboxArg {
		os.Exit(interp.RunForeignSandbox(os.Args[2:]))
	}
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

// run dispatches one CLI invocation. It is the whole driver, parameterized on
// its streams so tests exercise the real wiring rather than a shim.
func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, usage)
		return 2
	}

	// M44/D-T1: the off knob is declared, so it is loud at startup when set.
	// There is no upload switch: the tool has no path that sends anything.
	if line := tel.OffNotice(); line != "" {
		fmt.Fprintln(stderr, line)
	}

	// F4: a `--`-flag written after the first source is not a flag. Go's flag
	// package stops parsing at the first non-flag argument, so `belay run
	// prog.belay --events e.jsonl` runs the program WITHOUT the events mapping
	// the command line says it has. The source-taking subcommands refuse the
	// mis-ordering honestly instead of running the mis-read program.
	if sourceCommands[args[0]] {
		if boundary, bad, ok := misplacedFlag(args[1:]); ok {
			fmt.Fprintf(stderr, "belay %s: %s comes after the first source; flags come before the sources\n", args[0], bad)
			fmt.Fprintf(stderr, "  as written, parsing stops at the source and %s is dropped\n", bad)
			fmt.Fprintf(stderr, "  corrected: belay %s %s\n", args[0], reorderFlagsFirst(args[1:], boundary))
			return 2
		}
	}

	switch args[0] {
	case "fmt":
		return runFmt(args[1:], stdin, stdout, stderr)
	case "parse":
		return runParse(args[1:], stdin, stdout, stderr)
	case "check":
		return measuredGate("check", func() int { return runCheck(args[1:], stdin, stdout, stderr) })
	case "proof":
		return measuredGate("proof", func() int { return runProof(args[1:], stdin, stdout, stderr) })
	case "run":
		return runRun(args[1:], stdin, stdout, stderr)
	case "pin":
		return runPin(args[1:], stdin, stdout, stderr)
	case "serve":
		return runServe(args[1:], stdin, stdout, stderr)
	case "test":
		return measuredGate("test", func() int { return runTest(args[1:], stdin, stdout, stderr) })
	case "build":
		return measuredGate("build", func() int { return runBuild(args[1:], stdin, stdout, stderr) })
	case "migrate":
		return runMigrate(args[1:], stdin, stdout, stderr)
	case "new":
		return runNew(args[1:], stdout, stderr)
	case "packs":
		return runPacks(args[1:], stdin, stdout, stderr)
	case "verbs":
		return runVerbs(args[1:], stdout, stderr)
	case "refs":
		return runRefs(args[1:], stdout, stderr)
	case "map":
		return runMap(args[1:], stdout, stderr)
	case "diagnostics":
		return runDiagnostics(args[1:], stdout, stderr)
	case "telemetry":
		return runTelemetry(args[1:], stdout, stderr)
	case "secrets":
		return runSecrets(args[1:], stdin, stdout, stderr)
	case "help", "-h", "--help":
		fmt.Fprint(stdout, usage)
		return 0
	default:
		fmt.Fprintf(stderr, "belay: unknown command %q\n\n", args[0])
		fmt.Fprint(stderr, usage)
		return 2
	}
}

// noSource refuses a source-taking invocation that named no source. The old
// convention — read standard input when no file arguments are given — froze a
// terminal with no prompt: on a TTY the driver waits forever on a reader that
// never delivers, and the operator sees a silent hang. The first public user
// hit that frozen screen twice with `belay run --events X --route Y` and no
// source. Stdin remains a source, but only when named deliberately with `-`;
// the refusal names the verb and the usage shape so the repair is one look
// away, in the same style as the misplaced-flag refusal.
func noSource(verb string, stderr io.Writer) int {
	fmt.Fprintf(stderr, "belay %s: no source file\n", verb)
	fmt.Fprintf(stderr, "usage: belay %s [flags] <source> ...\n", verb)
	fmt.Fprintln(stderr, "  stdin is a source only when named with `-`")
	return 2
}

// sourceCommands are the subcommands whose positional arguments are Belay
// sources. They share one ordering rule — flags come before the sources —
// enforced once here at the dispatch level rather than re-implemented in each
// subcommand's flag setup.
var sourceCommands = map[string]bool{
	"fmt": true, "parse": true, "check": true, "proof": true,
	"run": true, "pin": true, "serve": true, "test": true,
	"build": true, "migrate": true,
}

// misplacedFlag applies the ordering rule to one invocation's arguments (the
// subcommand's arguments, without the subcommand name). It returns the index
// of the first source argument and the first `--`-prefixed token that follows
// it. The boundary rule mirrors Go's flag parser: a non-flag token directly
// after a value-taking flag (one without `=`) may be that flag's value, so it
// does not start the sources; the first non-flag token that cannot be a value
// does. ok is false when no `--` token follows the sources — the common,
// correct shape. Single-dash flags after a source are not flagged: the
// `build ... -o out` form is an accepted convention.
func misplacedFlag(args []string) (boundary int, offender string, ok bool) {
	maybeValue := false // the previous token was a `--`-flag without `=`
	for i, tok := range args {
		if strings.HasPrefix(tok, "-") {
			maybeValue = tok != "--" && !strings.Contains(tok, "=")
			continue
		}
		if maybeValue {
			// tok may be that flag's value; the sources have not started.
			maybeValue = false
			continue
		}
		// tok is the first source argument; what follows is sources and
		// misplaced flags, read exactly as Go's flag parser will read them.
		for _, later := range args[i+1:] {
			if strings.HasPrefix(later, "--") {
				return i, later, true
			}
		}
		return i, "", false
	}
	return -1, "", false
}

// reorderFlagsFirst renders the corrected form of one mis-ordered invocation:
// the `--`-flags that followed the sources move to the front, in order, with
// an immediately following non-flag token kept as their value. It is a hint,
// not a parse — the refusal never runs the program, and a boolean flag
// directly followed by another source renders that source after the flag.
func reorderFlagsFirst(args []string, boundary int) string {
	var front, rest []string
	for i := boundary; i < len(args); i++ {
		tok := args[i]
		if strings.HasPrefix(tok, "--") {
			front = append(front, tok)
			if !strings.Contains(tok, "=") && i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") {
				front = append(front, args[i+1])
				i++
			}
			continue
		}
		rest = append(rest, tok)
	}
	return shellWords(append(front, rest...))
}

// shellWords joins tokens as one command line, quoting a token that contains
// spaces or quotes (a route pattern, a path with a space) the way a shell
// would.
func shellWords(tokens []string) string {
	out := make([]string, len(tokens))
	for i, tok := range tokens {
		if strings.ContainsAny(tok, " \t'\"") {
			out[i] = "'" + strings.ReplaceAll(tok, "'", `'\''`) + "'"
		} else {
			out[i] = tok
		}
	}
	return strings.Join(out, " ")
}

// summary is the one-line JSON success record emitted by parse and check.
type summary struct {
	File        string                `json:"file"`
	Decls       int                   `json:"decls"`
	OK          bool                  `json:"ok"`
	RouteLaw    string                `json:"route_law,omitempty"`
	FieldChecks []check.FieldCheck    `json:"field_checks,omitempty"`
	Claims      []check.ContractClaim `json:"claims,omitempty"`
}

// allFieldChecks collects the required-runtime field-claim checks recorded on
// a file's function summaries. They are INFO items: `belay check` reports them
// without changing the exit code, because the runtime check will enforce them.
func allFieldChecks(res *check.Result) []check.FieldCheck {
	if res == nil || res.Summary == nil {
		return nil
	}
	var out []check.FieldCheck
	for _, fn := range res.Summary.Functions {
		out = append(out, fn.FieldChecks...)
	}
	return out
}

// contractClaims returns the z3-free prover's advisory verdicts. They are INFO
// items: `belay check` reports them without changing the exit code, because the
// proof gate is `belay proof`.
func contractClaims(res *check.Result) []check.ContractClaim {
	if res == nil {
		return nil
	}
	return res.Claims
}

// fieldObligations converts the checker's INFO records into the interpreter's
// runtime-check set. A statically proven claim has no record, so no guard is
// inserted for it in either runtime.
//
// M34: the result is ALWAYS materialized, even when the checker recorded no
// checks. An empty, non-nil set means "the summary is authoritative and this
// program needs no guards", which is exactly what `check` decided. Returning
// nil here made `SetFieldObligations` fall back to checking every claim, so a
// discharged construction diverged between check (green) and run (E_RUNTIME).
func fieldObligations(res *check.Result) []interp.FieldObligation {
	checks := allFieldChecks(res)
	out := make([]interp.FieldObligation, len(checks))
	for i, c := range checks {
		out[i] = interp.FieldObligation{
			Function:     c.Function,
			Construction: c.Construction,
			Field:        c.Field,
			Claim:        c.Claim,
			Line:         c.Line,
			Col:          c.Col,
		}
	}
	return out
}

// projectFieldObligations merges every project file's runtime field-check set.
// An empty, non-nil result means "the project needs no guards", never "check
// every claim".
func projectFieldObligations(p *check.Project) []interp.FieldObligation {
	out := []interp.FieldObligation{}
	if p == nil {
		return out
	}
	for _, f := range p.Files {
		if f.Result != nil {
			out = append(out, fieldObligations(f.Result)...)
		}
	}
	return out
}

// runFmt formats files (or stdin) canonically. With -w the result is written
// back to each named file; otherwise it goes to stdout.
func runFmt(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("fmt", flag.ContinueOnError)
	fs.SetOutput(stderr)
	write := fs.Bool("w", false, "write the formatted result back to each file in place")
	fs.Usage = func() { fmt.Fprint(fs.Output(), "usage: belay fmt [-w] <file>...  (- names stdin)\n") }
	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}

	paths := fs.Args()
	if *write && len(paths) == 0 {
		fmt.Fprintln(stderr, "belay fmt: -w requires at least one file")
		return 2
	}
	if len(paths) == 0 {
		return noSource("fmt", stderr)
	}

	code := 0
	for _, path := range paths {
		if path == "-" {
			// The explicit stdin source: a filter in, a filter out. `-w`
			// cannot rewrite a stream, so it is refused with the same
			// honesty as the migrate door's.
			if *write {
				fmt.Fprintln(stderr, "belay fmt: -w requires a file path, not stdin")
				code = atLeast(code, 2)
				continue
			}
			name, src, err := readInput("-", stdin)
			if err != nil {
				fmt.Fprintf(stderr, "belay fmt: read %s: %v\n", name, err)
				code = atLeast(code, 1)
				continue
			}
			out, err := belayfmt.FormatSource(name, src)
			if err != nil {
				writeDiagnostics(stderr, err)
				code = atLeast(code, 2)
				continue
			}
			if _, err := stdout.Write(out); err != nil {
				fmt.Fprintf(stderr, "belay fmt: write stdout: %v\n", err)
				code = atLeast(code, 1)
			}
			continue
		}
		src, err := os.ReadFile(path)
		if err != nil {
			fmt.Fprintf(stderr, "belay fmt: %v\n", err)
			code = atLeast(code, 1)
			continue
		}
		out, err := belayfmt.FormatSource(path, src)
		if err != nil {
			writeDiagnostics(stderr, err)
			code = atLeast(code, 2)
			continue
		}
		if *write {
			if err := writeFile(path, out); err != nil {
				fmt.Fprintf(stderr, "belay fmt: %v\n", err)
				code = atLeast(code, 1)
			}
			continue
		}
		if _, err := stdout.Write(out); err != nil {
			fmt.Fprintf(stderr, "belay fmt: write stdout: %v\n", err)
			code = atLeast(code, 1)
		}
	}
	return code
}

// runParse parses files (or stdin) and prints a JSON summary per successful
// file. A parse failure is a structured JSON diagnostic on stderr, exit 2.
func runParse(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("parse", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() { fmt.Fprint(fs.Output(), "usage: belay parse <file>...  (- names stdin)\n") }
	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}

	paths := fs.Args()
	if len(paths) == 0 {
		return noSource("parse", stderr)
	}

	enc := json.NewEncoder(stdout)
	enc.SetEscapeHTML(false)
	code := 0
	for _, path := range paths {
		name, src, err := readInput(path, stdin)
		if err != nil {
			fmt.Fprintf(stderr, "belay parse: read %s: %v\n", name, err)
			code = atLeast(code, 1)
			continue
		}
		f, err := syntax.Parse(name, src)
		if err != nil {
			writeDiagnostics(stderr, err)
			code = atLeast(code, 2)
			continue
		}
		if err := enc.Encode(summary{File: name, Decls: len(f.Decls), OK: true}); err != nil {
			fmt.Fprintf(stderr, "belay parse: write summary: %v\n", err)
			code = atLeast(code, 1)
		}
	}
	return code
}

// runCheck parses files (or stdin) as one project, runs declaration-time
// checks, checks every function and route body, resolves cross-file calls, and
// enforces capability requirements at call sites. All structured errors are
// aggregated (E_PARSE, E_COLLISION, E_UNMATCHED_WORD, E_TYPE, E_HOLE,
// E_NO_CAP, E_GET_SAFETY) and written as one JSON array to stderr; any of them
// makes the exit code 2. A file that checks clean prints its JSON summary to
// stdout. Definite call-site requirement violations are also surfaced; unknown
// obligations stay silent here and are reported by `belay proof`.
func runCheck(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("check", flag.ContinueOnError)
	fs.SetOutput(stderr)
	// --foreign is accepted for command-line symmetry with `run` so a driver
	// can share one flag set between checking and running. `check` never
	// executes a foreign, so the mapping has no effect here: linking a binary
	// is a runtime decision, and a missing mapping is an E_FOREIGN at the
	// call site when the program actually runs.
	foreigns := foreignFlag{}
	fs.Var(foreigns, "foreign", "map a declared foreign to its binary: NAME=path (repeatable; accepted for `run` symmetry)")
	world := fs.String("world", "demo", "capability world to check against (M18b); `demo` is the gym profile")
	deployment := fs.String("deployment", defaultDeployment(), "declared data tier: local (trusted consumer, v1) | ci | shared (attested v2 scope); a world declaration is primary and this is an override")
	keyFD := fs.Int("key-fd", defaultKeyFD(), "supervisor signing-key descriptor for an attested tier; -1 means unconfigured")
	keyMount := fs.String("key-mount", defaultKeyMount(), "read-only signing-key mount for an attested tier; empty means unconfigured")
	allowUnaudited := fs.Bool("allow-unaudited-trusted", false, "accept `foreign trusted` without a `.belay-audit` grant (deliberate escape; M22)")
	obligations := fs.Bool("obligations", false, "write obligations.json: every unproven claim as the agent's work list (M33)")
	headline := fs.Bool("headline", false, "print the M42 claim headline: what this program will do, in plain language")
	headlineJSON := fs.Bool("headline-json", false, "print the M42 claim headline as machine-readable JSON")
	diagLog := fs.String("diag-log", "", "append check diagnostics to a local JSONL file: {id, code, surface} (M33; opt-in, local-only)")
	fs.Usage = func() {
		fmt.Fprint(fs.Output(), "usage: belay check [--world NAME] [--deployment local|ci|shared] [--key-fd N] [--key-mount PATH] [--allow-unaudited-trusted] [--foreign NAME=path]... [--obligations] [--headline] [--headline-json] [--diag-log FILE] <source>...  (- names stdin)\n")
	}
	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}

	paths := fs.Args()
	if len(paths) == 0 {
		return noSource("check", stderr)
	}
	sources, rerr := readSources(paths, stdin)
	if rerr != nil {
		fmt.Fprintf(stderr, "belay check: %v\n", rerr)
		return 1
	}

	code := 0
	anchor := ""
	if len(sources) > 0 {
		anchor = sources[0].Name
	}
	// M39/S2: the escape is a selection among human pre-authorized grants, not
	// an authority the command line can create. Resolve the canonical policy
	// from the first source and refuse an un-granted flag with E_POLICY.
	var governed []string
	if *allowUnaudited {
		governed = append(governed, "--allow-unaudited-trusted")
	}
	// TR-5: the world's declared deployment is the PRIMARY tier source; an
	// explicit --deployment/BELAY_DEPLOYMENT is an override, printed loudly on
	// a contradiction.
	flagExplicit := false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "deployment" {
			flagExplicit = true
		}
	})
	choice := chooseTier(*world,
		declaredWorldDeployment(sources, *world),
		*deployment, flagExplicit, strings.TrimSpace(os.Getenv("BELAY_DEPLOYMENT")) != "", stderr)
	// TR-4: resolve the effective tier/key first, so BELAY_GRANTS is verified
	// rather than asserted. An attested tier with no key is E_DEPLOYMENT
	// (exit 2).
	trust, trustOK := resolveDataTier(choice.Tier, *keyFD, *keyMount, stderr)
	if !trustOK {
		return atLeast(code, 2)
	}
	policy := check.ResolvePolicyWithGrants(anchor, grantConfigFor(trust))
	if !enforcePolicy(policy, governed, stderr) {
		// M42: an E_POLICY abort is still a request. When the work list was
		// asked for, write the structured request alongside the diagnostic so
		// the agent has a citable artifact for the human conversation. The
		// exit code stays 2: a request is not a grant.
		if *obligations {
			var reqs []check.Obligation
			for _, flag := range governed {
				if !policy.GrantsFlag(flag) {
					reqs = append(reqs, check.GrantRequestForPolicyFlag(surfaceOf(anchor, 0), flag))
				}
			}
			if err := writeObligations("obligations.json", reqs); err != nil {
				fmt.Fprintf(stderr, "belay check: write obligations.json: %v\n", err)
				code = atLeast(code, 1)
			}
		}
		return atLeast(code, 2)
	}
	// TR-5: print the tier line whenever attestation or grants are in play.
	// The common local, grant-free check stays quiet.
	if trust.Tier.Attested() || len(policy.Tokens) > 0 || strings.TrimSpace(os.Getenv(check.GrantEnvVar)) != "" {
		fmt.Fprintln(stderr, dataTierLine(choice, trust))
	}
	for _, line := range policySessionTTLLines(policy) {
		fmt.Fprintln(stderr, line)
	}
	if line := authTTLDeprecationLine(); line != "" {
		fmt.Fprintln(stderr, line)
	}
	project := gateProject(sources, *world, check.ProjectOptions{
		AuditAnchor:           anchor,
		AllowUnauditedTrusted: *allowUnaudited,
		GrantTokens:           policy.Tokens,
	})
	for _, line := range unusedGrantLines(project, policy, governed) {
		fmt.Fprintln(stderr, line)
	}

	if errs := project.AllErrors(); len(errs) > 0 {
		// A single parse failure keeps the pre-project shape (one JSON
		// object); everything else aggregates as a JSON array. This keeps
		// `belay check` stable for callers that decode a lone E_PARSE.
		if len(project.Files) == 1 && project.Files[0].AST == nil && len(errs) == 1 {
			writeDiagnostics(stderr, errs[0])
		} else {
			writeDiagnostics(stderr, errs)
		}
		code = atLeast(code, 2)
	}

	enc := json.NewEncoder(stdout)
	enc.SetEscapeHTML(false)
	wantHeadline := *headline || *headlineJSON
	var obligationsOut []check.Obligation
	for _, pf := range project.Files {
		obligationsOut = append(obligationsOut, check.ObligationsForFile(pf.Name, pf.Result)...)
		if len(pf.Errors) > 0 || wantHeadline {
			continue
		}
		if err := enc.Encode(summary{File: pf.Name, Decls: pf.Decls, OK: true, RouteLaw: project.RouteLaw, FieldChecks: allFieldChecks(pf.Result), Claims: contractClaims(pf.Result)}); err != nil {
			fmt.Fprintf(stderr, "belay check: write summary: %v\n", err)
			code = atLeast(code, 1)
		}
	}
	// M42: authority needs are part of the work list. They are derived from
	// the program's own declarations (world roots, fs use, trusted foreigns)
	// and the human policy, never from agent prose. A grant request never
	// changes the exit code; it is a request, not a verdict.
	obligationsOut = append(obligationsOut, check.GrantRequests(project, policy)...)

	// M42 batch 2: the claim headline is the consent surface. `check` has no
	// --fs-real, so the tier is derived from the world and the policy; `run`
	// passes its actual selection.
	if wantHeadline {
		h := check.HeadlineForProject(project, policy, false)
		if *headline {
			for _, line := range check.RenderHeadline(h) {
				fmt.Fprintln(stdout, line)
			}
		}
		if *headlineJSON {
			hj := json.NewEncoder(stdout)
			hj.SetEscapeHTML(false)
			hj.SetIndent("", "  ")
			if err := hj.Encode(h); err != nil {
				fmt.Fprintf(stderr, "belay check: write headline: %v\n", err)
				code = atLeast(code, 1)
			}
		}
	}

	// M33: the obligations list is a first-class named artifact, derived from
	// the same claims and FieldChecks the summary already carries. Writing it
	// never changes the gate's exit code (it is a work list, not a verdict);
	// only an I/O failure does.
	if *obligations {
		if err := writeObligations("obligations.json", obligationsOut); err != nil {
			fmt.Fprintf(stderr, "belay check: write obligations.json: %v\n", err)
			code = atLeast(code, 1)
		}
	}

	// M33: the local diagnostic log is opt-in and append-only. It records the
	// stable ID, code, and surface of every diagnostic; it never records the
	// agent's next action or whether the agent recovered. That half of the
	// telemetry contract belongs to the loop, on its own machine, under its own
	// choice.
	if *diagLog != "" {
		if err := appendDiagLog(*diagLog, project); err != nil {
			fmt.Fprintf(stderr, "belay check: write diag log %s: %v\n", *diagLog, err)
			code = atLeast(code, 1)
		}
	}
	return code
}

// obligationFile is the obligations.json document. The array is always present
// (an empty list, never null) so an agent can consume the shape unconditionally.
type obligationFile struct {
	Obligations []check.Obligation `json:"obligations"`
}

// writeObligations writes the obligations document atomically enough for a
// work-list consumer: a full rewrite to a fixed path, with a stable key order.
func writeObligations(path string, obligations []check.Obligation) error {
	if obligations == nil {
		obligations = []check.Obligation{}
	}
	var buf strings.Builder
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(obligationFile{Obligations: obligations}); err != nil {
		return err
	}
	return writeFile(path, []byte(buf.String()))
}

// diagLogRecord is one line of the optional local diagnostic log (M33): the
// stable diagnostic ID, the code (for grouping), and the surface (where to
// look). It is deliberately this small. The loop appends its own fields — the
// next action and whether the agent recovered without re-asking — on its side;
// the compiler never invents or records those.
type diagLogRecord struct {
	ID      string        `json:"id"`
	Code    belayerr.Code `json:"code"`
	Surface string        `json:"surface"`
}

// appendDiagLog appends one JSONL record per check diagnostic. The log is
// local-only and opt-in: nothing is transmitted, and no command writes it
// unless --diag-log names a file. IDs are the same ones the stderr stream
// carries, so a log line joins its diagnostic without parsing prose.
func appendDiagLog(path string, project *check.Project) error {
	all := project.AllErrors()
	if len(all) == 0 {
		return nil
	}
	belayerr.AssignIDs(all)
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	enc := json.NewEncoder(f)
	enc.SetEscapeHTML(false)
	i := 0
	for _, pf := range project.Files {
		for range pf.Errors {
			if i >= len(all) {
				break
			}
			e := all[i]
			if err := enc.Encode(diagLogRecord{
				ID:      e.ID,
				Code:    e.Code,
				Surface: surfaceOf(pf.Name, e.Line),
			}); err != nil {
				return err
			}
			i++
		}
	}
	return nil
}

// surfaceOf renders a diagnostic's file:line for the diagnostic log.
func surfaceOf(file string, line int) string {
	if line <= 0 {
		return file
	}
	return fmt.Sprintf("%s:%d", file, line)
}

// runProof parses files (or stdin) as one project, generates verification
// conditions for contracts, same-file and cross-file call requirements, and
// central laws, and decides each with z3. Proven claims and vacuous laws are
// one-line records on stdout; a cross-file section renders the resolved call
// sites. Violations emit E_COUNTEREXAMPLE and unknowns emit E_UNKNOWN as
// structured JSON on stderr. Exit codes are 0 (all proven, or vacuous with
// --allow-vacuous), 2 (any violation), and 3 (any unknown or vacuous law, with
// no violation). A vacuous law is true by lack of subjects, not a proof, so it
// is not silent success (M26; Kimi #2 / DeepSeek wave-1 #8).
func runProof(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("proof", flag.ContinueOnError)
	fs.SetOutput(stderr)
	timeout := fs.Duration("timeout", 5*time.Second, "per-claim solver timeout")
	verdict := fs.String("verdict", "", "path to a kernel spec; its SHA-256 is recorded and checked (M43)")
	bitblast := fs.Bool("bitblast", true, "retry nonlinear/div UNKNOWNs over BV64 (slow; the deliberate proof gate)")
	allowVacuous := fs.Bool("allow-vacuous", false, "treat a vacuous law as success (default: vacuous is not proved, exit 3)")
	allowUnaudited := fs.Bool("allow-unaudited-trusted", false, "accept `foreign trusted` without a `.belay-audit` grant (deliberate escape; M22)")
	deployment := fs.String("deployment", defaultDeployment(), "declared data tier: local (trusted consumer, v1) | ci | shared (attested v2 scope); a world declaration is primary and this is an override")
	keyFD := fs.Int("key-fd", defaultKeyFD(), "supervisor signing-key descriptor for an attested tier; -1 means unconfigured")
	keyMount := fs.String("key-mount", defaultKeyMount(), "read-only signing-key mount for an attested tier; empty means unconfigured")
	fs.Usage = func() {
		fmt.Fprint(fs.Output(), "usage: belay proof [--timeout 5s] [--verdict path] [--bitblast=true|false] [--allow-vacuous] [--allow-unaudited-trusted] [--deployment local|ci|shared] [--key-fd N] [--key-mount PATH] <source>...  (- names stdin)\n")
	}
	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	if *timeout <= 0 {
		fmt.Fprintln(stderr, "belay proof: --timeout must be positive")
		return 2
	}

	paths := fs.Args()
	if len(paths) == 0 {
		return noSource("proof", stderr)
	}
	sources, rerr := readSources(paths, stdin)
	if rerr != nil {
		fmt.Fprintf(stderr, "belay proof: %v\n", rerr)
		return 1
	}
	code := 0
	if len(sources) == 0 {
		return code
	}

	// M39/S2: `--allow-unaudited-trusted` is refused unless the human-owned
	// `.belay-policy` pre-authorized it. The policy resolves upward from the
	// first source, exactly as `.belay-audit` does.
	var governed []string
	if *allowUnaudited {
		governed = append(governed, "--allow-unaudited-trusted")
	}
	// TR-5: the world's declared deployment is the PRIMARY tier source. Proof
	// is world-independent, so the first declared deployment world supplies the
	// tier; an explicit --deployment/BELAY_DEPLOYMENT overrides it loudly.
	flagExplicit := false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "deployment" {
			flagExplicit = true
		}
	})
	declWorld, declTier := declaredDeploymentAny(sources)
	choice := chooseTier(declWorld, declTier, *deployment, flagExplicit,
		strings.TrimSpace(os.Getenv("BELAY_DEPLOYMENT")) != "", stderr)
	// TR-4: resolve the effective tier/key first, so BELAY_GRANTS is verified
	// rather than asserted. An attested tier with no key is E_DEPLOYMENT
	// (exit 2).
	trust, trustOK := resolveDataTier(choice.Tier, *keyFD, *keyMount, stderr)
	if !trustOK {
		return mergeProofCode(code, 2)
	}
	policy := check.ResolvePolicyWithGrants(sources[0].Name, grantConfigFor(trust))
	if !enforcePolicy(policy, governed, stderr) {
		return mergeProofCode(code, 2)
	}
	if trust.Tier.Attested() || len(policy.Tokens) > 0 || strings.TrimSpace(os.Getenv(check.GrantEnvVar)) != "" {
		fmt.Fprintln(stderr, dataTierLine(choice, trust))
	}
	project := check.LoadProjectInWorldWithOptions(sources, "demo", check.ProjectOptions{
		AuditAnchor:           sources[0].Name,
		AllowUnauditedTrusted: *allowUnaudited,
		GrantTokens:           policy.Tokens,
	})
	if errs := project.AllErrors(); len(errs) > 0 {
		writeDiagnostics(stderr, errs)
		return mergeProofCode(code, 2)
	}

	if *verdict != "" {
		// M43/S2: the kernel spec is a trust input, so trust binds to its
		// content. Record its SHA-256 beside it and refuse a spec whose bytes
		// changed since the last record: the proof was reviewed against the old
		// bytes, and a silent re-pin would carry that review to unreviewed
		// content. The preamble line names the path and hash on every proof.
		drift, hash, err := recordVerdictHash(*verdict)
		if err != nil {
			fmt.Fprintf(stderr, "belay proof: record kernel spec %s: %v\n", *verdict, err)
			return mergeProofCode(code, 1)
		}
		if drift != nil {
			writeDiagnostics(stderr, drift)
			return mergeProofCode(code, 2)
		}
		if _, err := fmt.Fprintf(stdout, "verdict: kernel spec %s sha256 %s\n", *verdict, hash); err != nil {
			fmt.Fprintf(stderr, "belay proof: write stdout: %v\n", err)
			return mergeProofCode(code, 1)
		}
	}

	solver := check.NewZ3(*timeout)
	res := project.Prove(solver, check.ProofOptions{Verdict: *verdict, Bitblast: *bitblast})
	for _, c := range res.Claims {
		if c.Verdict.Kind == check.VerdictProven {
			fmt.Fprintln(stdout, check.RenderClaim(c))
		}
	}
	for _, c := range res.Claims {
		if c.Verdict.Kind == check.VerdictDeprecated || c.Verdict.Kind == check.VerdictAuditVerified {
			fmt.Fprintln(stdout, check.RenderClaim(c))
		}
	}
	for _, law := range res.Laws {
		if law.Vacuous {
			fmt.Fprintf(stdout, "VACUOUS   law %s: %s\n", law.Name, law.Reason)
		}
	}

	if len(res.CrossFile) > 0 {
		fmt.Fprintln(stdout, "cross-file obligations:")
		for i, c := range res.CrossFile {
			if i < len(res.CrossFileCalls) {
				fmt.Fprintf(stdout, "  %-9s %s\n", c.Verdict.Kind.String(), check.RenderProjectCall(res.CrossFileCalls[i]))
			} else {
				fmt.Fprintf(stdout, "  %-9s %s\n", c.Verdict.Kind.String(), c.Claim)
			}
		}
	}

	var errs belayerr.List
	if !solver.Available() && res.TotalClaims() > 0 {
		errs = append(errs, belayerr.Unknown(1, 1, "proof",
			"z3 not found on PATH; install z3 to run the proof gate"))
	} else {
		for _, c := range res.Claims {
			if c.Verdict.Kind == check.VerdictProven {
				continue
			}
			// Pass 10 F1: advisory verdicts (Deprecated, AuditVerified) carry no
			// diagnostic — Err() returns nil — and their rows are already on
			// stdout. Appending nil printed a literal `[null]` on stderr.
			if e := c.Err(); e != nil {
				errs = append(errs, e)
			}
		}
	}
	if len(errs) > 0 {
		writeDiagnostics(stderr, errs)
	}
	fmt.Fprintf(stdout, "proof: %d proven, %d unknown, %d violated, %d vacuous\n",
		res.Proven, res.Unknown, res.Violated, res.Vacuous)
	if res.TotalClaims() == 0 {
		// M39/P2: an empty selection is recorded explicitly instead of leaving
		// the zero counts to imply it. This is not a failure (there was nothing
		// to prove) and not a synthetic pass: the record says exactly what
		// happened. It mirrors `belay test`'s `unsampleable` honesty.
		fmt.Fprintln(stdout, "proof: nothing considered (no contract claims or laws in the input)")
	}

	switch {
	case res.Violated > 0:
		code = mergeProofCode(code, 2)
	case res.Unknown > 0 || (!solver.Available() && res.TotalClaims() > 0) || (res.Vacuous > 0 && !*allowVacuous):
		// A vacuous law has no function subject: it is not a proof of the
		// claim, so it joins the UNKNOWN family unless explicitly allowed.
		code = mergeProofCode(code, 3)
	}
	return code
}

// verdictRecordSuffix names the sidecar that remembers the SHA-256 last
// recorded for a kernel spec. It sits beside the spec so the record travels
// with the human-reviewed artifact rather than with a caller's working
// directory.
const verdictRecordSuffix = ".belay-sha256"

// verdictRecordPath returns the sidecar path for a kernel spec.
func verdictRecordPath(spec string) string { return spec + verdictRecordSuffix }

// recordVerdictHash reads spec, hashes its bytes, and records that hash beside
// it (M43/S2). A previous record with different content yields an
// E_VERDICT_DRIFT diagnostic and no write: the drift must be re-reviewed, never
// silently re-pinned. A missing or matching record is (re)written with the
// current hash, so the same bytes always proceed. It returns the hash on
// success.
func recordVerdictHash(spec string) (*belayerr.Err, string, error) {
	data, err := os.ReadFile(spec)
	if err != nil {
		return nil, "", err
	}
	sum := sha256.Sum256(data)
	hash := hex.EncodeToString(sum[:])
	record := verdictRecordPath(spec)
	if prev, err := os.ReadFile(record); err == nil {
		recorded := strings.ToLower(strings.TrimSpace(string(prev)))
		if recorded != hash {
			return belayerr.VerdictDrift(1, 1, spec, recorded, hash), hash, nil
		}
	} else if !os.IsNotExist(err) {
		return nil, "", err
	}
	if err := writeFile(record, []byte(hash+"\n")); err != nil {
		return nil, "", err
	}
	return nil, hash, nil
}

// mergeProofCode combines exit codes with the proof gate's precedence:
// a violation (2) outranks unknown (3), which outranks success (0); an I/O
// failure (1) is kept only when nothing more specific occurred.
func mergeProofCode(a, b int) int {
	rank := func(c int) int {
		switch c {
		case 2:
			return 3
		case 3:
			return 2
		case 1:
			return 1
		default:
			return 0
		}
	}
	if rank(b) > rank(a) {
		return b
	}
	return a
}

// readSources reads the door's positional arguments into one project source
// list. A `-` argument reads stdin as a single anonymous source, named on the
// command line on purpose; an empty argument list returns no sources — the
// verbs refuse a missing source loudly rather than fall through to an
// indefinite stdin wait (see noSource). A directory expands to its immediately
// contained `*.belay` files in sorted order; nested directories are not
// followed — a project is an explicit list, not a directory walk that guesses
// a closure.
func readSources(paths []string, stdin io.Reader) ([]check.Source, error) {
	var sources []check.Source
	for _, path := range paths {
		expanded, err := expandSourcePath(path)
		if err != nil {
			return nil, err
		}
		for _, p := range expanded {
			name, src, rerr := readInput(p, stdin)
			if rerr != nil {
				return nil, fmt.Errorf("read %s: %v", name, rerr)
			}
			sources = append(sources, check.Source{Name: name, Src: src})
		}
	}
	return sources, nil
}

// expandSourcePath expands one `<source>` argument. A `.belay` file (or the
// explicit `-` stdin name) passes through; a directory becomes its contained
// `*.belay` files sorted by name. An empty directory is an explicit error
// rather than a silently empty program.
func expandSourcePath(path string) ([]string, error) {
	if path == "" || path == "-" {
		return []string{"-"}, nil
	}
	info, err := os.Stat(path)
	if err != nil || !info.IsDir() {
		return []string{path}, nil
	}
	entries, err := os.ReadDir(path)
	if err != nil {
		return nil, fmt.Errorf("read directory %s: %v", path, err)
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".belay") {
			continue
		}
		out = append(out, filepath.Join(path, e.Name()))
	}
	sort.Strings(out)
	if len(out) == 0 {
		return nil, fmt.Errorf("directory %s contains no .belay files", path)
	}
	return out, nil
}

// readInput returns a display name and bytes for path, or reads stdin when
// path is `-` (the explicit stdin name; the verbs never pass the empty path
// anymore — a missing source is refused, not silently read). Keeping `-` and
// the legacy empty path on one branch keeps the stdin and file flows one code
// path.
func readInput(path string, stdin io.Reader) (string, []byte, error) {
	if path == "" || path == "-" {
		src, err := io.ReadAll(stdin)
		return "<stdin>", src, err
	}
	src, err := os.ReadFile(path)
	return path, src, err
}

// writeFile rewrites path with data, preserving its existing permission bits
// when the file already exists.
func writeFile(path string, data []byte) error {
	perm := os.FileMode(0o644)
	if info, err := os.Stat(path); err == nil {
		perm = info.Mode().Perm()
	}
	return os.WriteFile(path, data, perm)
}

// writeDiagnostics emits a structured diagnostic as one line of JSON. Values
// that are not structured fall back to their plain error text.
func writeDiagnostics(w io.Writer, err error) {
	switch e := err.(type) {
	case *belayerr.Err:
		writeJSON(w, e)
	case belayerr.List:
		writeJSON(w, e)
	case *belayerr.List:
		writeJSON(w, e)
	default:
		fmt.Fprintln(w, err)
	}
}

func writeJSON(w io.Writer, v any) {
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		fmt.Fprintf(w, "belay: encode diagnostic: %v\n", err)
	}
}

// atLeast returns the larger of a and b, used to combine exit codes so a
// program error (2) outranks an I/O error (1).
func atLeast(a, b int) int {
	if a > b {
		return a
	}
	return b
}
