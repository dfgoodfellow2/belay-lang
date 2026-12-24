package interp

import (
	"fmt"
	"math"
	"math/rand/v2"
	"strconv"
	"strings"

	belayerr "github.com/belay-lang/belay/errors"
	"github.com/belay-lang/belay/syntax"
)

// DefaultFuel is the default evaluation step budget. It is a knob, not a
// language constant: `belay run --fuel N` overrides it.
const DefaultFuel = 100_000

// DefaultMaxDepth bounds function-call nesting. Fuel alone would bound it too,
// but a flag-raised fuel value should not be able to exhaust the host stack.
const DefaultMaxDepth = 256

// Options tunes one interpreter. Zero values select the defaults.
type Options struct {
	Fuel     int
	MaxDepth int
}

// Interp is a tree-walking evaluator for one loaded program and one gym.
type Interp struct {
	prog     *Program
	gym      *Gym
	fuel     int
	maxDepth int
	steps    int
	depth    int
	fnName   string // current function, for runtime field-check lookup
	// current is the task whose body is executing on this frame (M28a). The
	// main body is task #1; a spawned task becomes current while the scheduler
	// runs it. Channel rendezvous and poll read it for the parked-task identity
	// and the deadlock diagnostic.
	current *taskState
	// loop is the dynamic owner-loop tag (IT5-2a), set while a runloop
	// handler runs and restored when it returns. Every spawn attributed while
	// it is set carries the loop; a task inherits its owner's tag for as long
	// as it executes, so spawns made by its children are attributed
	// transitively. Nil outside a loop (main and top-level spawns).
	loop *LoopID
	// decodeJSON is the adapter-installed JSON text decoder (NET-1c). The
	// interpreter core gains no JSON library: the adapter that owns the parser
	// installs it, and the net response decode calls it to turn a response body
	// string into the neutral tree the schema binder consumes. Nil means no
	// decoder is installed (the serve path is the only one that needs it).
	decodeJSON func(string) (JSONValue, bool)

	// I4 (design-concurrency §4.3, owner ruling 1: ADMISSION-ORDER-SEEDED).
	// The PROGRAM-OBSERVABLE environment streams live here, per request — the
	// I1 split completed for the two streams the program can read:
	//
	//   - rng is the `random` family's stream, derived from (gym seed, the
	//     request's admission sequence number) — admissionStream. A shared
	//     gym-level stream would make one request's draws shift every other
	//     request's values (a schedule leak into program values); per-request
	//     derivation makes the values a pure function of the admission order.
	//
	//   - harnessSteps is the request's harness clock base: the position this
	//     request's arrival occupies in the logical clock, seq+1 on the serve
	//     door and 0 on the run/check/loop doors (a single-shot run advances
	//     the harness clock by no request steps).
	//
	//   - obsSteps counts THIS request's clock.now/time.now observations; the
	//     presented logical clock is demoEpoch + (harnessSteps + obsSteps)·step
	//     (observedMillis). The expiry authority never reads it (the gym's
	//     reqSteps — D-T-c).
	//
	// New derives the defaults (position 0: the legacy gym stream, byte-identical
	// to the compiled tier's seeding); the serve door arms the request's real
	// position with SetAdmission before the body runs. Nothing shares either
	// stream across requests, so no guard is needed and no schedule can leak.
	rng          *rand.Rand
	harnessSteps int64
	obsSteps     int64

	// M28a: the run's scheduler data. tasks is the task table in creation
	// order (tasks[0] is the main task once RunEntry starts; a task id is
	// index+1), ready is the FIFO of UNSTARTED task ids, and sched is the
	// scheduler's own seeded stream. This state is PER-RUN and the run's unit
	// is one Interp, so it lives here: a serve's concurrent requests each own
	// a table (the concurrency arc's I2 cutover — a shared table would race
	// the appends and would let one request's unobservedCrash scan see
	// another request's tasks). The stream is seeded from the gym seed and is
	// deliberately a SEPARATE rand from the gym's `random` stream: the
	// program's `random.next` observations must not shift the schedule, and
	// scheduling must not shift the program's random stream. Same program +
	// same seed therefore always picks the same task order.
	tasks []*taskState
	ready []int64
	sched *rand.Rand
}

// SetJSONDecoder installs the adapter JSON text decoder (NET-1c). It preserves
// the boundary: the interpreter core still parses no text; the adapter that owns
// the parser supplies this hook.
func (in *Interp) SetJSONDecoder(fn func(string) (JSONValue, bool)) {
	in.decodeJSON = fn
}

// New builds an interpreter. The gym supplies capability values and the print
// sink; the interpreter supplies evaluation, the fuel counter, and the task
// scheduler. The gym receives the program and a back-pointer so `spawn` can
// resolve a task name and an unbuffered channel operation can pump.
func New(prog *Program, gym *Gym, opts Options) *Interp {
	if opts.Fuel <= 0 {
		opts.Fuel = DefaultFuel
	}
	if opts.MaxDepth <= 0 {
		opts.MaxDepth = DefaultMaxDepth
	}
	in := &Interp{prog: prog, gym: gym, fuel: opts.Fuel, maxDepth: opts.MaxDepth}
	if gym != nil {
		// The run's scheduler stream: a different PCG stream from the gym's
		// `random` rand (same seed, different increment), so task scheduling
		// and the program's random capability never perturb each other.
		in.sched = rand.New(rand.NewPCG(uint64(gym.seed), 0x5bf03635d3d9f4e3))
		// I4: the per-request environment streams at their default position —
		// admission 0, the legacy gym stream the compiled tier mirrors. The
		// serve door re-arms them for the request's real admission position
		// (SetAdmission) before the body runs; the run/check/loop doors keep
		// the default, which is why a single-shot run's outputs are unchanged.
		in.rng = admissionStream(gym.seed, 0)
		if prog != nil && gym.prog != prog {
			// The install is IDEMPOTENT per program: the serve door builds a
			// fresh Interp per request over one shared gym, so a concurrent
			// cutover must not re-write the load-immutable spine (and must
			// not re-run Materialize's map writes) for a program the gym
			// already holds. A different program pointer installs as before.
			gym.SetCapabilityTables(prog.Capabilities, prog.Kinds, prog.Methods, prog.NetConfig)
			gym.SetProgram(prog)
		}
	}
	return in
}

// SetAdmission arms the per-request environment streams from the request's
// ADMISSION SEQUENCE (design-concurrency §4.3, owner ruling 1:
// ADMISSION-ORDER-SEEDED; the §9.4 increment). The serve door mints the
// sequence — a guarded monotonic counter, one per request that reaches the
// runtime — and delivers it here right after interp.New, before any body
// runs. The request's `random` stream re-derives from (gym seed, seq) and its
// harness clock base becomes seq+1, the clock position this request's arrival
// occupies; in serial serving the admission order IS the execution order, so
// the serial serve observes exactly the pinned deterministic sequence.
//
// The streams are per-Interp, so arming is single-goroutine by construction —
// no guard, no shared cell, no schedule leak. A sequence is consumed exactly
// once per request; a door that never calls this keeps the default position 0
// (the run/check/loop doors, and the compiled tier's contract).
func (in *Interp) SetAdmission(seq int64) {
	if in.gym == nil || seq < 0 {
		return
	}
	in.harnessSteps = seq + 1
	in.rng = admissionStream(in.gym.seed, seq)
}

// Steps reports how many evaluation steps the run consumed.
func (in *Interp) Steps() int { return in.steps }

// RunEntry selects the entry point and runs it with gym-bound capability
// parameters. A non-capability entry parameter is an error: the gym has no
// way to synthesize one, and inventing a value would be a lie.
//
// M28a: the entry body is the run's MAIN task (task #1). When it returns, the
// scheduler drains every ready spawned task and then refuses to hide a crash
// nobody polled (see sched.go). The run's value is the main task's value; a
// spawned task's result is communicated over a channel, not returned.
func (in *Interp) RunEntry() (Value, *belayerr.Err) {
	fn, err := in.prog.Entry()
	if err != nil {
		return nil, err
	}
	args := make([]Value, len(fn.Params))
	for i, p := range fn.Params {
		// M36a: a Principal is identity, not authority, so the gym mints the
		// proof value at the harness boundary. This is the minimal binder the
		// R3 rule forces onto `main`; the seeded users, login, and session
		// flow (batch 3) replace the annotation-derived role with `--as`.
		if _, ok := principalRole(p.Type); ok {
			// `--as` is the test harness's explicit identity and wins over the
			// annotation; without it the annotation's role is the demo default.
			write := principalWriteFlag(p.Type)
			if in.gym.asRole != "" {
				// --as is the harness's explicit identity; it still goes
				// through the receipt-emitting mint so the delegated bind is
				// as loud as the annotation-derived one.
				args[i] = in.gym.mintPrincipal(in.gym.asRole, write)
			} else {
				args[i] = in.gym.PrincipalFor(p.Type, p.Name)
			}
			continue
		}
		if state, ok := sessionState(p.Type); ok {
			// The harness supplies the pre-login session cookie: a Guest
			// state with no server-side record. A non-Guest annotation still
			// starts anonymous; only login mints an authenticated session.
			args[i] = SessionValue{State: state}
			continue
		}
		if v, handled, berr := in.bindLoopHandle(p.Type, p.Name, fn.Line, fn.Col); handled {
			if berr != nil {
				return nil, berr
			}
			args[i] = v
			continue
		}
		if !in.gym.Bindable(p.Type) {
			return nil, belayerr.Runtime(fn.Line, fn.Col,
				"cannot run `"+fn.Name+"`: parameter `"+p.Name+"` has type `"+typeLabel(p.Type)+"`",
				"the gym can bind capability and Principal parameters only",
				"declare the entry point with capability parameters, or add a seedable parameter source")
		}
		args[i] = in.gym.CapabilityFor(p.Type, p.Name)
	}
	// SE-1: the secret door. Every declared secret must have a provisioned
	// value before ANY body runs, entry bodies included: the run refuses at
	// the door instead of resolving an empty credential mid-body.
	if err := in.runSecretDoor(); err != nil {
		return nil, err
	}
	return in.runEntryFunc(fn, args)
}

