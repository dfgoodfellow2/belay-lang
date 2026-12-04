package check_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/belay-lang/belay/check"
	belayerr "github.com/belay-lang/belay/errors"
)

// runloopArm names one preservation obligation: the arm's variant spelling and
// the handler the arm dispatches to. Tests derive the expected obligations from
// the arm set, never from a hard-coded count, so adding an arm to a fixture can
// never make a count assertion lie.
type runloopArm struct {
	variant string
	handler string
}

// runloopLawFixture is one runloop fixture and the arms the prover must report
// on. The invariant's state is the handler's threaded state parameter, which
// the adapter cannot reconstruct, so every obligation must stay honestly
// unproven — never a guessed green.
type runloopLawFixture struct {
	name  string
	path  string
	loop  string
	arms  []runloopArm
	state string
}

// TestRunloopLawsOpaqueState pins the three worked runloops (the Apsis spine,
// the order loop, the cadence loop). Their invariants name opaque state
// (a field of the threaded parameter, a method call, a record built from list
// operations), so the per-arm preservation adapter must record each obligation
// as UNPROVEN with the arm and handler named. The test does not assert a claim
// count: it requires exactly the arms the fixture declares, each unproven.
func TestRunloopLawsOpaqueState(t *testing.T) {
	fixtures := []runloopLawFixture{
		{
			name:  "apsis_spine",
			path:  filepath.Join("..", "testdata", "redteam", "apsis_spine", "src", "apsis_spine.belay"),
			loop:  "apsis_spine",
			state: "spine_consistent",
			arms: []runloopArm{
				{variant: "Judged", handler: "on_judged"},
				{variant: "Timer", handler: "on_timer"},
			},
		},
		{
			name:  "it5_order_loop",
			path:  filepath.Join("..", "testdata", "redteam", "it5_order_loop.belay"),
			loop:  "orders",
			state: "book_consistent",
			arms: []runloopArm{
				{variant: "Placed", handler: "on_placed"},
				{variant: "Paid", handler: "on_paid"},
				{variant: "Shipped", handler: "on_shipped"},
				{variant: "Cancelled", handler: "on_cancelled"},
			},
		},
		{
			name:  "it5_cadence_loop",
			path:  filepath.Join("..", "testdata", "redteam", "it5_cadence_loop.belay"),
			loop:  "review_desk",
			state: "desk_consistent",
			arms: []runloopArm{
				{variant: "GateFailed", handler: "note_failure"},
				{variant: "ReviewDue", handler: "queue_review"},
				{variant: "Timer", handler: "sweep_due"},
			},
		},
	}
	for _, fx := range fixtures {
		t.Run(fx.name, func(t *testing.T) {
			src, err := os.ReadFile(fx.path)
			if err != nil {
				t.Fatalf("read fixture: %v", err)
			}
			p := loadProject([]check.Source{{Name: fx.name + ".belay", Src: src}})
			if errs := p.AllErrors(); len(errs) != 0 {
				t.Fatalf("fixture must check green before the laws run: %v", errs)
			}
			claims := runloopClaims(p)
			if len(claims) == 0 {
				t.Fatalf("no runloop claims recorded for %s", fx.loop)
			}
			for _, arm := range fx.arms {
				claim := findRunloopArmClaim(claims, fx.loop, arm.variant, arm.handler)
				if claim == nil {
					t.Fatalf("no preservation obligation naming arm %s -> %s; claims: %#v",
						arm.variant, arm.handler, claimTexts(claims))
				}
				if claim.Status != check.ClaimUnproven {
					t.Errorf("arm %s -> %s: status = %s, want unproven (the state is opaque)",
						arm.variant, arm.handler, claim.Status)
				}
				if strings.TrimSpace(claim.Reason) == "" {
					t.Errorf("arm %s -> %s: unproven without a reason; opacity must be surfaced",
						arm.variant, arm.handler)
				}
				if !strings.Contains(claim.Claim, fx.state+"(new_state)") {
					t.Errorf("arm %s -> %s: claim = %q, want it to name %s(new_state)",
						arm.variant, arm.handler, claim.Claim, fx.state)
				}
			}
			// No arm obligation may be silently proven: an opaque reconstruction
			// is never green. This also catches a claim for an arm the fixture
			// did not declare, since that arm would not be in fx.arms.
			for _, claim := range claims {
				if claim.Status == check.ClaimProven && strings.Contains(claim.Claim, "arm ") {
					t.Errorf("opaque invariant reported proven: %q", claim.Claim)
				}
			}
		})
	}
}

// TestRunloopLawCounterexampleReconstruction pins the enforcing half of the
// adapter: a handler that literally reconstructs a state violating the
// invariant is refuted, and the E_COUNTEREXAMPLE names the failing arm and its
// handler. `OrderDesk(open: -1)` against `is_at_least(desk.open, 0)` is a
// concrete reconstruction the z3-free interval prover can decide.
func TestRunloopLawCounterexampleReconstruction(t *testing.T) {
	const src = `module orders exposing ()

enum OrderMsg {
  Placed(p: Int)
}

enum DeskError {
  Busy
}

type OrderDesk {
  open: Int
}

fn boot() -> OrderDesk
{
  OrderDesk(open: 0)
}

fn desk_open(d: OrderDesk) -> Bool
{
  is_at_least(d.open, 0)
}

fn on_placed(desk: OrderDesk, p: Int) -> Result<OrderDesk, DeskError>
{
  Result.ok(OrderDesk(open: -1))
}

runloop orders
  on inbox(OrderMsg)
  capacity 8
  drain at_most(16)
  state OrderDesk
  init boot()
  invariant desk_open
  pin "test.pin"
  with record: DbCapability
{
  when OrderMsg.Placed(p) -> on_placed(desk, p)
}
`
	p := loadProject([]check.Source{{Name: "orders.belay", Src: []byte(src)}})
	errs := errorsWithCode(p.AllErrors(), belayerr.ECounterexample)
	if len(errs) == 0 {
		t.Fatalf("E_COUNTEREXAMPLE = 0, want one for the violating reconstruction (all: %v)", p.AllErrors())
	}
	e := errs[0]
	joined := e.Msg + "\n" + strings.Join(e.Hints, "\n")
	for _, want := range []string{"desk_open(new_state)", "arm Placed", "on_placed"} {
		if !strings.Contains(joined, want) {
			t.Errorf("counterexample does not name %q:\n%s", want, joined)
		}
	}
}

// runloopClaims returns the project file's preservation claims. A runloop
// obligation's Claim text carries the `[runloop ...]` suffix that distinguishes
// it from an ordinary fn `ensures`.
func runloopClaims(p *check.Project) []check.ContractClaim {
	var out []check.ContractClaim
	for _, f := range p.Files {
		if f.Result == nil {
			continue
		}
		for _, c := range f.Result.Claims {
			if strings.Contains(c.Claim, "[runloop ") {
				out = append(out, c)
			}
		}
	}
	return out
}

// findRunloopArmClaim returns the claim for one arm, or nil. The claim text is
// the obligation's identity: `ensures <inv>(new_state) [runloop <loop> arm
// <Variant> -> <handler>]`.
func findRunloopArmClaim(claims []check.ContractClaim, loop, variant, handler string) *check.ContractClaim {
	needle := "[runloop " + loop + " arm " + variant + " -> " + handler + "]"
	for i := range claims {
		if strings.Contains(claims[i].Claim, needle) {
			return &claims[i]
		}
	}
	return nil
}

func claimTexts(claims []check.ContractClaim) []string {
	out := make([]string, len(claims))
	for i, c := range claims {
		out[i] = c.Claim
	}
	return out
}
