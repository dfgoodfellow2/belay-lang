package interp

// The gym census guards' concurrent pins (the concurrency arc I3,
// design-concurrency §9.3 + §2.2's census list). Every SHARED-MUTABLE cell the
// census named — the sandbox fs map, the audit log, the channel registry, the
// region registry, the principal mint counter, and the (timeLast, timeSeen)
// monotonic floor — is driven by MANY goroutines through its real capability
// seam, and the race detector is the primary witness that each named guard
// holds. The counters are the lost-update witness: every mint sequence is
// exactly 1..N with no duplicates, the append-only log holds exactly N
// entries, and the registry counters equal exactly the mints the run made.
// The I3 report names every cell and its guard so I5 can audit the claim:
//
//	fs / fsMu           — TestGymGuardConcurrentFSOps
//	audit / auditMu     — TestGymGuardConcurrentAuditRecords
//	chans+chanNext / chanMu   — TestGymGuardConcurrentChanMints
//	regions+regionNext / regionMu — TestGymGuardConcurrentRegionMints
//	principalNext (under sessionMu) — TestGymGuardPrincipalMintsNoLostUpdate
//	timeLast+timeSeen / timeMu — TestGymGuardTimeFloorNeverMovesBackwards

import (
	"bytes"
	"fmt"
	"io"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

// safeWriter is a mutex-guarded stdout capture: concurrent mint receipts and
// region summaries are whole lines, so the harness itself stays race-clean
// and the receipts stay parseable.
type safeWriter struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (w *safeWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.buf.Write(p)
}

func (w *safeWriter) String() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.buf.String()
}

// mintReceipts extracts the `mint: h=N` receipt handles from a captured
// stdout, in printed order. Concurrent mints may interleave their prints, but
// each Fprintf is one write, so every line is whole.
func mintReceipts(t *testing.T, out string) []uint32 {
	t.Helper()
	var handles []uint32
	for _, line := range strings.Split(out, "\n") {
		if !strings.HasPrefix(line, "mint: h=") {
			continue
		}
		rest := line[len("mint: h="):]
		end := strings.IndexByte(rest, ' ')
		if end < 0 {
			t.Fatalf("malformed mint receipt %q", line)
		}
		h, err := strconv.ParseUint(rest[:end], 10, 32)
		if err != nil {
			t.Fatalf("malformed mint receipt %q: %v", line, err)
		}
		handles = append(handles, uint32(h))
	}
	return handles
}

// TestGymGuardPrincipalMintsNoLostUpdate pins the principal mint counter's
// guard: N concurrent harness-bound mints (the entry binder's exact seam)
// print N receipts whose handles are EXACTLY 1..N — principalNext starts at 1
// (handle 0 is Guest) and the increments run under sessionMu, so concurrent
// binds mint unique handles with no lost update. The counter's final value is
// the second witness: N mints advance it by exactly N.
func TestGymGuardPrincipalMintsNoLostUpdate(t *testing.T) {
	out := &safeWriter{}
	g := NewGym(1, out)
	const n = 64
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			p := g.mintPrincipal("Student", false)
			if p.Role != "Student" || p.User == "" {
				t.Errorf("mint returned %+v, want a seeded Student", p)
			}
		}()
	}
	wg.Wait()

	handles := mintReceipts(t, out.String())
	if len(handles) != n {
		t.Fatalf("captured %d mint receipts, want %d", len(handles), n)
	}
	seen := make(map[uint32]bool, n)
	for _, h := range handles {
		if seen[h] {
			t.Fatalf("handle %d minted twice — the mint counter lost an update under sessionMu", h)
		}
		if h < 1 || h > n {
			t.Fatalf("handle %d outside [1, %d]", h, n)
		}
		seen[h] = true
	}
	if len(seen) != n {
		t.Fatalf("saw %d distinct handles, want %d", len(seen), n)
	}
	g.sessionMu.Lock()
	next := g.principalNext
	g.sessionMu.Unlock()
	if next != n+1 {
		t.Fatalf("principalNext = %d, want %d (one increment per mint, no lost update)", next, n+1)
	}
}