// runEntryFunc runs one already-bound function as the run's MAIN task. Both
// `fn main` and a `--route` handler enter here, so route execution has exactly
// the same task, fuel, drain, and crash semantics as a normal run.
func (in *Interp) runEntryFunc(fn *Func, args []Value) (Value, *belayerr.Err) {
	main := in.newTask(fn.Name, fn, args, fn.Line, fn.Col)
	main.started = true
	in.current = main
	v, rerr := in.invoke(fn, args, fn.Line, fn.Col)
	in.current = nil
	if rerr != nil {
		// The main task's failure is the run's failure; it is not a crash
		// value because there is no handle to poll.
		main.status = taskCrashed
		main.reason = rerr.Msg
		return nil, rerr
	}
	main.status = taskOK
	if derr := in.drainTasks(); derr != nil {
		return nil, derr
	}
	if cerr := in.unobservedCrash(); cerr != nil {
		return nil, cerr
	}
	return v, nil
}

// invoke calls fn with already-evaluated arguments. Every call gets a fresh
// environment: bodies are lexical, and M2 has no closures.
func (in *Interp) invoke(fn *Func, args []Value, line, col int) (Value, *belayerr.Err) {
	if err := in.tick(line, col); err != nil {
		return nil, err
	}
	if len(args) != len(fn.Params) {
		return nil, belayerr.Runtime(line, col,
			fmt.Sprintf("`%s` expects %d argument(s), got %d", fn.Name, len(fn.Params), len(args)),
			"check the declared signature; calls are positional")
	}
	if in.depth >= in.maxDepth {
		return nil, belayerr.Runtime(line, col, "call depth limit exceeded", []string{
			fmt.Sprintf("depth limit: %d", in.maxDepth),
			"recursion is bounded by a depth guard as well as --fuel",
		}...)
	}
	in.depth++
	defer func() { in.depth-- }()
	savedFn := in.fnName
	in.fnName = fn.Name
	defer func() { in.fnName = savedFn }()

	env := NewEnv(nil)
	for i, p := range fn.Params {
		env.Define(p.Name, args[i])
	}
	return in.evalBody(fn, env)
}

// evalBody walks a function body's statements and then evaluates the implicit
// return. A body with no return expression yields Unit, matching the AST
// contract.
func (in *Interp) evalBody(fn *Func, env *Env) (Value, *belayerr.Err) {
	return in.evalBodyValue(env, fn.Body)
}

// evalBodyValue evaluates one body (a function body or an if/else branch) in
// env. Branches receive a child environment, so their `let` bindings never leak
// into the enclosing scope or a sibling branch.
func (in *Interp) evalBodyValue(env *Env, b *syntax.Body) (Value, *belayerr.Err) {
	if err := in.evalStmts(env, b.Stmts); err != nil {
		return nil, err
	}
	if b.HasResult {
		return in.eval(env, b.Result)
	}
	return UnitValue{}, nil
}

// evalStmts executes a statement list. A `let` charges one step for the
// statement (the value expression charges its own steps); a discarded
// expression or `if` statement charges the same steps as its expression, so the
// budget matches the C backend exactly.
func (in *Interp) evalStmts(env *Env, stmts []syntax.Stmt) *belayerr.Err {
	for _, st := range stmts {
		switch st.Kind {
		case syntax.StmtExpr:
			if _, err := in.eval(env, st.Value); err != nil {
				return err
			}
		case syntax.StmtIf:
			if st.If == nil {
				continue
			}
			if _, err := in.eval(env, st.If); err != nil {
				return err
			}
		case syntax.StmtWhen:
			if st.When == nil {
				continue
			}
			if _, err := in.eval(env, st.When); err != nil {
				return err
			}
		case syntax.StmtDispatch:
			if st.Dispatch == nil {
				continue
			}
			if _, err := in.evalDispatch(env, st.Dispatch); err != nil {
				return err
			}
		case syntax.StmtFor:
			if st.For == nil {
				continue
			}
			if err := in.evalFor(env, st.For); err != nil {
				return err
			}
		default: // StmtLet
			if err := in.tick(st.Line, st.Col); err != nil {
				return err
			}
			v, err := in.eval(env, st.Value)
			if err != nil {
				return err
			}
			// A `let` annotation is a checker concern; runtime values are
			// the value. Same-scope rebinding shadows, as in the checker.
			env.Define(st.Name, v)
		}
	}
	return nil
}

// eval evaluates one body expression. Every node costs one fuel step, so a
// pathological program stops with E_FUEL instead of hanging the run.
func (in *Interp) eval(env *Env, e syntax.BodyExpr) (Value, *belayerr.Err) {
	line, col := exprPos(e)
	if err := in.tick(line, col); err != nil {
		return nil, err
	}
	switch x := e.(type) {
	case *syntax.HoleExpr:
		return nil, belayerr.RuntimeHole(x.Line, x.Col, "")
	case *syntax.LitBodyExpr:
		return literal(x)
	case *syntax.InterpStringExpr:
		return in.evalInterp(env, x)
	case *syntax.AtomExpr:
		return AtomValue(x.Name), nil
	case *syntax.ParenBodyExpr:
		return in.eval(env, x.Inner)
	case *syntax.SymExpr:
		return in.evalSym(env, x)
	case *syntax.FieldBodyExpr:
		recv, err := in.eval(env, x.Recv)
		if err != nil {
			return nil, err
		}
		return in.getField(recv, x.Name, x.Line, x.Col)
	case *syntax.CallBodyExpr:
		return in.evalCall(env, x)
	case *syntax.UpdateExpr:
		return in.evalUpdate(env, x)
	case *syntax.ListExpr:
		return in.evalList(env, x)
	case *syntax.MapExpr:
		return in.evalMap(env, x)
	case *syntax.ComprehensionExpr:
		return in.evalComprehension(env, x)
	case *syntax.BinExpr:
		return in.evalBin(env, x)
	case *syntax.UnaryExpr:
		return in.evalUnary(env, x)
	case *syntax.IfExpr:
		return in.evalIf(env, x)
	case *syntax.WhenExpr:
		return in.evalWhen(env, x)
	case *syntax.DispatchStmt:
		// M31: the dispatch atom yields the taken branch's value. evalDispatch
		// already returns it; the statement path simply discards it.
		return in.evalDispatch(env, x)
	}
	return nil, belayerr.Runtime(line, col, "unsupported expression in a body")
}

// evalFor executes one loop statement (IT-1). The collection form iterates a
// List in order, or a Map's (key, value) pairs in insertion order, visiting
// every element exactly once. Every element charges one fuel tick at the loop
// header, matching the comprehension and the C backend; the body charges its
// own steps. Each iteration gets a fresh child environment, so a `let` in the
// body never leaks into the next iteration or the enclosing scope.
//
// The counted form iterates the half-open range [lo, hi) with the index bound
// as Int. Its `at_most(N)` is the loop's trip cap (IT-2): the declared header
// budget is affordability-checked before the first body step, a real trip count
// above N fails closed with LoopError.bound_exceeded before any body effect,
// and the body's own work is charged to the global --fuel as it runs (so a body
// can still exhaust fuel mid-loop; P7-013 states this honestly). It never
// truncates.
func (in *Interp) evalFor(env *Env, x *syntax.ForStmt) *belayerr.Err {
	if x.Kind == syntax.ForCounted {
		lo, err := in.evalInt(env, x.Lo, x.Line, x.Col, "loop range lower bound")
		if err != nil {
			return err
		}
		hi, err := in.evalInt(env, x.Hi, x.Line, x.Col, "loop range upper bound")
		if err != nil {
			return err
		}
		if x.Bound == nil {
			// The checker rejects this as E_LOOP_UNBOUNDED; an unchecked
			// program still refuses at run rather than running unbounded.
			return belayerr.LoopUnbounded(x.Line, x.Col)
		}
		bound, err := in.evalInt(env, x.Bound, x.Line, x.Col, "`at_most` bound of the loop")
		if err != nil {
			return err
		}
		// IT-2: `hi <= lo` is zero trips, not an error. The span is computed
		// as an unsigned magnitude and clamped to MaxInt64 BEFORE any signed
		// wrap, exactly as the C runtime's bel_rt_loop_trips does. The naive
		// `hi - lo` wraps negative for a near-int64-width range (e.g.
		// `-2^62..2^62`), which would masquerade as zero trips and skip the
		// bound guard (P7-012). Mirroring C restores fail-closed parity.
		var trips int64
		if hi > lo {
			span := uint64(hi) - uint64(lo)
			if span > uint64(math.MaxInt64) {
				trips = math.MaxInt64
			} else {
				trips = int64(span)
			}
		}
		// IT-2: this is an AFFORDABILITY PRE-CHECK of the declared header
		// budget, not a deduction. If the remaining fuel is below the declared
		// bound, the loop fails before its first body step. It is NOT a
		// reservation of the body's cost: header ticks and body work charge
		// the global --fuel as they execute, so a body can still exhaust the
		// budget mid-loop after earlier effects. The bound caps trip count, not
		// body cost (P7-013, stated honestly).
		if int64(in.steps) > int64(in.fuel) || bound > int64(in.fuel)-int64(in.steps) {
			remaining := int64(in.fuel) - int64(in.steps)
			if remaining < 0 {
				remaining = 0
			}
			return belayerr.LoopFuelReserve(x.Line, x.Col, bound,
				remaining, int64(in.fuel))
		}
		// Fail closed if the real trip count exceeds the declared bound. The
		// bound is a safety bound, not a truncation point: the run stops with
		// LoopError.bound_exceeded (exit 4) instead of silently doing less
		// work than the program named.
		if trips > bound {
			return belayerr.BoundExceeded(x.Line, x.Col, trips, bound)
		}
		for i := lo; i < hi; i++ {
			if err := in.tick(x.Line, x.Col); err != nil {
				return err
			}
			child := NewEnv(env)
			child.Define(x.Var, IntValue(i))
			if _, err := in.evalBodyValue(child, x.Body); err != nil {
				return err
			}
		}
		return nil
	}

	src, err := in.eval(env, x.Source)
	if err != nil {
		return err
	}
	switch coll := src.(type) {
	case ListValue:
		if x.Var2 != "" {
			return belayerr.Runtime(x.Line, x.Col,
				"a List loop binds one element, not two", []string{
					"a List loop is `for x in xs { ... }`",
					"a Map loop is the two-binder form: `for k, v in m { ... }`",
				}...)
		}
		for _, item := range coll {
			if err := in.tick(x.Line, x.Col); err != nil {
				return err
			}
			child := NewEnv(env)
			child.Define(x.Var, item)
			if _, err := in.evalBodyValue(child, x.Body); err != nil {
				return err
			}
		}
		return nil
	case MapValue:
		if x.Var2 == "" {
			return belayerr.Runtime(x.Line, x.Col,
				"a Map loop binds two variables: key and value", []string{
					"a Map loop is `for k, v in m { ... }`",
					"a List loop is `for x in xs { ... }`",
				}...)
		}
		for _, entry := range coll {
			if err := in.tick(x.Line, x.Col); err != nil {
				return err
			}
			child := NewEnv(env)
			child.Define(x.Var, entry.Key)
			child.Define(x.Var2, entry.Value)
			if _, err := in.evalBodyValue(child, x.Body); err != nil {
				return err
			}
		}
		return nil
	default:
		return belayerr.Runtime(x.Line, x.Col,
			"loop source must be a List or Map, got "+TypeName(src), []string{
				"a collection loop iterates a `List<T>` or a `Map<K, V>`",
				"a scoped `rows()` result is a List<Row>",
			}...)
	}
}

