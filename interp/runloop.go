package interp

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/belay-lang/belay/construct"
	belayerr "github.com/belay-lang/belay/errors"
	"github.com/belay-lang/belay/syntax"
)

// RawLoopEvent is one gym-tier event: the bare variant name and its payload.
// Payloads arrive either as raw transport fields (Fields, bound per the
// declared payload types) or as already-typed Values (Values, from a
// LoopHandle `send`). Values non-nil wins; Fields is the gym/replay path.
// Variant "Shutdown" (reserved, not app-visible) is the harness-only
// seam-close marker (IT-5 §3).
type RawLoopEvent struct {
	Variant string
	Fields  map[string]any
	Values  []Value
}

// RunloopInfo is the interpreter's view of one declared runloop.
type RunloopInfo struct {
	Name string
	// Inbox is the inbox enum type text (e.g. "OrderMsg"), the key a
	// LoopHandle<M>'s message type resolves against.
	Inbox string
	// InboxQueue is the live event queue a serving loop consumes and a
	// LoopHandle `send` pushes into. LoadProgram populates one bounded by
	// Capacity; the gym fold path never touches it.
	InboxQueue *LoopInbox
	State      string // state type text
	Capacity   int
	Drain      int
	InitFn     string
	Arms       map[string]string // bare variant name -> handler fn name
	// InvariantFn is the declared invariant fn (an ordinary fn taking the
	// state and returning Bool), resolved from Decl.Invariant once the
	// function table is built. nil when the loop declares no invariant. The
	// runtime evaluates it on the new state after every `ok` fold; a false
	// result stops the run (E_RUNLOOP_INVARIANT).
	InvariantFn *Func
	// EnsuresLaw is the declared law named by Decl.Ensures, resolved once the
	// program's declarations are available. nil when the loop declares no
	// ensures. The run door evaluates it concretely over the final state;
	// regeneration evaluates it before writing (E_PIN_ENSURES).
	EnsuresLaw *syntax.LawDecl
	Decl       *syntax.RunloopDecl
	Line, Col  int
}

// LoopEvent records one handled event for the outcome (per-event mint receipt,
// fuel used, ok/err) — the accounting the IT-5 note §11 requires.
type LoopEvent struct {
	Variant  string
	FuelUsed int
	OK       bool
	// PrincipalRole is the per-event fresh mint receipt per IT-5 §11; the loop
	// itself has no Principal. It names the role this dispatch minted (empty
	// when the handler takes no leading Principal). PrincipalValue carries no
	// unique token by design, so the role — not the value — is the honest
	// observable that every handled event minted its identity anew.
	PrincipalRole string
}

// LoopOutcome is the result of running a loop over an event sequence.
type LoopOutcome struct {
	Events  []LoopEvent
	Drained int // events drained during the bounded drain
	Settled int // children settled at shutdown
	// State is the fold's final state after the last handled (or drained)
	// event. A refused event leaves it unchanged, exactly runloopStep's fold
	// rule. Both doors render it through interp.Render, so the run door shows
	// what the fold produced instead of only that events were processed.
	State Value
	// States is the state after each recorded event, index-aligned with
	// Events. TP-1's pin generator records a per-event state digest from it;
	// TP-2's replay comparison will use the same sequence. A refused event
	// contributes the unchanged state, so the slice is always len(Events).
	States []Value
	Err    error // drain_exceeded / internal — never silent
}

// buildRunloops lowers the construct's runloop declarations into the
// interpreter's view. The declaration is the one source: the type texts are the
// canonical renderings of the declared inbox/state types, the arm keys are the
// bare variant names (the dotted enum prefix is source spelling, not a runtime
// key), and the positions are the keyword's provenance.
func buildRunloops(cp *construct.Program) []*RunloopInfo {
	if cp == nil || len(cp.Runloops) == 0 {
		return nil
	}
	out := make([]*RunloopInfo, 0, len(cp.Runloops))
	for _, r := range cp.Runloops {
		if r == nil {
			continue
		}
		info := &RunloopInfo{
			Name: r.Name,
			Arms: make(map[string]string),
			Line: r.Line,
			Col:  r.Col,
		}
		if d := r.Decl; d != nil {
			info.Decl = d
			if d.Name != "" {
				info.Name = d.Name
			}
			info.Inbox = d.Inbox.String()
			info.State = d.State.String()
			info.Capacity = d.Capacity
			info.Drain = d.Drain
			if d.Init != nil {
				info.InitFn = d.Init.Name
			}
			for _, arm := range d.Arms {
				info.Arms[bareVariantName(arm.Variant)] = arm.Handler
			}
			if info.Line == 0 {
				info.Line, info.Col = d.Line, d.Col
			}
		}
		out = append(out, info)
	}
	return out
}

