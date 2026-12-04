package backend

// The CS-2-ii lowering: one declared runloop becomes one dispatch table, one
// init wrapper, and one loop main. The runtime layer (CS-2-i, scheduler.c)
// owns the semantics — the fold, the per-event mint, the bounded drain, the
// settle. This file owns only the compile-time derivation: the handler arms in
// DECLARATION order, the per-event Principal role read from the handler's own
// leading parameter, and the trace payloads materialized as ordinary C locals
// in main (they call bel_int/bel_string/bel_list, so they cannot be static
// initializers).
//
// Two deliberate gaps are recorded here rather than papered over:
//
//   - bel_loop_dispatch_entry has no write bit. The runtime mints every
//     per-event Principal with write=0 (bel_rt_principal_mint_event(g, role,
//     0)). The declaration's write authority belongs to the C-3 store; this
//     table must not invent a field the runtime does not read.
//   - Each emitted handler fn opens with bel_enter, which charges the single
//     call-entry tick interp.invoke charges per call. The runner adds none
//     (scheduler.c loop_dispatch), so a compiled event's fuel is exactly the
//     interpreter's. CS-2-ii fixed an earlier double charge here at the source.

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	belayerr "github.com/belay-lang/belay/errors"
	"github.com/belay-lang/belay/interp"
	"github.com/belay-lang/belay/syntax"
)

// loopArm is one lowered inbox arm: the bare variant, the handler it names,
// the compile-time role to mint (empty when the handler takes no leading
// Principal), and the declared payload types in declaration order.
type loopArm struct {
	variant  string
	handler  string
	cname    string
	role     string
	payloads []*syntax.Type
}

// loopLowering is the complete compile-time derivation of one runloop. It is
// built once, emitted once, and then referenced by the loop main so the trace
// and the table cannot disagree.
type loopLowering struct {
	index       int
	name        string
	initFn      string
	initArgs    []string // C expressions for the init call's literal arguments
	invariantFn string   // the declared invariant fn, or "" when none
	// ensuresLaw is the declared law named by the runloop's `ensures`, already
	// resolved by interp.LoadProgram. nil when the loop declares no ensures.
	// The static replay evaluates it after the baked trace; the live host does
	// not (serve never loads a pin).
	ensuresLaw *syntax.LawDecl
	stateType  string
	arms       []loopArm
	armDescs   [][]*loopPayloadDesc // parallel to arms: each arm's payload shape
	capacity   int
	drain      int
	line       int
	col        int
}

// loopPayloadDesc is the compile-time shape of one arm payload: the runtime
// bel_loop_payload_desc in Go form. The live serve path binds JSON with these,
// so they must be exactly the runtime shape (Int/String/Bool/Time/List, with
// Tainted<T> unwrapped). `name` is the JSON field name; list elements carry no
// name (the descriptor's NULL). `cname` is assigned when the descriptor is
// emitted, so nested list elements declare before the parents that point at
// them.
type loopPayloadDesc struct {
	kind  string
	name  string
	elem  *loopPayloadDesc
	cname string
}

// payloadDescOf derives one arm's payload descriptors from the inbox case's
// declared types and names — the same sources the interpreter's
// bindEventPayload reads, so the compiled binder cannot drift from `belay run`.
// The field name is PayloadNames[k] when declared, else the bare variant (the
// interpreter's own fallback).
func payloadDescOf(prog *interp.Program, rl *interp.RunloopInfo, arm loopArm) ([]*loopPayloadDesc, error) {
	var names []string
	if prog != nil && rl != nil {
		if ti := prog.Types[rl.Inbox]; ti != nil {
			if ci := ti.Case(arm.variant); ci != nil {
				names = ci.PayloadNames
			}
		}
	}
	descs := make([]*loopPayloadDesc, 0, len(arm.payloads))
	for k, pt := range arm.payloads {
		name := arm.variant
		if k < len(names) && names[k] != "" {
			name = names[k]
		}
		d, err := payloadDescForType(pt, name, arm.variant, k, rl)
		if err != nil {
			return nil, err
		}
		descs = append(descs, d)
	}
	return descs, nil
}