// TestGymGuardConcurrentFSOps pins the sandbox fs map's guard: 32 goroutines
// write their own file and hammer the contended shared file (concurrent
// writes and reads), while a reader wave reads/exists/lists everything and a
// delete wave removes one file per goroutine concurrently. The pinned
// invariants: a read of the shared file NEVER returns nothing once created
// (the map's answers are whole, never torn), every delete succeeds exactly
// once (each file dies once — no double delete races through the exists
// check), and the settled map holds exactly the shared file.
func TestGymGuardConcurrentFSOps(t *testing.T) {
	g := NewGym(1, io.Discard)
	fsCap := &gymCap{g: g, kind: "fs"}
	const n = 32

	// The shared file exists before the waves, so every read has an answer.
	if _, err := fsCap.Call(nil, "write", []Value{StringValue("shared.txt"), StringValue("seed")}, 1, 1); err != nil {
		t.Fatalf("seed write: %v", err)
	}

	var wg sync.WaitGroup
	var writes atomic.Int64
	for i := 0; i < n; i++ {
		// The own-file wave: write, read back, and the mixed reader wave
		// over everything, all at once.
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			path := fmt.Sprintf("own-%d.txt", i)
			if _, err := fsCap.Call(nil, "write", []Value{StringValue(path), StringValue("content")}, 1, 1); err != nil {
				t.Errorf("write %s: %v", path, err)
				return
			}
			v, err := fsCap.Call(nil, "read", []Value{StringValue(path)}, 1, 1)
			if err != nil {
				t.Errorf("read %s: %v", path, err)
				return
			}
			if caseName, _ := resultOf(t, v); caseName != "ok" {
				t.Errorf("read of just-written %s = %v, want ok (a torn map answer)", path, v)
				return
			}
		}(i)
		// The contended shared file: concurrent writers and readers. The
		// read's answer is whole content or (before the first wave write)
		// the seed — never a torn or missing answer after creation.
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			for r := 0; r < 25; r++ {
				if r%5 == 0 {
					if _, err := fsCap.Call(nil, "write", []Value{StringValue("shared.txt"), StringValue(fmt.Sprintf("w%d", i))}, 1, 1); err != nil {
						t.Errorf("shared write: %v", err)
						return
					}
					writes.Add(1)
					continue
				}
				v, err := fsCap.Call(nil, "read", []Value{StringValue("shared.txt")}, 1, 1)
				if err != nil {
					t.Errorf("shared read: %v", err)
					return
				}
				if caseName, _ := resultOf(t, v); caseName != "ok" {
					t.Errorf("read of existing shared.txt = %v, want ok (a torn map answer)", v)
					return
				}
				if _, err := fsCap.Call(nil, "exists", []Value{StringValue("shared.txt")}, 1, 1); err != nil {
					t.Errorf("shared exists: %v", err)
					return
				}
				if _, err := fsCap.Call(nil, "list", []Value{StringValue(".")}, 1, 1); err != nil {
					t.Errorf("list during writes: %v", err)
					return
				}
			}
		}(i)
	}
	wg.Wait()

	// The delete wave: every own file dies exactly once, concurrently. A
	// second delete of the same path would be a runtime refusal — the atomic
	// exists+delete rule the guard buys.
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			if _, err := fsCap.Call(nil, "delete", []Value{StringValue(fmt.Sprintf("own-%d.txt", i))}, 1, 1); err != nil {
				t.Errorf("delete own-%d.txt: %v", i, err)
			}
		}(i)
	}
	wg.Wait()

	// Settled: the own files are gone, the shared file survives, and the
	// map's listing agrees.
	v, err := fsCap.Call(nil, "exists", []Value{StringValue("shared.txt")}, 1, 1)
	if err != nil || v != BoolValue(true) {
		t.Fatalf("shared.txt exists = %v (err %v), want true", v, err)
	}
	if got := int64(g.fsLen()); got != 1 {
		t.Fatalf("settled fs holds %d files, want 1 (the shared file)", got)
	}
}

// fsLen is the guarded size read the test's witness uses.
func (g *Gym) fsLen() int {
	g.fsMu.RLock()
	defer g.fsMu.RUnlock()
	return len(g.fs)
}