// evalInt evaluates an expression that must be an Int, naming the position for
// a runtime type mismatch.
func (in *Interp) evalInt(env *Env, e syntax.BodyExpr, line, col int, what string) (int64, *belayerr.Err) {
	v, err := in.eval(env, e)
	if err != nil {
		return 0, err
	}
	n, ok := v.(IntValue)
	if !ok {
		return 0, belayerr.Runtime(line, col,
			what+" must be Int, got "+TypeName(v),
			"a counted loop's range bounds are Int expressions")
	}
	return int64(n), nil
}

// evalBin evaluates an infix operator. Operands are always evaluated left to
// right (no short-circuit): the C backend materializes both operands into temps
// before applying the operator, so strict evaluation is what keeps the two
// runtimes byte-identical. Arithmetic wraps at 64 bits, matching Go and the C
// backend's deliberate uint64 wrapping.
func (in *Interp) evalBin(env *Env, x *syntax.BinExpr) (Value, *belayerr.Err) {
	l, err := in.eval(env, x.Left)
	if err != nil {
		return nil, err
	}
	r, err := in.eval(env, x.Right)
	if err != nil {
		return nil, err
	}
	// NT-2: Interval arithmetic — outward rounding (the containment law). `+`/
	// `-` are componentwise and exact at the same scale; `*` takes the four
	// products' min/max at the composed scale; `/` takes the four quotients'
	// outward (floor/ceil) hull, refusing a divisor that straddles zero. The
	// checker has already enforced same-scale Interval operands.
	if li, lok := l.(IntervalValue); lok {
		ri, rok := r.(IntervalValue)
		if !rok {
			return nil, in.opTypeError(x.Line, x.Col, x.Op, "Interval", r)
		}
		if li.Lo.Scale != li.Hi.Scale || ri.Lo.Scale != ri.Hi.Scale || li.Lo.Scale != ri.Lo.Scale {
			return nil, belayerr.Runtime(x.Line, x.Col, "internal: Interval scales differ at runtime (checker-guaranteed)")
		}
		switch x.Op {
		case "+":
			return IntervalValue{
				Lo: DecimalValue{N: int64(uint64(li.Lo.N) + uint64(ri.Lo.N)), Scale: li.Lo.Scale},
				Hi: DecimalValue{N: int64(uint64(li.Hi.N) + uint64(ri.Hi.N)), Scale: li.Hi.Scale},
			}, nil
		case "-":
			return IntervalValue{
				Lo: DecimalValue{N: int64(uint64(li.Lo.N) - uint64(ri.Hi.N)), Scale: li.Lo.Scale},
				Hi: DecimalValue{N: int64(uint64(li.Hi.N) - uint64(ri.Lo.N)), Scale: li.Hi.Scale},
			}, nil
		case "*":
			p1 := intervalMulDec(li.Lo, ri.Lo)
			p2 := intervalMulDec(li.Lo, ri.Hi)
			p3 := intervalMulDec(li.Hi, ri.Lo)
			p4 := intervalMulDec(li.Hi, ri.Hi)
			lo, hi := p1, p1
			for _, p := range []DecimalValue{p2, p3, p4} {
				if p.N < lo.N {
					lo = p
				}
				if p.N > hi.N {
					hi = p
				}
			}
			return IntervalValue{Lo: lo, Hi: hi}, nil
		case "/":
			if ri.Lo.N <= 0 && ri.Hi.N >= 0 {
				return nil, belayerr.IntervalZeroDivisor(x.Line, x.Col)
			}
			loN, hiN := int64(0), int64(0)
			first := true
			for _, num := range []DecimalValue{li.Lo, li.Hi} {
				for _, den := range []DecimalValue{ri.Lo, ri.Hi} {
					f := decimalFloorDiv(num.N, den.N, num.Scale)
					c := decimalCeilDiv(num.N, den.N, num.Scale)
					if first || f < loN {
						loN = f
					}
					if first || c > hiN {
						hiN = c
					}
					first = false
				}
			}
			return IntervalValue{
				Lo: DecimalValue{N: loN, Scale: li.Lo.Scale},
				Hi: DecimalValue{N: hiN, Scale: li.Hi.Scale},
			}, nil
		case "==", "!=":
			eq := li.Lo == ri.Lo && li.Hi == ri.Hi
			if x.Op == "==" {
				return BoolValue(eq), nil
			}
			return BoolValue(!eq), nil
		default:
			return nil, in.opTypeError(x.Line, x.Col, x.Op, "Interval", l)
		}
	}
	// NT-1: Decimal arithmetic. Values carry their scale; the checker has
	// already enforced scale agreement/composition.
	if ld, lok := l.(DecimalValue); lok {
		rd, rok := r.(DecimalValue)
		if !rok {
			return nil, in.opTypeError(x.Line, x.Col, x.Op, "Decimal", r)
		}
		switch x.Op {
		case "+", "-":
			if ld.Scale != rd.Scale {
				return nil, belayerr.Runtime(x.Line, x.Col, "internal: Decimal scales differ at runtime (checker-guaranteed)")
			}
			if x.Op == "+" {
				return DecimalValue{N: int64(uint64(ld.N) + uint64(rd.N)), Scale: ld.Scale}, nil
			}
			return DecimalValue{N: int64(uint64(ld.N) - uint64(rd.N)), Scale: ld.Scale}, nil
		case "*":
			return DecimalValue{N: int64(uint64(ld.N) * uint64(rd.N)), Scale: ld.Scale + rd.Scale}, nil
		case "/":
			n, derr := decimalDiv(ld.N, rd.N, rd.Scale, ld.Scale)
			if derr != nil {
				return nil, belayerr.Runtime(x.Line, x.Col, "division by zero", "the divisor evaluated to 0")
			}
			return DecimalValue{N: n, Scale: ld.Scale}, nil
		case "<", "<=", "==", "!=":
			if ld.Scale != rd.Scale {
				return nil, belayerr.Runtime(x.Line, x.Col, "internal: Decimal scales differ at runtime (checker-guaranteed)")
			}
			switch x.Op {
			case "<":
				return BoolValue(ld.N < rd.N), nil
			case "<=":
				return BoolValue(ld.N <= rd.N), nil
			case "==":
				return BoolValue(ld.N == rd.N), nil
			default:
				return BoolValue(ld.N != rd.N), nil
			}
		default:
			return nil, in.opTypeError(x.Line, x.Col, x.Op, "Int", l)
		}
	}
	switch x.Op {
	case "+", "-", "*", "/", "%":
		li, ok := l.(IntValue)
		if !ok {
			return nil, in.opTypeError(x.Line, x.Col, x.Op, "Int", l)
		}
		ri, ok := r.(IntValue)
		if !ok {
			return nil, in.opTypeError(x.Line, x.Col, x.Op, "Int", r)
		}
		switch x.Op {
		case "+":
			return IntValue(int64(li) + int64(ri)), nil
		case "-":
			return IntValue(int64(li) - int64(ri)), nil
		case "*":
			return IntValue(int64(li) * int64(ri)), nil
		default:
			if ri == 0 {
				return nil, belayerr.Runtime(x.Line, x.Col,
					"division by zero", []string{
						"the divisor evaluated to 0",
						"`/` and `%` are Go truncation: -7/2 = -3, -7%2 = -1",
						"a symbolic divisor must be proven nonzero before dividing",
					}...)
			}
			// Go integer division truncates toward zero and the
			// MIN/-1 quotient wraps to MIN, which the C backend matches.
			if x.Op == "/" {
				return IntValue(int64(li) / int64(ri)), nil
			}
			return IntValue(int64(li) % int64(ri)), nil
		}
	case "<", "<=":
		// M20: ordering is defined over Int and, by BYTE order, over String.
		// A Belay string is a UTF-8 byte sequence, so Go's `<` on strings
		// (byte-wise lexicographic) is exactly the intended comparison; the C
		// runtime uses memcmp and the differential suite pins parity.
		if ls, ok := l.(StringValue); ok {
			rs, ok := r.(StringValue)
			if !ok {
				return nil, in.opTypeError(x.Line, x.Col, x.Op, "String", r)
			}
			if x.Op == "<" {
				return BoolValue(string(ls) < string(rs)), nil
			}
			return BoolValue(string(ls) <= string(rs)), nil
		}
		li, ok := l.(IntValue)
		if !ok {
			return nil, in.opTypeError(x.Line, x.Col, x.Op, "Int or String", l)
		}
		ri, ok := r.(IntValue)
		if !ok {
			return nil, in.opTypeError(x.Line, x.Col, x.Op, "Int or String", r)
		}
		if x.Op == "<" {
			return BoolValue(li < ri), nil
		}
		return BoolValue(li <= ri), nil
	case "++":
		ls, ok := l.(StringValue)
		if !ok {
			return nil, in.opTypeError(x.Line, x.Col, x.Op, "String", l)
		}
		rs, ok := r.(StringValue)
		if !ok {
			return nil, in.opTypeError(x.Line, x.Col, x.Op, "String", r)
		}
		// Bytes are bytes: concatenating UTF-8 byte sequences is exactly
		// string concatenation, with no re-encoding step to disagree about.
		return StringValue(string(ls) + string(rs)), nil
	case "==", "!=":
		eq, err := equalValues(l, r, x.Line, x.Col)
		if err != nil {
			return nil, err
		}
		if x.Op == "!=" {
			eq = !eq
		}
		return BoolValue(eq), nil
	case "and", "or", "implies":
		lb, ok := l.(BoolValue)
		if !ok {
			return nil, in.opTypeError(x.Line, x.Col, x.Op, "Bool", l)
		}
		rb, ok := r.(BoolValue)
		if !ok {
			return nil, in.opTypeError(x.Line, x.Col, x.Op, "Bool", r)
		}
		switch x.Op {
		case "and":
			return BoolValue(bool(lb) && bool(rb)), nil
		case "or":
			return BoolValue(bool(lb) || bool(rb)), nil
		default:
			return BoolValue(!bool(lb) || bool(rb)), nil
		}
	}
	return nil, belayerr.Runtime(x.Line, x.Col, "unsupported operator `"+x.Op+"`")
}