// payloadDescForType maps one declared type to the runtime descriptor shape.
// Nested lists recurse through elem; every other bindable type is a leaf. An
// unbindable type is the same honest E_BUILD loopPayloadBinder.value reports,
// so a serve program cannot advertise a descriptor its binder cannot fill.
func payloadDescForType(pt *syntax.Type, name, variant string, index int, rl *interp.RunloopInfo) (*loopPayloadDesc, error) {
	line, col := 1, 1
	if rl != nil {
		line, col = rl.Line, rl.Col
	}
	if pt == nil {
		return nil, belayerr.Build(line, col,
			"runloop event `"+variant+"` payload "+strconv.Itoa(index)+" has no declared type",
			"the inbox enum declares every payload; this is an internal seam")
	}
	if pt.Kind == syntax.TypeName {
		if len(pt.Args) == 0 {
			switch pt.Name {
			case "Int":
				return &loopPayloadDesc{kind: "BEL_PAYLOAD_INT", name: name}, nil
			case "String":
				return &loopPayloadDesc{kind: "BEL_PAYLOAD_STRING", name: name}, nil
			case "Bool":
				return &loopPayloadDesc{kind: "BEL_PAYLOAD_BOOL", name: name}, nil
			case "Time":
				return &loopPayloadDesc{kind: "BEL_PAYLOAD_TIME", name: name}, nil
			}
		} else {
			switch pt.Name {
			case "Tainted":
				// Taint is static-only at run time: the descriptor is the inner
				// shape, exactly the runtime value.
				return payloadDescForType(pt.Args[0], name, variant, index, rl)
			case "List":
				elem, err := payloadDescForType(pt.Args[0], "", variant, index, rl)
				if err != nil {
					return nil, err
				}
				return &loopPayloadDesc{kind: "BEL_PAYLOAD_LIST", name: name, elem: elem}, nil
			}
		}
	}
	return nil, belayerr.Build(line, col,
		"runloop event `"+variant+"` payload "+strconv.Itoa(index)+" has type `"+pt.String()+"`, which the live binder cannot bind",
		"bindable payloads are Int, String, Bool, Time, Tainted<T>, and List<T>",
		"the serve path binds JSON through these descriptors")
}

// deriveRunloop turns the interpreter's RunloopInfo into the lowering, reading
// payload types from the inbox enum's declaration (the same CaseInfo the
// interpreter's bindEventPayload consumes) and the Principal role from the
// handler function's own leading parameter. A handler that cannot be named or
// a payload type that cannot be built is an honest E_BUILD, never a stub.
func deriveRunloop(index int, prog *interp.Program, rl *interp.RunloopInfo) (*loopLowering, error) {
	if prog == nil || rl == nil {
		return nil, belayerr.Build(1, 1,
			"internal: runloop lowering needs a loaded program and a declared loop",
			"the checker guarantees a runloop row before lowering; this is an internal seam")
	}
	ll := &loopLowering{
		index:     index,
		name:      rl.Name,
		initFn:    rl.InitFn,
		stateType: rl.State,
		capacity:  rl.Capacity,
		drain:     rl.Drain,
		line:      rl.Line,
		col:       rl.Col,
	}
	ti := prog.Types[rl.Inbox]
	if ti == nil {
		return nil, belayerr.Build(rl.Line, rl.Col,
			"runloop `"+rl.Name+"`: inbox type `"+rl.Inbox+"` is not indexed",
			"the checker validates every runloop inbox; this is an internal seam")
	}

	// Declaration order is the emitted order: the table is the checker's closed
	// set, not a map iteration.
	if rl.Decl != nil {
		for _, arm := range rl.Decl.Arms {
			variant := bareLoopVariant(arm.Variant)
			handler := arm.Handler
			if handler == "" {
				handler = rl.Arms[variant]
			}
			fn := prog.Fns[handler]
			if fn == nil {
				return nil, belayerr.Build(arm.Line, arm.Col,
					"runloop `"+rl.Name+"`: arm `"+arm.Variant+"` names `"+handler+"`, which is not a declared function",
					"the checker validates every runloop handler name; this is an internal seam")
			}
			la := loopArm{
				variant: variant,
				handler: handler,
				cname:   fnCName(handler),
				role:    principalRoleOf(fn),
			}
			if ci := ti.Case(variant); ci != nil {
				la.payloads = ci.PayloadTypes
			}
			descs, derr := payloadDescOf(prog, rl, la)
			if derr != nil {
				return nil, derr
			}
			ll.arms = append(ll.arms, la)
			ll.armDescs = append(ll.armDescs, descs)
		}
	}

	if rl.Decl != nil && rl.Decl.Init != nil {
		for _, a := range rl.Decl.Init.Args {
			expr, err := loopLiteralExpr(a, rl.Line, rl.Col)
			if err != nil {
				return nil, err
			}
			ll.initArgs = append(ll.initArgs, expr)
		}
	}

	// The declared invariant is an ordinary fn resolved once: the interpreter
	// pre-resolves Decl.Invariant into InvariantFn, so prefer it; fall back to
	// the function table for a direct caller that has not run that pass. A
	// declaration the function table cannot resolve is an honest E_BUILD, never
	// a loop that silently forgets the belt it promised.
	if rl.Decl != nil && rl.Decl.Invariant != "" {
		inv := rl.InvariantFn
		if inv == nil {
			inv = prog.Fns[rl.Decl.Invariant]
		}
		if inv == nil {
			return nil, belayerr.Build(rl.Line, rl.Col,
				"runloop `"+rl.Name+"`: invariant `"+rl.Decl.Invariant+"` is not a declared function",
				"the checker validates every runloop invariant; this is an internal seam")
		}
		ll.invariantFn = inv.Name
	}
	// TP-3: a declared ensures law is compiled beside the invariant. The
	// interpreter resolved the law in LoadProgram; a missing one is an honest
	// E_BUILD, never a loop that silently forgets the check it promised.
	if rl.Decl != nil && rl.Decl.Ensures != "" {
		if rl.EnsuresLaw == nil {
			return nil, belayerr.Build(rl.Line, rl.Col,
				"runloop `"+rl.Name+"`: ensures `"+rl.Decl.Ensures+"` did not resolve to a declared law",
				"the checker validates every runloop ensures; this is an internal seam")
		}
		ll.ensuresLaw = rl.EnsuresLaw
	}
	return ll, nil
}

