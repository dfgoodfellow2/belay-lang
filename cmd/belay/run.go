package main

import (
	"flag"
	"fmt"
	"io"

	"github.com/belay-lang/belay/check"
	belayerr "github.com/belay-lang/belay/errors"
	"github.com/belay-lang/belay/interp"
	"github.com/belay-lang/belay/syntax"
)

// runRun parses, checks, and interprets one file in the gym (the demo
// capability profile). Parse and check failures exit 2, exactly as `belay
// check`; runtime failures (E_FUEL, a runtime E_HOLE, E_FOREIGN, E_NO_MAIN, or
// E_RUNTIME) exit 4, so a driver can tell "the program is wrong" from "the
// program stopped". Proof obligations are not re-run here: the M3 gate remains
// a separate step, and running a program should not depend on z3.
func runRun(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("run", flag.ContinueOnError)
	fs.SetOutput(stderr)
	seed := fs.Int64("seed", 1, "gym seed: the same seed produces the same ScratchDb rows and random stream")
	fuel := fs.Int("fuel", interp.DefaultFuel, "maximum evaluation steps before E_FUEL")
	fs.Usage = func() {
		fmt.Fprint(fs.Output(), "usage: belay run [--seed N] [--fuel N] [file]\n")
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
	paths := fs.Args()
	if len(paths) > 1 {
		fmt.Fprintln(stderr, "belay run: expected at most one file")
		return 2
	}

	path := ""
	if len(paths) == 1 {
		path = paths[0]
	}
	name, src, err := readInput(path, stdin)
	if err != nil {
		fmt.Fprintf(stderr, "belay run: read %s: %v\n", name, err)
		return 1
	}

	f, perr := syntax.Parse(name, src)
	if perr != nil {
		writeDiagnostics(stderr, perr)
		return 2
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
	if len(errs) > 0 {
		writeDiagnostics(stderr, errs)
		return 2
	}

	prog, lerr := interp.Load(src, f)
	if lerr != nil {
		writeDiagnostics(stderr, lerr)
		return 2
	}

	gym := interp.NewGym(*seed, stdout)
	in := interp.New(prog, gym, interp.Options{Fuel: *fuel})
	value, rerr := in.RunEntry()
	if rerr != nil {
		writeDiagnostics(stderr, rerr)
		return 4
	}
	if _, err := fmt.Fprintln(stdout, interp.Render(value)); err != nil {
		fmt.Fprintf(stderr, "belay run: write stdout: %v\n", err)
		return 1
	}
	return 0
}