// evalUnary evaluates prefix `-` over Int. Negating the minimum int64 wraps to
// itself, matching the C backend's uint64-based negation.
func (in *Interp) evalUnary(env *Env, x *syntax.UnaryExpr) (Value, *belayerr.Err) {
	v, err := in.eval(env, x.Operand)
	if err != nil {
		return nil, err
	}
	if x.Op != "-" {
		return nil, belayerr.Runtime(x.Line, x.Col, "unsupported unary operator `"+x.Op+"`")
	}
	n, ok := v.(IntValue)
	if !ok {
		return nil, in.opTypeError(x.Line, x.Col, "unary `-`", "Int", v)
	}
	return IntValue(-int64(n)), nil
}

// evalIf evaluates a condition and exactly one branch. Only the taken branch is
// evaluated, so its statements, effects, and fuel are the ones charged.
func (in *Interp) evalIf(env *Env, x *syntax.IfExpr) (Value, *belayerr.Err) {
	cond, err := in.eval(env, x.Cond)
	if err != nil {
		return nil, err
	}
	b, ok := cond.(BoolValue)
	if !ok {
		return nil, belayerr.Runtime(x.Line, x.Col,
			"`if` condition must be Bool, got "+TypeName(cond),
			"body conditions are comparisons: `if a < b { ... }`",
			"combine conditions with `and`, `or`, and `implies`")
	}
	if bool(b) {
		return in.evalBodyValue(NewEnv(env), x.Then)
	}
	if x.Else == nil {
		return UnitValue{}, nil
	}
	return in.evalBodyValue(NewEnv(env), x.Else)
}

// evalWhen evaluates a `when` citation and exactly one branch. The condition
// is a citation, not an expression: a Bool-typed symbol or a Bool verb. A when
// with no else that falls through is a runtime error, never a silent skip: the
// author asked for a branch, so a false condition with nowhere to go means the
// program's shape is wrong.
func (in *Interp) evalWhen(env *Env, x *syntax.WhenExpr) (Value, *belayerr.Err) {
	cond, err := in.evalCondition(env, x.Cond, x.CondLine, x.CondCol)
	if err != nil {
		return nil, err
	}
	b, ok := cond.(BoolValue)
	if !ok {
		return nil, belayerr.Runtime(x.Line, x.Col,
			"`when` condition must be Bool, got "+TypeName(cond), []string{
				"conditions are citations: a Bool verb or a Bool symbol",
				"bind a Bool first: `let ok = ...`, then `when ok { ... }`",
			}...)
	}
	if bool(b) {
		return in.evalBodyValue(NewEnv(env), x.Then)
	}
	if x.Else == nil {
		return nil, belayerr.Runtime(x.Line, x.Col,
			"when fell through — add an else branch", []string{
				"`when` with no `else` is only total when the condition always holds",
				"add `else { ... }` to cover the false case",
				"or use `dispatch` over a declared partition (M9b)",
			}...)
	}
	return in.evalBodyValue(NewEnv(env), x.Else)
}

// evalDispatch evaluates a partition dispatch: each case condition is tried in
// order and the first true case's body runs. No true case means the partition
// law was violated at runtime (or the checker was bypassed); that is an honest
// E_RUNTIME, never a silent no-op.
func (in *Interp) evalDispatch(env *Env, d *syntax.DispatchStmt) (Value, *belayerr.Err) {
	if err := in.tick(d.Line, d.Col); err != nil {
		return nil, err
	}
	// M14b: `dispatch s on EnumName` is enum-subject dispatch. The label names
	// the enum type; matching is by case value, not by condition verbs.
	if t := in.prog.Types[d.Partition]; t != nil && t.Enum {
		subj, err := in.eval(env, &syntax.SymExpr{Name: d.Subject, Line: d.Line, Col: d.Col})
		if err != nil {
			return nil, err
		}
		ev, ok := subj.(EnumValue)
		if !ok {
			return nil, belayerr.Runtime(d.Line, d.Col,
				"enum dispatch subject is not an enum value: got "+TypeName(subj),
				"`dispatch x on "+d.Partition+"` expects x: "+d.Partition)
		}
		return in.evalEnumDispatch(env, d, ev)
	}
	for _, cs := range d.Cases {
		cond, err := in.evalCondition(env, cs.Cond, cs.CondLine, cs.CondCol)
		if err != nil {
			return nil, err
		}
		b, ok := cond.(BoolValue)
		if !ok {
			return nil, belayerr.Runtime(cs.CondLine, cs.CondCol,
				"dispatch case condition must be Bool, got "+TypeName(cond), []string{
					"each case cites a Bool partition verb over the dispatched symbol",
				}...)
		}
		if bool(b) {
			return in.evalBodyValue(NewEnv(env), cs.Body)
		}
	}
	return nil, belayerr.Runtime(d.Line, d.Col,
		"dispatch fell through — partition violated?", []string{
			"no case of `dispatch " + d.Subject + " on " + d.Partition + "` held",
			"the partition law is exhaustive in the checker; reaching here means it was violated at runtime",
			"check the partition law's definitions and the dispatched value",
		}...)
}

// evalCondition evaluates one condition citation. The citation charges one
// step; arguments charge their own steps, matching the C backend's lowering.
func (in *Interp) evalCondition(env *Env, v syntax.VerbInstance, line, col int) (Value, *belayerr.Err) {
	if err := in.tick(line, col); err != nil {
		return nil, err
	}
	// The has-guard citation (record-surface arc I4, §3.5): `row.has(.field)`
	// answers the row's own field PRESENCE at run time — the checker-proven
	// Bool guard evaluates against the row's key set, where absence is the
	// omitted key, never a value. The gate is fail-closed: a receiver that
	// does not resolve to a row value (through the ordinary scope, which the
	// `when ok(row)` dispatch-arm payload binding feeds too), a non-atom or
	// non-`.` argument, or a bare `has` falls through to the ordinary
	// condition paths, never a guessed Bool.
	if strings.HasSuffix(v.Name, ".has") && len(v.Name) > len(".has") &&
		len(v.Args) == 1 && v.Args[0].Kind == syntax.ArgAtom &&
		strings.HasPrefix(v.Args[0].Value, ".") {
		recv := strings.TrimSuffix(v.Name, ".has")
		if row, ok := env.Lookup(recv); ok {
			if rv, ok := row.(*RowValue); ok {
				_, present := rv.Fields[v.Args[0].Value[1:]]
				return BoolValue(present), nil
			}
		}
	}
	if !v.HasArgs {
		return in.evalSym(env, &syntax.SymExpr{Name: v.Name, Line: line, Col: col})
	}
	args := make([]Value, len(v.Args))
	for i, a := range v.Args {
		av, err := in.eval(env, conditionArgExpr(a, line, col))
		if err != nil {
			return nil, err
		}
		args[i] = av
	}
	return in.evalBaseCondition(v.Name, args, line, col)
}

// conditionArgExpr turns a citation argument back into the body expression the
// evaluator understands. A citation argument is a symbol, atom, or literal.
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

// evalBaseConditionValue evaluates a Base condition verb used in value
// position (M25): `let ok = is_positive(n)`. Arguments are full body
// expressions, so they are evaluated left to right like any call; the verb
// itself reuses evalBaseCondition, the same semantics as a citation.
func (in *Interp) evalBaseConditionValue(env *Env, x *syntax.CallBodyExpr, base syntax.ConditionVerb) (Value, *belayerr.Err) {
	args := make([]Value, len(x.Args))
	for i, a := range x.Args {
		expr := a
		if na, ok := a.(*syntax.NamedArgExpr); ok {
			expr = na.Value
		}
		v, err := in.eval(env, expr)
		if err != nil {
			return nil, err
		}
		args[i] = v
	}
	return in.evalBaseCondition(base.Name, args, x.Line, x.Col)
}