// principalRoleOf reads the leading-Principal role from the handler's own
// signature. This is the one source of truth the interpreter also uses
// (mintEventPrincipal), so the compiled table cannot name a different role.
func principalRoleOf(fn *interp.Func) string {
	if fn == nil || len(fn.Params) == 0 || fn.Params[0].Type == nil {
		return ""
	}
	role, ok := interp.PrincipalRole(fn.Params[0].Type)
	if !ok {
		return ""
	}
	return role
}

// bareLoopVariant strips an arm's dotted enum prefix (`OrderMsg.Placed` ->
// `Placed`), exactly interp.bareVariantName: the runtime key is the bare name.
func bareLoopVariant(variant string) string {
	if i := strings.LastIndexByte(variant, '.'); i >= 0 {
		return variant[i+1:]
	}
	return variant
}

// loopLiteralExpr materializes one init argument as a C expression. The
// interpreter's runloopLiteral binds string and integer literals only, so a
// richer argument is refused here for the same reason it would be refused
// there.
func loopLiteralExpr(a syntax.Arg, line, col int) (string, error) {
	if a.Kind == syntax.ArgLiteral && a.Lit == syntax.LitString {
		return "bel_string(NULL, " + cString(a.Value) + ")", nil
	}
	if a.Kind == syntax.ArgLiteral && a.Lit == syntax.LitInt {
		n, err := strconv.ParseInt(a.Value, 10, 64)
		if err != nil {
			return "", belayerr.Build(line, col,
				"runloop init argument `"+a.Value+"` is not a 64-bit integer",
				"the compiled init wrapper binds the same literals the interpreter does")
		}
		return fmt.Sprintf("bel_int(NULL, INT64_C(%d))", n), nil
	}
	return "", belayerr.Build(line, col,
		"runloop init argument `"+a.Canonical()+"` is not a literal",
		"init binds string and integer literals only, exactly as `belay run` does",
		"declare the value inside the init function instead")
}