// TestGymGuardConcurrentAuditRecords pins the audit log's guard: 32
// concurrent records append under auditMu, so every entry's seq is unique and
// exactly 1..N (no duplicated seq, no lost entry), the entries list holds all
// N in order, and the count agrees — the append-only property surviving a
// concurrent serve.
func TestGymGuardConcurrentAuditRecords(t *testing.T) {
	g := NewGym(1, io.Discard)
	auditCap := &gymCap{g: g, kind: "audit"}
	const n = 64
	var wg sync.WaitGroup
	seqs := make(chan int64, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			v, err := auditCap.Call(nil, "record", []Value{AtomValue(fmt.Sprintf(".event_%d", i))}, 1, 1)
			if err != nil {
				t.Errorf("record: %v", err)
				return
			}
			entry, ok := v.(AuditEntryValue)
			if !ok {
				t.Errorf("record = %T, want AuditEntryValue", v)
				return
			}
			seqs <- entry.Seq
			// Concurrent counts while the log is still growing are honest
			// snapshots: never more than N, never negative.
			if c, err := auditCap.Call(nil, "count", nil, 1, 1); err == nil {
				if got := int64(c.(IntValue)); got < 0 || got > n {
					t.Errorf("mid-wave count = %d, want within [0, %d]", got, n)
				}
			}
		}(i)
	}
	wg.Wait()
	close(seqs)

	seen := make(map[int64]bool, n)
	for seq := range seqs {
		if seen[seq] {
			t.Fatalf("seq %d stamped twice — the append lost an update under auditMu", seq)
		}
		seen[seq] = true
	}
	if len(seen) != n {
		t.Fatalf("saw %d distinct seqs, want %d", len(seen), n)
	}
	entries, err := auditCap.Call(nil, "entries", nil, 1, 1)
	if err != nil {
		t.Fatalf("entries: %v", err)
	}
	list := entries.(ListValue)
	if len(list) != n {
		t.Fatalf("entries holds %d, want %d", len(list), n)
	}
	for i, e := range list {
		entry := e.(AuditEntryValue)
		if entry.Seq != int64(i)+1 {
			t.Fatalf("entry %d has seq %d, want %d (the log is append-ordered)", i, entry.Seq, i+1)
		}
		if atom, ok := entry.Event.(AtomValue); !ok || !strings.HasPrefix(string(atom), ".event_") {
			t.Fatalf("entry %d event = %v, want the recorded atom", i, entry.Event)
		}
	}
	if c, err := auditCap.Call(nil, "count", nil, 1, 1); err != nil || int64(c.(IntValue)) != n {
		t.Fatalf("settled count = %v (err %v), want %d", c, err, n)
	}
}

// TestGymGuardConcurrentChanMints pins the channel REGISTRY's guard (the
// census: the guard covers the registry — the map and the chanNext counter —
// not a channel's own FIFO, which is one request's state by design): 32
// concurrent chan.new mints get 32 DISTINCT ids 1..N with no lost increment,
// while the minted channels each serve their own (private, single-request)
// buffered send/recv cycle concurrently. chanNext's settled value is the
// second witness.
func TestGymGuardConcurrentChanMints(t *testing.T) {
	g := NewGym(1, io.Discard)
	chanCap := &gymCap{g: g, kind: "chan"}
	const n = 64
	ids := make(chan int64, n)
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			v, err := chanCap.Call(nil, "new", []Value{IntValue(2)}, 1, 1)
			if err != nil {
				t.Errorf("chan.new: %v", err)
				return
			}
			ch, ok := v.(ChanValue)
			if !ok {
				t.Errorf("chan.new = %T, want ChanValue", v)
				return
			}
			ids <- ch.ID
			// The channel's own FIFO is this goroutine's: two buffered sends,
			// two recvs in FIFO order, then the honest empty.
			for k := 0; k < 2; k++ {
				if got, err := chanCap.Call(nil, "send", []Value{v, IntValue(int64(k))}, 1, 1); err != nil {
					t.Errorf("send: %v", err)
					return
				} else if caseName, _ := resultOf(t, got); caseName != "ok" {
					t.Errorf("buffered send on capacity-2 channel = %v, want ok", got)
					return
				}
			}
			for k := 0; k < 2; k++ {
				got, err := chanCap.Call(nil, "recv", []Value{v}, 1, 1)
				if err != nil {
					t.Errorf("recv: %v", err)
					return
				}
				e, ok := got.(EnumValue)
				if !ok || e.Case != "ok" || e.Payload.(IntValue) != IntValue(k) {
					t.Errorf("recv %d = %v, want ok(%d) (the FIFO is ordered)", k, got, k)
					return
				}
			}
			if got, err := chanCap.Call(nil, "recv", []Value{v}, 1, 1); err != nil {
				t.Errorf("drained recv: %v", err)
			} else if caseName, _ := resultOf(t, got); caseName != "err" || errCase(t, got) != "empty" {
				t.Errorf("drained recv = %v, want ChanError.empty", got)
			}
		}(i)
	}
	wg.Wait()
	close(ids)

	seen := make(map[int64]bool, n)
	for id := range ids {
		if seen[id] {
			t.Fatalf("channel id %d minted twice — the registry counter lost an update under chanMu", id)
		}
		if id < 1 || id > n {
			t.Fatalf("channel id %d outside [1, %d]", id, n)
		}
		seen[id] = true
	}
	if len(seen) != n {
		t.Fatalf("saw %d distinct channel ids, want %d", len(seen), n)
	}
	g.chanMu.RLock()
	next, held := g.chanNext, len(g.chans)
	g.chanMu.RUnlock()
	if next != n {
		t.Fatalf("chanNext = %d, want %d (no lost mint)", next, n)
	}
	if held != n {
		t.Fatalf("registry holds %d channels, want %d", held, n)
	}
}