// evalScalarBuiltin applies the free `min`/`max` pair (EG-3). handled is false
// for every other name, so the ordinary fn/foreign/condition paths keep their
// meaning. The comparison is the pinned `<` over Int and String; the selection
// matches the C helper (`min` returns b on equality, `max` returns a).
func (in *Interp) evalScalarBuiltin(name string, env *Env, argExprs []syntax.BodyExpr, line, col int) (Value, *belayerr.Err, bool) {
	// R3b: the set constructors. `set()` is empty; `set_from_list(xs)` dedupes
	// in first-occurrence insertion order over the same association-list backing.
	if name == "set" || name == "set_from_list" {
		if name == "set" {
			if len(argExprs) != 0 {
				return nil, belayerr.Runtime(line, col, "`set()` takes no arguments"), true
			}
			return SetValue{}, nil, true
		}
		if len(argExprs) != 1 {
			return nil, belayerr.Runtime(line, col,
				"`set_from_list` expects 1 argument, got "+strconv.Itoa(len(argExprs))), true
		}
		args, err := in.evalArgs(env, argExprs)
		if err != nil {
			return nil, err, true
		}
		lv, ok := args[0].(ListValue)
		if !ok {
			return nil, belayerr.Runtime(line, col,
				"`set_from_list` expects a List, got "+TypeName(args[0])), true
		}
		out := make(SetValue, 0, len(lv))
		for _, e := range lv {
			// mapSetValue inserts at the sorted position and dedupes (the Set
			// shares the Map backing, so its order is the Map's canonical order).
			out = SetValue(mapSetValue(MapValue(out), e, UnitValue{}))
		}
		return out, nil, true
	}
	if name != "min" && name != "max" && name != "interval" && name != "wide_div" {
		return nil, nil, false
	}
	if len(argExprs) != 2 {
		return nil, belayerr.Runtime(line, col,
			"`"+name+"` expects 2 arguments, got "+strconv.Itoa(len(argExprs)), []string{
				"`" + name + "` takes exactly two arguments",
				"`interval(lo, hi)` builds an Interval; `wide_div(a, b)` encloses a quotient",
			}...), true
	}
	args, err := in.evalArgs(env, argExprs)
	if err != nil {
		return nil, err, true
	}
	if name == "interval" {
		v, ierr := intervalCtor(args, line, col)
		return v, ierr, true
	}
	if name == "wide_div" {
		v, werr := wideDiv(args, line, col)
		return v, werr, true
	}
	less, oerr := orderLess(args[0], args[1], line, col)
	if oerr != nil {
		return nil, oerr, true
	}
	if name == "min" {
		if less {
			return args[0], nil, true
		}
		return args[1], nil, true
	}
	if less {
		return args[1], nil, true
	}
	return args[0], nil, true
}

// orderLess is the runtime's pinned `<` over the Ordered fragment: Int and
// String byte order. A value outside the fragment is a loud runtime error, not
// a silent fallback.
func orderLess(a, b Value, line, col int) (bool, *belayerr.Err) {
	switch x := a.(type) {
	case IntValue:
		y, ok := b.(IntValue)
		if !ok {
			return false, belayerr.Runtime(line, col,
				"`min`/`max` arguments must share one type: got Int and "+TypeName(b),
				"Int and String are the runtime-pinned Ordered fragment")
		}
		return x < y, nil
	case StringValue:
		y, ok := b.(StringValue)
		if !ok {
			return false, belayerr.Runtime(line, col,
				"`min`/`max` arguments must share one type: got String and "+TypeName(b),
				"Int and String are the runtime-pinned Ordered fragment")
		}
		return string(x) < string(y), nil
	default:
		return false, belayerr.Runtime(line, col,
			"`min`/`max` cannot order "+TypeName(a),
			"Int and String are the runtime-pinned Ordered fragment; a user Ordered type needs a compiled comparison")
	}
}

// evalBaseCondition applies one Base condition verb. The SMT encodings in
// check/vc.go and the C lowering in backend/emit.go use the same semantics:
// in_range is half-open [lo, hi); expired(now, t) means now > t.
func (in *Interp) evalBaseCondition(name string, args []Value, line, col int) (Value, *belayerr.Err) {
	bad := func(want string, got Value) (Value, *belayerr.Err) {
		return nil, belayerr.Runtime(line, col,
			"condition verb `"+name+"` expects "+want+", got "+TypeName(got), []string{
				"Base condition verbs are typed; cite them with matching arguments",
				"or define a condition verb for this predicate",
			}...)
	}
	intArg := func(i int) (int64, bool) {
		if i >= len(args) {
			return 0, false
		}
		n, ok := args[i].(IntValue)
		return int64(n), ok
	}
	strArg := func(i int) (string, bool) {
		if i >= len(args) {
			return "", false
		}
		s, ok := args[i].(StringValue)
		return string(s), ok
	}
	arity := func(n int) (Value, *belayerr.Err) {
		if len(args) == n {
			return nil, nil
		}
		return nil, belayerr.Runtime(line, col,
			"condition verb `"+name+"` expects "+strconv.Itoa(n)+" argument(s), got "+strconv.Itoa(len(args)))
	}

	switch name {
	case "is_positive", "is_negative", "is_zero":
		if _, err := arity(1); err != nil {
			return nil, err
		}
		n, ok := intArg(0)
		if !ok {
			return bad("Int", args[0])
		}
		switch name {
		case "is_positive":
			return BoolValue(n > 0), nil
		case "is_negative":
			return BoolValue(n < 0), nil
		default:
			return BoolValue(n == 0), nil
		}
	case "is_less_than", "is_at_most", "is_greater_than", "is_at_least":
		if _, err := arity(2); err != nil {
			return nil, err
		}
		a, ok := intArg(0)
		if !ok {
			return bad("Int", args[0])
		}
		b, ok := intArg(1)
		if !ok {
			return bad("Int", args[1])
		}
		switch name {
		case "is_less_than":
			return BoolValue(a < b), nil
		case "is_at_most":
			return BoolValue(a <= b), nil
		case "is_greater_than":
			return BoolValue(a > b), nil
		default:
			return BoolValue(a >= b), nil
		}
	case "is_equal", "is_not_equal":
		if _, err := arity(2); err != nil {
			return nil, err
		}
		eq, err := equalValues(args[0], args[1], line, col)
		if err != nil {
			return nil, err
		}
		if name == "is_not_equal" {
			eq = !eq
		}
		return BoolValue(eq), nil
	case "divisible_by":
		if _, err := arity(2); err != nil {
			return nil, err
		}
		x, ok := intArg(0)
		if !ok {
			return bad("Int", args[0])
		}
		n, ok := intArg(1)
		if !ok {
			return bad("Int", args[1])
		}
		if n == 0 {
			return nil, belayerr.Runtime(line, col,
				"division by zero", []string{
					"`divisible_by(x, n)` computes x % n; n evaluated to 0",
					"the divisor of a divisibility condition must be nonzero",
				}...)
		}
		return BoolValue(x%n == 0), nil
	case "in_range":
		if _, err := arity(3); err != nil {
			return nil, err
		}
		value, ok := intArg(0)
		if !ok {
			return bad("Int", args[0])
		}
		lo, ok := intArg(1)
		if !ok {
			return bad("Int", args[1])
		}
		hi, ok := intArg(2)
		if !ok {
			return bad("Int", args[2])
		}
		return BoolValue(lo <= value && value < hi), nil
	case "expired":
		if _, err := arity(2); err != nil {
			return nil, err
		}
		now, ok := intArg(0)
		if !ok {
			return bad("Int", args[0])
		}
		t, ok := intArg(1)
		if !ok {
			return bad("Int", args[1])
		}
		return BoolValue(now > t), nil
	case "is_empty", "nonempty":
		if _, err := arity(1); err != nil {
			return nil, err
		}
		s, ok := strArg(0)
		if !ok {
			return bad("String", args[0])
		}
		if name == "is_empty" {
			return BoolValue(len(s) == 0), nil
		}
		return BoolValue(len(s) > 0), nil
	}
	return nil, belayerr.Runtime(line, col,
		"condition verb `"+name+"` is not executable in the gym", []string{
			"Base verbs run natively; a project verb needs a definition the runtime understands (M9b)",
			"cite a Base condition verb, or bind a Bool and cite the symbol",
		}...)
}

// opTypeError reports a mistyped body operator operand at the operator site.
func (in *Interp) opTypeError(line, col int, op, want string, got Value) *belayerr.Err {
	return belayerr.Runtime(line, col,
		"operator `"+op+"` expects "+want+" operands, got "+TypeName(got),
		"body operators are typed: Int arithmetic and comparisons, Bool conditions, String concatenation with `++`",
		"bind the value or compute over Int before applying an operator")
}

