// Package backend lowers the checked Belay body fragment to C.
//
// M5b is deliberately small: one C function per Belay `fn`, capability
// parameters become runtime capability handles, and every value is a bel_val
// (see runtime/belay_rt.h). The lowering preserves the interpreter's
// evaluation order and fuel accounting exactly, so a compiled binary and
// `belay run` produce byte-identical output for the same seed.
//
// The fragment is `let` bindings, discarded call/`if` statements, an implicit
// return, and expressions built from symbols, literals, atoms, field
// selections, calls, parentheses, `+ - *`, `++`, comparisons,
// `and or implies`, unary `-`, and `if`/`else`. Operators lower to runtime
// helpers whose
// semantics mirror interp.evalBin (operands strict and left to right, 64-bit
// wrapping arithmetic); an `if` lowers to a C `if` statement that assigns an
// outer temporary, so only the taken branch is evaluated and charged.
//
// Foreigns and identity now lower. An entry Principal is minted by the runtime
// binder (bel_rt_principal_bind), exactly the identity the interpreter supplies.
// With a ForeignConfig, every declaration emits a static bel_foreign_decl and a
// CALLED foreign lowers to the sandboxed harness (bel_rt_foreign_call); without
// one (Emit and the golden adapters) a called foreign keeps the honest
// bel_rt_foreign_pending boundary rather than forging a reply. Channels, tasks,
// and declared-root fs worlds are later links in the same chain; their refusals
// name that position. The C backend does not emit routes as entry points (the
// interpreter runs them: RUN-1 `--route`, RUN-2 `serve`, RUN-4 real data);
// `Emit` emits functions.
package backend

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/belay-lang/belay/construct"
	belayerr "github.com/belay-lang/belay/errors"
	"github.com/belay-lang/belay/interp"
	"github.com/belay-lang/belay/syntax"
)

// Emit translates one parsed file into one C translation unit. src must be the
// source that produced f: function bodies are re-parsed from it at their real
// positions, exactly as the interpreter does.
//
// Emit rejects typed holes with E_HOLE and foreign declarations with E_BUILD.
// The caller is expected to have run the normal check pipeline first; Emit
// still refuses incomplete or out-of-fragment programs on its own so the
// backend API cannot silently emit something that does not mean what it says.
func Emit(src []byte, f *syntax.File, seed int64) (string, error) {
	return emit(src, f, seed, nil, false, nil)
}

// EmitWithObligations is Emit plus the checker's required runtime field-claim
// checks. A construction or update site emits a guard exactly when its
// (function, type, field, line, col) is in obs; a statically proven claim has no
// entry, so no runtime check is inserted. Emit passes the unknown summary
// (check every claim).
func EmitWithObligations(src []byte, f *syntax.File, seed int64, obs []interp.FieldObligation) (string, error) {
	return emit(src, f, seed, obs, true, nil)
}

// Instantiation is one used type combination of a generic function (M20). The
// checker records these at call sites; the emitter generates exactly one C
// function per distinct (Function, TypeArgs) pair. This is the C model: no
// runtime tables, no boxing — a concrete function per combination, and nothing
// for a combination the program never uses.
//
// It is a backend-local mirror of check.Instantiation so the backend does not
// depend on the checker package; cmd/belay/build.go converts between them.
type Instantiation struct {
	Function string
	Caller   string
	Line     int
	Col      int
	TypeArgs []string
}

// EmitWithInstantiations is EmitWithObligations plus the checker's recorded
// generic-call instantiations. Each distinct (Function, TypeArgs) combination is
// emitted as a monomorphized C function (`fn_sort__Int`), and the matching call
// site is rewritten to it. A generic function with no recorded combination emits
// nothing.
func EmitWithInstantiations(src []byte, f *syntax.File, seed int64, obs []interp.FieldObligation, insts []Instantiation) (string, error) {
	return emit(src, f, seed, obs, true, insts)
}

// EmitProgram translates a neutral resolved project into one C translation
// unit. src-derived adapters (Emit/EmitWithObligations/EmitWithInstantiations)
// call it with a one-source construct; the build door calls it with the same
// construct the checker consumed, so the emitted program and the checked
// program are one resolved program.
func EmitProgram(cp *construct.Program, seed int64, obs []interp.FieldObligation, insts []Instantiation) (string, error) {
	return emitConstruct(cp, seed, obs, true, insts, nil, nil)
}

func emit(src []byte, f *syntax.File, seed int64, obs []interp.FieldObligation, summaryKnown bool, insts []Instantiation) (string, error) {
	name := "test.belay"
	if f != nil && f.Module != nil {
		name = f.Module.Name + ".belay"
	}
	return emitConstruct(construct.Construct([]construct.Source{{Name: name, Src: src}}, "demo"), seed, obs, summaryKnown, insts, nil, nil)
}

