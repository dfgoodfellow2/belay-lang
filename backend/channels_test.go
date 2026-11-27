package backend

import (
	"strings"
	"testing"

	belayerr "github.com/belay-lang/belay/errors"
)

// channelProgram is a checked, runnable channel program: it creates a buffered
// channel, sends, receives, and closes. `belay run` executes it; `belay build`
// must refuse it.
const channelProgram = `fn main(channels: ChanCapability) -> Result<Int, ChanError>
{
  let ch: chan<Int> = channels.new(2)
  let s: Result<Unit, ChanError> = channels.send(ch, 1)
  let c: Result<Unit, ChanError> = channels.close(ch)
  channels.recv(ch)
}
`

// TestEmitRejectsChannels pins the M27 backend boundary. Channels have no C
// runtime, so Emit refuses the program rather than emitting C whose semantics
// would diverge from `belay run`. This is also why the differential harness
// does not carry channel fixtures: there is no second implementation to
// compare against at M27 (the boundary test below is the substitute).
func TestEmitRejectsChannels(t *testing.T) {
	f := parseFile(t, channelProgram)
	_, err := Emit([]byte(channelProgram), f, 1)
	if err == nil {
		t.Fatal("Emit accepted a channel program, want E_BUILD")
	}
	be, ok := err.(*belayerr.Err)
	if !ok {
		t.Fatalf("error type = %T, want *errors.Err", err)
	}
	if be.Code != belayerr.EBuild {
		t.Fatalf("code = %s, want E_BUILD", be.Code)
	}
	joined := be.Msg + "\n" + strings.Join(be.Hints, "\n")
	for _, want := range []string{"interpreter-only", "channel use", "`belay run`"} {
		if !strings.Contains(joined, want) {
			t.Errorf("diagnostic missing %q:\n%s", want, joined)
		}
	}
}

// TestEmitRejectsChannelHelper pins that a channel used only by a helper (not
// the entry point) is still refused: the walk covers every declaration kind,
// so the boundary cannot be slipped by moving channels out of `main`.
func TestEmitRejectsChannelHelper(t *testing.T) {
	src := `fn drain(channels: ChanCapability, ch: chan<Int>) -> Result<Int, ChanError>
{
  channels.recv(ch)
}

fn main(channels: ChanCapability) -> Int
{
  0
}
`
	f := parseFile(t, src)
	_, err := Emit([]byte(src), f, 1)
	if err == nil {
		t.Fatal("Emit accepted a program with a channel-typed helper, want E_BUILD")
	}
	be, ok := err.(*belayerr.Err)
	if !ok || be.Code != belayerr.EBuild {
		t.Fatalf("error = %v, want E_BUILD", err)
	}
}