// equalValues compares two scalar values for `==`. Int, String, Atom, Bool, and
// Unit are comparable; aggregate values (rows, files, lists, capabilities) are
// not, because structural equality over them is not pinned in v1.
func equalValues(l, r Value, line, col int) (bool, *belayerr.Err) {
	switch lv := l.(type) {
	case SetValue:
		rv, ok := r.(SetValue)
		if !ok || len(lv) != len(rv) {
			return false, nil
		}
		for i := range lv {
			eq, err := equalValues(lv[i].Key, rv[i].Key, line, col)
			if err != nil || !eq {
				return false, err
			}
		}
		return true, nil
	case IntervalValue:
		rv, ok := r.(IntervalValue)
		return ok && lv.Lo == rv.Lo && lv.Hi == rv.Hi, nil
	case DecimalValue:
		rv, ok := r.(DecimalValue)
		return ok && lv.N == rv.N && lv.Scale == rv.Scale, nil
	case IntValue:
		rv, ok := r.(IntValue)
		return ok && lv == rv, nil
	case StringValue:
		rv, ok := r.(StringValue)
		return ok && lv == rv, nil
	case AtomValue:
		rv, ok := r.(AtomValue)
		return ok && lv == rv, nil
	case BoolValue:
		rv, ok := r.(BoolValue)
		return ok && lv == rv, nil
	case UnitValue:
		_, ok := r.(UnitValue)
		return ok, nil
	case *RecordValue:
		// Structural equality: same declared type and every field equal.
		rv, ok := r.(*RecordValue)
		if !ok || lv == nil || rv == nil || lv.Type != rv.Type || len(lv.Fields) != len(rv.Fields) {
			return false, nil
		}
		for name, lf := range lv.Fields {
			rf, ok := rv.Fields[name]
			if !ok {
				return false, nil
			}
			eq, err := equalValues(lf, rf, line, col)
			if err != nil || !eq {
				return eq, err
			}
		}
		return true, nil
	case EnumValue:
		// Enums are equal when the type and case match and the payloads (when
		// present) are structurally equal.
		rv, ok := r.(EnumValue)
		if !ok || lv.Type != rv.Type || lv.Case != rv.Case {
			return false, nil
		}
		lps, rps := lv.PayloadValues(), rv.PayloadValues()
		if len(lps) != len(rps) {
			return false, nil
		}
		for i := range lps {
			eq, err := equalValues(lps[i], rps[i], line, col)
			if err != nil || !eq {
				return eq, err
			}
		}
		return true, nil
	case ListValue:
		// Lists compare element-wise in index order.
		rv, ok := r.(ListValue)
		if !ok || len(lv) != len(rv) {
			return false, nil
		}
		for i := range lv {
			eq, err := equalValues(lv[i], rv[i], line, col)
			if err != nil || !eq {
				return eq, err
			}
		}
		return true, nil
	case MapValue:
		// Maps compare by key association, not insertion order: two maps with
		// the same keys mapped to equal values are equal. Insertion order stays
		// observable through keys()/values() and rendering.
		rv, ok := r.(MapValue)
		if !ok || len(lv) != len(rv) {
			return false, nil
		}
		for _, le := range lv {
			ri := mapKeyIndex(rv, le.Key)
			if ri < 0 {
				return false, nil
			}
			eq, err := equalValues(le.Value, rv[ri].Value, line, col)
			if err != nil || !eq {
				return eq, err
			}
		}
		return true, nil
	default:
		return false, belayerr.Runtime(line, col,
			"equality is not defined over "+TypeName(l),
			"`==` compares Int, String, Atom, Bool, Unit, records, enums, lists, and maps",
			"compare an Int field instead, or keep the value as data")
	}
}

// evalSym resolves a symbol. The lexer merges dotted names, so `row.name` is
// one SymExpr, not a FieldBodyExpr: resolve the first segment in the
// environment, then read the remaining segments as fields.
// unwrapRegion is the runtime liveness belt for region-owned locals (M-arc②).
// A `RegionValue` sitting in an environment slot is checked against the run's
// registry and unwrapped before use; a dead region is a loud E_REGION_DEAD
// naming both sites. A `RegionBufValue` is checked the same way but returned
// as-is (it is opaque by design). Non-region values pass through.
func (in *Interp) unwrapRegion(v Value, line, col int) (Value, *belayerr.Err) {
	switch rv := v.(type) {
	case RegionValue:
		if in.gym != nil {
			if err := in.gym.regionLive(rv.ID, line, col); err != nil {
				return nil, err
			}
		}
		return rv.Inner, nil
	case RegionBufValue:
		if in.gym != nil {
			if err := in.gym.regionLive(rv.ID, line, col); err != nil {
				return nil, err
			}
		}
		return rv, nil
	}
	return v, nil
}

// evalSym resolves one symbol name to its value.
func (in *Interp) evalSym(env *Env, x *syntax.SymExpr) (Value, *belayerr.Err) {
	head, rest, tail := splitSymbol(x.Name)
	v, ok := env.Lookup(head)
	if !ok {
		// SE-1 layer 5: `secrets.NAME` resolves through the world's declared
		// secret set at runtime, mirroring the checker's namespace rule (the
		// checker branch lives in the same env-lookup-miss position). A local
		// binding owns its head first (we are in the miss branch), and
		// `secrets` is a world-owned namespace, never a local. A declared
		// name resolves to the opaque SecretValue from the run's store; a
		// store miss is E_SECRET_MISSING; an undeclared name is
		// E_SECRET_UNDECLARED with a did-you-mean over the declared names
		// (defense in depth: the checker refuses first, the runtime repeats
		// the rule).
		if head == "secrets" && tail {
			return in.resolveSecret(rest, x.Line, x.Col)
		}
		// M19: a module file may qualify its own enum case value
		// (`users.State.ok`). Resolve the self-qualifier to the same-file
		// declaration; true cross-file runtime resolution is out of scope.
		if in.prog.IsSelfQualifier(head) {
			if item, caseName, hasCase := splitSymbol(rest); hasCase {
				if ev, ok := in.nullaryEnumValue(item + "." + caseName); ok {
					return ev, nil
				}
			}
		}
		// M16: a dotted nullary enum case is a value (`AuthError.denied`).
		if ev, ok := in.nullaryEnumValue(x.Name); ok {
			return ev, nil
		}
		return nil, in.unknownSymbol(x, head, env)
	}
	if !tail {
		return in.unwrapRegion(v, x.Line, x.Col)
	}
	unwrapped, err := in.unwrapRegion(v, x.Line, x.Col)
	if err != nil {
		return nil, err
	}
	v = unwrapped
	for _, seg := range strings.Split(rest, ".") {
		next, err := in.getField(v, seg, x.Line, x.Col)
		if err != nil {
			return nil, err
		}
		v = next
	}
	return v, nil
}

// getField reads one field from a value and, on failure, names what is
// available. Capabilities do not have fields: they have methods, so the error
// teaches the call form.
func (in *Interp) getField(v Value, name string, line, col int) (Value, *belayerr.Err) {
	if f, ok := field(v, name); ok {
		return f, nil
	}
	if capv, ok := v.(CapValue); ok {
		methods := []string{}
		if capv.Cap != nil {
			methods = capv.Cap.Methods()
		}
		hints := make([]string, 0, len(methods)+2)
		for _, cand := range belayerr.DidYouMean(name, methods) {
			hints = append(hints, "did you mean `"+name+"` as a method: `."+cand+"(...)`?")
		}
		if len(methods) > 0 {
			hints = append(hints, "available methods: "+strings.Join(methods, ", "))
		}
		hints = append(hints, "capability methods are called: `receiver.method(args)`")
		return nil, belayerr.Runtime(line, col,
			"capability `"+capv.Cap.Name()+"` has methods, not fields", hints...)
	}
	hints := []string{}
	if names := FieldNames(v); len(names) > 0 {
		for _, cand := range belayerr.DidYouMean(name, names) {
			hints = append(hints, "did you mean `"+cand+"`?")
		}
		hints = append(hints, "fields available: "+strings.Join(names, ", "))
	} else {
		hints = append(hints, "a value of type "+TypeName(v)+" has no fields")
	}
	return nil, belayerr.Runtime(line, col,
		"value of type "+TypeName(v)+" has no field `"+name+"`", hints...)
}

