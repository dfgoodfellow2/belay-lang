package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/belay-lang/belay/check"
	belayerr "github.com/belay-lang/belay/errors"
	"github.com/belay-lang/belay/interp"
	"github.com/belay-lang/belay/tracepin"
)

// runPin implements `belay pin --update`. It regenerates the committed replay
// record named by a runloop's `pin` clause and prints a short manifest. It is
// the ONLY writer of a record: `check`, `run`, and `build` verify or consume
// the committed bytes and never rewrite them. Keeping regeneration on its own
// verb makes the re-assert visible in review, instead of a run silently
// refreshing the expectation it is supposed to check.
//
// TP-1 generates the record only. The ensures evaluation that can fail a
// regeneration (`E_PIN_ENSURES`) lands with TP-2's replay machinery; the call
// site below is deliberately already in place.
func runPin(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("pin", flag.ContinueOnError)
	fs.SetOutput(stderr)
	update := fs.Bool("update", false, "regenerate the declared pin record (the only supported mode in TP-1)")
	eventsPath := fs.String("events", "", "first-generation trace: JSONL events replayed to build the record")
	fs.Usage = func() {
		fmt.Fprint(fs.Output(), "usage: belay pin --update [--events FILE] <source>  (- names stdin)\n")
	}
	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	if !*update {
		fmt.Fprint(stderr, "belay pin: only `--update` is supported; it regenerates the declared record\n")
		fmt.Fprint(stderr, "usage: belay pin --update [--events FILE] <source>  (- names stdin)\n")
		return 2
	}

	paths := fs.Args()
	if len(paths) == 0 {
		return noSource("pin", stderr)
	}
	sources, rerr := readSources(paths, stdin)
	if rerr != nil {
		fmt.Fprintf(stderr, "belay pin: %v\n", rerr)
		return 1
	}
	if len(sources) == 0 {
		fmt.Fprintln(stderr, "belay pin: no source")
		return 1
	}

	// GeneratingPin skips only the record presence/format/coverage rows: the
	// verb is about to write that record. Every other runloop row still runs,
	// and an `ensures` naming an undeclared law still refuses generation.
	project := check.LoadProjectWithOptions(sources, check.ProjectOptions{
		AuditAnchor:   sources[0].Name,
		GeneratingPin: true,
	})
	if errs := project.AllErrors(); len(errs) > 0 {
		writeDiagnostics(stderr, errs)
		return 2
	}

	prog, lerr := interp.LoadProgram(project.Program)
	if lerr != nil {
		writeDiagnostics(stderr, lerr)
		return 2
	}
	if len(prog.Runloops) != 1 {
		names := make([]string, len(prog.Runloops))
		for i, rl := range prog.Runloops {
			names[i] = "`" + rl.Name + "`"
		}
		writeDiagnostics(stderr, belayerr.Runtime(1, 1,
			"the program declares "+strconv.Itoa(len(prog.Runloops))+" runloops; a pin belongs to one loop",
			"declared runloops: "+strings.Join(names, ", "),
			"split them into separate programs; a record names one replay",
			"`belay pin` refuses rather than guess which loop a record belongs to"))
		return 2
	}
	rl := prog.Runloops[0]
	if rl.Decl == nil || rl.Decl.Pin == "" {
		writeDiagnostics(stderr, belayerr.RunloopUnpinned(rl.Line, rl.Col, rl.Name))
		return 2
	}
	recordPath, pathErr := pinRecordPathFor(sources[0].Name, rl.Decl.Pin)
	if pathErr != nil {
		writeDiagnostics(stderr, belayerr.PinMalformed(rl.Line, rl.Col, rl.Name, rl.Decl.Pin, pathErr.Error(),
			"the pin is a sidecar path beside the source, never an absolute or escaping path",
			"the verb refuses rather than Clean-collapsing an escape into a plausible path"))
		return 2
	}

	// First generation replays the supplied trace. Regeneration replays the
	// committed record's own events, so a handler edit that changes the fold
	// is what the regenerated digests will show (TP-2 compares them).
	var events []interp.RawLoopEvent
	if *eventsPath != "" {
		ev, eerr := readRunloopEvents(*eventsPath, rl)
		if eerr != nil {
			writeDiagnostics(stderr, eerr)
			return 2
		}
		events = ev
	} else {
		ev, eerr := readPinRecordEvents(recordPath, rl)
		if eerr != nil {
			writeDiagnostics(stderr, eerr)
			return 2
		}
		events = ev
	}

	in := interp.New(prog, interp.NewGym(1, io.Discard), interp.Options{})
	outcome, runErr := in.RunLoop(prog, rl, events)
	if runErr != nil {
		writeDiagnostics(stderr, runErr)
		return 4
	}

	// The app-visible events are the input order minus the reserved Shutdown
	// control marker. outcome.Events/States are aligned with that order.
	appEvents := make([]interp.RawLoopEvent, 0, len(events))
	for _, ev := range events {
		if ev.Variant == "Shutdown" {
			continue
		}
		appEvents = append(appEvents, ev)
	}
	if len(appEvents) != len(outcome.Events) || len(outcome.Events) != len(outcome.States) {
		writeDiagnostics(stderr, belayerr.Runtime(1, 1,
			"internal: pin replay accounting is not index-aligned",
			"events="+strconv.Itoa(len(appEvents))+
				" handled="+strconv.Itoa(len(outcome.Events))+
				" states="+strconv.Itoa(len(outcome.States)),
			"this is a compiler defect, not a program defect"))
		return 4
	}
	recordEvents := make([]tracepin.Event, len(appEvents))
	for i, ev := range appEvents {
		recordEvents[i] = tracepin.Event{
			Index:   i,
			Variant: ev.Variant,
			Fields:  ev.Fields,
			State:   tracepin.StateDigest(interp.Render(outcome.States[i])),
		}
	}
	final := tracepin.StateDigest(interp.Render(outcome.State))
	data, encErr := tracepin.Encode(recordEvents, final)
	if encErr != nil {
		fmt.Fprintf(stderr, "belay pin: encode record: %v\n", encErr)
		return 1
	}

	// TP-2: regeneration evaluates the ensures over the final replayed state
	// BEFORE writing. A violating regeneration fails with E_PIN_ENSURES and
	// leaves the committed record untouched.
	if eerr := pinEvaluateEnsures(rl, outcome.State); eerr != nil {
		writeDiagnostics(stderr, eerr)
		return 2
	}

	// The record is the only file this verb writes. It never edits source.
	if werr := os.MkdirAll(filepath.Dir(recordPath), 0o755); werr != nil && filepath.Dir(recordPath) != "." {
		fmt.Fprintf(stderr, "belay pin: create record directory: %v\n", werr)
		return 1
	}
	if werr := writeFile(recordPath, data); werr != nil {
		fmt.Fprintf(stderr, "belay pin: write record %s: %v\n", recordPath, werr)
		return 1
	}

	manifest := []string{
		"pin: " + rl.Name,
		"source: " + project.Program.Digest(),
		"record: " + recordPath,
		"events: " + strconv.Itoa(len(recordEvents)),
		"final: " + final,
	}
	for _, line := range manifest {
		if _, werr := fmt.Fprintln(stdout, line); werr != nil {
			fmt.Fprintf(stderr, "belay pin: write stdout: %v\n", werr)
			return 1
		}
	}
	return 0
}

