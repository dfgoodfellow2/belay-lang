package interp

import (
	"io"
	"strings"
	"testing"

	belayerr "github.com/belay-lang/belay/errors"
)

// newChanCap returns the gym's channel capability for direct runtime tests.
func newChanCap(t *testing.T, g *Gym) Capability {
	t.Helper()
	return capOf(t, g, "ChanCapability")
}

// callChanM runs one channel method and fails on a runtime error.
func callChanM(t *testing.T, c Capability, method string, args ...Value) Value {
	t.Helper()
	v, err := c.Call(nil, method, args, 1, 1)
	if err != nil {
		t.Fatalf("chan.%s: %s", method, err.Error())
	}
	return v
}

// TestChanFIFOOrdering pins the ordering claim: values come out in the order
// they went in. This is the law the substrate must keep even before real
// concurrency exists (M28), because ordering is what a channel MEANS.
func TestChanFIFOOrdering(t *testing.T) {
	g := NewGym(1, io.Discard)
	c := newChanCap(t, g)
	ch := callChanM(t, c, "new", IntValue(3))

	for _, n := range []int64{1, 2, 3} {
		got := Render(callChanM(t, c, "send", ch, IntValue(n)))
		if got != "Result.ok(())" {
			t.Fatalf("send(%d) = %s, want Result.ok(())", n, got)
		}
	}
	// Full: a fourth send has no room and must not drop the value silently.
	if got := Render(callChanM(t, c, "send", ch, IntValue(4))); got != "Result.err(ChanError.full)" {
		t.Fatalf("send on full = %s, want Result.err(ChanError.full)", got)
	}
	for _, want := range []string{"Result.ok(1)", "Result.ok(2)", "Result.ok(3)"} {
		if got := Render(callChanM(t, c, "recv", ch)); got != want {
			t.Fatalf("recv = %s, want %s", got, want)
		}
	}
	if got := Render(callChanM(t, c, "recv", ch)); got != "Result.err(ChanError.empty)" {
		t.Fatalf("recv on empty = %s, want Result.err(ChanError.empty)", got)
	}
}

// TestChanClosedOutcomes pins the closed protocol: close is idempotent, send
// after close is ChanError.closed, and recv DRAINS remaining buffered values
// before reporting closed. Draining is the no-lost-messages guarantee.
func TestChanClosedOutcomes(t *testing.T) {
	g := NewGym(1, io.Discard)
	c := newChanCap(t, g)
	ch := callChanM(t, c, "new", IntValue(2))
	callChanM(t, c, "send", ch, IntValue(7))

	if got := Render(callChanM(t, c, "close", ch)); got != "Result.ok(())" {
		t.Fatalf("close = %s, want Result.ok(())", got)
	}
	// Idempotent close: a cleanup retry is not a failure.
	if got := Render(callChanM(t, c, "close", ch)); got != "Result.ok(())" {
		t.Fatalf("second close = %s, want Result.ok(())", got)
	}
	if got := Render(callChanM(t, c, "send", ch, IntValue(8))); got != "Result.err(ChanError.closed)" {
		t.Fatalf("send after close = %s, want Result.err(ChanError.closed)", got)
	}
	if got := Render(callChanM(t, c, "recv", ch)); got != "Result.ok(7)" {
		t.Fatalf("recv after close = %s, want the buffered value ok(7)", got)
	}
	if got := Render(callChanM(t, c, "recv", ch)); got != "Result.err(ChanError.closed)" {
		t.Fatalf("recv on drained closed = %s, want Result.err(ChanError.closed)", got)
	}
}