// LoopInboxForMessage resolves a LoopHandle's message type text to the runloop
// that consumes it. The declared inbox type is the join key: a handle over
// `OrderMsg` may only enqueue into the loop whose inbox is `OrderMsg`. The
// second result is the loop's live queue; ok is false when no declared runloop
// consumes that message type, which the binding helper reports honestly.
func (p *Program) LoopInboxForMessage(msg string) (*RunloopInfo, *LoopInbox, bool) {
	if p == nil {
		return nil, nil, false
	}
	for _, rl := range p.Runloops {
		if rl != nil && rl.Inbox == msg {
			return rl, rl.InboxQueue, true
		}
	}
	return nil, nil, false
}

// bareVariantName strips the enum prefix from an arm's dotted source spelling:
// `OrderMsg.Placed` becomes `Placed`. A variant without a prefix is unchanged.
func bareVariantName(variant string) string {
	if i := strings.LastIndexByte(variant, '.'); i >= 0 {
		return variant[i+1:]
	}
	return variant
}

// The loop runtime has TWO driving modes, and they share one handler
// machinery (the IT-5 two-tier doctrine):
//
//   - RunLoop(p, rl, events) is the GYM mode: it folds a static event list.
//     The event sequence is input, so replay is byte-identical.
//   - ServeLoop(p, rl, inbox, stop) is the SERVE mode: it waits on a LIVE
//     inbox the harness feeds. Each admitted event is handled identically
//     (the same runloopHandleEvent, the same per-handler fuel reset, the same
//     per-event mint); the harness blocks on the durable stream when the
//     queue is at capacity, so the program seam is unaffected. Shutdown —
//     whether a queued Shutdown marker or the harness's stop signal — takes
//     the same bounded drain and settle.
//
// Both modes call runloopInit, runloopStep (runloopHandleEvent plus the fold),
// and runloopFinish verbatim: there is no divergent semantics between them.
// The gym's determinism story is untouched because ServeLoop is serve-only —
// it never runs in the gym, so replay discipline is unaffected.

// RunLoop executes the loop over the event sequence (IT-5 §4:
// state(n) = fold(init, handle, events[0..n])). Fuel ruling (ratified, §11):
// each handled event is an independently bounded unit — the per-handler
// budget resets around every handler invocation (option B).
func (in *Interp) RunLoop(p *Program, rl *RunloopInfo, events []RawLoopEvent) (LoopOutcome, error) {
	out := LoopOutcome{Events: []LoopEvent{}}
	if rl == nil {
		return out, fmt.Errorf("runloop: nil loop info")
	}
	loop := LoopID{Name: rl.Name}
	restore := in.withLoop(&loop)
	defer restore()

	// SE-1: the secret door. A runloop handler body is a body like any other,
	// so the same admission rule holds before runloopInit runs it.
	if err := in.runSecretDoor(); err != nil {
		return out, err
	}

	state, err := in.runloopInit(p, rl)
	if err != nil {
		return out, err
	}

	draining := false
	drained := 0
	for _, ev := range events {
		if ev.Variant == "Shutdown" {
			draining = true
			continue
		}
		if draining {
			if drained >= rl.Drain {
				return out, belayerr.DrainExceeded(rl.Line, rl.Col, rl.Name, drained, rl.Drain)
			}
			drained++
		}
		le, nextState, ferr := in.runloopStep(p, rl, state, ev)
		if ferr != nil {
			return out, ferr
		}
		out.Events = append(out.Events, le)
		state = nextState
		out.States = append(out.States, state)
	}

	in.runloopFinish(loop, rl, &out, drained)
	out.State = state
	return out, nil
}

