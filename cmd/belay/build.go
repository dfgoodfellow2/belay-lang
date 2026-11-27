package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/belay-lang/belay/backend"
	"github.com/belay-lang/belay/check"
	belayerr "github.com/belay-lang/belay/errors"
	"github.com/belay-lang/belay/syntax"
)

// runBuild parses, checks, lowers to C, and compiles the program to a native
// binary with the system C compiler. The check pipeline is identical to
// `belay run`: a program that would not run must not build.
//
// Exit codes follow the driver's split: 0 success, 1 I/O or environment
// failure (no C compiler), 2 a program error (parse/check, E_HOLE, E_BUILD for
// foreigns or a failing compiler). Compiler stderr is attached to E_BUILD as a
// hint, so a backend bug is diagnosable from JSON.
func runBuild(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("build", flag.ContinueOnError)
	fs.SetOutput(stderr)
	seed := fs.Int64("seed", 1, "gym seed baked into the binary: same seed as `belay run --seed` gives identical output")
	out := fs.String("o", "", "output binary path (default: the input file's basename without extension)")
	fs.Usage = func() {
		fmt.Fprint(fs.Output(), "usage: belay build [--seed N] [file] -o out\n")
	}
	if err := fs.Parse(reorderBuildArgs(args)); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	paths := fs.Args()
	if len(paths) > 1 {
		fmt.Fprintln(stderr, "belay build: expected at most one file")
		return 2
	}
	path := ""
	if len(paths) == 1 {
		path = paths[0]
	}

	name, src, err := readInput(path, stdin)
	if err != nil {
		fmt.Fprintf(stderr, "belay build: read %s: %v\n", name, err)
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
	foreignNames := make(map[string]bool)
	for _, d := range f.Decls {
		if fd, ok := d.(*syntax.ForeignDecl); ok {
			foreignNames[fd.Name] = true
		}
	}
	// The C backend takes no foreigns at all (E_BUILD below), so the audit
	// trust gate is moot for build: accept any trust tier here and let the
	// backend's foreign refusal be the single, honest diagnostic. This keeps
	// build from emitting an audit hint advertising a flag it does not accept
	// (M30).
	res := check.CheckWithOptions(src, f, check.CheckOptions{
		Foreigns:              foreignNames,
		AllowUnauditedTrusted: true,
	})
	errs = append(errs, res.Errors...)
	if len(errs) > 0 {
		writeDiagnostics(stderr, errs)
		return 2
	}

	cSource, berr := backend.EmitWithInstantiations(src, f, *seed, fieldObligations(res), backendInstantiations(res))
	if berr != nil {
		writeDiagnostics(stderr, berr)
		return 2
	}

	outPath := *out
	if outPath == "" {
		outPath = defaultBinaryName(path)
	}
	if err := backend.Build(cSource, outPath); err != nil {
		if errors.Is(err, backend.ErrNoCC) {
			fmt.Fprintf(stderr, "belay build: %v\n", err)
			return 1
		}
		writeDiagnostics(stderr, err)
		return 2
	}
	return 0
}

// backendInstantiations converts the checker's recorded generic instantiations
// into the backend's monomorphization plan (M20). The two types are mirrors so
// the backend does not import the checker.
func backendInstantiations(res *check.Result) []backend.Instantiation {
	if res == nil || len(res.Instantiations) == 0 {
		return nil
	}
	out := make([]backend.Instantiation, len(res.Instantiations))
	for i, in := range res.Instantiations {
		out[i] = backend.Instantiation{
			Function: in.Function,
			Caller:   in.Caller,
			Line:     in.Line,
			Col:      in.Col,
			TypeArgs: append([]string(nil), in.TypeArgs...),
		}
	}
	return out
}

// defaultBinaryName derives an output name from the input path, mirroring a
// compiler's default: the basename without its final extension.
func defaultBinaryName(path string) string {
	if path == "" {
		return "a.out"
	}
	base := filepath.Base(path)
	if ext := filepath.Ext(base); ext != "" {
		base = strings.TrimSuffix(base, ext)
	}
	if base == "" || base == "." || base == ".." {
		return "a.out"
	}
	return base
}

// reorderBuildArgs moves flags in front of positional arguments. Go's flag
// package stops parsing at the first non-flag, but `belay build FILE -o out`
// is the documented form, so the driver accepts flags in either position.
func reorderBuildArgs(args []string) []string {
	var flags, positional []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "-o" || a == "--seed" || a == "-seed":
			flags = append(flags, a)
			if i+1 < len(args) {
				i++
				flags = append(flags, args[i])
			}
		case strings.HasPrefix(a, "-o=") || strings.HasPrefix(a, "--seed=") || strings.HasPrefix(a, "-seed="):
			flags = append(flags, a)
		case strings.HasPrefix(a, "-") && a != "-":
			flags = append(flags, a)
		default:
			positional = append(positional, a)
		}
	}
	return append(flags, positional...)
}
