package interp

import (
	"fmt"
	"strings"

	"github.com/belay-lang/belay/construct"
	"github.com/belay-lang/belay/syntax"
)

// RawLoopEvent is one gym-tier event: the bare variant name and its payload
// fields. Variant "Shutdown" (reserved, not app-visible) is the harness-only
// seam-close marker (IT-5 §3).
type RawLoopEvent struct {
	Variant string
	Fields  map[string]any
}

// RunloopInfo is the interpreter's view of one declared runloop.
type RunloopInfo struct {
	Name      string
	Inbox     string // inbox enum type text
	State     string // state type text
	Capacity  int
	Drain     int
	InitFn    string
	Arms      map[string]string // bare variant name -> handler fn name
	Decl      *syntax.RunloopDecl
	Line, Col int
}

// LoopEvent records one handled event for the outcome (per-event mint receipt,
// fuel used, ok/err) — the accounting the IT-5 note §11 requires.
type LoopEvent struct {
	Variant  string
	FuelUsed int
	OK       bool
}

// LoopOutcome is the result of running a loop over an event sequence.
type LoopOutcome struct {
	Events  []LoopEvent
	Drained int   // events drained during the bounded drain
	Settled int   // children settled at shutdown
	Err     error // drain_exceeded / internal — never silent
}

// buildRunloops lowers the construct's runloop declarations into the
// interpreter's view. The declaration is the one source: the type texts are the
// canonical renderings of the declared inbox/state types, the arm keys are the
// bare variant names (the dotted enum prefix is source spelling, not a runtime
// key), and the positions are the keyword's provenance.
func buildRunloops(cp *construct.Program) []*RunloopInfo {
	if cp == nil || len(cp.Runloops) == 0 {
		return nil
	}
	out := make([]*RunloopInfo, 0, len(cp.Runloops))
	for _, r := range cp.Runloops {
		if r == nil {
			continue
		}
		info := &RunloopInfo{
			Name: r.Name,
			Arms: make(map[string]string),
			Line: r.Line,
			Col:  r.Col,
		}
		if d := r.Decl; d != nil {
			info.Decl = d
			if d.Name != "" {
				info.Name = d.Name
			}
			info.Inbox = d.Inbox.String()
			info.State = d.State.String()
			info.Capacity = d.Capacity
			info.Drain = d.Drain
			if d.Init != nil {
				info.InitFn = d.Init.Name
			}
			for _, arm := range d.Arms {
				info.Arms[bareVariantName(arm.Variant)] = arm.Handler
			}
			if info.Line == 0 {
				info.Line, info.Col = d.Line, d.Col
			}
		}
		out = append(out, info)
	}
	return out
}

// bareVariantName strips the enum prefix from an arm's dotted source spelling:
// `OrderMsg.Placed` becomes `Placed`. A variant without a prefix is unchanged.
func bareVariantName(variant string) string {
	if i := strings.LastIndexByte(variant, '.'); i >= 0 {
		return variant[i+1:]
	}
	return variant
}

// RunLoop executes the loop over the event sequence (IT-5 §4: state(n) =
// fold(init, handle, events[0..n])). IMPLEMENTED IN THE NEXT INCREMENT —
// this stub validates shapes and returns an honest not-implemented error.
func (in *Interp) RunLoop(p *Program, rl *RunloopInfo, events []RawLoopEvent) (LoopOutcome, error) {
	out := LoopOutcome{}
	if rl == nil {
		return out, fmt.Errorf("runloop: nil loop info")
	}
	// FUEL RULING (ratified: "fuel per handler"): each handled event is an
	// independently bounded unit — the per-handler budget resets at handler
	// begin/end (option B); the run-wide counter is untouched for loops.
	// Implemented in the next increment.
	return out, fmt.Errorf("runloop %s: runtime not implemented yet (IT5-2b-ii)", rl.Name)
}