// emitConstruct lowers one resolved program. events is the runloop trace the
// build door read from --events; it is baked into the loop main as typed
// payload locals. A non-runloop program ignores it (the door never supplies one
// for such a program).
func emitConstruct(cp *construct.Program, seed int64, obs []interp.FieldObligation, summaryKnown bool, insts []Instantiation, fc *ForeignConfig, events []interp.RawLoopEvent) (string, error) {
	prog, lerr := interp.LoadProgram(cp)
	if lerr != nil {
		return "", lerr
	}
	netConfig := map[string]netCapConfig{}
	for _, pf := range cp.Files {
		if pf.AST == nil {
			continue
		}
		for _, d := range pf.AST.Decls {
			if c, ok := d.(*syntax.CapabilityDecl); ok && c.MaxResponseBytes > 0 {
				netConfig[c.Name] = netCapConfig{maxBytes: c.MaxResponseBytes, connectMS: c.ConnectTimeoutMS, totalMS: c.TotalTimeoutMS}
			}
		}
	}

	for _, pf := range cp.Files {
		f := pf.AST
		if f == nil {
			continue
		}
		// M27: channels are a later chain link. The C backend has no channel
		// runtime, and emitting C with different semantics (or a stub) would
		// break the differential contract. Refuse the program before any
		// lowering, naming the chain position rather than a bare "not yet".
		if where, ok := channelUse(f); ok {
			return "", belayerr.Build(1, 1,
				"channels are a later chain link (the C tier does not implement them yet)",
				"the compiled tier lands in chain order: identity, then the subprocess harness (C1-2), then channels and tasks",
				"channel use: "+where,
				"refusing to emit C whose channel semantics would differ from `belay run`",
				"run the program with `belay run`, or remove the channel use")
		}

		// M28a: the task scheduler is a later chain link too, for the same
		// reason. The deterministic model (the seeded pick, the pump, the
		// rendezvous) has no C counterpart, so C for a spawn program would mean
		// something else.
		if where, ok := spawnUse(f); ok {
			return "", belayerr.Build(1, 1,
				"tasks are a later chain link (the C tier does not implement them yet)",
				"the compiled tier lands in chain order: identity, then the subprocess harness (C1-2), then channels and tasks",
				"task use: "+where,
				"refusing to emit C whose concurrency semantics would differ from `belay run`",
				"run the program with `belay run`, or remove the task use")
		}

		// NET-1d: the net capability's compiled transport is the `go.net`
		// foreign (NET-2). The kernel contract (host scope, caps, timeouts) is
		// check/run-green today; emitting C without the transport would make the
		// compiled tier disagree with the interpreter, so refuse it loudly at
		// build time rather than fail at run time.
		if where, ok := netUse(f); ok {
			// NET-2c: the guard lifts ONLY under an audited go.net mapping (the
			// build door refuses an unaudited trusted seam and only maps a
			// declared foreign). With the mapping, the dispatch lowers to the
			// harness (netCall); without it, the compiled tier would disagree
			// with the interpreter, so refuse.
			mapped := fc != nil
			if mapped {
				_, mapped = fc.Specs["go.net"]
			}
			if !mapped {
				return "", belayerr.Build(1, 1,
					"the net capability requires the go.net foreign (NET-2); the compiled tier does not lower net yet",
					"the kernel net contract (the host scope, the caps, the timeouts, the scripted gym) is check/run-green today",
					"map the audited foreign: `--foreign go.net=<path>` with a `.belay-audit` grant",
					"net use: "+where,
					"refusing to emit C whose net behavior would differ from `belay run`",
					"run the program with `belay run`, or map the go.net foreign")
			}
		}

		// M28b: declared-root real-fs worlds are a later chain link. The C
		// runtime's fs is not confined to declared roots (it is the M22-era
		// unconfined fs), so emitting C for a world that promises root
		// confinement would silently widen the program's authority. The point is
		// not the child's cwd: confining a child is not confining the program.
		if where, ok := fsRootUse(f); ok {
			return "", belayerr.Build(1, 1,
				"real-fs worlds are a later chain link: confining a child is not confining the program",
				"the C backend does not confine fs I/O to declared roots",
				"world use: "+where+" (declares `fs_root`)",
				"refusing to emit C whose filesystem authority would differ from `belay run`",
				"run the program with `belay run --fs-real`, or remove the fs_root declaration")
		}
	}

	for _, fn := range prog.Order {
		if h := findHole(fn.Body); h != nil {
			return "", belayerr.Hole(h.Line, h.Col, "", "the C backend body", nil)
		}
	}

	// v1 builds one loop per program: two declarations have no defined
	// interleaving, so the honest refusal names every loop instead of picking
	// one. This is the same rule the interpreter's run door enforces; the
	// compiled binary replays one deterministic trace against one loop.
	if len(prog.Runloops) > 1 {
		names := make([]string, len(prog.Runloops))
		for i, rl := range prog.Runloops {
			names[i] = "`" + rl.Name + "`"
		}
		return "", belayerr.Build(1, 1,
			"the program declares "+strconv.Itoa(len(prog.Runloops))+" runloops; v1 builds one loop per program",
			"declared runloops: "+strings.Join(names, ", "),
			"split them into separate programs; a program's entry is its one runloop",
			"the compiled binary replays one deterministic trace against one loop")
	}

	// C3-3b-ii: a program that declares routes is served, not run. The route
	// plan is derived BEFORE entry resolution because a route-only program has
	// no `main` fn and no loop: asking prog.Entry() would refuse it with
	// E_NO_MAIN (the very refusal this increment lifts). The plan is the same
	// table the interpreter dispatches over (Program.Routes), so the C table and
	// the checked routes are one inventory.
	serveRoutes := len(prog.Routes) > 0
	routeOnly := serveRoutes && prog.Fns["main"] == nil && len(prog.Runloops) == 0
	// C3-4d: a runloop program that ALSO declares routes gets one combined main
	// with two modes (--serve = live loop + route serving; otherwise the baked
	// replay). A runloop-only program keeps the loop main, and a route-only
	// program keeps the serve main.
	combined := serveRoutes && len(prog.Runloops) == 1
	var rpPlan *routePlan
	if serveRoutes {
		rp, rerr := deriveRoutePlan(prog)
		if rerr != nil {
			return "", rerr
		}
		rpPlan = rp
	}

	// A runloop program's entry is its loop, not a `main` fn. Resolving
	// prog.Entry() here would demand a function such a program does not have
	// (E_NO_MAIN), so the entry binding is derived only for a plain program.
	// The loop lowering below owns the main instead. A route-only program has
	// the same shape: the socket is its entry, and emitting the serve main
	// below owns it.
	var entry *interp.Func
	var caps []capParam
	if len(prog.Runloops) == 0 && !routeOnly {
		e, eerr := prog.Entry()
		if eerr != nil {
			return "", eerr
		}
		if len(e.TypeParams) > 0 {
			return "", belayerr.Build(e.Line, e.Col,
				"the entry point cannot be generic",
				"a monomorphized function needs a concrete instantiation, and the entry has none",
				"make `main` a monomorphic fn that calls the generic helper",
				"or run the program with `belay run`")
		}
		entry = e
		caps = make([]capParam, len(entry.Params))
		for i, p := range entry.Params {
			// C1-1b: identity lowers. The entry binder mints the Principal the
			// annotation declares, through the runtime's monotonic mint — the same
			// value the interpreter binds. The role/write split comes from the SAME
			// exported accessors the interpreter uses, so the two tiers cannot drift.
			if role, isPrincipal := interp.PrincipalRole(p.Type); isPrincipal {
				caps[i] = capParam{
					principal: true,
					role:      role,
					write:     interp.PrincipalWrite(p.Type),
					label:     typeLabel(p.Type),
				}
				continue
			}
			kind, ok := prog.CapabilityKind(p.Type)
			if !ok {
				return "", belayerr.Build(entry.Line, entry.Col,
					fmt.Sprintf("cannot build `%s`: parameter `%s` has type `%s`",
						entry.Name, p.Name, typeLabel(p.Type)),
					"the gym can bind capability and Principal parameters only",
					"declare the entry point with capability parameters, or run the program with `belay run`")
			}
			if kind == "chan" {
				return "", belayerr.Build(entry.Line, entry.Col,
					"channels are a later chain link (the C tier does not implement them yet)",
					fmt.Sprintf("entry parameter `%s` binds the channel capability `%s`", p.Name, typeLabel(p.Type)),
					"the compiled tier lands in chain order: identity, then the subprocess harness (C1-2), then channels and tasks",
					"run the program with `belay run`")
			}
			if kind == "spawn" {
				return "", belayerr.Build(entry.Line, entry.Col,
					"tasks are a later chain link (the C tier does not implement them yet)",
					fmt.Sprintf("entry parameter `%s` binds the task capability `%s`", p.Name, typeLabel(p.Type)),
					"the compiled tier lands in chain order: identity, then the subprocess harness (C1-2), then channels and tasks",
					"run the program with `belay run`")
			}
			caps[i] = capParam{kind: kind, label: interp.CapabilityLabel(p.Type)}
		}
	}

	mono, copies := planMonomorphization(prog, insts)

	// C2-2: one whole-program fixpoint, consumed by every body. The emitter and
	// the analyzer walk the SAME AST, so a summary's drop site is the exact
	// occurrence emitted here.
	summaries := summarizeRC(prog)

	routeFns := routeBodyFns(rpPlan)
	wrappers := collectNamespaces(append(append([]*interp.Func(nil), prog.Order...), routeFns...))
	checks := make(map[string]bool, len(obs))
	for _, o := range obs {
		checks[obligationKey(o.Function, o.Construction, o.Field, o.Line, o.Col)] = true
	}
	var checkSet map[string]bool
	if summaryKnown {
		checkSet = checks
	}

	var b strings.Builder
	b.WriteString("/* Generated by `belay build` (M5b). Do not edit. */\n")
	fmt.Fprintf(&b, "/* seed: %d */\n", seed)
	b.WriteString("#include \"belay_rt.h\"\n")

	// C1-2b: a compiled program carrying foreigns dispatches the hidden
	// filesystem sandbox before bel_gym_init, and its main therefore needs
	// argv. strcmp is the only libc call the generated unit adds. With no
	// foreign config the prelude is byte-identical to the pre-C1-2 output.
	//
	// C3-3b-ii: a route-only program's main parses `--port` (atoi/strcmp) and
	// prints the listening address, so it needs <string.h> and <stdlib.h>.
	// Neither include is emitted for a plain program, so every golden C file
	// stays byte-identical.
	var foreignDecls map[string]string
	needString := fc != nil || routeOnly || combined
	needStdlib := routeOnly || combined
	if needString {
		b.WriteString("#include <string.h>\n")
	}
	if needStdlib {
		b.WriteString("#include <stdlib.h>\n")
	}
	b.WriteString("\n")

	if fc != nil {
		foreignDecls = emitForeignTables(&b, prog, fc)
	}

	// Forward declarations: same-file calls may be mutually recursive. A
	// generic fn declares one C function per used combination; an unused
	// generic fn declares nothing.
	for _, fn := range prog.Order {
		if len(fn.TypeParams) > 0 {
			for _, c := range copies[fn.Name] {
				fmt.Fprintf(&b, "static bel_val %s(bel_gym *g, int line, int col%s);\n",
					c.cname, paramDecls(len(fn.Params)))
			}
			continue
		}
		fmt.Fprintf(&b, "static bel_val %s(bel_gym *g, int line, int col%s);\n",
			fnCName(fn.Name), paramDecls(len(fn.Params)))
	}
	// C3-3b-ii: every route body is a same-file fn the dispatch wrapper calls,
	// so it is forward-declared beside the ordinary fns.
	if rpPlan != nil {
		for _, re := range rpPlan.routes {
			fmt.Fprintf(&b, "static bel_val %s(bel_gym *g, int line, int col%s);\n",
				re.bodyCName, paramDecls(len(re.route.Fn.Params)))
		}
	}
	if (len(prog.Order) > 0 || (rpPlan != nil && len(rpPlan.routes) > 0)) && len(wrappers) > 0 {
		b.WriteString("\n")
	}
	for _, ns := range wrappers {
		fmt.Fprintf(&b, "static bel_val %s(bel_gym *g, int line, int col, bel_val *args, int nargs);\n",
			ns.cname)
	}
	b.WriteString("\n")

	for _, fn := range prog.Order {
		if len(fn.TypeParams) > 0 {
			for _, c := range copies[fn.Name] {
				if err := emitFn(&b, prog, fn, c.cname, mono, checkSet, foreignDecls, netConfig, summaries); err != nil {
					return "", err
				}
			}
			continue
		}
		if err := emitFn(&b, prog, fn, fnCName(fn.Name), mono, checkSet, foreignDecls, netConfig, summaries); err != nil {
			return "", err
		}
	}

	// C3-3b-ii: the route bodies. Each is a normal emitted fn (same call-entry
	// tick, fuel, and depth as the interpreter's `invoke`); the wrapper below
	// forwards the dispatcher-bound parameters positionally.
	if rpPlan != nil {
		for _, re := range rpPlan.routes {
			if err := emitFn(&b, prog, re.route.Fn, re.bodyCName, mono, checkSet, foreignDecls, netConfig, summaries); err != nil {
				return "", err
			}
		}
	}

	for _, ns := range wrappers {
		fmt.Fprintf(&b, "static bel_val %s(bel_gym *g, int line, int col, bel_val *args, int nargs) {\n",
			ns.cname)
		b.WriteString("  (void)args;\n  (void)nargs;\n")
		fmt.Fprintf(&b, "  return bel_rt_type_namespace(g, %s, %s, line, col);\n",
			cString(ns.head), cString(ns.method))
		b.WriteString("}\n\n")
	}

	// C3-3b-ii: the dispatch wrappers and the table name the emitted bodies, so
	// they follow the bodies and precede the entry the program actually gets.
	if rpPlan != nil {
		emitRouteWrappersAndTable(&b, rpPlan)
	}

	// A runloop program's main is the lowering's: the arm table, the init
	// wrapper, and the baked trace. It replaces the plain entry main (which a
	// runloop program does not have).
	if len(prog.Runloops) == 1 {
		ll, derr := deriveRunloop(0, prog, prog.Runloops[0])
		if derr != nil {
			return "", derr
		}
		if err := emitRunloopLowering(&b, prog, ll); err != nil {
			return "", err
		}
		if combined {
			// C3-4d: a runloop program that also declares routes gets one main
			// with two modes. --serve hosts the live loop and serves the table;
			// otherwise the baked replay runs exactly as `build --events` always
			// did.
			if err := emitCombinedLoopServeMain(&b, prog, ll, rpPlan, events, seed, foreignDecls, foreignPreambleNames(prog, fc)); err != nil {
				return "", err
			}
			return b.String(), nil
		}
		if err := emitLoopMain(&b, prog, ll, events, seed, foreignDecls, foreignPreambleNames(prog, fc)); err != nil {
			return "", err
		}
		return b.String(), nil
	}

	// A route-only program's entry is the socket: the serve main opens the
	// listener and hands the emitted table to the landed dispatcher. A program
	// with both a `main` and routes keeps its ordinary main (the table above is
	// additive; the serve tier links it in the next chain step).
	if routeOnly {
		emitRouteServeMain(&b, rpPlan, seed, foreignDecls, foreignPreambleNames(prog, fc))
		return b.String(), nil
	}

	emitMain(&b, entry, caps, seed, foreignDecls, foreignPreambleNames(prog, fc))
	return b.String(), nil
}

// capParam is one entry-point binding. A capability binds a gym handle; a
// Principal binds the runtime's minted identity proof (role + write bit).
type capParam struct {
	kind      string
	label     string
	principal bool
	role      string
	write     bool
}

// namespace is one `Type.method(...)` call lowered to a C function by
// convention. The wrapper exists so the emitted call is a real C call, while
// its behavior stays identical to the interpreter: the type namespace is not
// available in the gym.
type namespace struct {
	head   string
	method string
	cname  string
}

func collectNamespaces(fns []*interp.Func) []namespace {
	seen := make(map[string]namespace)
	for _, fn := range fns {
		env := make(map[string]bool, len(fn.Params))
		for _, p := range fn.Params {
			env[p.Name] = true
		}
		collectBodyNamespaces(fn.Body, env, seen)
	}
	out := make([]namespace, 0, len(seen))
	for _, ns := range seen {
		out = append(out, ns)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].cname < out[j].cname })
	return out
}

// collectBodyNamespaces walks a body (including nested if branches) for
// `Type.method(...)` calls, tracking which names are bound so a local that
// happens to be capitalized is not mistaken for a namespace.
func collectBodyNamespaces(b *syntax.Body, env map[string]bool, seen map[string]namespace) {
	if b == nil {
		return
	}
	for _, st := range b.Stmts {
		switch st.Kind {
		case syntax.StmtExpr:
			collectExprNamespaces(st.Value, env, seen)
		case syntax.StmtIf:
			collectIfNamespaces(st.If, env, seen)
		case syntax.StmtWhen:
			collectWhenNamespaces(st.When, env, seen)
		case syntax.StmtDispatch:
			collectDispatchNamespaces(st.Dispatch, env, seen)
		case syntax.StmtFor:
			collectForNamespaces(st.For, env, seen)
		default: // StmtLet
			collectExprNamespaces(st.Value, env, seen)
			env[st.Name] = true
		}
	}
	if b.HasResult {
		collectExprNamespaces(b.Result, env, seen)
	}
}

// collectForNamespaces walks a loop header and body, binding the loop
// variables inside the body so a capitalized local is not mistaken for a type
// namespace.
func collectForNamespaces(fs *syntax.ForStmt, env map[string]bool, seen map[string]namespace) {
	if fs == nil {
		return
	}
	if fs.Kind == syntax.ForCounted {
		collectExprNamespaces(fs.Lo, env, seen)
		collectExprNamespaces(fs.Hi, env, seen)
		collectExprNamespaces(fs.Bound, env, seen)
	} else {
		collectExprNamespaces(fs.Source, env, seen)
	}
	inner := cloneNames(env)
	inner[fs.Var] = true
	if fs.Var2 != "" {
		inner[fs.Var2] = true
	}
	collectBodyNamespaces(fs.Body, inner, seen)
}

func collectIfNamespaces(x *syntax.IfExpr, env map[string]bool, seen map[string]namespace) {
	if x == nil {
		return
	}
	collectExprNamespaces(x.Cond, env, seen)
	collectBodyNamespaces(x.Then, cloneNames(env), seen)
	collectBodyNamespaces(x.Else, cloneNames(env), seen)
}

func collectWhenNamespaces(x *syntax.WhenExpr, env map[string]bool, seen map[string]namespace) {
	if x == nil {
		return
	}
	collectBodyNamespaces(x.Then, cloneNames(env), seen)
	collectBodyNamespaces(x.Else, cloneNames(env), seen)
}

func collectDispatchNamespaces(d *syntax.DispatchStmt, env map[string]bool, seen map[string]namespace) {
	if d == nil {
		return
	}
	for _, cs := range d.Cases {
		collectBodyNamespaces(cs.Body, cloneNames(env), seen)
	}
}

func cloneNames(env map[string]bool) map[string]bool {
	out := make(map[string]bool, len(env))
	for k, v := range env {
		out[k] = v
	}
	return out
}

