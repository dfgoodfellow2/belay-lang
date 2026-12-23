package interp

import (
	"io"
	"testing"
	"time"

	"github.com/belay-lang/belay/authcore"
)

// TestTimeNowLogicalReplays pins the gym tier of the time capability: `time`
// and `clock` read the SAME logical clock, one observation per call, so a
// recorded sequence replays byte-for-byte with identical fuel. This is the
// determinism the gym and its fixtures depend on (D-T-a/D-T-b).
func TestTimeNowLogicalReplays(t *testing.T) {
	const src = `fn main(t: TimeCapability, clock: ClockCapability, out: PrintCapability) -> Int
{
  let a = t.now()
  let b = t.now()
  let c = clock.now()
  let _ = out.print(a)
  let _ = out.print(b)
  let _ = out.print(c)
  b
}`
	first := runSource(t, src, 7, Options{})
	second := runSource(t, src, 7, Options{})
	if first.err != nil || second.err != nil {
		t.Fatalf("run: %v / %v", first.err, second.err)
	}
	if first.out != second.out || first.steps != second.steps {
		t.Fatalf("time.now did not replay: out %q vs %q, steps %d vs %d",
			first.out, second.out, first.steps, second.steps)
	}
	// time.now and clock.now share one logical sequence: each call is one
	// observation, exactly like two clock.now calls.
	want := "1767225600000\n1767225601000\n1767225602000\n"
	if first.out != want {
		t.Fatalf("logical time sequence = %q, want %q", first.out, want)
	}
}

// TestTimeNowWallInjection pins the serve/deployment tier: the harness injects
// the source, the program only reads it, and the value is monotonic even if the
// underlying wall clock steps backwards.
func TestTimeNowWallInjection(t *testing.T) {
	g := NewGym(1, io.Discard)
	fake := int64(1_700_000_000_000)
	g.SetWallClock(func() int64 { return fake })

	if got := g.TimeTier(); got != "wall" {
		t.Fatalf("TimeTier = %q, want wall", got)
	}
	cap := capOf(t, g, "TimeCapability")

	call := func() int64 {
		t.Helper()
		v, err := cap.Call(nil, "now", nil, 1, 1)
		if err != nil {
			t.Fatalf("time.now: %v", err)
		}
		return int64(v.(IntValue))
	}

	if got := call(); got != fake {
		t.Fatalf("first now = %d, want %d", got, fake)
	}
	fake += 500
	if got := call(); got != 1_700_000_000_500 {
		t.Fatalf("second now = %d, want +500ms", got)
	}
	// A backward wall step is floored: the program never observes time
	// running backwards.
	fake -= 5_000
	if got := call(); got != 1_700_000_000_500 {
		t.Fatalf("now after backward step = %d, want the monotonic floor", got)
	}
	if s := g.TimeSource(); s == "" {
		t.Error("TimeSource is empty")
	}
}

// TestTimeNowAttestedAnchorsToDeployment pins the attested tier: an attested
// data tier anchors `time.now` to the deployment authority (the same host
// clock the TR-3 foreign uses), never to the gym's logical epoch.
func TestTimeNowAttestedAnchorsToDeployment(t *testing.T) {
	g := NewGym(1, io.Discard)
	g.SetDataTrust(DataTrust{Tier: authcore.TierShared})
	if got := g.TimeTier(); got != "attested" {
		t.Fatalf("TimeTier = %q, want attested", got)
	}
	cap := capOf(t, g, "TimeCapability")
	before := time.Now().UnixMilli()
	v, err := cap.Call(nil, "now", nil, 1, 1)
	if err != nil {
		t.Fatalf("time.now: %v", err)
	}
	got := int64(v.(IntValue))
	after := time.Now().UnixMilli()
	if got < before || got > after {
		t.Fatalf("attested now = %d, want within [%d, %d] (the deployment clock)", got, before, after)
	}
	if got <= demoEpoch.UnixMilli() {
		t.Fatalf("attested now = %d looks like the logical epoch, not the deployment clock", got)
	}
}
