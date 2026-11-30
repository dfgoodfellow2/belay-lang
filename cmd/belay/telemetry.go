package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"sort"
	"time"

	tel "github.com/belay-lang/belay/telemetry"
)

// coarseGateMillis rounds a measured duration down to 10 ms. Gate durations
// are a coarse signal (is a door slow?), never a timing fingerprint.
func coarseGateMillis(d time.Duration) int64 {
	return d.Milliseconds() / 10 * 10
}

// measuredGate times one gate invocation and records its exit class. It is
// the single call site for check, proof, test, and build: one event per
// invocation, no paths, no program text, no outcome detail beyond the class.
func measuredGate(door string, fn func() int) int {
	start := time.Now()
	code := fn()
	_ = tel.Emit(tel.Event{
		RunID:      tel.NewRunID(),
		Event:      tel.ClassGate,
		Door:       door,
		Outcome:    tel.OutcomeForExit(code),
		DurationMS: coarseGateMillis(time.Since(start)),
	})
	return code
}

// telCount is one row of the local summary: a class (and door, for gates) by
// outcome, with the summed count.
type telCount struct {
	Event   string `json:"event"`
	Door    string `json:"door,omitempty"`
	Outcome string `json:"outcome"`
	Count   int64  `json:"count"`
}

// telSummary is the machine-readable shape `belay telemetry --json` prints.
// It is derived only from the local store; producing it reads a file and
// writes stdout. Nothing is transmitted.
type telSummary struct {
	Path    string     `json:"path"`
	Events  int64      `json:"events"`
	Bytes   int64      `json:"bytes"`
	Counts  []telCount `json:"counts"`
	LastRun *tel.Event `json:"last_run,omitempty"`
	Budget  []telCount `json:"budget"`
}

// budgetOutcomes are the exhaustion and cap events the summary calls out
// separately: a spent fuel budget, a tripped login budget, a token or
// client-map eviction, or a rejected request frame.
func budgetOutcome(outcome string) bool {
	switch outcome {
	case tel.OutcomeFuel,
		tel.ServeLoginBudgetTrip,
		tel.ServeTokenEviction,
		tel.ServeLoginEviction,
		tel.ServeFrameRejection:
		return true
	}
	return false
}

// summarizeEvents folds the local event history into the summary shape.
// Counts are grouped by class, door, and outcome and sorted deterministically.
func summarizeEvents(path string, events []tel.Event, size int64) telSummary {
	groups := make(map[[3]string]int64)
	var total int64
	var budget []telCount
	for _, e := range events {
		n := e.Count
		if n == 0 {
			n = 1
		}
		total += n
		key := [3]string{e.Event, e.Door, e.Outcome}
		groups[key] += n
		if budgetOutcome(e.Outcome) {
			budget = append(budget, telCount{Event: e.Event, Door: e.Door, Outcome: e.Outcome, Count: n})
		}
	}
	counts := make([]telCount, 0, len(groups))
	for key, n := range groups {
		counts = append(counts, telCount{Event: key[0], Door: key[1], Outcome: key[2], Count: n})
	}
	sort.Slice(counts, func(i, j int) bool {
		if counts[i].Event != counts[j].Event {
			return counts[i].Event < counts[j].Event
		}
		if counts[i].Door != counts[j].Door {
			return counts[i].Door < counts[j].Door
		}
		return counts[i].Outcome < counts[j].Outcome
	})
	sort.Slice(budget, func(i, j int) bool {
		if budget[i].Event != budget[j].Event {
			return budget[i].Event < budget[j].Event
		}
		if budget[i].Outcome != budget[j].Outcome {
			return budget[i].Outcome < budget[j].Outcome
		}
		return budget[i].Door < budget[j].Door
	})
	// Collapse repeated budget rows produced by the per-event loop.
	budget = collapseCounts(budget)

	s := telSummary{Path: path, Events: total, Bytes: size, Counts: counts, Budget: budget}
	if len(events) > 0 {
		last := events[len(events)-1]
		s.LastRun = &last
	}
	if s.Counts == nil {
		s.Counts = []telCount{}
	}
	if s.Budget == nil {
		s.Budget = []telCount{}
	}
	return s
}

// collapseCounts merges adjacent equal (event, door, outcome) rows.
func collapseCounts(in []telCount) []telCount {
	if len(in) == 0 {
		return nil
	}
	out := make([]telCount, 0, len(in))
	for _, c := range in {
		if n := len(out); n > 0 {
			last := &out[n-1]
			if last.Event == c.Event && last.Door == c.Door && last.Outcome == c.Outcome {
				last.Count += c.Count
				continue
			}
		}
		out = append(out, c)
	}
	return out
}

// runTelemetry implements `belay telemetry`: a local summary of this machine's
// measured feedback. The command reads the store and writes stdout; it has no
// network path (D-T1: the tool that checks everything sends nothing).
func runTelemetry(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("telemetry", flag.ContinueOnError)
	fs.SetOutput(stderr)
	asJSON := fs.Bool("json", false, "print the summary as machine-readable JSON for agents")
	fs.Usage = func() {
		fmt.Fprint(fs.Output(), "usage: belay telemetry [--json]\n")
	}
	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	if fs.NArg() > 0 {
		fmt.Fprintln(stderr, "belay telemetry: takes no arguments")
		return 2
	}

	path := tel.Path()
	events, err := tel.ReadEvents(path)
	if err != nil {
		fmt.Fprintf(stderr, "belay telemetry: read %s: %v\n", path, err)
		return 1
	}
	var size int64
	if info, statErr := os.Stat(path); statErr == nil {
		size = info.Size()
	}
	s := summarizeEvents(path, events, size)

	if *asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetEscapeHTML(false)
		enc.SetIndent("", "  ")
		if err := enc.Encode(s); err != nil {
			fmt.Fprintf(stderr, "belay telemetry: write summary: %v\n", err)
			return 1
		}
		return 0
	}

	if s.Events == 0 {
		fmt.Fprintf(stdout, "telemetry: no events recorded yet (local store %s; local only, nothing is sent)\n", s.Path)
		return 0
	}
	fmt.Fprintf(stdout, "telemetry: %s — %d events, %d bytes; local only, the tool that checks everything sends nothing\n", s.Path, s.Events, s.Bytes)
	fmt.Fprintln(stdout, "counts:")
	for _, c := range s.Counts {
		door := c.Door
		if door == "" {
			door = "-"
		}
		fmt.Fprintf(stdout, "  %-6s %-8s %-20s %d\n", c.Event, door, c.Outcome, c.Count)
	}
	if len(s.Budget) > 0 {
		fmt.Fprintln(stdout, "budget/cap:")
		for _, c := range s.Budget {
			door := c.Door
			if door == "" {
				door = "-"
			}
			fmt.Fprintf(stdout, "  %-6s %-8s %-20s %d\n", c.Event, door, c.Outcome, c.Count)
		}
	}
	if s.LastRun != nil {
		e := s.LastRun
		door := e.Door
		if door == "" {
			door = "-"
		}
		fmt.Fprintf(stdout, "last run: %s %s/%s %s run=%s\n", e.TS, e.Event, door, e.Outcome, e.RunID)
	}
	return 0
}