func collectExprNamespaces(e syntax.BodyExpr, env map[string]bool, seen map[string]namespace) {
	switch x := e.(type) {
	case *syntax.CallBodyExpr:
		if callee, ok := x.Callee.(*syntax.SymExpr); ok {
			head, rest, tail := splitSymbol(callee.Name)
			if tail && !env[head] && isTypeName(head) {
				key := head + "." + rest
				if _, ok := seen[key]; !ok {
					seen[key] = namespace{head: head, method: rest, cname: nsCName(head, rest)}
				}
				return // the interpreter does not evaluate namespace arguments
			}
		}
		collectExprNamespaces(x.Callee, env, seen)
		for _, a := range x.Args {
			collectExprNamespaces(a, env, seen)
		}
	case *syntax.FieldBodyExpr:
		collectExprNamespaces(x.Recv, env, seen)
	case *syntax.ParenBodyExpr:
		collectExprNamespaces(x.Inner, env, seen)
	case *syntax.BinExpr:
		collectExprNamespaces(x.Left, env, seen)
		collectExprNamespaces(x.Right, env, seen)
	case *syntax.UnaryExpr:
		collectExprNamespaces(x.Operand, env, seen)
	case *syntax.IfExpr:
		collectIfNamespaces(x, env, seen)
	case *syntax.WhenExpr:
		collectWhenNamespaces(x, env, seen)
	case *syntax.DispatchStmt:
		collectDispatchNamespaces(x, env, seen)
	case *syntax.ListExpr:
		for _, e := range x.Elems {
			collectExprNamespaces(e, env, seen)
		}
	case *syntax.MapExpr:
		for _, e := range x.Entries {
			collectExprNamespaces(e.Key, env, seen)
			collectExprNamespaces(e.Value, env, seen)
		}
	case *syntax.ComprehensionExpr:
		collectExprNamespaces(x.Source, env, seen)
		inner := cloneNames(env)
		inner[x.Var] = true
		collectExprNamespaces(x.Body, inner, seen)
		collectExprNamespaces(x.Where, inner, seen)
	}
}

// findHole returns the first typed hole in a body, or nil.
func findHole(b *syntax.Body) *syntax.HoleExpr {
	if b == nil {
		return nil
	}
	for _, st := range b.Stmts {
		switch st.Kind {
		case syntax.StmtExpr:
			if h := findHoleExpr(st.Value); h != nil {
				return h
			}
		case syntax.StmtIf:
			if h := findHoleIf(st.If); h != nil {
				return h
			}
		case syntax.StmtWhen:
			if h := findHoleWhen(st.When); h != nil {
				return h
			}
		case syntax.StmtDispatch:
			if h := findHoleDispatch(st.Dispatch); h != nil {
				return h
			}
		case syntax.StmtFor:
			if h := findHoleFor(st.For); h != nil {
				return h
			}
		default: // StmtLet
			if h := findHoleExpr(st.Value); h != nil {
				return h
			}
		}
	}
	if b.HasResult {
		return findHoleExpr(b.Result)
	}
	return nil
}

func findHoleIf(x *syntax.IfExpr) *syntax.HoleExpr {
	if x == nil {
		return nil
	}
	if h := findHoleExpr(x.Cond); h != nil {
		return h
	}
	if h := findHole(x.Then); h != nil {
		return h
	}
	return findHole(x.Else)
}

func findHoleWhen(x *syntax.WhenExpr) *syntax.HoleExpr {
	if x == nil {
		return nil
	}
	if h := findHole(x.Then); h != nil {
		return h
	}
	return findHole(x.Else)
}

// findHoleFor returns the first typed hole in a loop header or body, or nil.
func findHoleFor(fs *syntax.ForStmt) *syntax.HoleExpr {
	if fs == nil {
		return nil
	}
	if h := findHoleExpr(fs.Source); h != nil {
		return h
	}
	if h := findHoleExpr(fs.Lo); h != nil {
		return h
	}
	if h := findHoleExpr(fs.Hi); h != nil {
		return h
	}
	if h := findHoleExpr(fs.Bound); h != nil {
		return h
	}
	return findHole(fs.Body)
}

func findHoleDispatch(d *syntax.DispatchStmt) *syntax.HoleExpr {
	if d == nil {
		return nil
	}
	for _, cs := range d.Cases {
		if h := findHole(cs.Body); h != nil {
			return h
		}
	}
	return nil
}

func findHoleExpr(e syntax.BodyExpr) *syntax.HoleExpr {
	switch x := e.(type) {
	case *syntax.HoleExpr:
		return x
	case *syntax.CallBodyExpr:
		if h := findHoleExpr(x.Callee); h != nil {
			return h
		}
		for _, a := range x.Args {
			if h := findHoleExpr(a); h != nil {
				return h
			}
		}
	case *syntax.FieldBodyExpr:
		return findHoleExpr(x.Recv)
	case *syntax.ParenBodyExpr:
		return findHoleExpr(x.Inner)
	case *syntax.BinExpr:
		if h := findHoleExpr(x.Left); h != nil {
			return h
		}
		return findHoleExpr(x.Right)
	case *syntax.UnaryExpr:
		return findHoleExpr(x.Operand)
	case *syntax.IfExpr:
		return findHoleIf(x)
	case *syntax.WhenExpr:
		return findHoleWhen(x)
	case *syntax.DispatchStmt:
		return findHoleDispatch(x)
	case *syntax.ListExpr:
		for _, e := range x.Elems {
			if h := findHoleExpr(e); h != nil {
				return h
			}
		}
	case *syntax.MapExpr:
		for _, e := range x.Entries {
			if h := findHoleExpr(e.Key); h != nil {
				return h
			}
			if h := findHoleExpr(e.Value); h != nil {
				return h
			}
		}
	case *syntax.ComprehensionExpr:
		if h := findHoleExpr(x.Body); h != nil {
			return h
		}
		if h := findHoleExpr(x.Source); h != nil {
			return h
		}
		return findHoleExpr(x.Where)
	}
	return nil
}

// emitFn lowers one Belay function. Every subexpression is materialized into a
// fresh C local so evaluation order is C-order independent and matches the
// interpreter: callee/receiver first, then arguments left to right.
func emitFn(w *strings.Builder, prog *interp.Program, fn *interp.Func, cname string, mono map[callSite]string, checks map[string]bool, foreignDecls map[string]string, netConfig map[string]netCapConfig, summaries map[string]*RCSummary) *belayerr.Err {
	fe := &fnEmitter{w: w, prog: prog, env: make(map[string]string, len(fn.Params)),
		tenv: make(map[string]string), checks: checks, fn: fn.Name, mono: mono, types: prog.Types,
		foreignDecls: foreignDecls, netHosts: make(map[string]netHostInfo), netConfig: netConfig}
	// C2-1/C2-2: prove the body's linear aggregates before emitting it. The
	// summary comes from the one whole-program fixpoint in emitConstruct, so
	// the emitter and analyzer walk the SAME AST and every caller sees the
	// same result-freshness facts. A missing entry (only possible for an
	// unreachable/degenerate body) falls back to an isolated walk rather than
	// silently proving nothing.
	var rc RCSummary
	if sum, ok := summaries[fn.Name]; ok && sum != nil {
		rc = *sum
	} else {
		rc = analyzeRCFn(prog, fn, summaries)
	}
	fe.rc = &rc
	if len(fn.Params) > 0 {
		for i, p := range fn.Params {
			fe.env[p.Name] = fmt.Sprintf("p%d", i)
			if p.Type != nil {
				fe.tenv[p.Name] = typeHead(p.Type.String())
			}
		}
	}
	fmt.Fprintf(w, "static bel_val %s(bel_gym *g, int line, int col%s) {\n",
		cname, paramDefs(fn.Params))
	w.WriteString("  bel_enter(g, line, col);\n")

	// Top-level statements carry the only drop sites: a drop is never placed
	// inside a branch or a loop (the analyzer classified those as escapes).
	for i := range fn.Body.Stmts {
		fe.stmt(&fn.Body.Stmts[i])
		fe.emitRCDrops(i)
	}

	result := "bel_unit(NULL)"
	if fn.Body.HasResult {
		result = fe.expr(fn.Body.Result)
	}
	w.WriteString("  bel_leave(g);\n")
	fmt.Fprintf(w, "  return %s;\n", result)
	w.WriteString("}\n\n")
	return fe.netErr
}

// netCapConfig is a net capability's declared transport config; netHostInfo is
// one tracked NetHost local (its bound host + the capability it came from).
type netCapConfig struct{ maxBytes, connectMS, totalMS int64 }

type netHostInfo struct{ host, capHead string }

// fnEmitter holds the compile-time environment and temporary counters for one
// function.
type fnEmitter struct {
	w      *strings.Builder
	prog   *interp.Program
	env    map[string]string
	tenv   map[string]string // symbol -> declared struct/enum type name
	types  map[string]*interp.TypeInfo
	checks map[string]bool // nil means "check every claim"
	fn     string
	// mono maps a call site inside a generic caller to the monomorphized C
	// function name chosen for its recorded type arguments (M20).
	mono map[callSite]string
	// foreignDecls maps a declared foreign name to the emitted
	// bel_foreign_decl constant. Nil means no ForeignConfig was threaded, so a
	// foreign call keeps the honest pending boundary (goldens, old callers).
	foreignDecls map[string]string
	tmps         int
	loops        int
	arrs         int
	// NET-2c-ii: the net capability's scoped clients and transport config. Each
	// NetHost local tracked here is lowered into a synthetic go.net foreign
	// call; any other use sets netErr (a build refusal, never a mis-lowering).
	netHosts  map[string]netHostInfo
	netConfig map[string]netCapConfig
	netErr    *belayerr.Err
	// rc is the C2-1 per-body summary. Nil means "prove nothing": every
	// emitted primitive is skipped, which is the pre-C2-1 shape.
	rc *RCSummary
}

func (fe *fnEmitter) temp() string {
	name := fmt.Sprintf("t%d", fe.tmps)
	fe.tmps++
	return name
}

func (fe *fnEmitter) newLocal() string {
	name := fmt.Sprintf("b%d", fe.loops)
	fe.loops++
	return name
}

// stmts emits a statement list. A `let` charges one step for the statement and
// binds the value's temp; a discarded expression or statement `if` charges the
// same steps as its expression, matching interp.evalStmts.
func (fe *fnEmitter) stmts(stmts []syntax.Stmt) {
	for i := range stmts {
		fe.stmt(&stmts[i])
	}
}

// stmt emits one statement. It is the unit the top-level loop pairs with a
// drop site; nested bodies call stmts and never emit drops.
func (fe *fnEmitter) stmt(st *syntax.Stmt) {
	{
		switch st.Kind {
		case syntax.StmtExpr:
			v := fe.expr(st.Value)
			fmt.Fprintf(fe.w, "  (void)%s;\n", v)
		case syntax.StmtIf:
			if st.If == nil {
				return
			}
			v := fe.expr(st.If)
			fmt.Fprintf(fe.w, "  (void)%s;\n", v)
		case syntax.StmtWhen:
			if st.When == nil {
				return
			}
			v := fe.expr(st.When)
			fmt.Fprintf(fe.w, "  (void)%s;\n", v)
		case syntax.StmtDispatch:
			if st.Dispatch == nil {
				return
			}
			v := fe.dispatchStmt(st.Dispatch)
			fmt.Fprintf(fe.w, "  (void)%s;\n", v)
		case syntax.StmtFor:
			fe.forStmt(st.For)
		default: // StmtLet
			if fe.netHostLet(st) {
				break
			}
			fmt.Fprintf(fe.w, "  bel_tick(g, %d, %d);\n", st.Line, st.Col)
			v := fe.expr(st.Value)
			name := fe.newLocal()
			fmt.Fprintf(fe.w, "  bel_val %s = %s;\n", name, v)
			fe.env[st.Name] = name
			// M-arc③: seed from the annotation when present so an `Arena`
			// binding is recognized even though `mem.new` is not a record/
			// enum construction. Inferred bindings fall back to exprType.
			if st.Ann != nil {
				fe.tenv[st.Name] = typeHead(st.Ann.String())
			} else {
				fe.tenv[st.Name] = fe.exprType(st.Value)
			}
		}
	}
}