// evalCall evaluates a call. Dotted names are capability method calls when the
// head resolves to a capability value; otherwise they are namespace calls,
// which the gym does not provide. A bare name is a same-file function or a
// declared foreign.
func (in *Interp) evalCall(env *Env, x *syntax.CallBodyExpr) (Value, *belayerr.Err) {
	switch callee := x.Callee.(type) {
	case *syntax.SymExpr:
		// M19: a module file may qualify its own items. Resolve the self-
		// qualifier before the ordinary type/namespace rules; cross-file
		// runtime resolution is out of scope (one file per run).
		if head, rest, tail := splitSymbol(callee.Name); tail && in.prog.IsSelfQualifier(head) {
			if item, caseName, hasCase := splitSymbol(rest); hasCase {
				if t := in.prog.Types[item]; t != nil && t.Enum {
					return in.evalEnumConstruction(env, x, t, caseName)
				}
			} else if t := in.prog.Types[rest]; t != nil && !t.Enum {
				return in.evalConstruction(env, x, t)
			}
		}
		// M14b: a call whose callee names a declared type is construction.
		if !strings.Contains(callee.Name, ".") {
			if t := in.prog.Types[callee.Name]; t != nil && !t.Enum {
				return in.evalConstruction(env, x, t)
			}
			// A `rows NAME { ... }` name is a Row-literal constructor, not a
			// declared struct; it lives in the RowsSchemas table, so the
			// type-table branch above does not reach it. The schema resolves
			// BY NAME (storage-generalization I2: many schemas, no pick).
			if schema := in.prog.RowsSchemas[callee.Name]; schema != nil {
				return in.evalRowsConstruction(env, x, schema)
			}
		} else if head, rest, tail := splitSymbol(callee.Name); tail && !strings.Contains(rest, ".") {
			if t := in.prog.Types[head]; t != nil && t.Enum {
				return in.evalEnumConstruction(env, x, t, rest)
			}
		}
		if decl, ok := in.prog.Foreigns[callee.Name]; ok {
			return in.callForeign(decl, env, x)
		}
		head, rest, tail := splitSymbol(callee.Name)
		if recv, ok := env.Lookup(head); ok {
			if !tail {
				return nil, belayerr.Runtime(x.Line, x.Col,
					"`"+head+"` is a value and is not callable", []string{
						"capabilities are called as `cap.method(args)`",
						"same-file functions are called by name",
					}...)
			}
			if strings.Contains(rest, ".") {
				return in.dispatchChained(recv, callee.Name, rest, env, x.Args, x.Line, x.Col)
			}
			return in.dispatch(recv, rest, env, x.Args, x.Line, x.Col)
		}
		if tail && in.prog.IsSelfQualifier(head) && !strings.Contains(rest, ".") {
			if fn, ok := in.prog.Fns[rest]; ok {
				args, err := in.evalArgs(env, x.Args)
				if err != nil {
					return nil, err
				}
				return in.invoke(fn, args, x.Line, x.Col)
			}
		}
		if !tail {
			if fn, ok := in.prog.Fns[head]; ok {
				args, err := in.evalArgs(env, x.Args)
				if err != nil {
					return nil, err
				}
				return in.invoke(fn, args, x.Line, x.Col)
			}
			// EG-3: the free scalar pair. A declared fn/local of the same
			// spelling wins (handled above); only a name that would otherwise
			// fall through is the builtin. Arguments are evaluated here so
			// effects/fuel match the call site.
			if v, err, handled := in.evalScalarBuiltin(head, env, x.Args, x.Line, x.Col); handled {
				return v, err
			}
			// M25: a Base condition verb in value position evaluates through
			// the same table and semantics as a citation. The call node already
			// charged its step in eval, so the argument evaluations are the only
			// remaining fuel; the C backend's baseValueCall matches.
			if base, ok := syntax.LookupBaseConditionVerb(head); ok {
				return in.evalBaseConditionValue(env, x, base)
			}
			return nil, in.unknownCall(callee.Name, x.Line, x.Col, env)
		}
		// Storage-generalization I2/I3: the table-scoped mint's runtime half.
		// The checker accepts `Notes.scoped(p)` (checkTableScopedMint) and the
		// interp mints the handle here: a request-scoped ScopeValue whose
		// Table is the schema's name lowercased, exactly the selector the
		// MAC'd claim attests and the store resolves against. The dispatch
		// precedes the isTypeName refusal so a declared schema name is never
		// read as a type namespace (the mint is the namespace's one verb; any
		// other tail refuses naming that).
		if tail && !strings.Contains(rest, ".") && in.prog.RowsSchemas[head] != nil {
			if rest != "scoped" {
				return nil, belayerr.Runtime(x.Line, x.Col,
					"`"+head+"` is a declared `rows` schema and has no method `"+rest+"`", []string{
						"the schema namespace mints exactly one handle: `" + head + ".scoped(p)`",
						"the handle carries the table; its row verbs are the DbScope surface",
					}...)
			}
			args, aerr := in.evalArgs(env, x.Args)
			if aerr != nil {
				return nil, aerr
			}
			if err := wantArgs(head, "scoped", args, 1, x.Line, x.Col); err != nil {
				return nil, err
			}
			p, err := argPrincipal(head, "scoped", args, 0, x.Line, x.Col)
			if err != nil {
				return nil, err
			}
			sv := in.gym.scopeFromPrincipal(p)
			sv.Table = strings.ToLower(head)
			return sv, nil
		}
		if isTypeName(head) {
			return nil, belayerr.Runtime(x.Line, x.Col,
				"type namespace `"+head+"` is not available in the gym", []string{
					"the gym dispatches capability methods and same-file functions only",
					"`" + head + "." + rest + "` needs the stdlib/foreign surface (M5)",
				}...)
		}
		return nil, in.unknownCall(callee.Name, x.Line, x.Col, env)
	case *syntax.FieldBodyExpr:
		recv, err := in.eval(env, callee.Recv)
		if err != nil {
			return nil, err
		}
		return in.dispatch(recv, callee.Name, env, x.Args, x.Line, x.Col)
	case *syntax.ParenBodyExpr:
		recv, err := in.eval(env, callee.Inner)
		if err != nil {
			return nil, err
		}
		return nil, belayerr.Runtime(x.Line, x.Col,
			"value of type "+TypeName(recv)+" is not callable", []string{
				"capabilities are called as `cap.method(args)`",
				"a field is read without parentheses: `row.name`",
			}...)
	default:
		return nil, belayerr.Runtime(x.Line, x.Col,
			"expression is not callable", []string{
				"callees are capability methods, same-file function names, or fields",
			}...)
	}
}

// callForeign runs one declared foreign through the harness. Without a mapped
// binary the gym keeps its M3.5 behaviour: E_FOREIGN names the gap, and a
// declared-but-never-called foreign costs nothing. Arguments are evaluated
// before the seam so a body failure stays a body failure.
func (in *Interp) callForeign(decl *syntax.ForeignDecl, env *Env, x *syntax.CallBodyExpr) (Value, *belayerr.Err) {
	if in.gym == nil || in.gym.foreign == nil {
		return nil, belayerr.Foreign(x.Line, x.Col, decl.Name)
	}
	if !in.gym.foreign.Has(decl.Name) {
		return nil, belayerr.ForeignNoBinary(x.Line, x.Col, decl.Name)
	}
	args, err := in.evalArgs(env, x.Args)
	if err != nil {
		return nil, err
	}
	if decl.ResultBody != "" {
		// TF-2/TF-4b: a structured result is decoded AGAINST the declared body
		// schema, so a Decimal field converts exactly from the raw JSON number
		// (never through the strict generic unmarshal, which refuses
		// fractions). The shape belt runs inside CallSchema.
		return in.gym.foreign.CallSchema(decl, args, x.Line, x.Col, in.prog.Bodies)
	}
	return in.gym.foreign.Call(decl, args, x.Line, x.Col)
}

// dispatch evaluates call arguments and invokes a capability method.
func (in *Interp) dispatch(recv Value, method string, env *Env, argExprs []syntax.BodyExpr, line, col int) (Value, *belayerr.Err) {
	// M-arc④: a method call on a region-owned value reads it. Unwrap through
	// the registry first so a post-free call is a loud E_REGION_DEAD and a live
	// region container dispatches on its inner List/Map. Non-region receivers
	// pass through unchanged.
	unwrapped, err := in.unwrapRegion(recv, line, col)
	if err != nil {
		return nil, err
	}
	recv = unwrapped
	if dv, ok := recv.(DecimalValue); ok && method == "to_scale" {
		args, err := in.evalArgs(env, argExprs)
		if err != nil {
			return nil, err
		}
		if len(args) != 1 {
			return nil, belayerr.Runtime(line, col, "`to_scale` expects 1 argument")
		}
		target, ok := args[0].(IntValue)
		if !ok || target < 0 {
			return nil, belayerr.Runtime(line, col, "`to_scale` expects a non-negative Int scale")
		}
		return convertDecimal(dv, int(target)), nil
	}
	// Collections first (M15): List/Map are their own receivers. Only then do
	// builtin scalar receivers (String/Int) apply.
	if kind, ok := collectionReceiver(recv); ok {
		args, err := in.evalArgs(env, argExprs)
		if err != nil {
			return nil, err
		}
		return in.callCollection(recv, kind, method, args, line, col)
	}
	if _, ok := builtinReceiver(recv); ok {
		args, err := in.evalArgs(env, argExprs)
		if err != nil {
			return nil, err
		}
		return in.callBuiltin(recv, method, args, line, col)
	}
	capv, ok := recv.(CapValue)
	if !ok {
		// M36b: a derived DbScope is a local value with its own row verbs.
		if sv, isScope := recv.(ScopeValue); isScope {
			args, err := in.evalArgs(env, argExprs)
			if err != nil {
				return nil, err
			}
			return in.dispatchScope(sv, method, args, line, col)
		}
		// NET-1b: the sealed NetHost scoped client's request verbs.
		if nv, isNet := recv.(NetHostValue); isNet {
			args, err := in.evalArgs(env, argExprs)
			if err != nil {
				return nil, err
			}
			return in.dispatchNetHost(nv, method, args, line, col)
		}
		// NET-1c: the Response decode (`resp.body_json(schema)`).
		if rv, isResp := recv.(*RecordValue); isResp && rv.Type == "Response" {
			args, err := in.evalArgs(env, argExprs)
			if err != nil {
				return nil, err
			}
			return in.dispatchResponse(rv, method, args, line, col)
		}
		// M-arc②: an Arena handle is a sealed local witness with its own
		// memory verbs. It is not authority (only `arena.new` is), so it
		// dispatches here, beside DbScope.
		if av, isArena := recv.(ArenaValue); isArena {
			args, err := in.evalArgs(env, argExprs)
			if err != nil {
				return nil, err
			}
			return in.dispatchArena(av, method, args, line, col)
		}
		// The Principal is sealed against forging, but reading its granted
		// role is legitimate: an authorization check has to name the role it
		// was handed. Only read-only verbs dispatch here.
		if pv, isPrincipal := recv.(PrincipalValue); isPrincipal {
			args, err := in.evalArgs(env, argExprs)
			if err != nil {
				return nil, err
			}
			return in.dispatchPrincipal(pv, method, args, line, col)
		}
		return nil, belayerr.Runtime(line, col,
			"value of type "+TypeName(recv)+" is not callable", []string{
				"capabilities are called as `cap.method(args)`",
				"fields are read with `.name`, not `(...)`",
			}...)
	}
	if capv.Cap == nil {
		return nil, belayerr.Runtime(line, col, "capability handle is empty")
	}
	args, err := in.evalArgs(env, argExprs)
	if err != nil {
		return nil, err
	}
	return capv.Cap.Call(in, method, args, line, col)
}

// dispatchChained lowers a method call whose callee is a field path,
// `r.xs.len()`. The head is already resolved to a value; the intermediate
// segments are field reads (mirroring evalSym's walk), and the final segment
// is dispatched as a method on the value the path names. A failed field read
// names the full callee path so the diagnostic points at the call, not just
// the segment.
func (in *Interp) dispatchChained(recv Value, full, rest string, env *Env, argExprs []syntax.BodyExpr, line, col int) (Value, *belayerr.Err) {
	unwrapped, err := in.unwrapRegion(recv, line, col)
	if err != nil {
		return nil, err
	}
	recv = unwrapped
	segs := strings.Split(rest, ".")
	for _, seg := range segs[:len(segs)-1] {
		next, ferr := in.getField(recv, seg, line, col)
		if ferr != nil {
			ferr.Msg = "cannot resolve `" + full + "`: " + ferr.Msg
			return nil, ferr
		}
		// A region-owned field reads through the registry before the next
		// segment, exactly as evalSym unwraps the head before its walk.
		next, err = in.unwrapRegion(next, line, col)
		if err != nil {
			return nil, err
		}
		recv = next
	}
	return in.dispatch(recv, segs[len(segs)-1], env, argExprs, line, col)
}

func (in *Interp) evalArgs(env *Env, argExprs []syntax.BodyExpr) ([]Value, *belayerr.Err) {
	args := make([]Value, len(argExprs))
	for i, a := range argExprs {
		v, err := in.eval(env, a)
		if err != nil {
			return nil, err
		}
		args[i] = v
	}
	return args, nil
}