// ServeLoop executes the loop against a LIVE inbox (the serve mode). Events
// are pulled from the harness-fed queue and dispatched through the same
// runloopStep every gym event goes through; a queued Shutdown marker or the
// harness's stop signal ends the wait, after which the same bounded drain and
// settle run. It is serve-only: the gym never calls it, so the replay story
// RunLoop carries is unaffected.
//
// THE TRACE PIN (design-concurrency §9.6): because every event goes through
// the same runloopStep and the inbox's serialized push defines the arrival
// order, a concurrently-fed ServeLoop commits the SAME tracepin.Record a
// serial RunLoop does over the same admission order — the record is a pure
// function of the order, never of the schedule. Pinned by
// TestRunloopTraceAdmissionOrderEqualsTraceOrderUnderConcurrency.
func (in *Interp) ServeLoop(p *Program, rl *RunloopInfo, inbox *LoopInbox, stop <-chan struct{}) (LoopOutcome, error) {
	out := LoopOutcome{Events: []LoopEvent{}}
	if rl == nil {
		return out, fmt.Errorf("runloop: nil loop info")
	}
	if inbox == nil {
		return out, fmt.Errorf("runloop: nil inbox")
	}
	loop := LoopID{Name: rl.Name}
	restore := in.withLoop(&loop)
	defer restore()

	// The harness's stop channel is a Shutdown call: closing the inbox wakes
	// the blocked pop and refuses further admission. The watcher exits with
	// done so a loop that shuts down through the queue does not leak it.
	done := make(chan struct{})
	defer close(done)
	if stop != nil {
		go func() {
			select {
			case <-stop:
				inbox.close()
			case <-done:
			}
		}()
	}

	state, err := in.runloopInit(p, rl)
	if err != nil {
		return out, err
	}

	// The live wait: pop blocks until the harness admits an event or Shutdown
	// closes the queue. Each admitted event takes the shared transition.
	for {
		ev, ok := inbox.pop()
		if !ok {
			break // closed: Shutdown arrived, so the drain phase follows
		}
		if ev.Variant == "Shutdown" {
			break // the queued Shutdown marker: same drain phase
		}
		le, nextState, ferr := in.runloopStep(p, rl, state, ev)
		if ferr != nil {
			return out, ferr
		}
		out.Events = append(out.Events, le)
		state = nextState
		out.States = append(out.States, state)
	}

	// The SAME bounded drain: events still queued at Shutdown are dispatched
	// FIFO up to at_most(rl.Drain); one beyond is fail-closed, never a silent
	// drop. A repeated Shutdown marker is skipped exactly as in RunLoop.
	drained := 0
	for {
		ev, ok := inbox.popReady()
		if !ok {
			break
		}
		if ev.Variant == "Shutdown" {
			continue
		}
		if drained >= rl.Drain {
			return out, belayerr.DrainExceeded(rl.Line, rl.Col, rl.Name, drained, rl.Drain)
		}
		drained++
		le, nextState, ferr := in.runloopStep(p, rl, state, ev)
		if ferr != nil {
			return out, ferr
		}
		out.Events = append(out.Events, le)
		state = nextState
		out.States = append(out.States, state)
	}

	in.runloopFinish(loop, rl, &out, drained)
	out.State = state
	return out, nil
}

// runloopStep is the one transition both driving modes use: dispatch the event
// through runloopHandleEvent and fold state on Result.ok. A handler rejection
// (OK=false) leaves the folded state untouched (IT-5 §6); a dispatch error
// aborts the loop. An `ok` fold then evaluates the declared invariant on the
// new state: a false result stops the run with E_RUNLOOP_INVARIANT, the
// runtime belt under the checker's per-arm preservation obligations.
func (in *Interp) runloopStep(p *Program, rl *RunloopInfo, state Value, ev RawLoopEvent) (LoopEvent, Value, error) {
	le, next, err := in.runloopHandleEvent(p, rl, state, ev)
	if err != nil {
		return le, state, err
	}
	if le.OK {
		state = next
		if ierr := in.runloopInvariant(rl, state, ev); ierr != nil {
			return le, state, ierr
		}
	}
	return le, state, nil
}

// runloopInvariant evaluates the loop's declared invariant on the state an
// `ok` transition produced. No invariant means no belt (the checker recorded
// no preservation row); an invariant fn is an ordinary fn, so this is the same
// invoke path as a handler. A non-Bool result is an internal shape error, not
// a verdict: the checker guarantees `fn(state) -> Bool`. A false verdict is
// fail-closed — the run stops and the diagnostic names the loop, the arm's
// handler, and the event.
func (in *Interp) runloopInvariant(rl *RunloopInfo, state Value, ev RawLoopEvent) error {
	if rl.InvariantFn == nil {
		return nil
	}
	res, err := in.invoke(rl.InvariantFn, []Value{state}, rl.Line, rl.Col)
	if err != nil {
		return err
	}
	b, ok := res.(BoolValue)
	if !ok {
		return fmt.Errorf("internal: runloop %s invariant %s returned %s, not Bool (checker-guaranteed)",
			rl.Name, rl.InvariantFn.Name, typeLabelOf(res))
	}
	if !bool(b) {
		return belayerr.RunloopInvariant(rl.Line, rl.Col, rl.Name, rl.Arms[ev.Variant], ev.Variant)
	}
	return nil
}