// emitRCDrops places the C2-1 drops after the last statement that consumes a
// binding. A binding's drop is emitted only when the analyzer proved every use
// consuming; the name is looked up in the current environment, so it is the
// same C local the uses read.
//
// C2-3: when the analyzer proved the drop is immediately followed by a
// same-kind construction, the drop lowers to bel_rc_reuse. That token stashes
// the still-owned block for the next same-kind allocation instead of releasing
// it; a shared block (count > 1) falls back to an ordinary decrement inside the
// runtime.
func (fe *fnEmitter) emitRCDrops(stmt int) {
	if fe.rc == nil {
		return
	}
	for _, name := range fe.rc.Body.Drops[stmt] {
		v, ok := fe.env[name]
		if !ok {
			continue
		}
		if fe.rc.Body.Reuse[stmt] != nil && fe.rc.Body.Reuse[stmt][name] {
			fmt.Fprintf(fe.w, "  (void)bel_rc_reuse(%s);\n", v)
			continue
		}
		fmt.Fprintf(fe.w, "  (void)bel_rc_drop(%s);\n", v)
	}
}

// withScope runs f with the current name environment and restores it
// afterwards, so a branch-local `let` never leaks into a sibling or the
// enclosing body.
func (fe *fnEmitter) withScope(f func()) {
	saved := make(map[string]string, len(fe.env))
	for k, v := range fe.env {
		saved[k] = v
	}
	savedTypes := make(map[string]string, len(fe.tenv))
	for k, v := range fe.tenv {
		savedTypes[k] = v
	}
	f()
	fe.env = saved
	fe.tenv = savedTypes
}

// expr emits the statements that evaluate e and returns the C expression that
// names the result. The tick is emitted first, matching interp.eval, which
// charges one step before dispatching on the node.
func (fe *fnEmitter) expr(e syntax.BodyExpr) string {
	line, col := bodyExprPos(e)
	fmt.Fprintf(fe.w, "  bel_tick(g, %d, %d);\n", line, col)
	switch x := e.(type) {
	case *syntax.HoleExpr:
		t := fe.temp()
		fmt.Fprintf(fe.w, "  bel_val %s = bel_rt_hole(g, %d, %d);\n", t, x.Line, x.Col)
		return t
	case *syntax.LitBodyExpr:
		if x.Kind == syntax.LitString {
			return "bel_string(NULL, " + cString(x.Text) + ")"
		}
		if x.Kind == syntax.LitBool {
			if x.Text == "true" {
				return "bel_bool(NULL, 1)"
			}
			return "bel_bool(NULL, 0)"
		}
		if x.Kind == syntax.LitDecimal {
			n, scale, ok := decimalLiteralParts(x.Text)
			if !ok {
				t := fe.temp()
				fmt.Fprintf(fe.w, "  bel_val %s = bel_rt_bad_int(g, %s, %d, %d);\n",
					t, cString(x.Text), x.Line, x.Col)
				return t
			}
			return fmt.Sprintf("bel_decimal(NULL, INT64_C(%d), %d)", n, scale)
		}
		if _, err := strconv.ParseInt(x.Text, 10, 64); err != nil {
			t := fe.temp()
			fmt.Fprintf(fe.w, "  bel_val %s = bel_rt_bad_int(g, %s, %d, %d);\n",
				t, cString(x.Text), x.Line, x.Col)
			return t
		}
		return "bel_int(NULL, INT64_C(" + x.Text + "))"
	case *syntax.InterpStringExpr:
		return fe.interp(x)
	case *syntax.AtomExpr:
		return "bel_atom(NULL, " + cString(x.Name) + ")"
	case *syntax.ParenBodyExpr:
		return fe.expr(x.Inner)
	case *syntax.SymExpr:
		return fe.sym(x)
	case *syntax.FieldBodyExpr:
		recv := fe.expr(x.Recv)
		t := fe.temp()
		fmt.Fprintf(fe.w, "  bel_val %s = bel_get_field(g, %s, %s, %d, %d);\n",
			t, recv, cString(x.Name), x.Line, x.Col)
		return t
	case *syntax.CallBodyExpr:
		return fe.call(x)
	case *syntax.UpdateExpr:
		return fe.update(x)
	case *syntax.ListExpr:
		return fe.listLiteral(x)
	case *syntax.MapExpr:
		return fe.mapLiteral(x)
	case *syntax.ComprehensionExpr:
		return fe.comprehension(x)
	case *syntax.BinExpr:
		return fe.binary(x)
	case *syntax.UnaryExpr:
		return fe.unary(x)
	case *syntax.IfExpr:
		return fe.ifExpr(x)
	case *syntax.WhenExpr:
		return fe.whenExpr(x)
	case *syntax.DispatchStmt:
		// M31: value-mode dispatch. fe.expr already charged the expression
		// tick; dispatchStmt charges the dispatch tick, matching interp.eval +
		// evalDispatch exactly (two steps in value position, one as a
		// statement).
		return fe.dispatchStmt(x)
	}
	return "bel_unit(NULL)"
}

// binary evaluates both operands left to right, then applies the operator
// through its runtime helper. Both operands are materialized first, which is
// what makes evaluation strict and identical to interp.evalBin.
func (fe *fnEmitter) binary(x *syntax.BinExpr) string {
	l := fe.expr(x.Left)
	r := fe.expr(x.Right)
	t := fe.temp()
	fmt.Fprintf(fe.w, "  bel_val %s = %s(g, %s, %s, %d, %d);\n",
		t, opFunc(x.Op), l, r, x.Line, x.Col)
	return t
}

// unary evaluates its operand and applies prefix `-`.
func (fe *fnEmitter) unary(x *syntax.UnaryExpr) string {
	v := fe.expr(x.Operand)
	t := fe.temp()
	fmt.Fprintf(fe.w, "  bel_val %s = bel_neg(g, %s, %d, %d);\n",
		t, v, x.Line, x.Col)
	return t
}

// ifExpr lowers an if/else to a C `if` statement assigning an outer temporary:
// only the taken branch is evaluated, so its effects and fuel match the
// interpreter. Branches run in a saved/restored name scope.
func (fe *fnEmitter) ifExpr(x *syntax.IfExpr) string {
	cond := fe.expr(x.Cond)
	t := fe.temp()
	fmt.Fprintf(fe.w, "  bel_val %s;\n", t)
	fmt.Fprintf(fe.w, "  if (bel_cond(g, %s, %d, %d)) {\n", cond, x.Line, x.Col)
	fe.withScope(func() {
		fe.stmts(x.Then.Stmts)
		if x.Then.HasResult {
			fmt.Fprintf(fe.w, "  %s = %s;\n", t, fe.expr(x.Then.Result))
		} else {
			fmt.Fprintf(fe.w, "  %s = bel_unit(NULL);\n", t)
		}
	})
	fmt.Fprintf(fe.w, "  } else {\n")
	if x.Else != nil {
		fe.withScope(func() {
			fe.stmts(x.Else.Stmts)
			if x.Else.HasResult {
				fmt.Fprintf(fe.w, "  %s = %s;\n", t, fe.expr(x.Else.Result))
			} else {
				fmt.Fprintf(fe.w, "  %s = bel_unit(NULL);\n", t)
			}
		})
	} else {
		fmt.Fprintf(fe.w, "  %s = bel_unit(NULL);\n", t)
	}
	fmt.Fprintf(fe.w, "  }\n")
	return t
}

// whenExpr lowers `when <citation> { ... } else { ... }` to a C `if`/`else` on
// the citation's Bool value. Only the taken branch is evaluated, matching
// interp.evalWhen. A when with no else that falls through calls the runtime
// fallthrough helper, which terminates with the same E_RUNTIME diagnostic as
// the interpreter.
func (fe *fnEmitter) whenExpr(x *syntax.WhenExpr) string {
	cond := fe.condition(x.Cond, x.CondLine, x.CondCol)
	t := fe.temp()
	fmt.Fprintf(fe.w, "  bel_val %s;\n", t)
	fmt.Fprintf(fe.w, "  if (bel_cond(g, %s, %d, %d)) {\n", cond, x.Line, x.Col)
	fe.withScope(func() {
		fe.stmts(x.Then.Stmts)
		if x.Then.HasResult {
			fmt.Fprintf(fe.w, "  %s = %s;\n", t, fe.expr(x.Then.Result))
		} else {
			fmt.Fprintf(fe.w, "  %s = bel_unit(NULL);\n", t)
		}
	})
	fmt.Fprintf(fe.w, "  } else {\n")
	if x.Else != nil {
		fe.withScope(func() {
			fe.stmts(x.Else.Stmts)
			if x.Else.HasResult {
				fmt.Fprintf(fe.w, "  %s = %s;\n", t, fe.expr(x.Else.Result))
			} else {
				fmt.Fprintf(fe.w, "  %s = bel_unit(NULL);\n", t)
			}
		})
	} else {
		fmt.Fprintf(fe.w, "  %s = bel_rt_when_fallthrough(g, %d, %d);\n", t, x.Line, x.Col)
	}
	fmt.Fprintf(fe.w, "  }\n")
	return t
}

// dispatchStmt lowers a partition dispatch to a C if / else-if chain: each case
// condition is evaluated in order and the first true case body runs. The final
// else calls the runtime fallthrough helper, matching interp.evalDispatch: a
// no-case-true dispatch means the partition law was violated at runtime.
func (fe *fnEmitter) dispatchStmt(d *syntax.DispatchStmt) string {
	fmt.Fprintf(fe.w, "  bel_tick(g, %d, %d);\n", d.Line, d.Col)
	t := fe.temp()
	fmt.Fprintf(fe.w, "  bel_val %s;\n", t)
	if ty := fe.types[d.Partition]; ty != nil && ty.Enum {
		subj := fe.expr(&syntax.SymExpr{Name: d.Subject, Line: d.Line, Col: d.Col})
		fe.enumDispatchChain(d, ty, 0, subj, t)
		return t
	}
	fe.dispatchChain(d, 0, t)
	return t
}

// dispatchChain emits one nested `if/else` per case so each condition's
// statement temporaries stay in scope and only the taken branch is evaluated,
// matching interp.evalDispatch's first-true order.
func (fe *fnEmitter) dispatchChain(d *syntax.DispatchStmt, i int, t string) {
	if i >= len(d.Cases) {
		fmt.Fprintf(fe.w, "  %s = bel_rt_dispatch_fallthrough(g, %d, %d);\n", t, d.Line, d.Col)
		return
	}
	cs := d.Cases[i]
	cond := fe.condition(cs.Cond, cs.CondLine, cs.CondCol)
	fmt.Fprintf(fe.w, "  if (bel_cond(g, %s, %d, %d)) {\n", cond, cs.Line, cs.Col)
	fe.withScope(func() {
		fe.stmts(cs.Body.Stmts)
		if cs.Body.HasResult {
			fmt.Fprintf(fe.w, "  %s = %s;\n", t, fe.expr(cs.Body.Result))
		} else {
			fmt.Fprintf(fe.w, "  %s = bel_unit(NULL);\n", t)
		}
	})
	fmt.Fprintf(fe.w, "  } else {\n")
	fe.dispatchChain(d, i+1, t)
	fmt.Fprintf(fe.w, "  }\n")
}

// condition emits the statements that evaluate a condition citation and returns
// the C expression naming its Bool value. The citation charges one tick, then
// each argument charges its own, matching interp.evalCondition.
func (fe *fnEmitter) condition(v syntax.VerbInstance, line, col int) string {
	fmt.Fprintf(fe.w, "  bel_tick(g, %d, %d);\n", line, col)
	if !v.HasArgs {
		return fe.sym(&syntax.SymExpr{Name: v.Name, Line: line, Col: col})
	}
	args := make([]string, len(v.Args))
	for i, a := range v.Args {
		args[i] = fe.expr(conditionArgExpr(a, line, col))
	}
	return fe.conditionValue(v.Name, args, line, col)
}