// emitRunloopLowering writes the arm wrappers, the init wrapper, the static
// dispatch table, and the static spec for one loop. It runs after the function
// bodies (the wrappers call them) and before the loop main (which references
// the spec and the trace).
func emitRunloopLowering(w *strings.Builder, prog *interp.Program, ll *loopLowering) error {
	// Arm wrappers. Declaration order is preserved so the table is stable.
	for i, arm := range ll.arms {
		fmt.Fprintf(w, "static bel_val bel_loop_%d_arm_%d(bel_gym *g, bel_val state, bel_val *payloads, int np, int line, int col) {\n",
			ll.index, i)
		w.WriteString("  (void)np;\n")
		// The emitted handler fn opens with bel_enter — the single call-entry
		// tick interp.invoke charges. The runner adds none (scheduler.c
		// loop_dispatch), and this wrapper ticks nothing, so the event's fuel is
		// exactly the handler body's, matching interp.runloopHandleEvent.
		args := make([]string, 0, len(arm.payloads)+2)
		if arm.role != "" {
			// The runtime minted the Principal and PREPENDED it: payloads[0] IS
			// that proof. The arm never mints — the mint is uniform across every
			// handler shape.
			args = append(args, "payloads[0]", "state")
			for k := range arm.payloads {
				args = append(args, fmt.Sprintf("payloads[%d]", k+1))
			}
		} else {
			args = append(args, "state")
			for k := range arm.payloads {
				args = append(args, fmt.Sprintf("payloads[%d]", k))
			}
		}
		fmt.Fprintf(w, "  return %s(g, line, col, %s);\n", arm.cname, strings.Join(args, ", "))
		w.WriteString("}\n\n")
	}

	// Init wrapper. It runs through the normal fn path; the runner charges the
	// call-entry tick, exactly as interp.invoke does for runloopInit.
	fmt.Fprintf(w, "static bel_val bel_loop_%d_init(bel_gym *g, int line, int col) {\n", ll.index)
	initArgs := ""
	if len(ll.initArgs) > 0 {
		initArgs = ", " + strings.Join(ll.initArgs, ", ")
	}
	fmt.Fprintf(w, "  return %s(g, line, col%s);\n", fnCName(ll.initFn), initArgs)
	w.WriteString("}\n\n")

	// Invariant wrapper. It is the declared fn in the runner's calling shape:
	// the runner calls it after every `ok` fold, outside the per-event fuel
	// window, so the emitted fn's own bel_enter is the one call-entry tick and
	// the wrapper adds none — exactly interp.runloopInvariant's invoke.
	if ll.invariantFn != "" {
		fmt.Fprintf(w, "static bel_val bel_loop_%d_invariant(bel_gym *g, bel_val state, int line, int col) {\n", ll.index)
		fmt.Fprintf(w, "  return %s(g, line, col, state);\n", fnCName(ll.invariantFn))
		w.WriteString("}\n\n")
	}

	// Ensures wrapper (TP-3). The static replay calls it once after the baked
	// trace completes, over the final state. It mirrors interp.EvaluateLawOnState:
	// closed Int claims, one quantifier bound to the state, record Int fields as
	// dotted terms, arithmetic, and and/or/implies. A shape outside that fragment
	// is an honest E_BUILD here, never a compiled silent pass.
	if ll.ensuresLaw != nil {
		if err := emitEnsuresLowering(w, ll); err != nil {
			return err
		}
	}

	// The per-arm payload descriptors. Nested list elements must be declared
	// before the descriptors that point at them, so each arm's shape is emitted
	// post-order (child first, then parent) and only then the top-level array.
	// The emitted C names are stable: tests and the dispatch table key on them.
	for i := range ll.arms {
		descs := ll.armDescs[i]
		if len(descs) == 0 {
			continue
		}
		counter := 0
		var walk func(d *loopPayloadDesc)
		walk = func(d *loopPayloadDesc) {
			if d.elem != nil {
				walk(d.elem)
			}
			d.cname = fmt.Sprintf("bel_loop_%d_arm_%d_d%d", ll.index, i, counter)
			counter++
			fmt.Fprintf(w, "static const bel_loop_payload_desc %s = {%s, %s, %s};\n",
				d.cname, d.kind, descName(d), descElem(d))
		}
		for _, d := range descs {
			walk(d)
		}
		fmt.Fprintf(w, "static const bel_loop_payload_desc bel_loop_%d_arm_%d_payloads[] = {\n", ll.index, i)
		for _, d := range descs {
			fmt.Fprintf(w, "  {%s, %s, %s},\n", d.kind, descName(d), descElem(d))
		}
		w.WriteString("};\n\n")
	}

	// The dispatch table. WHY there is no write flag: bel_loop_dispatch_entry
	// carries variant, principal_role, arm_fn, and the payload descriptors. The
	// runner mints every per-event Principal with write=0. The declaration's
	// write authority is a C-3 store concern; adding a field here would invent a
	// bit the runtime never reads (and would silently disagree with the
	// interpreter).
	fmt.Fprintf(w, "/* Write authority is not in this table: the runtime mints each\n")
	fmt.Fprintf(w, " * per-event Principal with write=0. The C-3 store decides it. */\n")
	fmt.Fprintf(w, "static const bel_loop_dispatch_entry bel_loop_%d_dispatch[] = {\n", ll.index)
	for i, arm := range ll.arms {
		role := "NULL"
		if arm.role != "" {
			role = cString(arm.role)
		}
		payloads := "NULL"
		if len(ll.armDescs[i]) > 0 {
			payloads = fmt.Sprintf("bel_loop_%d_arm_%d_payloads", ll.index, i)
		}
		fmt.Fprintf(w, "  {%s, %s, bel_loop_%d_arm_%d, %s, %d},\n",
			cString(arm.variant), role, ll.index, i, payloads, len(ll.armDescs[i]))
	}
	w.WriteString("};\n\n")

	invariant := "NULL"
	if ll.invariantFn != "" {
		invariant = fmt.Sprintf("bel_loop_%d_invariant", ll.index)
	}
	ensures := "NULL"
	ensuresLaw := "NULL"
	if ll.ensuresLaw != nil {
		ensures = fmt.Sprintf("bel_loop_%d_ensures", ll.index)
		ensuresLaw = cString(ll.ensuresLaw.Name)
	}
	fmt.Fprintf(w, "static const bel_runloop_spec bel_loop_%d_spec = {\n", ll.index)
	fmt.Fprintf(w, "  %s, bel_loop_%d_init, bel_loop_%d_dispatch, %d, %d, %d, %d, %d, %s, %s, %s\n",
		cString(ll.name), ll.index, ll.index, len(ll.arms), ll.capacity, ll.drain, ll.line, ll.col, invariant, ensures, ensuresLaw)
	w.WriteString("};\n\n")
	return nil
}

