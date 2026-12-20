package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"github.com/belay-lang/belay/backend"
	"github.com/belay-lang/belay/check"
	belayerr "github.com/belay-lang/belay/errors"
	"github.com/belay-lang/belay/interp"
	"github.com/belay-lang/belay/syntax"
)

// foreignEnvFlag collects repeatable `--foreign-env KEY=VALUE` pairs. A value
// is baked into the trusted declaration table so the compiled harness forwards
// exactly the allowlist `belay run --foreign-env` would read from its own
// environment. The sandboxed tier never receives these variables.
type foreignEnvFlag map[string]string

func (f foreignEnvFlag) String() string {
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

func (f foreignEnvFlag) Set(s string) error {
	name, value, ok := strings.Cut(s, "=")
	if !ok || name == "" {
		return fmt.Errorf("want KEY=VALUE, got %q", s)
	}
	f[name] = value
	return nil
}

// secretsDeclaringWorld scans the consumer sources for a `world` declaration
// that names at least one secret (SE-1), returning the first one in source
// order with its position. A source that does not parse is skipped: the gate
// reports the real parse diagnostics, and this refusal must never mask one.
// The decl-site table supplies the keyword position, aligned by declaration
// order exactly as construct's own world indexing aligns it.
func secretsDeclaringWorld(sources []check.Source) (name string, secrets []string, line, col int, ok bool) {
	for _, src := range sources {
		ast, perr := syntax.Parse(src.Name, src.Src)
		if perr != nil || ast == nil {
			continue
		}
		sites := syntax.DeclSites(src.Src)
		for i, d := range ast.Decls {
			w, isWorld := d.(*syntax.WorldDecl)
			if !isWorld || len(w.Secrets) == 0 {
				continue
			}
			names := make([]string, 0, len(w.Secrets))
			for _, s := range w.Secrets {
				names = append(names, s.Name)
			}
			line, col = 1, 1
			if i < len(sites) {
				line, col = sites[i].Line, sites[i].Col
			}
			return w.Name, names, line, col, true
		}
	}
	return "", nil, 0, 0, false
}

// runBuild parses, checks, lowers to C, and compiles the program to a native
// binary with the system C compiler. The check pipeline is identical to
// `belay run`: a program that would not run must not build.
//
// Exit codes follow the driver's split: 0 success, 1 I/O or environment
// failure (no C compiler), 2 a program error (parse/check, E_HOLE, E_BUILD for
// out-of-fragment programs, build-door refusals such as a secrets-declaring
// program, or a failing compiler). Compiler stderr is attached to E_BUILD as a
// hint, so a backend bug is diagnosable from JSON.
func runBuild(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("build", flag.ContinueOnError)
	fs.SetOutput(stderr)
	seed := fs.Int64("seed", 1, "gym seed baked into the binary: same seed as `belay run --seed` gives identical output")
	out := fs.String("o", "", "output binary path (default: the input file's basename without extension)")
	foreigns := foreignFlag{}
	fs.Var(foreigns, "foreign", "map a declared foreign to its binary: NAME=path (repeatable)")
	noEnforce := fs.Bool("no-enforce", false, "skip OS isolation for sandboxed foreigns in the compiled harness (degraded mode)")
	foreignTimeout := fs.Duration("foreign-timeout", interp.DefaultForeignTimeout, "per-call foreign timeout baked into the compiled binary")
	foreignEnv := foreignEnvFlag{}
	fs.Var(foreignEnv, "foreign-env", "forward KEY=VALUE to TRUSTED foreigns in the compiled harness (repeatable; the value is baked into the binary)")
	events := fs.String("events", "", "JSONL event trace baked into the compiled loop main: one {variant,fields} object per line (Shutdown is appended when absent)")
	fs.Usage = func() {
		fmt.Fprint(fs.Output(), "usage: belay build [--seed N] [--events FILE] [--foreign NAME=path]... [--foreign-timeout 5s] [--foreign-env KEY=VALUE]... [--no-enforce] <source> ... -o out  (- names stdin)\n")
	}
	if err := fs.Parse(reorderBuildArgs(args)); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	if *foreignTimeout <= 0 {
		fmt.Fprintln(stderr, "belay build: --foreign-timeout must be positive")
		return 2
	}
	paths := fs.Args()
	if len(paths) == 0 {
		return noSource("build", stderr)
	}
	sources, rerr := readSources(paths, stdin)
	if rerr != nil {
		fmt.Fprintf(stderr, "belay build: %v\n", rerr)
		return 1
	}
	path := ""
	if len(paths) > 0 {
		path = paths[0]
	}

	// SE-2b (the pass-13 dissent's build-door suspicion, resolved as an
	// accidental refusal): the build tier has no secrets resolution. The
	// compiled binary carries no secrets store behind it — the fail-closed
	// `belay secrets` unlock exists only on the run and serve doors — so a
	// secrets-declaring program can never be built honestly. Without this
	// pre-gate refusal such a program dies in the gate below by accident: as
	// E_SECRET_UNDECLARED with a misleading "declare the secret" hint when the
	// gate's world declares no matching secret, or as an unrelated diagnostic
	// whenever the fragment gate's fixed world selects differently. The
	// refusal IS the honest limit, naming the actual boundary. `--world` is
	// deliberately NOT wired into build: the build tier's fragment boundary
	// stands (the gate stays on its fixed world), and widening the door would
	// widen the tier past what the binary can carry. The scan reads the
	// consumer sources' own world declarations — pack sources cannot declare
	// worlds (E_WORLD_DECLARED_IN_PACK), so the consumer files are the whole
	// secrets-declaring surface.
	if wname, snames, line, col, ok := secretsDeclaringWorld(sources); ok {
		writeDiagnostics(stderr, belayerr.Build(line, col,
			fmt.Sprintf("world `%s` declares secrets: secrets-declaring programs are run/serve-door only — the build tier has no secrets resolution", wname),
			"declared secrets: "+strings.Join(snames, ", "),
			"the compiled binary has no secrets store behind it: no `belay secrets` unlock exists below the build door",
			"run the program with `belay run` or deploy it with `belay serve` — those doors resolve secrets through the fail-closed unlock",
			"or remove the world's `secrets` list if the program genuinely needs no secrets"))
		return 2
	}

	// M40/F4: build is the fourth door of the one gate (M30). A program that
	// `check`, `run`, or `test` rejects must not become a native binary here:
	// runBuild consumes gateProject — the same obligation surface — so call
	// and spawn requirements, M34 discharge, GET-route write safety, and
	// E_NO_CAP are enforced before lowering.
	//
	// C1-2b: a compiled program can now CALL a declared foreign through the
	// out-of-process harness, so build no longer compiles a declaration it
	// cannot execute. It still does not carry a data claim — there is no scope
	// to resolve and no BELAY_GRANTS to load — but the binary does carry the
	// declaration table the auditor reviewed. --foreign bakes the resolved
	// executable path, project.AuditBinaryPins() bakes the human's executable
	// digest, and the runtime enforces that pin before exec. A `foreign
	// trusted` seam therefore needs the same `.belay-audit` grant here that it
	// needs at `run`; build no longer accepts an unaudited trusted seam,
	// because the compiled call can reach it. The world-deployment validation
	// still runs through gateProject.
	project := gateProject(sources, "demo", check.ProjectOptions{
		AuditAnchor: path,
	})
	if errs := project.AllErrors(); len(errs) > 0 {
		writeDiagnostics(stderr, errs)
		return 2
	}
	// IT5-2b-iii: `run` executes a runloop and CS-2-ii makes build lower one:
	// the loop main carries the arm table, the init wrapper, and the baked
	// trace. The one-loop rule and the trace itself are applied below, before
	// lowering, so a program with an undefined interleaving or an unreadable
	// trace never produces a binary.

	// CS-2-ii: a runloop program's entry is its loop, not a `main` fn. Load
	// the resolved program once to apply v1's one-loop rule and to read the
	// trace; the emitter loads the same construct again for lowering.
	var loopEvents []interp.RawLoopEvent
	if project.Program != nil {
		prog, lerr := interp.LoadProgram(project.Program)
		if lerr != nil {
			writeDiagnostics(stderr, lerr)
			return 2
		}
		if len(prog.Runloops) > 1 {
			names := make([]string, len(prog.Runloops))
			for i, rl := range prog.Runloops {
				names[i] = "`" + rl.Name + "`"
			}
			writeDiagnostics(stderr, belayerr.Build(1, 1,
				fmt.Sprintf("the program declares %d runloops; v1 builds one loop per program", len(prog.Runloops)),
				"declared runloops: "+strings.Join(names, ", "),
				"split them into separate programs; a program's entry is its one runloop",
				"the compiled binary replays one deterministic trace against one loop"))
			return 2
		}
		if len(prog.Runloops) == 1 {
			rl := prog.Runloops[0]
			if *events != "" {
				ev, eerr := readRunloopEvents(*events, rl)
				if eerr != nil {
					writeDiagnostics(stderr, eerr)
					return 2
				}
				loopEvents = ev
			} else if rl.Decl != nil && rl.Decl.Pin != "" {
				// TP-3: a pinned loop default-bakes the committed record. CS-2-ii
				// proved the compiled replay is byte-identical to the
				// interpreter's, so the record is a valid bake input and no
				// --events is needed. An explicit --events still wins: it is the
				// author's chosen trace, and the run door compares it.
				baseDir := "."
				if len(sources) > 0 {
					baseDir = filepath.Dir(sources[0].Name)
				}
				recordPath := filepath.Join(baseDir, filepath.FromSlash(rl.Decl.Pin))
				ev, eerr := readPinRecordEvents(recordPath, rl)
				if eerr != nil {
					writeDiagnostics(stderr, eerr)
					return 2
				}
				loopEvents = ev
			}
		} else if *events != "" {
			writeDiagnostics(stderr, belayerr.Build(1, 1,
				"--events "+*events+": the program declares no runloop",
				"a trace is replayed against one declared runloop; this program has no consumer for it",
				"omit --events for a plain program"))
			return 2
		}
	}

	// C1-2b: a mapping for an undeclared foreign is a typo, not a plan. Reject
	// it before lowering, exactly as `belay run` does.
	for _, name := range sortedKeys(foreigns) {
		if _, ok := project.Program.Foreign[name]; !ok {
			fmt.Fprintf(stderr, "belay build: --foreign %s: no foreign declaration named %q\n", name, name)
			return 2
		}
	}

	// C1-2b: resolve every mapping now, at build time. The harness runs each
	// foreign from a fresh scratch cwd, so a path with a separator is made
	// absolute and stat'ed here; a bare name is looked up on PATH. The result
	// is baked into the declaration table, together with the audit pin the
	// human wrote in `.belay-audit`. A nil config is byte-for-byte the old
	// emitter: a program with no foreign declarations emits no tables, no
	// preamble, and no argv-taking main.
	var foreignConfig *backend.ForeignConfig
	if project.Program != nil && len(project.Program.Foreign) > 0 {
		pins := project.AuditBinaryPins()
		specs := make(map[string]backend.ForeignSpec, len(foreigns))
		for _, name := range sortedKeys(foreigns) {
			binary, rerr := resolveBuildForeignBinary(foreigns[name])
			if rerr != nil {
				fmt.Fprintf(stderr, "belay build: --foreign %s: %v\n", name, rerr)
				return 2
			}
			specs[name] = backend.ForeignSpec{
				Name:           name,
				Binary:         binary,
				ExpectedSHA256: strings.ToLower(pins[name]),
			}
		}
		foreignConfig = &backend.ForeignConfig{
			Specs:   specs,
			Enforce: !*noEnforce,
			Timeout: *foreignTimeout,
			Env:     map[string]string(foreignEnv),
		}
	}

	cSource, berr := backend.EmitProgramWithForeignsAndEvents(project.Program, *seed, projectFieldObligations(project), projectInstantiations(project), foreignConfig, loopEvents)
	if berr != nil {
		writeDiagnostics(stderr, berr)
		return 2
	}

	outPath := *out
	if outPath == "" {
		outPath = defaultBinaryName(path)
		if path == "" && len(sources) > 0 {
			outPath = defaultBinaryName(sources[0].Name)
		}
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

// projectInstantiations merges the checker's per-file generic instantiations
// into one project-wide monomorphization plan. Every recorded call site is
// kept: the backend needs each (caller, line, col) to rewrite that call to its
// concrete C function, while it deduplicates the emitted copies by
// (Function, TypeArgs) itself. Deduplicating here would silently drop a call
// site in a second file that shares a combination with the first.
func projectInstantiations(p *check.Project) []backend.Instantiation {
	if p == nil {
		return nil
	}
	var out []backend.Instantiation
	for _, f := range p.Files {
		if f.Result == nil {
			continue
		}
		out = append(out, backendInstantiations(f.Result)...)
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

// resolveBuildForeignBinary turns a `--foreign NAME=path` value into the
// executable path baked into the compiled declaration table. A bare name is
// looked up on PATH; a path is made absolute and stat'ed because the harness
// runs the foreign from a fresh scratch working directory. This mirrors
// interp.resolveForeignBinary at the build door, so a mapping that `belay run`
// would reject is rejected before a binary exists.
func resolveBuildForeignBinary(bin string) (string, error) {
	if strings.ContainsRune(bin, os.PathSeparator) {
		abs, err := filepath.Abs(bin)
		if err != nil {
			return "", fmt.Errorf("resolve %q: %w", bin, err)
		}
		info, err := os.Stat(abs)
		if err != nil {
			return "", fmt.Errorf("foreign binary %q: %w", bin, err)
		}
		if info.IsDir() {
			return "", fmt.Errorf("foreign binary %q is a directory", bin)
		}
		return abs, nil
	}
	path, err := exec.LookPath(bin)
	if err != nil {
		return "", fmt.Errorf("foreign binary %q not found on PATH: %w", bin, err)
	}
	return path, nil
}

// reorderBuildArgs moves flags in front of positional arguments. Go's flag
// package stops parsing at the first non-flag, but `belay build FILE -o out`
// is the documented form, so the driver accepts flags in either position.
func reorderBuildArgs(args []string) []string {
	// Flags that take a separate value must consume the following argument
	// even when it does not start with "-" (a foreign path or an env value).
	takesValue := func(a string) bool {
		switch a {
		case "-o", "--seed", "-seed",
			"--foreign", "-foreign",
			"--foreign-timeout", "-foreign-timeout",
			"--foreign-env", "-foreign-env",
			"--events", "-events":
			return true
		}
		return false
	}
	hasInlineValue := func(a string) bool {
		for _, prefix := range []string{
			"-o=", "--seed=", "-seed=",
			"--foreign=", "-foreign=",
			"--foreign-timeout=", "-foreign-timeout=",
			"--foreign-env=", "-foreign-env=",
			"--events=", "-events=",
		} {
			if strings.HasPrefix(a, prefix) {
				return true
			}
		}
		return false
	}
	var flags, positional []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case takesValue(a):
			flags = append(flags, a)
			if i+1 < len(args) {
				i++
				flags = append(flags, args[i])
			}
		case hasInlineValue(a):
			flags = append(flags, a)
		case strings.HasPrefix(a, "-") && a != "-":
			flags = append(flags, a)
		default:
			positional = append(positional, a)
		}
	}
	return append(flags, positional...)
}