// runloopFinish is the shared drain-and-settle tail: settle the loop's
// children (bounded by the in-flight work bound — the declared capacity,
// documented as such per IT-5 §3) and record the accounting. Both modes call
// it so shutdown semantics cannot drift.
func (in *Interp) runloopFinish(loop LoopID, rl *RunloopInfo, out *LoopOutcome, drained int) {
	in.settleChildren(loop, rl.Capacity, rl.Line, rl.Col)
	out.Drained = drained
	out.Settled = len(in.childrenOf(loop))
}

// runloopInit invokes the loop's init (pure — no Principal, no fuel reset of
// its own beyond the run budget).
func (in *Interp) runloopInit(p *Program, rl *RunloopInfo) (Value, error) {
	var args []Value
	if rl.Decl != nil && rl.Decl.Init != nil {
		for _, a := range rl.Decl.Init.Args {
			v, err := runloopLiteral(a)
			if err != nil {
				return nil, err
			}
			args = append(args, v)
		}
	}
	return in.invokeByName(p, rl.InitFn, args)
}

// runloopHandleEvent dispatches one event: per-handler fuel reset (option B),
// payload binding, invoke, Result ok/err folding.
func (in *Interp) runloopHandleEvent(p *Program, rl *RunloopInfo, state Value, ev RawLoopEvent) (LoopEvent, Value, error) {
	le := LoopEvent{Variant: ev.Variant}
	handlerName, ok := rl.Arms[ev.Variant]
	if !ok {
		return le, state, fmt.Errorf("internal: runloop %s has no arm for variant %s (checker-guaranteed)", rl.Name, ev.Variant)
	}
	ti := p.Types[rl.Inbox]
	if ti == nil {
		return le, state, fmt.Errorf("internal: runloop %s inbox type %s is not indexed", rl.Name, rl.Inbox)
	}
	ci := ti.Case(ev.Variant)

	// Per-handler fuel reset (option B, IT-5 §11): snapshot both, zero the
	// steps (keep the configured fuel), invoke, capture the used delta, restore.
	fuelSnap, stepsSnap := in.fuel, in.steps
	in.steps = 0
	restore := func() { in.fuel, in.steps = fuelSnap, stepsSnap }

	args := []Value{}
	// Per-event mint (IT-5 §11): a handler whose leading parameter is a
	// Principal receives a fresh proof minted for this event, prepended ahead
	// of the folded state. A mint failure is a failed admission (§6): the
	// event yields OK=false with the role receipt, the state is unchanged, and
	// the loop continues — never a crash.
	//
	// KNOWN GAP (predates this batch, out of scope): invoke requires an exact
	// arg count, so a handler with trailing capability params already receives
	// too few arguments; this seam does not change that.
	principal, role, minted := in.mintEventPrincipal(p, handlerName)
	if !minted {
		restore()
		le.OK = false
		le.PrincipalRole = role
		return le, state, nil
	}
	if principal != nil {
		le.PrincipalRole = role
		args = append(args, principal)
	}
	args = append(args, state)
	if ci != nil {
		if ev.Values != nil {
			// A LoopHandle `send` already carries typed payload Values;
			// they are the event's payloads verbatim.
			args = append(args, ev.Values...)
		} else {
			for i, pt := range ci.PayloadTypes {
				key := ev.Variant
				if i < len(ci.PayloadNames) && ci.PayloadNames[i] != "" {
					key = ci.PayloadNames[i]
				}
				v, berr := bindEventPayload(pt, ev.Fields[key], p.Types)
				if berr != nil {
					restore()
					return le, state, berr
				}
				args = append(args, v)
			}
		}
	}
	res, ierr := in.invokeByName(p, handlerName, args)
	used := in.steps
	restore()
	if ierr != nil {
		return le, state, ierr
	}
	le.FuelUsed = used
	ok, payload, rerr := splitResult(res)
	if rerr != nil {
		return le, state, rerr
	}
	if !ok {
		le.OK = false // terminal rejection per §6: state unchanged, folding continues
		return le, state, nil
	}
	le.OK = true
	return le, payload, nil
}