// emitEnsuresLowering emits the static replay's final-state law check. The
// wrapper is a loop spec field, not a handler: the static runner calls it once
// after the bake replay and stops on false; the live host never calls it, so a
// served loop pays nothing for a pin (trace-bloat closure).
func emitEnsuresLowering(w *strings.Builder, ll *loopLowering) error {
	law := ll.ensuresLaw
	if law == nil {
		return nil
	}
	var quant string
	switch len(law.For) {
	case 0:
		// A closed law: claims mention literals only.
	case 1:
		q := law.For[0]
		qt := ""
		if q.Type != nil {
			qt = q.Type.String()
		}
		if qt != ll.stateType {
			return belayerr.Build(ll.line, ll.col,
				"runloop `"+ll.name+"` ensures `"+law.Name+"`: quantifier `"+q.Name+": "+qt+"` does not bind the loop state `"+ll.stateType+"`",
				"the compiled ensures evaluates one loop state; bind the law's quantifier to the state type")
		}
		quant = q.Name
	default:
		return belayerr.Build(ll.line, ll.col,
			"runloop `"+ll.name+"` ensures `"+law.Name+"`: the law has "+strconv.Itoa(len(law.For))+" quantifiers",
			"the compiled ensures evaluates one loop state; use a single state quantifier (or a closed law)")
	}

	fmt.Fprintf(w, "static bel_val bel_loop_%d_ensures(bel_gym *g, bel_val state, int line, int col) {\n", ll.index)
	if quant == "" {
		w.WriteString("  (void)state;\n")
	}
	tmp := 0
	for _, claim := range law.Claims {
		expr, err := emitLawExpr(w, claim, quant, ll, &tmp)
		if err != nil {
			return err
		}
		fmt.Fprintf(w, "  if (!bel_cond(g, %s, line, col)) return bel_bool(NULL, 0);\n", expr)
	}
	w.WriteString("  return bel_bool(NULL, 1);\n}\n\n")
	return nil
}

// emitLawExpr is the compiled mirror of evalClaimBool/evalClaimInt's supported
// fragment. It emits temporaries as it walks and returns the C expression for
// the claim's bel_val. A call, a string term, a nested field, or a second
// variable is refused with E_BUILD naming the claim: the compiled tier never
// pretends to evaluate a shape it does not implement.
func emitLawExpr(w *strings.Builder, e syntax.Expr, quant string, ll *loopLowering, tmp *int) (string, error) {
	next := func() string {
		s := "t" + strconv.Itoa(*tmp)
		*tmp = *tmp + 1
		return s
	}
	switch x := e.(type) {
	case *syntax.LitExpr:
		switch x.Kind {
		case syntax.LitInt:
			n, err := strconv.ParseInt(x.Text, 10, 64)
			if err != nil {
				return "", belayerr.Build(ll.line, ll.col,
					"runloop `"+ll.name+"` ensures `"+ll.ensuresLaw.Name+"`: integer literal `"+x.Text+"` is out of range",
					"the compiled ensures uses signed 64-bit Int terms")
			}
			return "bel_int(NULL, INT64_C(" + strconv.FormatInt(n, 10) + "))", nil
		case syntax.LitBool:
			// P9-TP-x: the compiled fragment is intersected with the concrete
			// interpreter evaluator. evalClaimBool has no bool-literal case, so
			// a compiled `true`/`false` claim would build green and fail the run
			// door's E_PIN_ENSURES; refuse it here instead.
			return "", unsupportedEnsures(ll, x)
		}
		return "", unsupportedEnsures(ll, x)
	case *syntax.NameExpr:
		if quant == "" {
			return "", unsupportedEnsures(ll, x)
		}
		if x.Name == quant {
			return "state", nil
		}
		if !strings.HasPrefix(x.Name, quant+".") {
			return "", unsupportedEnsures(ll, x)
		}
		// P9-TP-x: bindLawState binds only TOP-LEVEL record fields, so the
		// concrete evaluator cannot resolve a nested chain. Refuse the nested
		// shape at build rather than compiling a check the run door cannot make.
		path := strings.TrimPrefix(x.Name, quant+".")
		if strings.Contains(path, ".") {
			return "", unsupportedEnsures(ll, x)
		}
		recv := "state"
		for _, field := range []string{path} {
			t := next()
			fmt.Fprintf(w, "  bel_val %s = bel_get_field(g, %s, %s, line, col);\n", t, recv, cString(field))
			recv = t
		}
		return recv, nil
	case *syntax.NegExpr:
		v, err := emitLawExpr(w, x.Operand, quant, ll, tmp)
		if err != nil {
			return "", err
		}
		t := next()
		fmt.Fprintf(w, "  bel_val %s = bel_neg(g, %s, line, col);\n", t, v)
		return t, nil
	case *syntax.NotExpr:
		v, err := emitLawExpr(w, x.Operand, quant, ll, tmp)
		if err != nil {
			return "", err
		}
		t := next()
		fmt.Fprintf(w, "  bel_val %s = bel_not(g, %s, line, col);\n", t, v)
		return t, nil
	case *syntax.BinaryExpr:
		l, err := emitLawExpr(w, x.Left, quant, ll, tmp)
		if err != nil {
			return "", err
		}
		r, err := emitLawExpr(w, x.Right, quant, ll, tmp)
		if err != nil {
			return "", err
		}
		fn := ""
		switch x.Op {
		case "+":
			fn = "bel_add"
		case "-":
			fn = "bel_sub"
		case "*":
			fn = "bel_mul"
		case "==":
			fn = "bel_eq"
		case "!=":
			fn = "bel_ne"
		case "<":
			fn = "bel_lt"
		case "<=":
			fn = "bel_le"
		case ">":
			l, r, fn = r, l, "bel_lt"
		case ">=":
			l, r, fn = r, l, "bel_le"
		case "and":
			fn = "bel_and"
		case "or":
			fn = "bel_or"
		case "implies":
			fn = "bel_implies"
		default:
			return "", unsupportedEnsures(ll, x)
		}
		t := next()
		fmt.Fprintf(w, "  bel_val %s = %s(g, %s, %s, line, col);\n", t, fn, l, r)
		return t, nil
	}
	return "", unsupportedEnsures(ll, e)
}

