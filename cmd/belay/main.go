// Command belay is the Belay compiler driver.
//
// M3.5 wires the syntax, fmt, errors, check, proof, and interpreter libraries
// into five subcommands:
//
//	belay fmt [-w] [file ...]   canonical formatting (stdin when no files)
//	belay parse [file ...]      parse and print a JSON summary per file
//	belay check [file ...]      parse, declaration checks, and body checking
//	belay proof [flags] [file ...]  generate VCs and decide them with z3
//	belay run [--seed N] [--fuel N] [file]  execute in the gym
//
// Parse, name, type, hole, proof, registry, and runtime diagnostics are
// written as structured JSON to stderr so an agent can consume them directly.
// The exit codes are 0 for success, 1 for I/O failures, 2 for program errors
// (parse errors, name collisions, type mismatches, unknown symbols, typed
// holes, or a violated claim with a counterexample), 3 for a proof the M3 gate
// cannot decide, and 4 for a runtime failure in the gym (E_FUEL, a runtime
// E_HOLE, E_FOREIGN, E_NO_MAIN, or E_RUNTIME). Unknown is not a proof: exit 3
// is deliberately distinct from exit 2. A stopped program is not a wrong
// program: exit 4 is deliberately distinct from exit 2.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/belay-lang/belay/check"
	belayerr "github.com/belay-lang/belay/errors"
	belayfmt "github.com/belay-lang/belay/fmt"
	"github.com/belay-lang/belay/syntax"
)

const usage = `belay — the Belay language compiler (M3.5)

Usage:
  belay <command> [flags] [file ...]

Commands:
  fmt [-w] [file ...]   format Belay source canonically (stdin when no files)
  parse [file ...]      parse and print a JSON summary per file
  check [file ...]      parse, declaration checks, body checking, and
                        single-file call-requirement violations
  proof [flags] [file ...]  generate verification conditions and decide them
                        with z3
  run [--seed N] [--fuel N] [file]
                        parse, check, then execute in the gym (the demo
                        capability profile: virtual fs, seeded ScratchDb,
                        logical clock, seeded random, print, audit; no net)

With no file arguments each command reads standard input. ` + "`fmt -w`" + `
rewrites the named files in place; it requires at least one file. Diagnostics
are written as structured JSON to standard error. Exit 2 means a program error
(including a claim violated with a counterexample); among those, E_HOLE means
the program is incomplete. Exit 3 means the proof gate could not decide a
claim; unknown is never reported as proven. Exit 4 means the program stopped
at run time (E_FUEL, a runtime E_HOLE, E_FOREIGN, E_NO_MAIN, or E_RUNTIME).
`

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

// run dispatches one CLI invocation. It is the whole driver, parameterized on
// its streams so tests exercise the real wiring rather than a shim.
func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, usage)
		return 2
	}

	switch args[0] {
	case "fmt":
		return runFmt(args[1:], stdin, stdout, stderr)
	case "parse":
		return runParse(args[1:], stdin, stdout, stderr)
	case "check":
		return runCheck(args[1:], stdin, stdout, stderr)
	case "proof":
		return runProof(args[1:], stdin, stdout, stderr)
	case "run":
		return runRun(args[1:], stdin, stdout, stderr)
	case "help", "-h", "--help":
		fmt.Fprint(stdout, usage)
		return 0
	default:
		fmt.Fprintf(stderr, "belay: unknown command %q\n\n", args[0])
		fmt.Fprint(stderr, usage)
		return 2
	}
}

// summary is the one-line JSON success record emitted by parse and check.
type summary struct {
	File  string `json:"file"`
	Decls int    `json:"decls"`
	OK    bool   `json:"ok"`
}