// mintEventPrincipal mints the per-event identity proof for a handler whose
// leading parameter is a Principal (IT-5 §11). minted=false means the mint
// failed — the declared role could not be read — which the caller treats as a
// failed admission, never a crash. A nil principal with minted=true means the
// handler takes no leading Principal (nothing was minted for this event).
//
// Distinct allocation across events is not observable: PrincipalValue has no
// unique token by design, so the LoopEvent.PrincipalRole receipt is the only
// honest witness that each dispatch minted afresh.
func (in *Interp) mintEventPrincipal(p *Program, handlerName string) (Value, string, bool) {
	fn := p.Fns[handlerName]
	if fn == nil || len(fn.Params) == 0 {
		return nil, "", true
	}
	t := fn.Params[0].Type
	if t == nil || construct.TypeHead(t.String()) != "Principal" {
		return nil, "", true
	}
	role, ok := principalRole(t)
	if !ok || in.gym == nil {
		return nil, role, false
	}
	return in.gym.principalForRole(role, principalWriteFlag(t)), role, true
}

// splitResult folds a handler's Result value: ok yields the new state, err is a
// terminal rejection whose state is unchanged (IT-5 §6).
func splitResult(v Value) (bool, Value, error) {
	ev, ok := v.(EnumValue)
	if !ok || ev.Type != baseResultType {
		return false, nil, fmt.Errorf("internal: runloop handler returned %s, not Result<state, E> (checker-guaranteed)", typeLabelOf(v))
	}
	switch ev.Case {
	case "ok":
		ps := ev.PayloadValues()
		if len(ps) == 0 {
			return false, nil, fmt.Errorf("internal: Result.ok carried no payload (checker-guaranteed)")
		}
		return true, ps[0], nil
	case "err":
		return false, nil, nil
	default:
		return false, nil, fmt.Errorf("internal: Result carried case %q (checker-guaranteed)", ev.Case)
	}
}

// typeLabelOf names a value's runtime shape for an internal-diagnostic message.
func typeLabelOf(v Value) string {
	if v == nil {
		return "nil"
	}
	return fmt.Sprintf("%T", v)
}

// runloopLiteral materializes one simple init argument (a string or integer
// literal, syntax.Arg's only literal kinds).
func runloopLiteral(a syntax.Arg) (Value, error) {
	if a.Kind == syntax.ArgLiteral && a.Lit == syntax.LitString {
		return StringValue(a.Value), nil
	}
	if a.Kind == syntax.ArgLiteral && a.Lit == syntax.LitInt {
		n, err := strconv.ParseInt(a.Value, 10, 64)
		if err != nil {
			return nil, fmt.Errorf("runloop init argument %q is not a 64-bit integer", a.Value)
		}
		return IntValue(n), nil
	}
	return nil, fmt.Errorf("runloop init argument %q is not a literal; init binds literals only", a.Canonical())
}