func unsupportedEnsures(ll *loopLowering, e syntax.Expr) error {
	law := ""
	if ll.ensuresLaw != nil {
		law = ll.ensuresLaw.Name
	}
	return belayerr.Build(ll.line, ll.col,
		"runloop `"+ll.name+"` ensures `"+law+"`: claim `"+syntax.RenderClaim(e)+"` is outside the compiled evaluator",
		"the compiled ensures supports closed Int claims, one state quantifier, record Int fields, arithmetic, and and/or/implies",
		"a predicate call (for example `is_at_least`) is not compiled yet; keep the law in the comparable fragment, or use the interpreter run door")
}

// descName renders a descriptor's JSON field name, or NULL for list elements.
func descName(d *loopPayloadDesc) string {
	if d.name == "" {
		return "NULL"
	}
	return cString(d.name)
}

// descElem renders a descriptor's element pointer, or NULL for a leaf.
func descElem(d *loopPayloadDesc) string {
	if d.elem == nil {
		return "NULL"
	}
	return "&" + d.elem.cname
}

// normalizeLoopEvents returns the trace the loop main must bake, appending the
// reserved Shutdown marker when the caller supplied a non-empty trace without
// one. readRunloopEvents already appends it for the build door, so this is the
// emitter's own guarantee for direct callers. An empty trace stays empty (the
// loop still runs init and the immediate drain).
func normalizeLoopEvents(events []interp.RawLoopEvent) []interp.RawLoopEvent {
	if len(events) == 0 {
		return nil
	}
	out := append([]interp.RawLoopEvent(nil), events...)
	if out[len(out)-1].Variant != "Shutdown" {
		out = append(out, interp.RawLoopEvent{Variant: "Shutdown"})
	}
	return out
}