func (in *Interp) unknownSymbol(x *syntax.SymExpr, head string, env *Env) *belayerr.Err {
	names := env.Names()
	hints := make([]string, 0, len(names)+3)
	for _, cand := range belayerr.DidYouMean(head, names) {
		hints = append(hints, "did you mean `"+cand+"`?")
	}
	if isTypeName(head) {
		hints = append(hints, "type namespaces are not values in the gym; capabilities are parameters")
	}
	hints = append(hints,
		"body symbols resolve to parameters and earlier `let` bindings only",
		"add it as a parameter, or bind it with `let` before use")
	return belayerr.Runtime(x.Line, x.Col, "unknown symbol: "+head, hints...)
}

func (in *Interp) unknownCall(name string, line, col int, env *Env) *belayerr.Err {
	candidates := append(in.prog.FunctionNames(), env.Names()...)
	hints := make([]string, 0, len(candidates)+2)
	for _, cand := range belayerr.DidYouMean(name, candidates) {
		hints = append(hints, "did you mean `"+cand+"`?")
	}
	if len(in.prog.Foreigns) > 0 {
		hints = append(hints, "foreigns are declared but not runnable in the gym")
	}
	hints = append(hints, "call a same-file function by name, or a capability method as `cap.method(args)`")
	return belayerr.Runtime(line, col, "unknown function: "+name, hints...)
}

// tick charges one evaluation step and reports E_FUEL when the budget is
// exhausted. The budget is inclusive: fuel == 1 permits exactly one step.
func (in *Interp) tick(line, col int) *belayerr.Err {
	in.steps++
	if in.steps > in.fuel {
		return belayerr.Fuel(line, col, in.fuel)
	}
	return nil
}

// evalInterp builds an interpolated string (M17b). Each part renders with the
// Display rule — a String contributes its raw bytes, every other value its
// canonical Render form — and the parts concatenate in source order. Working on
// []byte-equivalent bytes keeps the interpreter and the C backend byte-identical.
func (in *Interp) evalInterp(env *Env, x *syntax.InterpStringExpr) (Value, *belayerr.Err) {
	var b strings.Builder
	for _, seg := range x.Segs {
		if seg.Kind == syntax.InterpLit {
			b.WriteString(seg.Lit)
			continue
		}
		v, err := in.eval(env, seg.Expr)
		if err != nil {
			return nil, err
		}
		b.WriteString(Display(v))
	}
	return StringValue(b.String()), nil
}

func literal(x *syntax.LitBodyExpr) (Value, *belayerr.Err) {
	switch x.Kind {
	case syntax.LitString:
		return StringValue(x.Text), nil
	case syntax.LitBool:
		return BoolValue(x.Text == "true"), nil
	case syntax.LitDecimal:
		// NT-1: a decimal literal carries its smallest fitting scale in the
		// text; parse to the scaled Int at that scale.
		n, scale, ok := parseDecimalLiteral(x.Text)
		if !ok {
			return nil, belayerr.Runtime(x.Line, x.Col,
				"decimal literal out of range: "+x.Text)
		}
		return DecimalValue{N: n, Scale: scale}, nil
	}
	n, err := strconv.ParseInt(x.Text, 10, 64)
	if err != nil {
		return nil, belayerr.Runtime(x.Line, x.Col,
			"integer literal out of range: "+x.Text,
			"integer literals are 64-bit signed values")
	}
	return IntValue(n), nil
}

// splitSymbol splits a dotted name at the first dot.
func splitSymbol(name string) (head, rest string, hasTail bool) {
	if i := strings.IndexByte(name, '.'); i >= 0 {
		return name[:i], name[i+1:], true
	}
	return name, "", false
}

// isTypeName reports whether name follows the Belay convention for a type or
// namespace name (an uppercase ASCII initial).
func isTypeName(name string) bool {
	return name != "" && name[0] >= 'A' && name[0] <= 'Z'
}

// exprPos returns the starting position of a body expression.
func exprPos(e syntax.BodyExpr) (int, int) {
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
		return exprPos(x.Inner)
	}
	return 1, 1
}

// decimalDiv computes (a / 10^sa) / (b / 10^sb) at result scale sr with the
// declared half-up (away-from-zero) policy. Returns ok=false for b == 0.
func decimalDiv(a, b int64, sb, sr int) (int64, error) {
	if b == 0 {
		return 0, fmt.Errorf("division by zero")
	}
	pow := int64(1)
	for i := 0; i < sb; i++ {
		pow *= 10
	}
	if sr > sb {
		for i := 0; i < sr-sb; i++ {
			pow /= 10
			if pow == 0 {
				pow = 1
				break
			}
		}
	}
	num := int64(uint64(a) * uint64(pow))
	q := num / b
	rem := num % b
	if rem != 0 {
		absRem := rem
		if absRem < 0 {
			absRem = -absRem
		}
		absB := b
		if absB < 0 {
			absB = -absB
		}
		if absRem*2 >= absB {
			if (num < 0) != (b < 0) {
				q--
			} else {
				q++
			}
		}
	}
	return q, nil
}

// convertDecimal rescales with half-up (away-from-zero) rounding.
func convertDecimal(d DecimalValue, target int) DecimalValue {
	if target == d.Scale {
		return d
	}
	if target > d.Scale {
		pow := int64(1)
		for i := 0; i < target-d.Scale; i++ {
			pow *= 10
		}
		return DecimalValue{N: int64(uint64(d.N) * uint64(pow)), Scale: target}
	}
	pow := int64(1)
	for i := 0; i < d.Scale-target; i++ {
		pow *= 10
	}
	q := d.N / pow
	rem := d.N % pow
	if rem != 0 {
		absRem := rem
		if absRem < 0 {
			absRem = -absRem
		}
		if absRem*2 >= pow {
			if d.N < 0 {
				q--
			} else {
				q++
			}
		}
	}
	return DecimalValue{N: q, Scale: target}
}

// parseDecimalLiteral parses a `1.25` source literal into the scaled Int at its
// smallest fitting scale (the digits after the dot). It reports ok=false on a
// malformed or out-of-range literal so the caller emits the runtime diagnostic.
func parseDecimalLiteral(text string) (int64, int, bool) {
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

// intervalMulDec multiplies two scaled Decimals exactly; the scales compose.
func intervalMulDec(a, b DecimalValue) DecimalValue {
	return DecimalValue{N: int64(uint64(a.N) * uint64(b.N)), Scale: a.Scale + b.Scale}
}

// decimalPow10 is 10^n with the same wrap semantics as decimalDiv's scaling
// loop, so the interval tier matches the Decimal tier exactly.
func decimalPow10(n int) int64 {
	pow := int64(1)
	for i := 0; i < n; i++ {
		pow *= 10
	}
	return pow
}

// decimalFloorDiv returns floor(a * 10^scale / b): the lower directed rounding
// of the exact quotient a/b represented at the given scale.
func decimalFloorDiv(a, b int64, scale int) int64 {
	num := int64(uint64(a) * uint64(decimalPow10(scale)))
	q := num / b
	r := num % b
	if r != 0 && ((r < 0) != (b < 0)) {
		q--
	}
	return q
}

// decimalCeilDiv returns ceil(a * 10^scale / b): the upper directed rounding.
func decimalCeilDiv(a, b int64, scale int) int64 {
	num := int64(uint64(a) * uint64(decimalPow10(scale)))
	q := num / b
	r := num % b
	if r != 0 && ((r < 0) == (b < 0)) {
		q++
	}
	return q
}

// intervalCtor builds an Interval from two same-scale Decimals. It is the only
// way an Interval exists; lo > hi is a programming error (v1 intervals are never
// empty by construction — a computed empty interval needs solving ops).
func intervalCtor(args []Value, line, col int) (Value, *belayerr.Err) {
	lo, ok := args[0].(DecimalValue)
	hi, ok2 := args[1].(DecimalValue)
	if !ok || !ok2 {
		return nil, belayerr.Runtime(line, col,
			"`interval` expects two Decimal endpoints, got "+TypeName(args[0])+" and "+TypeName(args[1]),
			"interval(lo, hi) builds an honest enclosure from two same-scale Decimals")
	}
	if lo.Scale != hi.Scale {
		return nil, belayerr.Runtime(line, col,
			"`interval` endpoints must share one scale",
			"convert explicitly with `d.to_scale(n)`")
	}
	if lo.N > hi.N {
		return nil, belayerr.IntervalBounds(line, col,
			renderDecimal(lo.N, lo.Scale), renderDecimal(hi.N, hi.Scale))
	}
	return IntervalValue{Lo: lo, Hi: hi}, nil
}

// wideDiv returns the guaranteed enclosure of the exact quotient a/b at the
// operands' scale: [floor, ceil] of a*10^s/b. This is the explicit escalation —
// a Decimal division the program declares it wants bounded, never ambient.
func wideDiv(args []Value, line, col int) (Value, *belayerr.Err) {
	a, ok := args[0].(DecimalValue)
	b, ok2 := args[1].(DecimalValue)
	if !ok || !ok2 {
		return nil, belayerr.Runtime(line, col,
			"`wide_div` expects two Decimal arguments, got "+TypeName(args[0])+" and "+TypeName(args[1]),
			"wide_div(a, b) returns the enclosure of the exact quotient")
	}
	if a.Scale != b.Scale {
		return nil, belayerr.Runtime(line, col,
			"`wide_div` arguments must share one scale",
			"convert explicitly with `d.to_scale(n)`")
	}
	if b.N == 0 {
		return nil, belayerr.Runtime(line, col, "division by zero", "the divisor evaluated to 0")
	}
	lo := decimalFloorDiv(a.N, b.N, a.Scale)
	hi := decimalCeilDiv(a.N, b.N, a.Scale)
	return IntervalValue{
		Lo: DecimalValue{N: lo, Scale: a.Scale},
		Hi: DecimalValue{N: hi, Scale: a.Scale},
	}, nil
}