// conditionValue lowers a Base condition verb over already-evaluated C
// expressions and returns the expression naming its Bool value. The caller has
// already emitted the tick for the citation or call node, and every argument
// has already charged its own, so citations and M25 value-position calls share
// this lowering and stay byte-identical to the interpreter.
func (fe *fnEmitter) conditionValue(name string, args []string, line, col int) string {
	helper := func(expr string) string {
		t := fe.temp()
		fmt.Fprintf(fe.w, "  bel_val %s = %s;\n", t, expr)
		return t
	}
	need := func(n int) bool { return len(args) == n }
	switch name {
	case "is_positive":
		if need(1) {
			return helper(fmt.Sprintf("bel_lt(g, bel_int(NULL, INT64_C(0)), %s, %d, %d)", args[0], line, col))
		}
	case "is_negative":
		if need(1) {
			return helper(fmt.Sprintf("bel_lt(g, %s, bel_int(NULL, INT64_C(0)), %d, %d)", args[0], line, col))
		}
	case "is_zero":
		if need(1) {
			return helper(fmt.Sprintf("bel_eq(g, %s, bel_int(NULL, INT64_C(0)), %d, %d)", args[0], line, col))
		}
	case "is_less_than":
		if need(2) {
			return helper(fmt.Sprintf("bel_lt(g, %s, %s, %d, %d)", args[0], args[1], line, col))
		}
	case "is_at_most":
		if need(2) {
			return helper(fmt.Sprintf("bel_le(g, %s, %s, %d, %d)", args[0], args[1], line, col))
		}
	case "is_greater_than":
		if need(2) {
			return helper(fmt.Sprintf("bel_lt(g, %s, %s, %d, %d)", args[1], args[0], line, col))
		}
	case "is_at_least":
		if need(2) {
			return helper(fmt.Sprintf("bel_le(g, %s, %s, %d, %d)", args[1], args[0], line, col))
		}
	case "is_equal":
		if need(2) {
			return helper(fmt.Sprintf("bel_eq(g, %s, %s, %d, %d)", args[0], args[1], line, col))
		}
	case "is_not_equal":
		if need(2) {
			return helper(fmt.Sprintf("bel_ne(g, %s, %s, %d, %d)", args[0], args[1], line, col))
		}
	case "divisible_by":
		if need(2) {
			// x % n == 0; bel_rem guards n == 0 with the runtime
			// division-by-zero diagnostic, matching the interpreter.
			rem := helper(fmt.Sprintf("bel_rem(g, %s, %s, %d, %d)", args[0], args[1], line, col))
			return helper(fmt.Sprintf("bel_eq(g, %s, bel_int(NULL, INT64_C(0)), %d, %d)", rem, line, col))
		}
	case "in_range":
		if need(3) {
			// Documentation order (value, lo, hi), half-open: lo <= value &&
			// value < hi, matching the interpreter and the SMT encoding.
			lower := helper(fmt.Sprintf("bel_le(g, %s, %s, %d, %d)", args[1], args[0], line, col))
			upper := helper(fmt.Sprintf("bel_lt(g, %s, %s, %d, %d)", args[0], args[2], line, col))
			return helper(fmt.Sprintf("bel_and(g, %s, %s, %d, %d)", lower, upper, line, col))
		}
	case "expired":
		if need(2) {
			return helper(fmt.Sprintf("bel_lt(g, %s, %s, %d, %d)", args[1], args[0], line, col))
		}
	case "is_empty":
		if need(1) {
			return helper(fmt.Sprintf("bel_eq(g, %s, bel_string(NULL, \"\"), %d, %d)", args[0], line, col))
		}
	case "nonempty":
		if need(1) {
			return helper(fmt.Sprintf("bel_ne(g, %s, bel_string(NULL, \"\"), %d, %d)", args[0], line, col))
		}
	}
	t := fe.temp()
	fmt.Fprintf(fe.w, "  bel_val %s = bel_rt_condition_verb(g, %s, %d, %d);\n",
		t, cString(name), line, col)
	return t
}

// baseValueCall lowers a Base condition verb used in value position (M25). The
// call node's tick was already emitted by expr; arguments are body expressions
// (a named label is a checker concern), and the verb shares conditionValue with
// the citation path so the two runtimes agree byte for byte.
func (fe *fnEmitter) baseValueCall(x *syntax.CallBodyExpr, name string) string {
	args := make([]string, len(x.Args))
	for i, a := range x.Args {
		expr := a
		if na, ok := a.(*syntax.NamedArgExpr); ok {
			expr = na.Value
		}
		args[i] = fe.expr(expr)
	}
	return fe.conditionValue(name, args, x.Line, x.Col)
}

// conditionArgExpr turns a citation argument back into the body expression the
// emitter understands.
func conditionArgExpr(a syntax.Arg, line, col int) syntax.BodyExpr {
	switch a.Kind {
	case syntax.ArgAtom:
		return &syntax.AtomExpr{Name: a.Value, Line: line, Col: col}
	case syntax.ArgLiteral:
		if a.Lit == syntax.LitString {
			return &syntax.LitBodyExpr{Kind: syntax.LitString, Text: a.Value, Line: line, Col: col}
		}
		return &syntax.LitBodyExpr{Kind: syntax.LitInt, Text: a.Value, Line: line, Col: col}
	default:
		return &syntax.SymExpr{Name: a.Value, Line: line, Col: col}
	}
}

// interp lowers an interpolated literal to the `++` chain it denotes (M17b).
// Each part goes through bel_interp — identity for a String, canonical Render
// form otherwise — and the parts fold with bel_concat, so the shape the VC
// reasons about (a length sum by construction) is the shape the runtime builds.
func (fe *fnEmitter) interp(x *syntax.InterpStringExpr) string {
	var acc string
	for _, seg := range x.Segs {
		var part string
		if seg.Kind == syntax.InterpLit {
			part = "bel_string(NULL, " + cString(seg.Lit) + ")"
		} else {
			v := fe.expr(seg.Expr)
			t := fe.temp()
			fmt.Fprintf(fe.w, "  bel_val %s = bel_interp(g, %s, %d, %d);\n",
				t, v, x.Line, x.Col)
			part = t
		}
		if acc == "" {
			acc = part
			continue
		}
		t := fe.temp()
		fmt.Fprintf(fe.w, "  bel_val %s = bel_concat(g, %s, %s, %d, %d);\n",
			t, acc, part, x.Line, x.Col)
		acc = t
	}
	if acc == "" {
		return `bel_string(NULL, "")`
	}
	return acc
}

// decimalLiteralParts mirrors interp.parseDecimalLiteral: a `1.25` literal
// lowers to the scaled Int (125) at its smallest fitting scale (2). ok=false on
// a malformed or out-of-range literal.
func decimalLiteralParts(text string) (int64, int, bool) {
	dot := strings.IndexByte(text, '.')
	if dot < 0 {
		n, err := strconv.ParseInt(text, 10, 64)
		return n, 0, err == nil
	}
	scale := len(text) - dot - 1
	digits := text[:dot] + text[dot+1:]
	n, err := strconv.ParseInt(digits, 10, 64)
	if err != nil {
		return 0, 0, false
	}
	return n, scale, true
}

// opFunc maps a pinned operator to its runtime helper.
func opFunc(op string) string {
	switch op {
	case "+":
		return "bel_add"
	case "++":
		return "bel_concat"
	case "-":
		return "bel_sub"
	case "*":
		return "bel_mul"
	case "/":
		return "bel_div"
	case "%":
		return "bel_rem"
	case "==":
		return "bel_eq"
	case "!=":
		return "bel_ne"
	case "<":
		return "bel_lt"
	case "<=":
		return "bel_le"
	case "and":
		return "bel_and"
	case "or":
		return "bel_or"
	case "implies":
		return "bel_implies"
	}
	return "bel_add"
}

// sym resolves a body symbol. A dotted name is one lexer token: resolve the
// head in the environment, then read the remaining segments as fields, exactly
// like interp.evalSym.
func (fe *fnEmitter) sym(x *syntax.SymExpr) string {
	head, rest, tail := splitSymbol(x.Name)
	// NET-2c-ii: a NetHost is a sealed scoped client. Any bare/field use of a
	// tracked NetHost local (not the `.get`/`.post` receiver, handled in
	// fe.call) is an escape: record a build refusal instead of mis-lowering.
	if _, isNet := fe.netHosts[head]; isNet {
		fe.setNetErr(x.Line, x.Col)
	}
	v, ok := fe.env[head]
	if !ok {
		// M19: a module file may qualify its own enum case value.
		if fe.prog.IsSelfQualifier(head) {
			if item, caseName, hasCase := splitSymbol(rest); hasCase {
				if t := fe.types[item]; t != nil && t.Enum {
					if cs := t.Case(caseName); cs != nil && !cs.HasPayload {
						tmp := fe.temp()
						fmt.Fprintf(fe.w, "  bel_val %s = bel_enum(NULL, %s, %s, 0, bel_unit(NULL));\n",
							tmp, cString(t.Name), cString(cs.Name))
						return tmp
					}
				}
			}
		}
		// M16: a dotted nullary enum case is a value (`AuthError.denied`).
		if t := fe.types[head]; t != nil && t.Enum && tail && !strings.Contains(rest, ".") {
			if cs := t.Case(rest); cs != nil && !cs.HasPayload {
				tmp := fe.temp()
				fmt.Fprintf(fe.w, "  bel_val %s = bel_enum(NULL, %s, %s, 0, bel_unit(NULL));\n",
					tmp, cString(t.Name), cString(cs.Name))
				return tmp
			}
		}
		t := fe.temp()
		fmt.Fprintf(fe.w, "  bel_val %s = bel_rt_unknown_symbol(g, %s, %d, %d);\n",
			t, cString(x.Name), x.Line, x.Col)
		return t
	}
	// C2-1: a shared consuming use of a proven-linear binding duplicates the
	// reference before the use. The last use consumes the original, so only
	// the shared prefix carries a dup; a single-use binding (the linear path)
	// never touches the count word here.
	if fe.rc != nil && fe.rc.Body.Dups[x] {
		t := fe.temp()
		fmt.Fprintf(fe.w, "  bel_val %s = bel_rc_dup(%s);\n", t, v)
		v = t
	}
	if !tail {
		return v
	}
	for _, seg := range strings.Split(rest, ".") {
		t := fe.temp()
		fmt.Fprintf(fe.w, "  bel_val %s = bel_get_field(g, %s, %s, %d, %d);\n",
			t, v, cString(seg), x.Line, x.Col)
		v = t
	}
	return v
}

// call lowers one call. The dispatch order mirrors interp.evalCall: a callee
// that is a value errors before its arguments are evaluated; a same-file
// function evaluates its arguments before the arity check; a namespace call
// does not evaluate its arguments at all.
// scalarBuiltin lowers `min(a, b)` / `max(a, b)` (EG-3) to the runtime selector
// over the pinned Ordered `<`. A declared fn of the same name was resolved
// earlier (directCall), so the builtin never shadows program meaning. Arity is
// checker-guaranteed; an unchecked emitter call falls through honestly.
func (fe *fnEmitter) scalarBuiltin(x *syntax.CallBodyExpr, name string) (string, bool) {
	// R3b: the set constructors, lowered to the runtime set helpers (the view
	// over the map machinery). `set()` is empty; `set_from_list(xs)` dedupes.
	if name == "set" {
		if len(x.Args) != 0 {
			return "", false
		}
		t := fe.temp()
		fmt.Fprintf(fe.w, "  bel_val %s = bel_set(g, %d, %d);\n", t, x.Line, x.Col)
		return t, true
	}
	if name == "set_from_list" {
		if len(x.Args) != 1 {
			return "", false
		}
		arg := fe.expr(x.Args[0])
		t := fe.temp()
		fmt.Fprintf(fe.w, "  bel_val %s = bel_set_from_list(g, %s, %d, %d);\n", t, arg, x.Line, x.Col)
		return t, true
	}
	// NT-2: the interval escalation constructors. A declared fn of the same
	// spelling was resolved by directCall first and wins, so only the builtin
	// reaches here. Both arguments evaluate left to right via fe.args.
	if name == "interval" || name == "wide_div" {
		if len(x.Args) != 2 {
			return "", false
		}
		args := fe.args(x.Args)
		t := fe.temp()
		helper := "bel_interval"
		if name == "wide_div" {
			helper = "bel_wide_div"
		}
		fmt.Fprintf(fe.w, "  bel_val %s = %s(g, %s, %s, %d, %d);\n",
			t, helper, args[0], args[1], x.Line, x.Col)
		return t, true
	}
	if name != "min" && name != "max" {
		return "", false
	}
	if len(x.Args) != 2 {
		return "", false
	}
	args := fe.args(x.Args)
	t := fe.temp()
	helper := "bel_rt_min"
	if name == "max" {
		helper = "bel_rt_max"
	}
	fmt.Fprintf(fe.w, "  bel_val %s = %s(g, %s, %s, %d, %d);\n",
		t, helper, args[0], args[1], x.Line, x.Col)
	return t, true
}

