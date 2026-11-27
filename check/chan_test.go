package check_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/belay-lang/belay/check"
	belayerr "github.com/belay-lang/belay/errors"
)

// TestChanTypeHeadKnown pins the M27 rule-10 behaviour for the channel head:
// `chan` is a KNOWN Base type constructor, so its argument is resolved and a
// typo inside it is E_UNKNOWN_TYPE. Before M27 an applied unknown head stayed
// an opaque scheme (`Principal<Student>`); making `chan` known is what keeps
// `chan<Ghost>` from hiding.
func TestChanTypeHeadKnown(t *testing.T) {
	clean := checkSource(t, `fn f(ch: chan<Int>) -> chan<Int>
{
  ch
}
`)
	if len(clean.Errors) != 0 {
		t.Fatalf("chan<Int> errors = %v, want none", clean.Errors)
	}

	bare := checkSource(t, `fn f(ch: chan) -> chan
{
  ch
}
`)
	if len(bare.Errors) != 0 {
		t.Fatalf("bare chan errors = %v, want none", bare.Errors)
	}

	bad := checkSource(t, `fn f(ch: chan<Ghost>) -> Int
{
  0
}
`)
	errs := resultErrorsWithCode(bad, belayerr.EUnknownType)
	if len(errs) == 0 {
		t.Fatalf("chan<Ghost> errors = %v, want E_UNKNOWN_TYPE", bad.Errors)
	}
}

// TestAppliedOpaqueHeadStillAccepted pins that the two-tier rule is intact:
// registering `chan` as a known head does not make the illustrative applied
// schemes resolve. `Report<Private>` stays opaque. `Principal<Student>` is the
// M36a exception: it is a KNOWN sealed head with a declared-role argument.
func TestAppliedOpaqueHeadStillAccepted(t *testing.T) {
	res := checkSource(t, `role Student

fn f(p: Principal<Student>, r: Report<Private>) -> Principal<Student>
{
  p
}
`)
	if len(res.Errors) != 0 {
		t.Fatalf("applied head errors = %v, want none", res.Errors)
	}
}

// TestChanErrorReserved pins that the Base error enum cannot be redeclared:
// a user enum reusing `ChanError` is the reserved-name diagnostic.
func TestChanErrorReserved(t *testing.T) {
	res := checkSource(t, `enum ChanError {
  closed
  full
  empty
}

fn f() -> Int
{
  0
}
`)
	errs := resultErrorsWithCode(res, belayerr.ECollision)
	if len(errs) == 0 {
		t.Fatalf("redeclared ChanError errors = %v, want E_COLLISION", res.Errors)
	}
}

// TestChanVerbsTypeEndToEnd pins the structural M27 typing: every verb gets its
// real type from the channel argument, and `new` takes its element from the
// annotation. There is no generic capability inference here; the channel's
// declared element type is the source of truth.
func TestChanVerbsTypeEndToEnd(t *testing.T) {
	res := checkSource(t, `fn main(channels: ChanCapability) -> Result<Int, ChanError>
{
  let ch: chan<Int> = channels.new(8)
  let a: Result<Unit, ChanError> = channels.send(ch, 1)
  let b: Result<Int, ChanError> = channels.recv(ch)
  let c: Result<Unit, ChanError> = channels.close(ch)
  channels.recv(ch)
}
`)
	if len(res.Errors) != 0 {
		t.Fatalf("channel verbs errors = %v, want none", res.Errors)
	}
}

// TestChanSendElementMismatch pins exact element typing: sending a String into
// an `chan<Int>` is E_TYPE, not an opaque capability call.
func TestChanSendElementMismatch(t *testing.T) {
	res := checkSource(t, `fn f(channels: ChanCapability, c: chan<Int>) -> Result<Unit, ChanError>
{
  channels.send(c, "x")
}
`)
	errs := resultErrorsWithCode(res, belayerr.EType)
	if len(errs) == 0 {
		t.Fatalf("send String into chan<Int> errors = %v, want E_TYPE", res.Errors)
	}
}

// TestChanTaintSink pins the M26 mechanism through the new substrate: a tainted
// value sent into a clean channel element is E_TAINT at the capability sink.
func TestChanTaintSink(t *testing.T) {
	res := checkSource(t, `fn f(channels: ChanCapability, c: chan<String>, t: Tainted<String>) -> Result<Unit, ChanError>
{
  channels.send(c, t)
}
`)
	errs := resultErrorsWithCode(res, belayerr.ETaint)
	if len(errs) != 1 {
		t.Fatalf("tainted send errors = %d, want exactly 1 E_TAINT: %v", len(errs), res.Errors)
	}
	if !hasHint(errs[0], "tainted value flows in the element sink of `chan<String>`") {
		t.Errorf("hints = %v, want the channel element sink named", errs[0].Hints)
	}
}