// emitLoopReplay writes the statements that replay one baked trace against the
// loop: gym init, foreign preamble, the typed payload locals, the trace array,
// and the runner call. It owns no braces: the caller supplies the surrounding
// main (or, for the C3-4d combined main, the non-serve branch of it) and the
// exit. The runner prints the outcome itself, so the caller adds nothing.
func emitLoopReplay(w *strings.Builder, prog *interp.Program, ll *loopLowering, events []interp.RawLoopEvent, seed int64, foreignPreamble []string) error {
	w.WriteString("  bel_gym g;\n")
	fmt.Fprintf(w, "  bel_gym_init(&g, INT64_C(%d));\n", seed)
	for _, cname := range foreignPreamble {
		fmt.Fprintf(w, "  bel_rt_foreign_preamble(&g, &%s, 1, 1);\n", cname)
	}

	trace := normalizeLoopEvents(events)
	if len(trace) > 0 {
		// Payload locals: the trace is a value, so it is built with the same
		// bel_int/bel_string/bel_list calls any body uses — never a static
		// initializer (those cannot call the runtime).
		types := make(map[string][]*syntax.Type, len(ll.arms))
		for _, arm := range ll.arms {
			types[arm.variant] = arm.payloads
		}
		ci := make(map[string]*interp.CaseInfo, len(ll.arms))
		if ti := prog.Types[inboxOf(ll, prog)]; ti != nil {
			for _, arm := range ll.arms {
				ci[arm.variant] = ti.Case(arm.variant)
			}
		}

		pb := &loopPayloadBinder{w: w}
		for i, ev := range trace {
			if ev.Variant == "Shutdown" {
				continue
			}
			pts, ok := types[ev.Variant]
			if !ok {
				return belayerr.Build(ll.line, ll.col,
					"runloop `"+ll.name+"`: trace variant `"+ev.Variant+"` is not a declared inbox arm",
					"the trace must use the loop's declared variants; `Shutdown` is the reserved marker",
					"the checker validates the arm set; the trace is an invocation input")
			}
			name := fmt.Sprintf("bel_ev_%d_payloads", i)
			if len(pts) == 0 {
				fmt.Fprintf(w, "  bel_val *%s = NULL;\n", name)
				continue
			}
			fmt.Fprintf(w, "  bel_val %s[%d];\n", name, len(pts))
			for k, pt := range pts {
				key := ev.Variant
				if info := ci[ev.Variant]; info != nil && k < len(info.PayloadNames) && info.PayloadNames[k] != "" {
					key = info.PayloadNames[k]
				}
				var raw any
				if ev.Fields != nil {
					raw = ev.Fields[key]
				}
				expr, err := pb.value(pt, raw, ev.Variant, k, ll.line, ll.col)
				if err != nil {
					return err
				}
				fmt.Fprintf(w, "  %s[%d] = %s;\n", name, k, expr)
			}
		}

		fmt.Fprintf(w, "  bel_loop_trace_event bel_trace[%d];\n", len(trace))
		for i, ev := range trace {
			fmt.Fprintf(w, "  bel_trace[%d].variant = %s;\n", i, cString(ev.Variant))
			if ev.Variant == "Shutdown" {
				fmt.Fprintf(w, "  bel_trace[%d].payloads = NULL;\n", i)
				fmt.Fprintf(w, "  bel_trace[%d].np = 0;\n", i)
				continue
			}
			fmt.Fprintf(w, "  bel_trace[%d].payloads = bel_ev_%d_payloads;\n", i, i)
			fmt.Fprintf(w, "  bel_trace[%d].np = %d;\n", i, len(types[ev.Variant]))
		}
		fmt.Fprintf(w, "  bel_rt_loop_run(&g, &bel_loop_%d_spec, bel_trace, %d, stdout);\n", ll.index, len(trace))
	} else {
		// No trace: still run init and the immediate (empty) drain. The runner
		// renders the same `runloop:`/`drained:`/`settled:` lines `belay run`
		// prints for an empty trace.
		fmt.Fprintf(w, "  bel_rt_loop_run(&g, &bel_loop_%d_spec, NULL, 0, stdout);\n", ll.index)
	}
	return nil
}

// emitLoopMain writes a runloop-only program's main: the baked trace replay and
// a zero exit. C3-4d makes the signature argv-taking even without routes so the
// loop main has one shape; a runloop-only program simply ignores the arguments.
// (A program that ALSO declares routes gets the combined main instead, which
// switches this same replay into serve mode.)
func emitLoopMain(w *strings.Builder, prog *interp.Program, ll *loopLowering, events []interp.RawLoopEvent, seed int64, foreignDecls map[string]string, foreignPreamble []string) error {
	hasForeigns := len(foreignDecls) > 0
	w.WriteString("int main(int argc, char **argv) {\n")
	if hasForeigns {
		w.WriteString("  if (argc > 1 && strcmp(argv[1], \"__belay-fs-sandbox\") == 0) {\n")
		w.WriteString("    return bel_rt_foreign_sandbox_main(argc, argv);\n")
		w.WriteString("  }\n")
	} else {
		w.WriteString("  (void)argc;\n")
		w.WriteString("  (void)argv;\n")
	}
	if err := emitLoopReplay(w, prog, ll, events, seed, foreignPreamble); err != nil {
		return err
	}
	w.WriteString("  return 0;\n")
	w.WriteString("}\n")
	return nil
}

// inboxOf returns the loop's inbox type text (used to reach the enum's
// CaseInfo for payload names).
func inboxOf(ll *loopLowering, prog *interp.Program) string {
	for _, rl := range prog.Runloops {
		if rl != nil && rl.Name == ll.name {
			return rl.Inbox
		}
	}
	return ""
}

// loopPayloadBinder builds one trace payload as a C expression, emitting any
// temporary arrays the expression needs into the main body. It mirrors
// interp.bindEventPayload: Int/String/Bool/Time bind directly, Tainted unwraps,
// and List binds elementwise. Anything else is an honest E_BUILD naming the
// type — a compiled trace cannot invent a binding the interpreter refuses.
type loopPayloadBinder struct {
	w    *strings.Builder
	temp int
}