func (fe *fnEmitter) call(x *syntax.CallBodyExpr) string {
	// NET-2c-ii: a NetHost receiver's request verbs lower to a synthetic go.net
	// foreign call. A `net.host(...)` used anywhere but a `let` binding fails
	// closed (the binding is the only sanctioned form).
	if sym, ok := x.Callee.(*syntax.SymExpr); ok {
		head, rest, tail := splitSymbol(sym.Name)
		if tail && (rest == "get" || rest == "post") {
			if info, isNet := fe.netHosts[head]; isNet {
				return fe.netCall(x, info, rest)
			}
		}
		if tail && rest == "host" {
			if _, isLocal := fe.env[head]; isLocal {
				if _, isNet := fe.netConfig[fe.tenv[head]]; isNet {
					fe.setNetErr(x.Line, x.Col)
					t := fe.temp()
					fmt.Fprintf(fe.w, "  bel_val %s = bel_unit(NULL);\n", t)
					return t
				}
			}
		}
	}
	switch callee := x.Callee.(type) {
	case *syntax.SymExpr:
		// M14b: a callee naming a declared type is construction.
		if !strings.Contains(callee.Name, ".") {
			if t := fe.types[callee.Name]; t != nil && !t.Enum {
				return fe.construction(x, t)
			}
		} else if head, rest, tail := splitSymbol(callee.Name); tail && !strings.Contains(rest, ".") {
			if t := fe.types[head]; t != nil && t.Enum {
				return fe.enumConstruction(x, t, rest)
			}
		}
		// C1-2b: a declared foreign with a build-time config lowers to the
		// sandboxed harness entry point. Arguments are evaluated left to right
		// into the array first: interp.callForeign evaluates them before the
		// seam, so their effects and fuel are identical. The declaration table
		// is a compile-time constant, so even an uncalled foreign carries only
		// its declaration and no runtime registry.
		if cname, ok := fe.foreignDecls[callee.Name]; ok {
			_, arr, n := fe.argArray(x.Args)
			t := fe.temp()
			fmt.Fprintf(fe.w, "  bel_val %s = bel_rt_foreign_call(g, &%s, %s, %d, %d, %d);\n",
				t, cname, arr, n, x.Line, x.Col)
			return t
		}
		// C1-1b compatibility: with no ForeignConfig (Emit/EmitProgram, the
		// adapter and golden path) a declared foreign keeps the honest pending
		// limit. The arguments are still evaluated left to right first: their
		// effects and fuel must happen even though the call cannot cross. The
		// runtime dies naming C1-2; it never fabricates a reply.
		if _, ok := fe.prog.Foreigns[callee.Name]; ok {
			fe.args(x.Args)
			t := fe.temp()
			fmt.Fprintf(fe.w, "  bel_val %s = bel_rt_foreign_pending(g, %s, %d, %d);\n",
				t, cString(callee.Name), x.Line, x.Col)
			return t
		}
		head, rest, tail := splitSymbol(callee.Name)
		if recv, ok := fe.env[head]; ok {
			if !tail {
				t := fe.temp()
				fmt.Fprintf(fe.w, "  bel_val %s = bel_rt_not_callable(g, %s, %d, %d);\n",
					t, recv, x.Line, x.Col)
				return t
			}
			// A field path callee (`r.xs.len()`): read the intermediate
			// segments as fields, then dispatch the final segment on the
			// resolved value, exactly like sym's field walk and
			// interp.dispatchChained.
			if segs := strings.Split(rest, "."); len(segs) > 1 {
				// C2-1: the callee symbol is a consuming use of the head
				// binding, exactly as sym's field walk. A shared prefix carries
				// the dup before the read; the last use consumes the original.
				if fe.rc != nil && fe.rc.Body.Dups[callee] {
					t := fe.temp()
					fmt.Fprintf(fe.w, "  bel_val %s = bel_rc_dup(%s);\n", t, recv)
					recv = t
				}
				v := recv
				for _, seg := range segs[:len(segs)-1] {
					t := fe.temp()
					fmt.Fprintf(fe.w, "  bel_val %s = bel_get_field(g, %s, %s, %d, %d);\n",
						t, v, cString(seg), x.Line, x.Col)
					v = t
				}
				_, arr, n := fe.argArray(x.Args)
				t := fe.temp()
				fmt.Fprintf(fe.w, "  bel_val %s = bel_dispatch(g, %s, %s, %s, %d, %d, %d);\n",
					t, v, cString(segs[len(segs)-1]), arr, n, x.Line, x.Col)
				return t
			}
			// C1: the Principal's only read-only verb. `p.role()` reads the
			// granted role as a String; the index is the sealed handle the
			// runtime minted, and the reader validates it against the table.
			if !strings.Contains(rest, ".") && fe.tenv[head] == "Principal" && rest == "role" {
				return fe.principalRole(x, recv)
			}
			// M-arc③: the Arena surface is lowered structurally, exactly as
			// interp.dispatchArena dispatches on the handle. `arena.new` mints
			// into the capability; the handle verbs thread the explicit
			// `bel_arena *` from the binding's value header (recv.region), not
			// an ambient context.
			if !strings.Contains(rest, ".") {
				if fe.tenv[head] == "ArenaCapability" && rest == "new" {
					return fe.arenaNew(x)
				}
				if fe.tenv[head] == "Arena" {
					switch rest {
					case "alloc":
						return fe.arenaAlloc(x, recv)
					case "copy":
						return fe.arenaCopy(x, recv)
					case "list", "map":
						return fe.arenaContainer(x, recv, rest)
					case "free_region":
						return fe.arenaFree(x, recv)
					}
				}
			}
			// NT-1: the Decimal scale conversion. The checker admits
			// `to_scale` only on a Decimal receiver with a literal scale, so
			// the branch is unambiguous; the runtime re-checks the receiver.
			if !strings.Contains(rest, ".") && rest == "to_scale" && len(x.Args) == 1 {
				target := fe.expr(x.Args[0])
				t := fe.temp()
				fmt.Fprintf(fe.w, "  bel_val %s = bel_decimal_to_scale(g, %s, %s, %d, %d);\n",
					t, recv, target, x.Line, x.Col)
				return t
			}
			_, arr, n := fe.argArray(x.Args)
			t := fe.temp()
			fmt.Fprintf(fe.w, "  bel_val %s = bel_dispatch(g, %s, %s, %s, %d, %d, %d);\n",
				t, recv, cString(rest), arr, n, x.Line, x.Col)
			return t
		}
		// M19: resolve a self-qualified call (`users.balance_of(...)`) against
		// this file's own declarations. Cross-file runtime resolution is out of
		// scope: the backend lowers one file, and the checker owns the project.
		if tail && fe.prog.IsSelfQualifier(head) {
			if item, caseName, hasCase := splitSymbol(rest); hasCase {
				if t := fe.types[item]; t != nil && t.Enum {
					return fe.enumConstruction(x, t, caseName)
				}
			} else if t := fe.types[rest]; t != nil && !t.Enum {
				return fe.construction(x, t)
			}
			if t, ok := fe.directCall(x, rest); ok {
				return t
			}
		}
		if !tail {
			if t, ok := fe.directCall(x, head); ok {
				return t
			}
			// EG-3: the free scalar pair. A declared fn was resolved by
			// directCall above and wins; only an otherwise-unknown bare name is
			// the builtin. Both arguments evaluate left to right first, exactly
			// as interp.evalScalarBuiltin.
			if t, ok := fe.scalarBuiltin(x, head); ok {
				return t
			}
			// M25: a Base condition verb in value position shares the citation
			// lowering (conditionValue). A declared function of the same name
			// was resolved by directCall above and wins.
			if _, ok := syntax.LookupBaseConditionVerb(head); ok {
				return fe.baseValueCall(x, head)
			}
			t := fe.temp()
			fmt.Fprintf(fe.w, "  bel_val %s = bel_rt_unknown_call(g, %s, %d, %d);\n",
				t, cString(callee.Name), x.Line, x.Col)
			return t
		}
		if isTypeName(head) {
			// The interpreter refuses namespace calls before evaluating
			// their arguments; preserve that (no side effects).
			t := fe.temp()
			fmt.Fprintf(fe.w, "  bel_val %s = %s(g, %d, %d, NULL, 0);\n",
				t, nsCName(head, rest), x.Line, x.Col)
			return t
		}
		t := fe.temp()
		fmt.Fprintf(fe.w, "  bel_val %s = bel_rt_unknown_call(g, %s, %d, %d);\n",
			t, cString(callee.Name), x.Line, x.Col)
		return t
	case *syntax.FieldBodyExpr:
		recv := fe.expr(callee.Recv)
		_, arr, n := fe.argArray(x.Args)
		t := fe.temp()
		fmt.Fprintf(fe.w, "  bel_val %s = bel_dispatch(g, %s, %s, %s, %d, %d, %d);\n",
			t, recv, cString(callee.Name), arr, n, x.Line, x.Col)
		return t
	case *syntax.ParenBodyExpr:
		recv := fe.expr(callee.Inner)
		t := fe.temp()
		fmt.Fprintf(fe.w, "  bel_val %s = bel_rt_not_callable(g, %s, %d, %d);\n",
			t, recv, x.Line, x.Col)
		return t
	default:
		t := fe.temp()
		fmt.Fprintf(fe.w, "  bel_val %s = bel_rt_not_a_callable_expr(g, %d, %d);\n",
			t, x.Line, x.Col)
		return t
	}
}

// arenaNew lowers `arena.new([quota])`. The capability mints a bump arena and
// wraps the pointer in an Arena handle value; the interpreter's `region:`
// preamble is printed by the runtime at mint, so the compiled binary's stdout
// carries the same line in the same position.
func (fe *fnEmitter) arenaNew(x *syntax.CallBodyExpr) string {
	args := fe.args(x.Args)
	if len(args) > 1 {
		t := fe.temp()
		fmt.Fprintf(fe.w, "  bel_val %s = bel_rt_arity(g, %s, %d, %d, %d, %d);\n",
			t, cString("arena.new"), 1, len(args), x.Line, x.Col)
		return t
	}
	quota := "INT64_C(1048576)"
	if len(args) == 1 {
		quota = args[0] + ".i"
	}
	t := fe.temp()
	fmt.Fprintf(fe.w, "  bel_val %s = bel_arena_handle(bel_arena_new(g, %s, %d, %d));\n",
		t, quota, x.Line, x.Col)
	return t
}

// arenaAlloc lowers `a.alloc(sz)`. The size is checked by exactly one runtime
// helper: negative, over max-alloc, or over the remaining quota is E_REGION_*
// (exit 4), never a truncating allocation. Bounds are checked in release.
func (fe *fnEmitter) arenaAlloc(x *syntax.CallBodyExpr, recv string) string {
	if len(x.Args) != 1 {
		t := fe.temp()
		fmt.Fprintf(fe.w, "  bel_val %s = bel_rt_arity(g, %s, %d, %d, %d, %d);\n",
			t, cString("alloc"), 1, len(x.Args), x.Line, x.Col)
		return t
	}
	arg := fe.argExpr(x.Args[0])
	val := fe.expr(arg)
	sz := fe.newLocal()
	fmt.Fprintf(fe.w, "  int64_t %s = bel_rt_expect_int(g, %s, %d, %d);\n",
		sz, val, x.Line, x.Col)
	t := fe.temp()
	fmt.Fprintf(fe.w, "  bel_val %s = bel_arena_alloc_val(g, %s.region, %s, %d, %d);\n",
		t, recv, sz, x.Line, x.Col)
	return t
}

// arenaCopy lowers `a.copy(v)`: evaluate the GC value, then deep-copy it into
// the arena. This is the GC-interop boundary — the copy's bytes are never
// traced by the host allocator, so freeing the region later is invisible to it.
func (fe *fnEmitter) arenaCopy(x *syntax.CallBodyExpr, recv string) string {
	if len(x.Args) != 1 {
		t := fe.temp()
		fmt.Fprintf(fe.w, "  bel_val %s = bel_rt_arity(g, %s, %d, %d, %d, %d);\n",
			t, cString("copy"), 1, len(x.Args), x.Line, x.Col)
		return t
	}
	v := fe.expr(fe.argExpr(x.Args[0]))
	t := fe.temp()
	fmt.Fprintf(fe.w, "  bel_val %s = bel_arena_copy(%s.region, %s);\n",
		t, recv, v)
	return t
}

