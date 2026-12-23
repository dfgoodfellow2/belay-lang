package main

// The I4 admission-order seeding pins at the serve door (design-concurrency
// §4.3, owner ruling 1: ADMISSION-ORDER-SEEDED; §9.4). The door mints each
// request's admission sequence (rt.admissionNext, minted under rt.mu) and the
// request's `random`/clock streams derive from it, so the program-observable
// values are a deterministic function of the ADMISSION ORDER — never of the
// goroutine lottery. The pins:
//
//   - the no-schedule-leak pin: two serves with the same admission order
//     produce identical values, and a concurrent serve's pooled values are
//     exactly the serial serve's set for the positions the door consumed —
//     the lottery may PERMUTE which request takes which position; it can
//     never invent a value;
//   - the clock's observation-ordering pin: within a request the
//     observations advance exactly one step each from the request's own
//     admission base, and the serial serve's sequence is the pinned
//     deterministic one (serial admission order ≡ execution order).
//
// The interp-level derivation pins live in interp/admission_streams_test.go.

import (
	"bytes"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/belay-lang/belay/interp"
)

// admissionProgram is the stream fixture: public routes whose responses are
// the program-observable environment values themselves. random.next (a
// 63-bit draw, so the admission positions' first draws cannot collide) and
// clock.now (one observation per /tick request, plus a two-observation /gap
// route pinning the within-request step).
const admissionProgram = `role Student

route GET /roll public
  (dice: RandomCapability) -> Int
{
  dice.next()
}

route GET /tick public
  (clock: ClockCapability) -> Int
{
  clock.now()
}

route GET /gap public
  (clock: ClockCapability) -> Int
{
  let a = clock.now()
  let b = clock.now()
  b - a
}
`

// newAdmissionRuntime loads admissionProgram with the requested grants.
func newAdmissionRuntime(t *testing.T, grants ...string) *serveRuntime {
	t.Helper()
	path := writeRepoProgram(t, "admission.belay", admissionProgram, grants...)
	var out, errText bytes.Buffer
	rt, code := loadServe(oneSourceFile(path), path, serveConfig{seed: 1, fuel: interp.DefaultFuel, world: "demo"}, &out, &errText)
	if rt == nil {
		t.Fatalf("loadServe = code %d, want a runtime (stderr %q)", code, errText.String())
	}
	return rt
}

// bodyInt parses one integer response body.
func bodyInt(t *testing.T, o outcome) int64 {
	t.Helper()
	n, err := strconv.ParseInt(strings.TrimSpace(o.body), 10, 64)
	if err != nil {
		t.Fatalf("body %q is not an integer (status %d)", o.body, o.status)
	}
	return n
}

// serialRolls serves n sequential /roll requests and returns the values.
func serialRolls(t *testing.T, base string, n int) []int64 {
	t.Helper()
	out := make([]int64, n)
	for i := 0; i < n; i++ {
		o := get(t, base, "/roll")
		if o.status != http.StatusOK {
			t.Fatalf("serial /roll %d = %d (body %q)", i, o.status, o.body)
		}
		out[i] = bodyInt(t, o)
	}
	return out
}

// TestServeRandomNoScheduleLeak is the no-schedule-leak pin. The serial
// reference: the same request sequence served twice on fresh runtimes — the
// same admission order — observes IDENTICAL per-position values, and the
// positions' streams are distinct. The concurrent run: N requests per round,
// every goroutine its own client, repeated so the OS lottery orders the
// door's admission differently each round — and every observed value is a
// member of the serial reference set for the positions the door consumed
// (consecutive from 0, whatever order the lottery assigned them). A value
// that depended on the interleaving rather than the admission position — a
// shared stream's continuation, a timing read — would fall outside the set;
// twelve rounds never let one through.
func TestServeRandomNoScheduleLeak(t *testing.T) {
	const n = 8
	const rounds = 12

	// The serial reference: rounds*n positions, taken in request order (in
	// serial the admission order IS the execution order).
	ref := serialRolls(t, startHandler(t, newAdmissionRuntime(t, "--listen")), rounds*n)

	// Two serves with the same admission order produce the same values: a
	// fresh runtime replays the first n positions byte-identically.
	again := serialRolls(t, startHandler(t, newAdmissionRuntime(t, "--listen")), n)
	for i := range again {
		if ref[i] != again[i] {
			t.Fatalf("same admission order, different values at position %d: %d vs %d", i, ref[i], again[i])
		}
	}
	seen := make(map[int64]bool)
	for _, v := range ref[:n] {
		if seen[v] {
			t.Fatalf("two admission positions share the value %d — the positions are not distinct streams", v)
		}
		seen[v] = true
	}

	// The concurrent run: the lottery permutes the admission positions; it
	// must never invent a value outside the reference set.
	allowed := make(map[int64]bool, rounds*n)
	for _, v := range ref {
		allowed[v] = true
	}
	conc := startHandler(t, newAdmissionRuntime(t, "--listen"))
	var mu sync.Mutex
	for r := 0; r < rounds; r++ {
		var start, wg sync.WaitGroup
		start.Add(n)
		for i := 0; i < n; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				start.Done()
				start.Wait()
				o := get(t, conc, "/roll")
				if o.status != http.StatusOK {
					t.Errorf("concurrent /roll = %d (body %q)", o.status, o.body)
					return
				}
				v := bodyInt(t, o)
				mu.Lock()
				defer mu.Unlock()
				if !allowed[v] {
					t.Errorf("concurrent /roll observed %d — outside the admission-position set; the schedule leaked into the program's random values", v)
				}
			}()
		}
		wg.Wait()
	}
}