// TestGymGuardConcurrentRegionMints pins the region REGISTRY's guard: 32
// concurrent arena.new mints get 32 DISTINCT ids 1..N under regionMu while a
// sweeper goroutine looks every id up repeatedly (the read-lock side of the
// registry), and the settled counter and registry agree. A region's own
// quota fields stay out of the registry lock by design, so the pin exercises
// exactly the shared surface: mint and lookup.
func TestGymGuardConcurrentRegionMints(t *testing.T) {
	g := NewGym(1, io.Discard)
	arenaCap := &gymCap{g: g, kind: "arena"}
	const n = 64
	ids := make(chan uint32, n)
	stop := make(chan struct{})
	var sweepWG sync.WaitGroup
	sweepWG.Add(1)
	go func() {
		defer sweepWG.Done()
		for {
			select {
			case <-stop:
				return
			default:
			}
			for id := uint32(1); id <= n; id++ {
				_ = g.regionByID(id) // the registry's read side, under RLock
			}
		}
	}()
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			v, err := arenaCap.Call(nil, "new", nil, 1, 1)
			if err != nil {
				t.Errorf("arena.new: %v", err)
				return
			}
			a, ok := v.(ArenaValue)
			if !ok {
				t.Errorf("arena.new = %T, want ArenaValue", v)
				return
			}
			if a.g != g {
				t.Errorf("arena handle bound to a foreign gym")
			}
			ids <- a.ID
		}()
	}
	wg.Wait()
	close(stop)
	sweepWG.Wait()
	close(ids)

	seen := make(map[uint32]bool, n)
	for id := range ids {
		if seen[id] {
			t.Fatalf("region id %d minted twice — the registry counter lost an update under regionMu", id)
		}
		if id < 1 || id > n {
			t.Fatalf("region id %d outside [1, %d]", id, n)
		}
		seen[id] = true
	}
	if len(seen) != n {
		t.Fatalf("saw %d distinct region ids, want %d", len(seen), n)
	}
	g.regionMu.RLock()
	next, held := g.regionNext, len(g.regions)
	g.regionMu.RUnlock()
	if next != n {
		t.Fatalf("regionNext = %d, want %d (no lost mint)", next, n)
	}
	if held != n {
		t.Fatalf("registry holds %d regions, want %d", held, n)
	}
}

// TestGymGuardTimeFloorNeverMovesBackwards pins the monotonic floor's
// two-field invariant: the floor is (timeLast, timeSeen) under ONE timeMu —
// the read-modify-write in callTime and the reset in SetWallClock must hold
// the same lock. The fixture feeds a wall clock that jumps BACKWARDS after
// its first reading (5000, then 1 forever); once the floor is set, every
// concurrent time.now must observe the floor (5000), never the backwards
// reading (1). Without the guard the concurrent read-modify-writes would
// both race (the detector's witness) and let a program watch time run
// backwards.
func TestGymGuardTimeFloorNeverMovesBackwards(t *testing.T) {
	g := NewGym(1, io.Discard)
	var calls atomic.Int64
	g.SetWallClock(func() int64 {
		if calls.Add(1) == 1 {
			return 5000 // the first reading sets the floor
		}
		return 1 // every later reading jumps backwards
	})
	timeCap := &gymCap{g: g, kind: "time"}

	// Phase A: the floor is set by one settled call.
	v, err := timeCap.Call(nil, "now", nil, 1, 1)
	if err != nil {
		t.Fatalf("first now: %v", err)
	}
	if got := int64(v.(IntValue)); got != 5000 {
		t.Fatalf("first reading = %d, want 5000", got)
	}

	// Phase B: 32 goroutines read while the clock jumps backwards. Every
	// observation is floored: 5000, never 1.
	const workers = 32
	const rounds = 50
	var wg sync.WaitGroup
	var backwards atomic.Int64
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for r := 0; r < rounds; r++ {
				v, err := timeCap.Call(nil, "now", nil, 1, 1)
				if err != nil {
					t.Errorf("concurrent now: %v", err)
					return
				}
				if got := int64(v.(IntValue)); got != 5000 {
					backwards.Add(1)
					t.Errorf("time.now observed %d, want the 5000 floor (time ran backwards)", got)
					return
				}
			}
		}()
	}
	wg.Wait()
	if got := backwards.Load(); got != 0 {
		t.Fatalf("%d observations ran the clock backwards", got)
	}
	// The floor is intact: the last write was the floored value, and the
	// seen bit is set.
	g.timeMu.Lock()
	last, seen := g.timeLast, g.timeSeen
	g.timeMu.Unlock()
	if last != 5000 || !seen {
		t.Fatalf("floor = (%d, %v), want (5000, true) — the two-field invariant broke", last, seen)
	}
}