// arenaContainer lowers `a.list(v)` / `a.map(v)` (M-arc④ phase b): a container
// whose every owned byte lives in the receiver's region. An empty call uses the
// arena-taking constructor directly; a one-argument call deep-copies the
// argument through bel_arena_copy, which walks BEL_LIST/BEL_MAP into the bump
// block. Iteration needs no special lowering: the value is an ordinary BEL_LIST
// / BEL_MAP with a non-NULL region tag, and free_region frees the block wholesale.
func (fe *fnEmitter) arenaContainer(x *syntax.CallBodyExpr, recv, kind string) string {
	if len(x.Args) > 1 {
		t := fe.temp()
		fmt.Fprintf(fe.w, "  bel_val %s = bel_rt_arity(g, %s, %d, %d, %d, %d);\n",
			t, cString(kind), 1, len(x.Args), x.Line, x.Col)
		return t
	}
	t := fe.temp()
	if len(x.Args) == 0 {
		if kind == "map" {
			fmt.Fprintf(fe.w, "  bel_val %s = bel_map(%s.region, NULL, NULL, 0);\n", t, recv)
		} else {
			fmt.Fprintf(fe.w, "  bel_val %s = bel_list(%s.region, NULL, 0);\n", t, recv)
		}
		return t
	}
	v := fe.expr(fe.argExpr(x.Args[0]))
	fmt.Fprintf(fe.w, "  bel_val %s = bel_arena_copy(%s.region, %s);\n", t, recv, v)
	return t
}

// arenaFree lowers `a.free_region()`: one wholesale reset. The runtime refuses
// a double free loudly in debug builds; in release the dead arena has
// cap = used = 0, so a later allocation still fails the spatial bound.
func (fe *fnEmitter) arenaFree(x *syntax.CallBodyExpr, recv string) string {
	t := fe.temp()
	fmt.Fprintf(fe.w, "  bel_val %s = bel_arena_free_region(g, %s.region, %d, %d);\n",
		t, recv, x.Line, x.Col)
	return t
}

// principalRole lowers `p.role()`. The args are evaluated first (their effects
// and fuel must happen exactly as in interp.dispatchPrincipal), then a nonzero
// count is the shared arity diagnostic. The WHY: reading the role is read-only
// on a sealed value — authorization, not forgery. The index is the capability
// handle the runtime minted; bel_rt_principal_role_name validates it against
// the table and dies loudly on a dead handle rather than fabricating a role.
func (fe *fnEmitter) principalRole(x *syntax.CallBodyExpr, recv string) string {
	args := fe.args(x.Args)
	t := fe.temp()
	if len(args) != 0 {
		fmt.Fprintf(fe.w, "  bel_val %s = bel_rt_arity(g, %s, %d, %d, %d, %d);\n",
			t, cString("role"), 0, len(args), x.Line, x.Col)
		return t
	}
	fmt.Fprintf(fe.w, "  bel_val %s = bel_string(NULL, bel_rt_principal_role_name(g, (bel_principal){ .idx = (uint32_t)%s.i }, %d, %d));\n",
		t, recv, x.Line, x.Col)
	return t
}

// argExpr unwraps a named argument to the body expression the emitter
// evaluates, matching baseValueCall's handling.
func (fe *fnEmitter) argExpr(a syntax.BodyExpr) syntax.BodyExpr {
	if na, ok := a.(*syntax.NamedArgExpr); ok {
		return na.Value
	}
	return a
}

// directCall lowers a call to a same-file function by name. It is shared by the
// bare path and the M19 self-qualified path so both preserve the interpreter's
// order (arguments first, then the arity check).
func (fe *fnEmitter) directCall(x *syntax.CallBodyExpr, name string) (string, bool) {
	fn, ok := fe.prog.Fns[name]
	if !ok {
		return "", false
	}
	args := fe.args(x.Args)
	if len(args) != len(fn.Params) {
		t := fe.temp()
		fmt.Fprintf(fe.w, "  bel_val %s = bel_rt_arity(g, %s, %d, %d, %d, %d);\n",
			t, cString(name), len(fn.Params), len(args), x.Line, x.Col)
		return t, true
	}
	callee := fnCName(name)
	if len(fn.TypeParams) > 0 {
		// M20: a generic callee resolves to the monomorphized C function
		// selected for this call site's recorded type arguments. A site with
		// no record means the checker could not infer a concrete combination
		// (an opaque argument); keep the interpreter's honest refusal rather
		// than calling a function that was never emitted.
		c, ok := fe.mono[callSite{caller: fe.fn, line: x.Line, col: x.Col}]
		if !ok {
			t := fe.temp()
			fmt.Fprintf(fe.w, "  bel_val %s = bel_rt_unknown_call(g, %s, %d, %d);\n",
				t, cString(name), x.Line, x.Col)
			return t, true
		}
		callee = c
	}
	t := fe.temp()
	extra := ""
	if len(args) > 0 {
		extra = ", " + strings.Join(args, ", ")
	}
	fmt.Fprintf(fe.w, "  bel_val %s = %s(g, %d, %d%s);\n",
		t, callee, x.Line, x.Col, extra)
	return t, true
}

// args evaluates arguments left to right and returns their C temp names.
func (fe *fnEmitter) args(exprs []syntax.BodyExpr) []string {
	names := make([]string, len(exprs))
	for i, a := range exprs {
		names[i] = fe.expr(a)
	}
	return names
}

// argArray evaluates arguments left to right and also packs them into a C array
// for runtime dispatch. With no arguments it passes NULL, 0.
func (fe *fnEmitter) argArray(exprs []syntax.BodyExpr) ([]string, string, int) {
	names := fe.args(exprs)
	if len(names) == 0 {
		return names, "NULL", 0
	}
	arr := fmt.Sprintf("a%d", fe.arrs)
	fe.arrs++
	fmt.Fprintf(fe.w, "  bel_val %s[%d] = {%s};\n", arr, len(names), strings.Join(names, ", "))
	return names, arr, len(names)
}

func emitMain(w *strings.Builder, entry *interp.Func, caps []capParam, seed int64, foreignDecls map[string]string, foreignPreamble []string) {
	hasForeigns := len(foreignDecls) > 0
	if hasForeigns {
		w.WriteString("int main(int argc, char **argv) {\n")
		// C1-2b: the Landlock shim re-execs this same binary with a hidden
		// argv[1]. Dispatch it BEFORE bel_gym_init, exactly as the interpreter
		// dispatches ForeignSandboxArg, so the child is a single-purpose exec
		// wrapper rather than program startup running under the ruleset.
		w.WriteString("  if (argc > 1 && strcmp(argv[1], \"__belay-fs-sandbox\") == 0) {\n")
		w.WriteString("    return bel_rt_foreign_sandbox_main(argc, argv);\n")
		w.WriteString("  }\n")
	} else {
		w.WriteString("int main(void) {\n")
	}
	w.WriteString("  bel_gym g;\n")
	fmt.Fprintf(w, "  bel_gym_init(&g, INT64_C(%d));\n", seed)
	// C1-2b: record the enforcement plan for every MAPPED foreign before the
	// principal binds and before any body effect — the same order and the same
	// lines `belay run` writes. Unmapped declarations have no table preamble,
	// exactly as Harness.Records returns nil without a binary mapping.
	for _, cname := range foreignPreamble {
		fmt.Fprintf(w, "  bel_rt_foreign_preamble(&g, &%s, 1, 1);\n", cname)
	}
	// C1-1b: bind identity BEFORE the entry call, in parameter order, so the
	// mint receipt (printed by the runtime mint) precedes any body output —
	// exactly the interpreter's harness-boundary order. A compiled program with
	// no Principal entry parameter emits none of these lines, so every golden C
	// file is unchanged.
	for i, c := range caps {
		if !c.principal {
			continue
		}
		write := 0
		if c.write {
			write = 1
		}
		fmt.Fprintf(w, "  bel_val principal%d = bel_rt_principal_bind(&g, %s, %d, %d, %d);\n",
			i, cString(c.role), write, entry.Line, entry.Col)
	}
	extra := ""
	if len(caps) > 0 {
		parts := make([]string, len(caps))
		for i, c := range caps {
			if c.principal {
				parts[i] = fmt.Sprintf("principal%d", i)
				continue
			}
			kind := c.kind
			if kind == "" {
				kind = "missing"
			}
			parts[i] = "bel_cap(NULL, " + cString(kind) + ", " + cString(c.label) + ")"
		}
		extra = ", " + strings.Join(parts, ", ")
	}
	fmt.Fprintf(w, "  bel_val r = %s(&g, %d, %d%s);\n",
		fnCName(entry.Name), entry.Line, entry.Col, extra)
	w.WriteString("  bel_render_value(stdout, r);\n")
	w.WriteString("  fputc('\\n', stdout);\n")
	w.WriteString("  return 0;\n")
	w.WriteString("}\n")
}

// --- small helpers -------------------------------------------------------

func paramDecls(n int) string {
	if n == 0 {
		return ""
	}
	parts := make([]string, n)
	for i := range parts {
		parts[i] = fmt.Sprintf(", bel_val p%d", i)
	}
	return strings.Join(parts, "")
}

func paramDefs(params []syntax.Param) string {
	if len(params) == 0 {
		return ""
	}
	parts := make([]string, len(params))
	for i := range params {
		parts[i] = fmt.Sprintf(", bel_val p%d", i)
	}
	return strings.Join(parts, "")
}

// callSite identifies one call inside one declared caller. Generic call sites
// are keyed this way because the checker records instantiations per position.
type callSite struct {
	caller    string
	line, col int
}

// monoCopy is one monomorphized C function to emit.
type monoCopy struct {
	cname string
	fn    *interp.Func
}

// planMonomorphization turns the checker's recorded instantiations into (a) a
// call-site -> C-name map for rewriting calls and (b) the set of copies to emit,
// grouped by declared function. Duplicate combinations collapse to one copy;
// combinations the program never uses produce nothing. Ordering is the order the
// checker recorded, which is source order, so emission is deterministic.
func planMonomorphization(prog *interp.Program, insts []Instantiation) (map[callSite]string, map[string][]monoCopy) {
	sites := make(map[callSite]string, len(insts))
	copies := make(map[string][]monoCopy)
	seen := make(map[string]bool, len(insts))
	for _, in := range insts {
		fn := prog.Fns[in.Function]
		if fn == nil || len(fn.TypeParams) == 0 {
			// A non-generic callee needs no copy; ignore a stray record.
			continue
		}
		cname := monoCName(fn.Name, in.TypeArgs)
		key := in.Function + "\x00" + strings.Join(in.TypeArgs, "\x00")
		if !seen[key] {
			seen[key] = true
			copies[in.Function] = append(copies[in.Function], monoCopy{cname: cname, fn: fn})
		}
		sites[callSite{caller: in.Caller, line: in.Line, col: in.Col}] = cname
	}
	return sites, copies
}

// monoCName names one monomorphized function: `fn_choose__Int`,
// `fn_sort__String`. Type arguments join with `_`; a plain-identifier argument
// passes through, and anything else is sanitized to `_` folds plus a
// deterministic hash tail of the raw text, so distinct type texts — including
// a record `A_Int` versus an application `A<Int>` — never share one symbol
// (C-P3-1).
func monoCName(name string, typeArgs []string) string {
	parts := make([]string, len(typeArgs))
	for i, a := range typeArgs {
		parts[i] = monoTypeIdent(a)
	}
	return fnCName(name) + "__" + strings.Join(parts, "_")
}