// TestServeClockIsAdmissionOrderSeeded is the clock's observation-ordering
// pin, with the serial sequence pinned byte-exact: the k-th /tick request
// observes demoEpoch + (k+1)·step — its own admission position's base, zero
// own observations — and two fresh runtimes agree on every position. Within
// one request, successive observations advance exactly one step (the /gap
// route), whatever the base; concurrently the same membership assertion
// holds for the positions the door consumed.
func TestServeClockIsAdmissionOrderSeeded(t *testing.T) {
	const n = 8
	const rounds = 12
	const epoch = int64(1767225600000)

	// The serial /tick sequence, byte-exact: request k's base is k+1.
	base := startHandler(t, newAdmissionRuntime(t, "--listen"))
	for k := 0; k < n; k++ {
		want := epoch + int64(k+1)*1000
		if got := bodyInt(t, get(t, base, "/tick")); got != want {
			t.Fatalf("serial /tick %d = %d, want the admission base +0 (%d)", k, got, want)
		}
	}
	// Within one request the observations are exactly one step apart — the
	// gap is the observation ordering itself, independent of the base.
	for k := 0; k < n; k++ {
		if got := bodyInt(t, get(t, base, "/gap")); got != 1000 {
			t.Fatalf("serial /gap %d = %d, want exactly one step between this request's observations", k, got)
		}
	}
	// A fresh runtime observes the identical sequence: the values are a
	// function of the admission order, not of anything else the process did.
	base2 := startHandler(t, newAdmissionRuntime(t, "--listen"))
	for k := 0; k < n; k++ {
		want := epoch + int64(k+1)*1000
		if got := bodyInt(t, get(t, base2, "/tick")); got != want {
			t.Fatalf("fresh runtime /tick %d = %d, want the same admission-derived %d", k, got, want)
		}
	}

	// Concurrent: /tick and /gap requests both consume positions, so the
	// door consumes 2·n·rounds of them in some lottery order — the pooled
	// /tick observations are that position set's bases, and each /gap is
	// exactly one step (each request's own stream), whatever the interleaving.
	allowed := make(map[int64]bool, 2*n*rounds)
	for k := 0; k < 2*n*rounds; k++ {
		allowed[epoch+int64(k+1)*1000] = true
	}
	conc := startHandler(t, newAdmissionRuntime(t, "--listen"))
	var mu sync.Mutex
	for r := 0; r < rounds; r++ {
		var start, wg sync.WaitGroup
		start.Add(n)
		for i := 0; i < n; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				start.Done()
				start.Wait()
				if o := get(t, conc, "/tick"); o.status == http.StatusOK {
					v := bodyInt(t, o)
					mu.Lock()
					defer mu.Unlock()
					if !allowed[v] {
						t.Errorf("concurrent /tick observed %d — outside the admission-base set; the schedule leaked into the clock", v)
					}
				} else {
					t.Errorf("concurrent /tick = %d (body %q)", o.status, o.body)
				}
				if o := get(t, conc, "/gap"); o.status == http.StatusOK {
					if got := bodyInt(t, o); got != 1000 {
						t.Errorf("concurrent /gap = %d, want exactly one step within the request's own stream", got)
					}
				} else {
					t.Errorf("concurrent /gap = %d (body %q)", o.status, o.body)
				}
			}()
		}
		wg.Wait()
	}
}