// bindEventPayload converts one raw JSON field into the typed Value the
// payload's *syntax.Type demands. Model: bindRequestValue (interp/route.go).
// types is the program's declared-type table: an enum-typed payload field binds
// the wire's variant NAME against the declared enum (R1).
func bindEventPayload(pt *syntax.Type, raw any, types map[string]*TypeInfo) (Value, error) {
	if pt == nil {
		return nil, fmt.Errorf("runloop event payload has no declared type")
	}
	if pt.Kind == syntax.TypeName && pt.Name == "Decimal" && len(pt.Args) == 1 {
		lit := pt.Args[0].String()
		if pt.Args[0].Kind == syntax.TypeLiteral {
			lit = pt.Args[0].Lit
		}
		scale, err := strconv.Atoi(lit)
		if err != nil || scale < 0 {
			return nil, fmt.Errorf("runloop event payload has a malformed Decimal scale")
		}
		v, berr := bindEventInt(raw)
		if berr != nil {
			return nil, berr
		}
		return DecimalValue{N: int64(v.(IntValue)), Scale: scale}, nil
	}
	if pt.Kind == syntax.TypeName && len(pt.Args) == 0 {
		// R1: an enum-typed payload binds the wire's variant NAME. The name is
		// diffable and honest; an unknown name is refused fail-closed naming
		// the declared variants.
		if ti := types[pt.Name]; ti != nil && ti.Enum {
			name, ok := raw.(string)
			if !ok {
				return nil, fmt.Errorf("runloop event payload for enum `%s` must be a variant-name string, got %T", pt.Name, raw)
			}
			cs := ti.Case(name)
			if cs == nil {
				return nil, fmt.Errorf("runloop event payload `%s` is not a variant of enum `%s`; declared variants: %s",
					name, pt.Name, strings.Join(eventEnumCaseNames(ti), ", "))
			}
			if cs.HasPayload {
				return nil, fmt.Errorf("runloop event payload variant `%s.%s` carries a payload; nested enum payloads are not event-bindable yet", pt.Name, name)
			}
			return EnumValue{Type: pt.Name, Case: name}, nil
		}
	}
	if pt.Kind != syntax.TypeName || len(pt.Args) == 0 {
		switch {
		case pt.Kind == syntax.TypeName && pt.Name == "Int":
			return bindEventInt(raw)
		case pt.Kind == syntax.TypeName && pt.Name == "String":
			s, ok := raw.(string)
			if !ok {
				return nil, fmt.Errorf("runloop event payload is not a String: %T", raw)
			}
			return StringValue(s), nil
		case pt.Kind == syntax.TypeName && pt.Name == "Bool":
			b, ok := raw.(bool)
			if !ok {
				return nil, fmt.Errorf("runloop event payload is not a Bool: %T", raw)
			}
			return BoolValue(b), nil
		case pt.Kind == syntax.TypeName && pt.Name == "Time":
			s, ok := raw.(string)
			if !ok {
				return nil, fmt.Errorf("runloop event payload is not a Time string: %T", raw)
			}
			return StringValue(s), nil
		}
		return nil, fmt.Errorf("runloop event payload has type `%s`, which is not event-bindable", pt.String())
	}
	// A named generic head: unwrap Tainted<T>, and bind List<T> elementwise.
	switch pt.Name {
	case "Tainted":
		return bindEventPayload(pt.Args[0], raw, types)
	case "List":
		items, ok := raw.([]any)
		if !ok {
			return nil, fmt.Errorf("runloop event payload is not a List: %T", raw)
		}
		out := make(ListValue, 0, len(items))
		for i, item := range items {
			v, err := bindEventPayload(pt.Args[0], item, types)
			if err != nil {
				return nil, fmt.Errorf("runloop event payload element %d: %w", i, err)
			}
			out = append(out, v)
		}
		return out, nil
	}
	return nil, fmt.Errorf("runloop event payload has type `%s`, which is not event-bindable", pt.String())
}

// eventEnumCaseNames returns an enum's declared variant names in declaration
// order, for the unknown-variant refusal.
func eventEnumCaseNames(ti *TypeInfo) []string {
	names := make([]string, len(ti.Cases))
	for i := range ti.Cases {
		names[i] = ti.Cases[i].Name
	}
	return names
}

// bindEventInt accepts the integer shapes a JSON decoder can hand over.
func bindEventInt(raw any) (Value, error) {
	switch n := raw.(type) {
	case int:
		return IntValue(n), nil
	case int64:
		return IntValue(n), nil
	case float64:
		if math.Trunc(n) != n || n < math.MinInt64 || n > math.MaxInt64 {
			return nil, fmt.Errorf("runloop event payload is not an integer: %v", n)
		}
		return IntValue(int64(n)), nil
	case string:
		v, err := strconv.ParseInt(n, 10, 64)
		if err != nil {
			return nil, fmt.Errorf("runloop event payload is not an Int: %q", n)
		}
		return IntValue(v), nil
	default:
		return nil, fmt.Errorf("runloop event payload is not an Int: %T", raw)
	}
}

// invokeByName invokes a named fn with positional Values through the one
// function-call path (invoke).
func (in *Interp) invokeByName(p *Program, name string, args []Value) (Value, error) {
	if name == "" {
		return nil, fmt.Errorf("runloop: empty function name")
	}
	fn := p.Fns[name]
	if fn == nil {
		return nil, belayerr.Runtime(0, 0,
			"runloop names `"+name+"`, which is not a declared function",
			"the checker validates runloop handler and init names; this is an internal seam")
	}
	v, err := in.invoke(fn, args, fn.Line, fn.Col)
	if err != nil {
		return nil, err
	}
	return v, nil
}