// runFmt formats files (or stdin) canonically. With -w the result is written
// back to each named file; otherwise it goes to stdout.
func runFmt(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("fmt", flag.ContinueOnError)
	fs.SetOutput(stderr)
	write := fs.Bool("w", false, "write the formatted result back to each file in place")
	fs.Usage = func() { fmt.Fprint(fs.Output(), "usage: belay fmt [-w] [file ...]\n") }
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
		name, src, err := readInput("", stdin)
		if err != nil {
			fmt.Fprintf(stderr, "belay fmt: read %s: %v\n", name, err)
			return 1
		}
		out, err := belayfmt.FormatSource(name, src)
		if err != nil {
			writeDiagnostics(stderr, err)
			return 2
		}
		if _, err := stdout.Write(out); err != nil {
			fmt.Fprintf(stderr, "belay fmt: write stdout: %v\n", err)
			return 1
		}
		return 0
	}

	code := 0
	for _, path := range paths {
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
	fs.Usage = func() { fmt.Fprint(fs.Output(), "usage: belay parse [file ...]\n") }
	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}

	paths := fs.Args()
	if len(paths) == 0 {
		paths = []string{""}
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

// runCheck parses files (or stdin), runs declaration-time checks, and checks
// every function and route body. All structured errors for one file are
// aggregated (E_PARSE, E_COLLISION, E_UNMATCHED_WORD, E_TYPE, E_HOLE) and
// written as one JSON array to stderr; any of them makes the exit code 2. A
// file that checks clean prints its JSON summary to stdout.
func runCheck(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("check", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() { fmt.Fprint(fs.Output(), "usage: belay check [file ...]\n") }
	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}

	paths := fs.Args()
	if len(paths) == 0 {
		paths = []string{""}
	}

	enc := json.NewEncoder(stdout)
	enc.SetEscapeHTML(false)
	code := 0
	for _, path := range paths {
		name, src, err := readInput(path, stdin)
		if err != nil {
			fmt.Fprintf(stderr, "belay check: read %s: %v\n", name, err)
			code = atLeast(code, 1)
			continue
		}
		f, err := syntax.Parse(name, src)
		if err != nil {
			writeDiagnostics(stderr, err)
			code = atLeast(code, 2)
			continue
		}
		var errs belayerr.List
		if collisions := syntax.CheckRoutes(src, f); len(collisions) > 0 {
			errs = append(errs, collisions...)
		}
		if registry := syntax.CheckRegistry(src, f); len(registry) > 0 {
			errs = append(errs, registry...)
		}
		res := check.Check(src, f)
		errs = append(errs, res.Errors...)
		// Single-file call requirements are consumed from the M2 summary.
		// Only a definite violation is a check error here: an obligation the
		// solver cannot decide is reported by `belay proof` as unknown, not
		// silently treated as proven.
		if len(errs) == 0 {
			for _, c := range check.ProveCalls(src, f, res.Summary, check.NewZ3(2*time.Second)) {
				if c.Verdict.Kind == check.VerdictViolated {
					errs = append(errs, c.Err())
				}
			}
		}
		if len(errs) > 0 {
			writeDiagnostics(stderr, errs)
			code = atLeast(code, 2)
			continue
		}
		if err := enc.Encode(summary{File: name, Decls: len(f.Decls), OK: true}); err != nil {
			fmt.Fprintf(stderr, "belay check: write summary: %v\n", err)
			code = atLeast(code, 1)
		}
	}
	return code
}

// runProof parses files (or stdin), generates verification conditions for
// contracts, same-file call requirements, and central laws, and decides each
// with z3. Proven claims and vacuous laws are one-line records on stdout.
// Violations emit E_COUNTEREXAMPLE and unknowns emit E_UNKNOWN as structured
// JSON on stderr. Exit codes are 0 (all proven or vacuous), 2 (any violation),
// and 3 (any unknown, with no violation).
func runProof(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("proof", flag.ContinueOnError)
	fs.SetOutput(stderr)
	timeout := fs.Duration("timeout", 5*time.Second, "per-claim solver timeout")
	verdict := fs.String("verdict", "", "path to a kernel spec (reserved; M3 records it but does not consume it)")
	fs.Usage = func() {
		fmt.Fprint(fs.Output(), "usage: belay proof [--timeout 5s] [--verdict path] [file ...]\n")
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
		paths = []string{""}
	}

	code := 0
	for _, path := range paths {
		name, src, err := readInput(path, stdin)
		if err != nil {
			fmt.Fprintf(stderr, "belay proof: read %s: %v\n", name, err)
			code = mergeProofCode(code, 1)
			continue
		}
		f, err := syntax.Parse(name, src)
		if err != nil {
			writeDiagnostics(stderr, err)
			code = mergeProofCode(code, 2)
			continue
		}
		var declErrs belayerr.List
		if collisions := syntax.CheckRoutes(src, f); len(collisions) > 0 {
			declErrs = append(declErrs, collisions...)
		}
		if registry := syntax.CheckRegistry(src, f); len(registry) > 0 {
			declErrs = append(declErrs, registry...)
		}
		if len(declErrs) > 0 {
			writeDiagnostics(stderr, declErrs)
			code = mergeProofCode(code, 2)
			continue
		}
		if *verdict != "" {
			// Reserved kernel path: the plumbing exists from the start, but
			// M3 does not consume the spec's contents.
			if _, err := os.ReadFile(*verdict); err != nil {
				fmt.Fprintf(stderr, "belay proof: read kernel spec %s: %v\n", *verdict, err)
				code = mergeProofCode(code, 1)
				continue
			}
		}

		solver := check.NewZ3(*timeout)
		res := check.Prove(src, f, solver, check.ProofOptions{Verdict: *verdict})
		for _, c := range res.Claims {
			if c.Verdict.Kind == check.VerdictProven {
				fmt.Fprintln(stdout, check.RenderClaim(c))
			}
		}
		for _, law := range res.Laws {
			if law.Vacuous {
				fmt.Fprintf(stdout, "VACUOUS   law %s: %s\n", law.Name, law.Reason)
			}
		}

		var errs belayerr.List
		if !solver.Available() && res.TotalClaims() > 0 {
			errs = append(errs, belayerr.Unknown(1, 1, "proof",
				"z3 not found on PATH; install z3 to run the proof gate"))
		} else {
			for _, c := range res.Claims {
				if c.Verdict.Kind != check.VerdictProven {
					errs = append(errs, c.Err())
				}
			}
		}
		if len(errs) > 0 {
			writeDiagnostics(stderr, errs)
		}
		fmt.Fprintf(stdout, "proof: %d proven, %d unknown, %d violated, %d vacuous\n",
			res.Proven, res.Unknown, res.Violated, res.Vacuous)

		switch {
		case res.Violated > 0:
			code = mergeProofCode(code, 2)
		case res.Unknown > 0 || (!solver.Available() && res.TotalClaims() > 0):
			code = mergeProofCode(code, 3)
		}
	}
	return code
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

// readInput returns a display name and bytes for path, or reads stdin when
// path is empty. The empty-path convention keeps the stdin and file flows one
// code path.
func readInput(path string, stdin io.Reader) (string, []byte, error) {
	if path == "" {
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