// pinEvaluateEnsures evaluates the declared ensures law over the final
// replayed state before a regenerated record is written. The replay is
// concrete, so this is the same exact evaluator the run door uses; a false
// claim makes regeneration fail rather than commit a record for a state the law
// forbids.
func pinEvaluateEnsures(rl *interp.RunloopInfo, final interp.Value) *belayerr.Err {
	if rl == nil || rl.Decl == nil || rl.Decl.Ensures == "" {
		return nil
	}
	ok, reason := interp.EvaluateLawOnState(rl.EnsuresLaw, rl.State, final)
	if ok {
		return nil
	}
	return belayerr.PinEnsures(rl.Line, rl.Col, rl.Name, rl.Decl.Ensures, reason, interp.Render(final))
}

// pinRecordPathFor resolves a declared pin beside the source. The path is the
// same one the check row uses, so the verb and the door cannot disagree about
// which file is committed. P9-TP-y: it refuses an absolute or escaping spelling
// instead of Clean-collapsing it; the manifest must never hide an escape.
func pinRecordPathFor(sourceName, pin string) (string, error) {
	if filepath.IsAbs(pin) {
		return "", fmt.Errorf("`%s` is absolute; a pin is relative to the source", pin)
	}
	clean := filepath.Clean(pin)
	if clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("`%s` escapes the source directory", pin)
	}
	if sourceName == "" || sourceName == "<stdin>" {
		return clean, nil
	}
	return filepath.Join(filepath.Dir(sourceName), clean), nil
}

// readPinRecordEvents loads a committed record and returns its events as the
// interpreter's replay input. The terminal final-digest line is not an event;
// the record's event lines are already the gym trace shape.
func readPinRecordEvents(path string, rl *interp.RunloopInfo) ([]interp.RawLoopEvent, *belayerr.Err) {
	rec, rerr := readPinRecord(path)
	if rerr != nil {
		return nil, rerr
	}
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

// readPinRecord parses one committed record, distinguishing a missing file
// (pass --events for a first generation) from a corrupt one (regenerate it).
func readPinRecord(path string) (*tracepin.Record, *belayerr.Err) {
	data, err := os.ReadFile(path)
	if err != nil {
		hint := "pass `--events FILE` for the first generation"
		if os.IsNotExist(err) {
			return nil, belayerr.Runtime(1, 1,
				"cannot read pin record `"+path+"`: file does not exist",
				hint,
				"the record is generated by `belay pin --update --events <trace>`")
		}
		return nil, belayerr.Runtime(1, 1,
			"cannot read pin record `"+path+"`: "+err.Error(),
			"fix the file permissions, or pass `--events FILE` to regenerate")
	}
	rec, perr := tracepin.Parse(data)
	if perr != nil {
		return nil, belayerr.Runtime(1, 1,
			"pin record `"+path+"` is malformed: "+perr.Error(),
			"regenerate it with `belay pin --update --events <trace>`")
	}
	return rec, nil
}