// TestChanTaintedElementHonest pins the opposite direction: `chan<Tainted<String>>`
// is an honest type. A tainted value may be sent, and recv returns the tainted
// wrapper (it does not silently launder to clean).
func TestChanTaintedElementHonest(t *testing.T) {
	res := checkSource(t, `fn f(channels: ChanCapability, c: chan<Tainted<String>>, t: Tainted<String>) -> Result<Tainted<String>, ChanError>
{
  let a: Result<Unit, ChanError> = channels.send(c, t)
  channels.recv(c)
}
`)
	if len(res.Errors) != 0 {
		t.Fatalf("chan<Tainted<String>> errors = %v, want none", res.Errors)
	}
}

// TestChanBareChannelNeedsAnnotation pins the deliberate v1 constraint: a
// `new` without an element annotation yields a bare `chan`, and using it in
// send/recv fails closed with the annotate repair. This is what keeps the
// element type (and therefore taint) from being erased by inference.
func TestChanBareChannelNeedsAnnotation(t *testing.T) {
	res := checkSource(t, `fn f(channels: ChanCapability) -> Result<Unit, ChanError>
{
  let c = channels.new(8)
  channels.send(c, 1)
}
`)
	errs := resultErrorsWithCode(res, belayerr.EType)
	if len(errs) == 0 {
		t.Fatalf("bare channel send errors = %v, want E_TYPE", res.Errors)
	}
	found := false
	for _, e := range errs {
		if hasHint(e, "annotate the channel: `let ch: chan<Int> = channels.new(8)`") {
			found = true
		}
	}
	if !found {
		t.Errorf("diagnostics = %v, want the annotate-the-channel repair", res.Errors)
	}
}

// TestChanCloseBareAllowed pins that close is a cleanup action, not a data
// path: a bare channel may be closed without naming its element type.
func TestChanCloseBareAllowed(t *testing.T) {
	res := checkSource(t, `fn f(channels: ChanCapability, c: chan) -> Result<Unit, ChanError>
{
  channels.close(c)
}
`)
	if len(res.Errors) != 0 {
		t.Fatalf("close on a bare channel errors = %v, want none", res.Errors)
	}
}

// TestChanNonChannelArg pins that a non-channel value is rejected at the verb,
// rather than treated as an opaque capability argument.
func TestChanNonChannelArg(t *testing.T) {
	res := checkSource(t, `fn f(channels: ChanCapability) -> Result<Unit, ChanError>
{
  channels.send(42, 1)
}
`)
	errs := resultErrorsWithCode(res, belayerr.EType)
	if len(errs) == 0 {
		t.Fatalf("send on Int errors = %v, want E_TYPE", res.Errors)
	}
}

// TestChanRoundtripLawProven pins the M27 channel law under the real proof
// gate. `chan_roundtrip` creates/sends/receives/returns a value under a
// positive-capacity precondition, and its `ensures result == x` is PROVEN.
//
// Honesty note (rule 11): the M27 proof fragment has no channel theory, so this
// proves the helper's VALUE contract, not "the received value equals the sent
// value" from channel semantics. Delivery (FIFO, full/empty/closed) is pinned
// by the interpreter tests; a channel-aware VC is deferred with real
// concurrency (M28). The fixture comment says the same thing.
func TestChanRoundtripLawProven(t *testing.T) {
	requireZ3(t)
	src, err := os.ReadFile(filepath.Join("..", "testdata", "chan_roundtrip.belay"))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	res := check.Prove(src, parse(t, string(src)), z3Solver(), check.ProofOptions{})
	if res.Proven != 1 || res.Violated != 0 || res.Unknown != 0 || res.Vacuous != 0 {
		t.Fatalf("counts = proven %d violated %d unknown %d vacuous %d; want 1/0/0/0\nclaims: %#v",
			res.Proven, res.Violated, res.Unknown, res.Vacuous, res.Claims)
	}
	c := claimByText(t, res, "ensures smt.eq(result, x)")
	if c.Verdict.Kind != check.VerdictProven {
		t.Fatalf("verdict = %s (%s), want PROVEN", c.Verdict.Kind, c.Verdict.Reason)
	}
}