func (pb *loopPayloadBinder) value(pt *syntax.Type, raw any, variant string, index, line, col int) (string, error) {
	if pt == nil {
		return "", belayerr.Build(line, col,
			"runloop event `"+variant+"` payload "+strconv.Itoa(index)+" has no declared type",
			"the inbox enum declares every payload; this is an internal seam")
	}
	if pt.Kind == syntax.TypeName && len(pt.Args) == 0 {
		switch pt.Name {
		case "Int":
			n, err := loopEventInt(raw)
			if err != nil {
				return "", belayerr.Build(line, col,
					"runloop event `"+variant+"` payload "+strconv.Itoa(index)+": "+err.Error(),
					"the compiled trace binds the same Int shapes `belay run` accepts")
			}
			return fmt.Sprintf("bel_int(NULL, INT64_C(%d))", n), nil
		case "String":
			s, ok := raw.(string)
			if !ok {
				return "", belayerr.Build(line, col,
					"runloop event `"+variant+"` payload "+strconv.Itoa(index)+" is not a String",
					"a String payload must be a JSON string in the --events trace")
			}
			return "bel_string(NULL, " + cString(s) + ")", nil
		case "Bool":
			b, ok := raw.(bool)
			if !ok {
				return "", belayerr.Build(line, col,
					"runloop event `"+variant+"` payload "+strconv.Itoa(index)+" is not a Bool",
					"a Bool payload must be JSON true or false in the --events trace")
			}
			if b {
				return "bel_bool(NULL, 1)", nil
			}
			return "bel_bool(NULL, 0)", nil
		case "Time":
			s, ok := raw.(string)
			if !ok {
				return "", belayerr.Build(line, col,
					"runloop event `"+variant+"` payload "+strconv.Itoa(index)+" is not a Time string",
					"a Time payload is a string in the --events trace, exactly as `belay run` binds it")
			}
			return "bel_string(NULL, " + cString(s) + ")", nil
		}
		return "", belayerr.Build(line, col,
			"runloop event `"+variant+"` payload "+strconv.Itoa(index)+" has type `"+pt.String()+"`, which the compiled tier cannot bind",
			"bindable trace payloads are Int, String, Bool, Time, Tainted<T>, and List<T>",
			"run the program with `belay run --events`, or use a bindable payload type")
	}
	if pt.Kind == syntax.TypeName && len(pt.Args) > 0 {
		switch pt.Name {
		case "Tainted":
			// Taint is static-only at runtime: unwrap and bind the inner type.
			return pb.value(pt.Args[0], raw, variant, index, line, col)
		case "List":
			items, ok := raw.([]any)
			if !ok {
				return "", belayerr.Build(line, col,
					"runloop event `"+variant+"` payload "+strconv.Itoa(index)+" is not a List",
					"a List payload must be a JSON array in the --events trace")
			}
			if len(items) == 0 {
				return "bel_list(NULL, NULL, 0)", nil
			}
			name := fmt.Sprintf("bel_evpay_%d", pb.temp)
			pb.temp++
			fmt.Fprintf(pb.w, "  bel_val %s[%d];\n", name, len(items))
			for i, item := range items {
				expr, err := pb.value(pt.Args[0], item, variant, index, line, col)
				if err != nil {
					return "", err
				}
				fmt.Fprintf(pb.w, "  %s[%d] = %s;\n", name, i, expr)
			}
			return fmt.Sprintf("bel_list(NULL, %s, %d)", name, len(items)), nil
		}
	}
	return "", belayerr.Build(line, col,
		"runloop event `"+variant+"` payload "+strconv.Itoa(index)+" has type `"+pt.String()+"`, which the compiled tier cannot bind",
		"bindable trace payloads are Int, String, Bool, Time, Tainted<T>, and List<T>",
		"run the program with `belay run --events`, or use a bindable payload type")
}

// loopEventInt accepts the integer shapes a JSON decoder can hand over, exactly
// interp.bindEventInt (json.Unmarshal yields float64, so an integral float is a
// valid Int trace value).
func loopEventInt(raw any) (int64, error) {
	switch n := raw.(type) {
	case int:
		return int64(n), nil
	case int64:
		return n, nil
	case float64:
		if math.Trunc(n) != n || n < math.MinInt64 || n > math.MaxInt64 {
			return 0, fmt.Errorf("not an integer: %v", n)
		}
		return int64(n), nil
	case string:
		v, err := strconv.ParseInt(n, 10, 64)
		if err != nil {
			return 0, fmt.Errorf("not an Int: %q", n)
		}
		return v, nil
	default:
		return 0, fmt.Errorf("not an Int (%T)", raw)
	}
}
