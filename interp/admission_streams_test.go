package interp

// The I4 admission-order seeding pins (design-concurrency §4.3, owner ruling
// 1: ADMISSION-ORDER-SEEDED; §9.4). The program-observable environment streams
// — `random` and the logical clock — derive from (gym seed, the request's
// admission sequence number), so their values are admission-order-dependent
// and NEVER goroutine-lottery-dependent: no schedule leaks into program
// values. These tests drive the Interp directly, where the admission order is
// a defined, delivered input (SetAdmission); the serve door's pins live in
// cmd/belay (the door mints the sequence there).

import (
	"io"
	"math/rand/v2"
	"strconv"
	"strings"
	"testing"
)

// admissionRandom draws N random.next values through an Interp armed at the
// given admission position, over a fresh gym of the given seed.
func admissionRandom(t *testing.T, seed, seq int64, n int) []int64 {
	t.Helper()
	g := NewGym(seed, io.Discard)
	in := New(nil, g, Options{})
	in.SetAdmission(seq)
	cap := capOf(t, g, "RandomCapability")
	out := make([]int64, n)
	for i := 0; i < n; i++ {
		v, err := cap.Call(in, "next", nil, 1, 1)
		if err != nil {
			t.Fatalf("random.next at seq %d: %v", seq, err)
		}
		out[i] = int64(v.(IntValue))
	}
	return out
}

// TestAdmissionStreamIsPositionPinned is the derivation pin: the values a
// request observes are the pure function of (gym seed, admission sequence)
// the ruling demands. Each admission position draws from its own PCG stream
// (gymStreamBase advanced two steps per position); position 0 IS the legacy
// gym stream — the same seeding the compiled C runtime's bel_gym_init uses,
// which is what keeps the differential parity byte-for-byte.
func TestAdmissionStreamIsPositionPinned(t *testing.T) {
	const seed = 7
	const n = 4
	for seq := int64(0); seq < 4; seq++ {
		want := rand.New(rand.NewPCG(uint64(seed), gymStreamBase+2*uint64(seq)))
		got := admissionRandom(t, seed, seq, n)
		for i := 0; i < n; i++ {
			w := int64(want.Uint64() >> 1)
			if got[i] != w {
				t.Fatalf("seq %d draw %d = %d, want the position stream's %d", seq, i, got[i], w)
			}
		}
	}
	// Two arms of the same position produce identical streams: same admission
	// order → same values, whatever the OS did between the two.
	first := admissionRandom(t, seed, 3, n)
	second := admissionRandom(t, seed, 3, n)
	for i := range first {
		if first[i] != second[i] {
			t.Fatalf("same admission position diverged: %v vs %v", first, second)
		}
	}
}

// TestAdmissionStreamsAreIndependent pins the independence the shared stream
// could never give: different admission positions start DIFFERENT streams, so
// one request's draws cannot shift another's, and the positions' first draws
// are distinct (the serve door's pooled-value assertion leans on this).
func TestAdmissionStreamsAreIndependent(t *testing.T) {
	const seed = 11
	firsts := make(map[int64]bool)
	for seq := int64(0); seq < 8; seq++ {
		got := admissionRandom(t, seed, seq, 1)
		if firsts[got[0]] {
			t.Fatalf("admission position %d shares its first draw (%d) with an earlier position", seq, got[0])
		}
		firsts[got[0]] = true
	}
	// A request armed at position k is untouched by another request's draws:
	// arm two Interps over the SAME gym, drain one, and the other still reads
	// its own position's stream.
	g := NewGym(seed, io.Discard)
	a := New(nil, g, Options{})
	a.SetAdmission(5)
	b := New(nil, g, Options{})
	b.SetAdmission(6)
	ca := capOf(t, g, "RandomCapability")
	if v, err := ca.Call(a, "next", nil, 1, 1); err != nil {
		t.Fatalf("random.next (a): %v", err)
	} else if _, err := ca.Call(a, "next", nil, 1, 1); err != nil {
		t.Fatalf("random.next (a, second): %v", err)
	} else {
		_ = int64(v.(IntValue))
	}
	want := admissionRandom(t, seed, 6, 1)[0]
	if v, err := ca.Call(b, "next", nil, 1, 1); err != nil {
		t.Fatalf("random.next (b): %v", err)
	} else if got := int64(v.(IntValue)); got != want {
		t.Fatalf("b's first draw = %d, want position 6's stream first draw %d — a's draws leaked in", got, want)
	}
}

