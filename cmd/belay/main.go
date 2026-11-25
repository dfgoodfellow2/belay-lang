// Command belay is the Belay compiler driver.
//
// M1 wires the syntax, fmt, and errors libraries into three subcommands:
//
//	belay fmt [-w] [file ...]   canonical formatting (stdin when no files)
//	belay parse [file ...]      parse and print a JSON summary per file
//	belay check [file ...]      parse plus declaration-time checks
//
// Parse and collision diagnostics are written as structured JSON to stderr so
// an agent can consume them directly. The exit codes are 0 for success, 1 for
// I/O failures, and 2 for program errors (parse errors, name collisions, or
// bad usage).
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"

	belayerr "github.com/belay-lang/belay/errors"
	belayfmt "github.com/belay-lang/belay/fmt"
	"github.com/belay-lang/belay/syntax"
)

const usage = `belay — the Belay language compiler (M1)

Usage:
  belay <command> [flags] [file ...]

Commands:
  fmt [-w] [file ...]   format Belay source canonically (stdin when no files)
  parse [file ...]      parse and print a JSON summary per file
  check [file ...]      parse plus declaration-time checks

With no file arguments each command reads standard input. ` + "`fmt -w`" + `
rewrites the named files in place; it requires at least one file. Parse and
check diagnostics are written as structured JSON to standard error.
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

// runCheck parses files (or stdin) and runs the M1 declaration-time checks.
// M1 checks route-name collisions; type checking begins at M2. Errors from all
// files are aggregated; any program error makes the exit code 2.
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
		if collisions := syntax.CheckRoutes(src, f); len(collisions) > 0 {
			writeDiagnostics(stderr, collisions)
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
