package main

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"reflect"

	belayerr "github.com/belay-lang/belay/errors"
	"github.com/belay-lang/belay/interp"
	"github.com/belay-lang/belay/tracepin"
)

// loadPinForRun resolves and parses the record a pinned loop commits. A run
// with a declared pin always verifies it; an absent record is a run-door
// refusal, not an empty replay.
func loadPinForRun(rl *interp.RunloopInfo, baseDir string) (string, *tracepin.Record, *belayerr.Err) {
	path := filepath.Join(baseDir, filepath.FromSlash(rl.Decl.Pin))
	rec, rerr := readPinRecord(path)
	if rerr != nil {
		return path, nil, rerr
	}
	return path, rec, nil
}

// pinEventsFromRecord turns a committed record into the interpreter's replay
// input. The terminal final-digest line is not an event.
func pinEventsFromRecord(rec *tracepin.Record, rl *interp.RunloopInfo, path string) ([]interp.RawLoopEvent, *belayerr.Err) {
	events := make([]interp.RawLoopEvent, 0, len(rec.Events))
	for _, ev := range rec.Events {
		if _, ok := rl.Arms[ev.Variant]; !ok {
			return nil, belayerr.Runtime(1, 1,
				"pin record `"+path+"` names `"+ev.Variant+"`, which is not a `"+rl.Name+"` arm",
				"the record no longer matches the loop's declared arms",
				"regenerate it with `belay pin --update --events <trace>`")
		}
		events = append(events, interp.RawLoopEvent{Variant: ev.Variant, Fields: ev.Fields})
	}
	return events, nil
}

// verifyPinReplay compares the replay against the committed record and returns
// the FIRST divergence, naming the event index, its arm, and the exact delta.
// The first-differing-event shape is deliberate: a human reviewing a pin needs
// to see the one transition that moved, not a whole-record diff. A count
// mismatch is reported at the first missing or extra index.
func verifyPinReplay(rl *interp.RunloopInfo, path string, rec *tracepin.Record, events []interp.RawLoopEvent, out interp.LoopOutcome) *belayerr.Err {
	app := appEvents(events)
	n := len(rec.Events)
	if len(app) > n {
		n = len(app)
	}
	for i := 0; i < n; i++ {
		if i >= len(rec.Events) {
			ev := app[i]
			return belayerr.ReplayDivergence(rl.Line, rl.Col, rl.Name, path, i, ev.Variant,
				"<no event in the record>", renderTraceEvent(ev))
		}
		if i >= len(app) {
			ev := rec.Events[i]
			return belayerr.ReplayDivergence(rl.Line, rl.Col, rl.Name, path, i, ev.Variant,
				renderRecordEvent(ev), "<no event in the replay>")
		}
		re := rec.Events[i]
		ae := app[i]
		if re.Variant != ae.Variant {
			return belayerr.ReplayDivergence(rl.Line, rl.Col, rl.Name, path, i, re.Variant,
				"variant "+re.Variant, "variant "+ae.Variant)
		}
		if !reflect.DeepEqual(re.Fields, ae.Fields) {
			return belayerr.ReplayDivergence(rl.Line, rl.Col, rl.Name, path, i, re.Variant,
				"fields "+renderFields(re.Fields), "fields "+renderFields(ae.Fields))
		}
		got := tracepin.StateDigest(interp.Render(out.States[i]))
		if re.State != got {
			return belayerr.ReplayDivergence(rl.Line, rl.Col, rl.Name, path, i, re.Variant,
				"state digest "+re.State, "state digest "+got)
		}
	}
	final := tracepin.StateDigest(interp.Render(out.State))
	if rec.Final != final {
		idx := len(rec.Events) - 1
		variant := ""
		if idx >= 0 {
			variant = rec.Events[idx].Variant
		}
		return belayerr.ReplayDivergence(rl.Line, rl.Col, rl.Name, path, idx, variant,
			"final digest "+rec.Final, "final digest "+final)
	}
	return nil
}

// verifyPinEnsures evaluates the declared law over the FINAL replayed state.
// This is the row that gives regeneration teeth: without it `belay pin
// --update` is mechanically always green, and the review convention is trust.
func verifyPinEnsures(rl *interp.RunloopInfo, out interp.LoopOutcome) *belayerr.Err {
	if rl == nil || rl.Decl == nil || rl.Decl.Ensures == "" {
		return nil
	}
	ok, reason := interp.EvaluateLawOnState(rl.EnsuresLaw, rl.State, out.State)
	if ok {
		return nil
	}
	return belayerr.PinEnsures(rl.Line, rl.Col, rl.Name, rl.Decl.Ensures, reason, interp.Render(out.State))
}

// appEvents drops the reserved Shutdown control marker; the record and the
// outcome are aligned with the application events only.
func appEvents(events []interp.RawLoopEvent) []interp.RawLoopEvent {
	out := make([]interp.RawLoopEvent, 0, len(events))
	for _, ev := range events {
		if ev.Variant == "Shutdown" {
			continue
		}
		out = append(out, ev)
	}
	return out
}

func renderTraceEvent(ev interp.RawLoopEvent) string {
	return ev.Variant + " " + renderFields(ev.Fields)
}

func renderRecordEvent(ev tracepin.Event) string {
	return ev.Variant + " " + renderFields(ev.Fields) + " " + ev.State
}

func renderFields(fields map[string]any) string {
	if len(fields) == 0 {
		return "{}"
	}
	data, err := json.Marshal(fields)
	if err != nil {
		return fmt.Sprintf("%v", fields)
	}
	return string(data)
}