// monoTypeIdent renders one concrete type text as a C-identifier fragment.
// A plain identifier passes through unchanged (`Int` -> Int, `A_Int` ->
// A_Int): those fragments are byte-stable and the differential corpus pins
// them. Anything else — a type application like `List<Int>`, `Result<Int,
// String>`, or a capability arg like `DbCapability<School("apsis")>` — is
// sanitized as before and then suffixed with a deterministic FNV-1a hash of
// the RAW text, hex-encoded: `List<Int>` -> List_Int_<16 hex digits>.
//
// The hash tail exists because sanitization alone is not injective: the record
// `A_Int` and the application `A<Int>` both fold to `A_Int`, so two distinct
// instantiations of a generic collapsed onto one C symbol and the program
// failed to build with E_BUILD-1 (C-P3-1). Distinct raw texts hash to distinct
// tails with overwhelming probability, so applications never collide with
// each other or with plain identifiers.
//
// Injectivity limit, stated honestly: a 64-bit hash is collision-resistant,
// not provably injective. Two distinct type texts could in principle produce
// the same tail (probability ~2^-64 per pair), and a pathological pair would
// still fail loudly — the same E_BUILD-1 redefinition at build time — not as a
// silent wrong-monomorph. A real collision is therefore detectable and
// attributable, which is the property that matters.
func monoTypeIdent(s string) string {
	if isPlainTypeIdent(s) {
		// Identity for pure identifiers keeps the pinned fragments
		// (`fn_same__Int(`, `fn_same__String(`) byte-stable.
		return s
	}
	var b strings.Builder
	lastUnderscore := true // suppress a leading underscore
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') {
			b.WriteByte(c)
			lastUnderscore = false
			continue
		}
		if !lastUnderscore {
			b.WriteByte('_')
			lastUnderscore = true
		}
	}
	out := strings.TrimSuffix(b.String(), "_")
	if out == "" {
		out = "T"
	}
	return out + "_" + fnv1a64Hex(s)
}

// isPlainTypeIdent reports whether s is already a valid C-identifier body:
// ASCII letters, digits, and underscores only, with no leading or trailing
// underscore and no collapsed run. Such text sanitizes to itself, so the
// encoder returns it verbatim.
func isPlainTypeIdent(s string) bool {
	if s == "" {
		return false
	}
	if s[0] == '_' || s[len(s)-1] == '_' || strings.Contains(s, "__") {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_') {
			return false
		}
	}
	return true
}

// fnv1a64Hex hashes s with FNV-1a (64-bit) and renders the digest as
// lowercase hex. FNV-1a is order-sensitive over raw bytes and needs no
// dependencies, so the same type text produces the same tail on every run and
// every platform.
func fnv1a64Hex(s string) string {
	const (
		fnvOffset64 = 14695981039346656037
		fnvPrime64  = 1099511628211
	)
	h := uint64(fnvOffset64)
	for i := 0; i < len(s); i++ {
		h ^= uint64(s[i])
		h *= fnvPrime64
	}
	return strconv.FormatUint(h, 16)
}

func fnCName(name string) string { return "fn_" + cIdent(name) }

func nsCName(head, method string) string {
	return "bel_ns_" + cIdent(head) + "_" + cIdent(method)
}

func cIdent(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') ||
			(c >= '0' && c <= '9') || c == '_' {
			b.WriteByte(c)
		} else {
			b.WriteByte('_')
		}
	}
	if b.Len() == 0 {
		return "_"
	}
	return b.String()
}

// cString renders a decoded Belay string as a C string literal. ASCII
// printable bytes pass through; quotes, backslashes, and common controls use
// short escapes; every other byte becomes a three-digit octal escape (which is
// unambiguous, unlike C's variable-length \x). Embedded NUL bytes are not
// representable — the runtime uses NUL-terminated strings, and the lexer does
// not produce a NUL from a valid escape.
func cString(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch c {
		case '"':
			b.WriteString(`\"`)
		case '\\':
			b.WriteString(`\\`)
		case '\n':
			b.WriteString(`\n`)
		case '\t':
			b.WriteString(`\t`)
		case '\r':
			b.WriteString(`\r`)
		default:
			if c >= 0x20 && c < 0x7f {
				b.WriteByte(c)
			} else {
				fmt.Fprintf(&b, "\\%03o", c)
			}
		}
	}
	b.WriteByte('"')
	return b.String()
}

func splitSymbol(name string) (head, rest string, hasTail bool) {
	if i := strings.IndexByte(name, '.'); i >= 0 {
		return name[:i], name[i+1:], true
	}
	return name, "", false
}

func isTypeName(name string) bool {
	return name != "" && name[0] >= 'A' && name[0] <= 'Z'
}

func typeLabel(t *syntax.Type) string {
	if t == nil {
		return "unknown"
	}
	return t.String()
}

func bodyExprPos(e syntax.BodyExpr) (int, int) {
	switch x := e.(type) {
	case *syntax.SymExpr:
		return x.Line, x.Col
	case *syntax.AtomExpr:
		return x.Line, x.Col
	case *syntax.LitBodyExpr:
		return x.Line, x.Col
	case *syntax.InterpStringExpr:
		return x.Line, x.Col
	case *syntax.CallBodyExpr:
		return x.Line, x.Col
	case *syntax.FieldBodyExpr:
		return x.Line, x.Col
	case *syntax.NamedArgExpr:
		return x.Line, x.Col
	case *syntax.UpdateExpr:
		return x.Line, x.Col
	case *syntax.ListExpr:
		return x.Line, x.Col
	case *syntax.MapExpr:
		return x.Line, x.Col
	case *syntax.ComprehensionExpr:
		return x.Line, x.Col
	case *syntax.HoleExpr:
		return x.Line, x.Col
	case *syntax.BinExpr:
		return x.Line, x.Col
	case *syntax.UnaryExpr:
		return x.Line, x.Col
	case *syntax.IfExpr:
		return x.Line, x.Col
	case *syntax.WhenExpr:
		return x.Line, x.Col
	case *syntax.DispatchStmt:
		return x.Line, x.Col
	case *syntax.ParenBodyExpr:
		return bodyExprPos(x.Inner)
	}
	return 1, 1
}

// netUse reports the first declaration that mentions the Net authority, with a
// label for the diagnostic. A net program declares a capability whose interface
// set includes `Net` (or a world that provides one); the compiled tier refuses
// such a program until the go.net foreign lands (NET-2).
func netUse(f *syntax.File) (string, bool) {
	if f == nil {
		return "", false
	}
	hasNet := func(names []string) bool {
		for _, n := range names {
			if n == "Net" {
				return true
			}
		}
		return false
	}
	for _, d := range f.Decls {
		switch x := d.(type) {
		case *syntax.CapabilityDecl:
			if hasNet(x.Interfaces) {
				return "capability " + x.Name, true
			}
		case *syntax.WorldDecl:
			for _, c := range x.Capabilities {
				if hasNet(c.Interfaces) || c.Name == "NetCapability" {
					return "world " + x.Name, true
				}
			}
		}
	}
	return "", false
}

// setNetErr records the first NetHost escape as a build refusal. A NetHost is a
// sealed scoped client; the only sanctioned use is a `.get(...)`/`.post(...)`
// receiver on a `let`-bound local. Anything else is a refusal, never a
// mis-lowered call (the sealed-type discipline extended to the emitter).
func (fe *fnEmitter) setNetErr(line, col int) {
	if fe.netErr != nil {
		return
	}
	fe.netErr = belayerr.Build(line, col,
		"a NetHost escapes its scoped-client use",
		"a NetHost is a sealed scoped client minted by `net.host`",
		"it may only be the receiver of `.get(...)`/`.post(...)` on a `let`-bound local",
		"bind it with `let c = net.host(\"declared.host\")` and call `c.get`/`c.post`; never store, return, or pass it")
}

// netHostLet detects `let <c> = <cap>.host("<literal>")` on a net capability and
// lowers it to a harmless host-string binding while recording the NetHost local
// for the request-verb lowering. Returns false for any other let.
func (fe *fnEmitter) netHostLet(st *syntax.Stmt) bool {
	c, ok := st.Value.(*syntax.CallBodyExpr)
	if !ok {
		return false
	}
	sym, ok := c.Callee.(*syntax.SymExpr)
	if !ok {
		return false
	}
	head, rest, tail := splitSymbol(sym.Name)
	if !tail || rest != "host" {
		return false
	}
	capHead := fe.tenv[head]
	if _, isNet := fe.netConfig[capHead]; !isNet {
		return false
	}
	if len(c.Args) != 1 {
		fe.setNetErr(c.Line, c.Col)
		return true
	}
	lit, isLit := c.Args[0].(*syntax.LitBodyExpr)
	if !isLit || lit.Kind != syntax.LitString || lit.Multi {
		fe.setNetErr(c.Line, c.Col)
		return true
	}
	fe.netHosts[st.Name] = netHostInfo{host: lit.Text, capHead: capHead}
	fe.tenv[st.Name] = "NetHost"
	fmt.Fprintf(fe.w, "  bel_tick(g, %d, %d);\n", st.Line, st.Col)
	name := fe.newLocal()
	fmt.Fprintf(fe.w, "  bel_val %s = bel_string(NULL, %s);\n", name, cString(lit.Text))
	fe.env[st.Name] = name
	return true
}

// netCall lowers `c.get(path)` / `c.post(path, body)` on a tracked NetHost to a
// synthetic `go.net` foreign call: the declared-foreign ABI (op first), the
// capability's policy constants, and the evidence decode (bel_net_from_evidence).
// The `post` body is rendered through the shared bel_render_json.
func (fe *fnEmitter) netCall(x *syntax.CallBodyExpr, info netHostInfo, method string) string {
	decl := fe.foreignDecls["go.net"]
	if decl == "" {
		fe.setNetErr(x.Line, x.Col)
		t := fe.temp()
		fmt.Fprintf(fe.w, "  bel_val %s = bel_unit(NULL);\n", t)
		return t
	}
	cfg, ok := fe.netConfig[info.capHead]
	if !ok || cfg.maxBytes <= 0 {
		fe.setNetErr(x.Line, x.Col)
		t := fe.temp()
		fmt.Fprintf(fe.w, "  bel_val %s = bel_unit(NULL);\n", t)
		return t
	}
	var pathv, bodyv string
	if method == "get" {
		if len(x.Args) != 1 {
			fe.setNetErr(x.Line, x.Col)
		}
		pathv = fe.expr(x.Args[0])
		bodyv = fe.emptyString()
	} else {
		if len(x.Args) != 2 {
			fe.setNetErr(x.Line, x.Col)
		}
		pathv = fe.expr(x.Args[0])
		raw := fe.expr(x.Args[1])
		bodyv = fe.jsonString(raw)
	}
	arr := fmt.Sprintf("a%d", fe.arrs)
	fe.arrs++
	httpMethod := "GET"
	if method == "post" {
		httpMethod = "POST"
	}
	fmt.Fprintf(fe.w, "  bel_val %s[8];\n", arr)
	fmt.Fprintf(fe.w, "  %s[0] = bel_atom(NULL, \".request\");\n", arr)
	fmt.Fprintf(fe.w, "  %s[1] = bel_string(NULL, %s);\n", arr, cString(info.host))
	fmt.Fprintf(fe.w, "  %s[2] = %s;\n", arr, pathv)
	fmt.Fprintf(fe.w, "  %s[3] = bel_atom(NULL, %s);\n", arr, cString(httpMethod))
	fmt.Fprintf(fe.w, "  %s[4] = %s;\n", arr, bodyv)
	fmt.Fprintf(fe.w, "  %s[5] = bel_int(NULL, INT64_C(%d));\n", arr, cfg.maxBytes)
	fmt.Fprintf(fe.w, "  %s[6] = bel_int(NULL, INT64_C(%d));\n", arr, cfg.connectMS)
	fmt.Fprintf(fe.w, "  %s[7] = bel_int(NULL, INT64_C(%d));\n", arr, cfg.totalMS)
	t := fe.temp()
	fmt.Fprintf(fe.w, "  bel_val %s = bel_rt_foreign_call(g, &%s, %s, 8, %d, %d);\n", t, decl, arr, x.Line, x.Col)
	u := fe.temp()
	fmt.Fprintf(fe.w, "  bel_val %s = bel_net_from_evidence(g, %s, %d, %d);\n", u, t, x.Line, x.Col)
	return u
}

func (fe *fnEmitter) emptyString() string {
	t := fe.temp()
	fmt.Fprintf(fe.w, "  bel_val %s = bel_string(NULL, \"\");\n", t)
	return t
}

func (fe *fnEmitter) jsonString(raw string) string {
	jsonName := fe.newLocal()
	lenName := fe.newLocal()
	fmt.Fprintf(fe.w, "  size_t %s = 0;\n", lenName)
	fmt.Fprintf(fe.w, "  char *%s = bel_render_json(g, %s, &%s);\n", jsonName, raw, lenName)
	b := fe.temp()
	fmt.Fprintf(fe.w, "  bel_val %s = bel_string(NULL, %s == NULL ? \"\" : %s);\n", b, jsonName, jsonName)
	fmt.Fprintf(fe.w, "  free(%s);\n", jsonName)
	return b
}
