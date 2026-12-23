package interp

import (
	"io"
	"reflect"
	"strings"
	"testing"

	"github.com/belay-lang/belay/syntax"
)

// loophandleMessageFixture builds one declared message value of the handle's
// inbox type. The runtime carries enum values structurally, so a test can mint
// one without a parsed program.
func loophandleMessageFixture() EnumValue {
	return EnumValue{Type: "OrderMsg", Case: "Placed", Payload: IntValue(7)}
}

// TestLoopHandleSendAdmitted pins the enqueue path: a valid message is offered
// to the inbox, `send` reports Result.ok(()), and the loop later pops the event
// with its typed payload Values intact (no re-binding from transport fields).
func TestLoopHandleSendAdmitted(t *testing.T) {
	inbox := NewLoopInbox(2)
	h := loopHandleFor("OrderMsg", inbox)

	got, rerr := h.Cap.Call(nil, "send", []Value{loophandleMessageFixture()}, 1, 1)
	if rerr != nil {
		t.Fatalf("send: %v", rerr)
	}
	if !reflect.DeepEqual(got, resultOK(UnitValue{})) {
		t.Fatalf("send result = %#v, want Result.ok(())", got)
	}

	ev, ok := inbox.pop()
	if !ok {
		t.Fatal("admitted send did not leave a poppable event")
	}
	if ev.Variant != "Placed" {
		t.Errorf("event variant = %q, want Placed", ev.Variant)
	}
	want := []Value{IntValue(7)}
	if !reflect.DeepEqual(ev.Values, want) {
		t.Errorf("event Values = %#v, want %#v", ev.Values, want)
	}
}

// TestLoopHandleSendFull pins the capacity path: a full queue is an expected
// VALUE (`Result.err(EnqueueError.full)`), never a crash and never a new E_.
func TestLoopHandleSendFull(t *testing.T) {
	inbox := NewLoopInbox(1)
	h := loopHandleFor("OrderMsg", inbox)

	if _, rerr := h.Cap.Call(nil, "send", []Value{loophandleMessageFixture()}, 1, 1); rerr != nil {
		t.Fatalf("first send: %v", rerr)
	}
	got, rerr := h.Cap.Call(nil, "send", []Value{loophandleMessageFixture()}, 1, 1)
	if rerr != nil {
		t.Fatalf("second send: %v", rerr)
	}
	if !reflect.DeepEqual(got, resultErrEnqueue("full")) {
		t.Fatalf("full send result = %#v, want Result.err(EnqueueError.full)", got)
	}
}

// TestLoopHandleSendStopped pins the closed path: once Shutdown closes the
// inbox, admission is refused as the same expected VALUE, `stopped`.
func TestLoopHandleSendStopped(t *testing.T) {
	inbox := NewLoopInbox(2)
	inbox.close()
	h := loopHandleFor("OrderMsg", inbox)

	got, rerr := h.Cap.Call(nil, "send", []Value{loophandleMessageFixture()}, 1, 1)
	if rerr != nil {
		t.Fatalf("send after close: %v", rerr)
	}
	if !reflect.DeepEqual(got, resultErrEnqueue("stopped")) {
		t.Fatalf("stopped send result = %#v, want Result.err(EnqueueError.stopped)", got)
	}
}

// TestLoopHandleSendWrongMessageType pins the call-site type law: the handle
// accepts only its declared message type. A mismatch is E_RUNTIME (the checker
// guarantees it), not an admission value.
func TestLoopHandleSendWrongMessageType(t *testing.T) {
	h := loopHandleFor("OrderMsg", NewLoopInbox(2))
	other := EnumValue{Type: "OtherMsg", Case: "Placed"}
	if _, rerr := h.Cap.Call(nil, "send", []Value{other}, 1, 1); rerr == nil {
		t.Fatal("send of a foreign message type was accepted")
	}
}

// TestLoopHandleBindingResolves pins the binding helper: a `LoopHandle<M>`
// parameter resolves through LoopInboxForMessage to the runloop whose declared
// inbox is M, and the handle it yields drives that very queue. An unknown
// message type is reported honestly instead of producing a dead handle.
func TestLoopHandleBindingResolves(t *testing.T) {
	inbox := NewLoopInbox(2)
	prog := &Program{Runloops: []*RunloopInfo{{
		Name:       "orders",
		Inbox:      "OrderMsg",
		InboxQueue: inbox,
	}}}
	in := New(prog, NewGym(1, io.Discard), Options{})

	handleType := &syntax.Type{
		Kind: syntax.TypeName,
		Name: "LoopHandle",
		Args: []*syntax.Type{{Kind: syntax.TypeName, Name: "OrderMsg"}},
	}
	v, handled, berr := in.bindLoopHandle(handleType, "outbox", 1, 1)
	if berr != nil {
		t.Fatalf("bind LoopHandle<OrderMsg>: %v", berr)
	}
	if !handled {
		t.Fatal("bindLoopHandle did not claim the LoopHandle parameter")
	}
	cv, ok := v.(CapValue)
	if !ok {
		t.Fatalf("bound value = %T, want CapValue", v)
	}
	if _, rerr := cv.Cap.Call(nil, "send", []Value{loophandleMessageFixture()}, 1, 1); rerr != nil {
		t.Fatalf("send through bound handle: %v", rerr)
	}
	if ev, ok := inbox.pop(); !ok || ev.Variant != "Placed" {
		t.Fatalf("bound handle did not enqueue into the declared loop inbox: %+v ok=%v", ev, ok)
	}

	// Unknown message type: an honest error, never a silent no-op handle.
	unknown := &syntax.Type{
		Kind: syntax.TypeName,
		Name: "LoopHandle",
		Args: []*syntax.Type{{Kind: syntax.TypeName, Name: "GhostMsg"}},
	}
	if _, handled, berr := in.bindLoopHandle(unknown, "outbox", 1, 1); !handled {
		t.Fatal("bindLoopHandle ignored a LoopHandle parameter")
	} else if berr == nil || !strings.Contains(berr.Msg, "no runloop consumes") {
		t.Fatalf("unknown message type error = %v, want a no-runloop refusal", berr)
	}

	// A non-LoopHandle parameter is not claimed; the gym binder keeps it.
	if _, handled, berr := in.bindLoopHandle(capType("DbCapability"), "db", 1, 1); handled || berr != nil {
		t.Fatalf("bindLoopHandle claimed a non-handle parameter (handled=%v err=%v)", handled, berr)
	}
}