// TestChanNewRejectsNegative pins the capacity boundary. M28a made capacity 0
// legal (the unbuffered rendezvous), so the only remaining bad capacity is a
// negative one: a negative buffer cannot mean anything.
func TestChanNewRejectsNegative(t *testing.T) {
	g := NewGym(1, io.Discard)
	c := newChanCap(t, g)
	// M28a: 0 is the rendezvous form and must be accepted.
	if _, err := c.Call(nil, "new", []Value{IntValue(0)}, 1, 1); err != nil {
		t.Fatalf("new(0) = %s, want an unbuffered channel", err.Error())
	}
	_, err := c.Call(nil, "new", []Value{IntValue(-1)}, 1, 1)
	if err == nil {
		t.Fatal("new(-1) succeeded, want E_RUNTIME")
	}
	if err.Code != belayerr.ERuntime {
		t.Fatalf("new(-1) code = %s, want E_RUNTIME", err.Code)
	}
	if !strings.Contains(err.Msg, "non-negative capacity") {
		t.Errorf("new(-1) message = %q", err.Msg)
	}
}

// TestChanHandleNotLive pins fail-closed identity: a channel id the gym never
// issued is a runtime error, not a silent no-op.
func TestChanHandleNotLive(t *testing.T) {
	g := NewGym(1, io.Discard)
	c := newChanCap(t, g)
	_, err := c.Call(nil, "send", []Value{ChanValue{ID: 99}, IntValue(1)}, 1, 1)
	if err == nil {
		t.Fatal("send on a forged handle succeeded")
	}
	if !strings.Contains(err.Msg, "not live") {
		t.Errorf("message = %q, want a not-live diagnostic", err.Msg)
	}
}

// TestChanRoundtripProgram pins the end-to-end substrate: a body creates a
// channel, sends three values, receives them in order, and returns the last
// receive. The run is deterministic, so the same source and seed render the
// same final value.
func TestChanRoundtripProgram(t *testing.T) {
	src := `fn main(channels: ChanCapability) -> Result<Int, ChanError>
{
  let ch: chan<Int> = channels.new(3)
  let a: Result<Unit, ChanError> = channels.send(ch, 1)
  let b: Result<Unit, ChanError> = channels.send(ch, 2)
  let c: Result<Unit, ChanError> = channels.send(ch, 3)
  let d: Result<Int, ChanError> = channels.recv(ch)
  let e: Result<Int, ChanError> = channels.recv(ch)
  channels.recv(ch)
}
`
	for i := 0; i < 2; i++ {
		res := runSource(t, src, 7, Options{})
		if res.err != nil {
			t.Fatalf("run %d: %s", i, res.err.Error())
		}
		if got := Render(res.val); got != "Result.ok(3)" {
			t.Fatalf("run %d final = %s, want Result.ok(3)", i, got)
		}
	}
}

// TestChanSendCopiesProgramValue is the channel half of the memory-arc
// milestone ① copy-on-boundary rule: a send retains a channel-owned clone, so
// a program that mutates its own value after the send cannot reach the buffered
// (or parked) channel state.
func TestChanSendCopiesProgramValue(t *testing.T) {
	g := NewGym(1, io.Discard)
	c := newChanCap(t, g)
	ch := callChanM(t, c, "new", IntValue(1))

	program := &RowValue{Fields: map[string]Value{
		"name":  StringValue("First"),
		"items": ListValue{StringValue("a")},
	}}
	if got := Render(callChanM(t, c, "send", ch, program)); got != "Result.ok(())" {
		t.Fatalf("send = %s, want Result.ok(())", got)
	}

	// Mutate the program's value after the channel retained it.
	program.Fields["name"] = StringValue("Mutated")
	program.Fields["items"].(ListValue)[0] = StringValue("mutated")

	res, ok := callChanM(t, c, "recv", ch).(EnumValue)
	if !ok || res.Case != "ok" {
		t.Fatalf("recv = %s, want Result.ok(<row>)", Render(res))
	}
	got, ok := res.Payload.(*RowValue)
	if !ok {
		t.Fatalf("recv payload = %T, want *RowValue", res.Payload)
	}
	if name := got.Fields["name"]; name != StringValue("First") {
		t.Fatalf("received name = %v, want First (channel aliased the sender's value)", name)
	}
	items, ok := got.Fields["items"].(ListValue)
	if !ok || len(items) == 0 || items[0] != StringValue("a") {
		t.Fatalf("received items = %v, want [\"a\"] (channel aliased the sender's slice)", got.Fields["items"])
	}
}
