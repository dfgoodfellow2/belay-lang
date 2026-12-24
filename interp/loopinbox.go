package interp

import "sync"

// Admission is the result of offering one event to a LoopInbox. The serve
// harness reads it to decide whether to keep reading the durable stream:
// admitted means the loop will handle it, full means the harness blocks on the
// stream until the loop catches up (IT5-3b's reader owns that wait), and
// stopped means Shutdown already happened so nothing more is accepted.
type Admission int

const (
	// AdmissionAdmitted means the event was queued for the loop.
	AdmissionAdmitted Admission = iota
	// AdmissionFull means the queue is at capacity. The event was not queued;
	// the harness must block on the durable stream (the program seam is
	// unaffected — the loop keeps running).
	AdmissionFull
	// AdmissionStopped means Shutdown was already observed (a popped Shutdown
	// marker or the harness's stop call); the event was not queued.
	AdmissionStopped
)

// LoopInbox is the serve mode's live event queue: a bounded, thread-safe FIFO
// the harness feeds. It is the seam between the harness (IT5-3b's stream
// reader and the future send) and the loop runtime; the program never sees it.
//
// push is non-blocking and reports the capacity path through Admission. pop
// blocks until an event is available or Shutdown closes the queue. close marks
// Shutdown: it wakes a waiting pop, refuses future pushes, and leaves the
// already-admitted events for the loop's bounded drain (popReady), so a
// shutdown never silently drops work.
type LoopInbox struct {
	mu       sync.Mutex
	cond     *sync.Cond
	events   []RawLoopEvent
	capacity int
	// stopped refuses further pushes once Shutdown is observed. closed wakes
	// pop and begins the drain; stopped is a superset of closed's admission
	// effect because a popped Shutdown marker stops admission before the queue
	// is formally closed.
	stopped bool
	closed  bool
}

// NewLoopInbox builds a live inbox with the given capacity. Both the harness's
// stream reader (IT5-3b) and the LoopHandle's `send` push through it, so the
// bound is the loop's declared in-flight work bound (IT-5 §3). It is exported
// so the serve harness and tests can construct one without a loaded program.
func NewLoopInbox(capacity int) *LoopInbox { return newLoopInbox(capacity) }

// Offer is the HARNESS admission seam (IT5-3b): the serve stream reader offers
// one event and reads the Admission to decide whether to keep reading or block
// on the durable stream. It is the same non-blocking push a program's
// LoopHandle `send` performs; only the harness calls it, and it confers no
// program-visible authority (the program cannot reach the inbox itself).
func (b *LoopInbox) Offer(ev RawLoopEvent) Admission { return b.push(ev) }

// newLoopInbox builds an inbox whose capacity is the runloop's declared
// capacity. Both the harness's stream reader and the future send push through
// it, so the bound is the loop's declared in-flight work bound (IT-5 §3).
func newLoopInbox(capacity int) *LoopInbox {
	if capacity < 0 {
		capacity = 0
	}
	b := &LoopInbox{capacity: capacity}
	b.cond = sync.NewCond(&b.mu)
	return b
}

// push offers one event to the loop without blocking. It reports whether the
// event was queued, the queue was full, or Shutdown already stopped admission.
//
// THE TRACE PIN (design-concurrency §9.6): this mutex hold IS the admission
// order. Two pushers that race here are serialized by it, and the queue's
// FIFO pop hands events to the loop in exactly that order — so the committed
// tracepin.Record is identical whether events arrive serially or concurrently
// in the same admission order. The equivalence is pinned by
// TestRunloopTraceAdmissionOrderEqualsTraceOrderUnderConcurrency
// (cmd/belay/runloop_gate_test.go); a second ordering input would break it.
func (b *LoopInbox) push(ev RawLoopEvent) Admission {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.stopped || b.closed {
		return AdmissionStopped
	}
	if len(b.events) >= b.capacity {
		return AdmissionFull
	}
	b.events = append(b.events, ev)
	b.cond.Broadcast()
	return AdmissionAdmitted
}

// pop blocks until an event can be returned or Shutdown closes the inbox. It
// returns false only after close, at which point the caller takes the drain
// path. A popped Shutdown marker stops admission for every later push.
func (b *LoopInbox) pop() (RawLoopEvent, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for {
		if b.closed {
			return RawLoopEvent{}, false
		}
		if len(b.events) > 0 {
			ev := b.events[0]
			b.events = b.events[1:]
			if ev.Variant == "Shutdown" {
				b.stopped = true
			}
			return ev, true
		}
		b.cond.Wait()
	}
}

// popReady returns the next already-queued event without blocking. It is the
// bounded drain's primitive: after Shutdown the remaining FIFO is served, and
// an empty (or closed-and-empty) queue reports false.
func (b *LoopInbox) popReady() (RawLoopEvent, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.events) == 0 {
		return RawLoopEvent{}, false
	}
	ev := b.events[0]
	b.events = b.events[1:]
	if ev.Variant == "Shutdown" {
		b.stopped = true
	}
	return ev, true
}

// close marks Shutdown: it wakes a blocked pop, refuses all later pushes, and
// leaves the admitted events for the drain. It is idempotent, so the harness's
// stop call and a queued Shutdown marker cannot conflict.
func (b *LoopInbox) close() {
	b.mu.Lock()
	b.closed = true
	b.stopped = true
	b.cond.Broadcast()
	b.mu.Unlock()
}
