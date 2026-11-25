// Command belay is the Belay compiler driver.
//
// M1 ships the library packages (syntax, fmt, errors). The subcommands exist
// and dispatch, but print "not implemented" and exit 2 until their milestone
// lands: fmt (this milestone's library, wired next), check (M2+), parse (M1
// library, wired next).
package main

import (
	"fmt"
	"io"
	"os"
)

const usage = `belay — the Belay language compiler (M1 scaffold)

Usage:
  belay <command>

Commands:
  fmt     format Belay source canonically
  check   check contracts and bodies
  parse   parse a file and emit structured diagnostics

The M1 scaffold implements the syntax, fmt, and errors libraries. The
subcommands exit 2 until they are wired to those libraries.
`

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, usage)
		return 2
	}

	switch args[0] {
	case "fmt", "check", "parse":
		fmt.Fprintf(stderr, "belay: %s: not implemented (M1 scaffold)\n", args[0])
		return 2
	case "help", "-h", "--help":
		fmt.Fprint(stdout, usage)
		return 0
	default:
		fmt.Fprintf(stderr, "belay: unknown command %q\n\n", args[0])
		fmt.Fprint(stderr, usage)
		return 2
	}
}