// TestAdmissionClockOrdering is the clock's observation-ordering pin: within
// one request the observations advance exactly one step each from the
// admission-derived base, and across requests the base is the request's own
// admission position — never another request's observations. The expiry
// authority (reqSteps) is untouched by any of it (D-T-c: a program cannot
// expire its own session by spinning the clock).
func TestAdmissionClockOrdering(t *testing.T) {
	g := NewGym(3, io.Discard)
	in := New(nil, g, Options{})
	in.SetAdmission(2) // the serve door's third-admitted request
	clock := capOf(t, g, "ClockCapability")
	epoch := int64(1767225600000)
	for i := int64(0); i < 3; i++ {
		v, err := clock.Call(in, "now", nil, 1, 1)
		if err != nil {
			t.Fatalf("clock.now: %v", err)
		}
		want := epoch + (in.harnessSteps+i)*1000
		if got := int64(v.(IntValue)); got != want {
			t.Fatalf("observation %d = %d, want the admission base + %d steps (%d)", i, got, i, want)
		}
	}
	if g.reqSteps.Load() != 0 {
		t.Fatalf("clock observations moved reqSteps to %d — the expiry authority must stay harness-owned", g.reqSteps.Load())
	}
	// A second request armed over the same gym reads ITS OWN base: the first
	// request's observations shifted nothing.
	in2 := New(nil, g, Options{})
	in2.SetAdmission(4)
	v, err := clock.Call(in2, "now", nil, 1, 1)
	if err != nil {
		t.Fatalf("clock.now (second request): %v", err)
	}
	if got := int64(v.(IntValue)); got != epoch+5*1000 {
		t.Fatalf("second request's first observation = %d, want its own base +0 (%d)", got, epoch+5*1000)
	}
}

// TestRunDoorStreamsUnchanged is the serial-equivalence pin for the corpus
// (single-shot) programs: the run/check doors never arm an admission
// position, so their streams are position 0 — the legacy gym stream — and the
// programs' random/clock outputs are byte-identical to the pre-I4 behavior
// the fixtures pin (TestRunClockAndRandomAreSeededStable, the differential
// parity, the full-suite corpus). The full-program path is the same one
// runSource drives.
func TestRunDoorStreamsUnchanged(t *testing.T) {
	src := `fn main(clock: ClockCapability, dice: RandomCapability, out: PrintCapability) -> Int
{
  let t = clock.now()
  let r = dice.next()
  out.print(t)
  out.print(r)
}`
	first := runSource(t, src, 9, Options{})
	second := runSource(t, src, 9, Options{})
	if first.err != nil || second.err != nil {
		t.Fatalf("run: %v / %v", first.err, second.err)
	}
	if first.out != second.out {
		t.Fatalf("run door diverged across identical serves:\n%q\n%q", first.out, second.out)
	}
	lines := strings.Split(strings.TrimSuffix(first.out, "\n"), "\n")
	if len(lines) != 2 || lines[0] != "1767225600000" {
		t.Fatalf("run door clock output = %q, want the demo epoch first observation", first.out)
	}
	// And the random half is the legacy stream's first Uint64>>1, the same
	// bytes the compiled tier's bel_gym_init seeding produces.
	want := int64(rand.New(rand.NewPCG(9, gymStreamBase)).Uint64() >> 1)
	if lines[1] != strconv.FormatInt(want, 10) {
		t.Fatalf("run door random = %q, want the legacy stream's first draw %d", lines[1], want)
	}
}
