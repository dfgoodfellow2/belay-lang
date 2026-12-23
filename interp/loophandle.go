package interp

import (
	"strconv"

	"github.com/belay-lang/belay/construct"
	belayerr "github.com/belay-lang/belay/errors"
	"github.com/belay-lang/belay/syntax"
)

// The LoopHandle is the program's enqueue-only authority into a declared
// runloop's inbox (IT5-3a). A handler or route that declares a parameter of
// type `LoopHandle<M>` receives a handle whose ONLY verb is `send`. The handle
// cannot pop, inspect, stop, or read the loop; it can only offer one message
// value. Admission is reported as a VALUE (`Result<Unit, EnqueueError>`),
// mirroring resultErrChan in outcome.go: a full queue or a stopped loop is an
// expected, data-dependent outcome, never a crash and never a new E_ code.
//
// The inbox type is the join key. A `LoopHandle<OrderMsg>` may only enqueue
// values of the declared `OrderMsg` enum, and only into the runloop whose
// declared inbox is `OrderMsg`. The binding helper resolves that runloop at the
// program seam (RunEntry / bindRouteArgs); an unresolvable message type is an
// honest runtime error, not a silently dead handle.

const (
	// loopHandleType is the applied head the checker treats as an opaque
	// capability. The runtime recognizes the same spelling.
	loopHandleType = "LoopHandle"
	// baseEnqueueErrorType is the Base EnqueueError enum name. Its two
	// alternatives are the runtime-honest admission failures: full and
	// stopped.
	baseEnqueueErrorType = "EnqueueError"
)

// resultErrEnqueue builds `Result.err(EnqueueError.<caseName>)`. Queue
// admission failures are expected data-dependent outcomes, so they are values,
// never E_RUNTIME. This mirrors resultErrChan exactly, with the LoopHandle's own
// Base error enum.
func resultErrEnqueue(caseName string) Value {
	return EnumValue{
		Type: baseResultType,
		Case: "err",
		Payload: EnumValue{
			Type: baseEnqueueErrorType,
			Case: caseName,
		},
	}
}

// loopHandleCap is the Capability implementing `LoopHandle<M>`. It carries the
// handle's declared message type text and the target runloop's live inbox.
// There is no other state: the handle is authority to enqueue, nothing more.
type loopHandleCap struct {
	msgType string
	inbox   *LoopInbox
}

// loopHandleFor builds the CapValue a `LoopHandle<M>` parameter binds to.
func loopHandleFor(msgType string, inbox *LoopInbox) CapValue {
	return CapValue{Cap: &loopHandleCap{msgType: msgType, inbox: inbox}}
}

// Name is the capability's canonical name for rendering and diagnostics.
func (h *loopHandleCap) Name() string { return loopHandleType }

// Methods is the complete verb set: enqueue-only authority exposes `send`.
func (h *loopHandleCap) Methods() []string { return []string{"send"} }

// Call dispatches one LoopHandle method. An unknown verb is a law violation at
// the call site (the checker validates the verb set); `send` validates its
// argument shape before touching the inbox. The threaded interpreter is
// unused here — enqueue-only authority never pumps — but the interface carries
// it so no capability can reach a shared back-pointer.
func (h *loopHandleCap) Call(_ *Interp, method string, args []Value, line, col int) (Value, *belayerr.Err) {
	switch method {
	case "send":
		return h.send(args, line, col)
	default:
		return nil, belayerr.Runtime(line, col,
			"LoopHandle has no method `"+method+"`",
			"the only verb is `send(message)`; a handle cannot pop, inspect, or stop the loop")
	}
}

// send offers one message to the target inbox. It validates that the argument
// is exactly one EnumValue of the handle's declared message type, then pushes
// the variant and its typed payloads. The result is a VALUE:
//
//	send(msg) -> Result.ok(())            admitted
//	send(msg) -> Result.err(EnqueueError.full)     queue at capacity
//	send(msg) -> Result.err(EnqueueError.stopped)  loop stopped/closed
//
// A wrong argument shape is a type law violation at the call site
// (E_RUNTIME), since the checker guarantees the message type.
func (h *loopHandleCap) send(args []Value, line, col int) (Value, *belayerr.Err) {
	if len(args) != 1 {
		return nil, belayerr.Runtime(line, col,
			"LoopHandle.send expects exactly one message, got "+strconv.Itoa(len(args)),
			"declare `send(message)`; the handle offers no other verbs")
	}
	ev, ok := args[0].(EnumValue)
	if !ok {
		return nil, belayerr.Runtime(line, col,
			"LoopHandle.send expects a `"+h.msgType+"` value, got "+typeLabelOf(args[0]),
			"send one value of the handle's declared message type")
	}
	if ev.Type != h.msgType {
		return nil, belayerr.Runtime(line, col,
			"LoopHandle.send expects a `"+h.msgType+"` value, got `"+ev.Type+"`",
			"the handle's message type is fixed by its declaration")
	}
	if h.inbox == nil {
		// A handle without a live queue means the loop already stopped (or was
		// never serving). Refuse honestly as a value, never a crash.
		return resultErrEnqueue("stopped"), nil
	}
	switch h.inbox.push(RawLoopEvent{Variant: ev.Case, Values: ev.PayloadValues()}) {
	case AdmissionAdmitted:
		return resultOK(UnitValue{}), nil
	case AdmissionFull:
		return resultErrEnqueue("full"), nil
	default: // AdmissionStopped
		return resultErrEnqueue("stopped"), nil
	}
}

// loopHandleMessage reports whether t names a `LoopHandle<M>` and, if so, the
// message type text M. handled is true for the applied head even when its
// argument is missing or malformed, so the binder reports one honest error
// instead of falling through to a generic capability failure.
func loopHandleMessage(t *syntax.Type) (string, bool) {
	if t == nil || construct.TypeHead(t.String()) != loopHandleType {
		return "", false
	}
	if len(t.Args) != 1 {
		return "", true
	}
	return t.Args[0].String(), true
}

// bindLoopHandle resolves a `LoopHandle<M>` parameter at the program seam: it
// finds the runloop whose declared inbox is M and returns a handle over that
// loop's live queue. handled is false for every non-LoopHandle parameter, so
// the caller continues to the gym binder. A LoopHandle whose M matches no
// declared runloop is an honest runtime error — a handle into nowhere would be
// a lie.
func (in *Interp) bindLoopHandle(t *syntax.Type, param string, line, col int) (Value, bool, *belayerr.Err) {
	msg, handled := loopHandleMessage(t)
	if !handled {
		return nil, false, nil
	}
	if msg == "" || in.prog == nil {
		return nil, true, belayerr.Runtime(line, col,
			"parameter `"+param+"` declares `LoopHandle` without a message type",
			"declare the handle as `LoopHandle<MessageType>` naming a declared inbox enum")
	}
	_, inbox, ok := in.prog.LoopInboxForMessage(msg)
	if !ok {
		return nil, true, belayerr.Runtime(line, col,
			"parameter `"+param+"` declares `LoopHandle<"+msg+">`, and no runloop consumes `"+msg+"`",
			"declare a runloop `on inbox("+msg+")`, or name the message type it consumes")
	}
	return loopHandleFor(msg, inbox), true, nil
}
