package main

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tel "github.com/belay-lang/belay/telemetry"
)

// readTel reads the local store and fails the test on an unreadable file.
func readTel(t *testing.T, path string) []tel.Event {
	t.Helper()
	events, err := tel.ReadEvents(path)
	if err != nil {
		t.Fatalf("ReadEvents(%s): %v", path, err)
	}
	return events
}

// telOutcome returns the summed count for one class/door/outcome triple.
func telOutcome(events []tel.Event, class, door, outcome string) int64 {
	var n int64
	for _, e := range events {
		if e.Event != class || e.Outcome != outcome || e.Door != door {
			continue
		}
		if e.Count == 0 {
			n++
			continue
		}
		n += e.Count
	}
	return n
}

// TestM44CheckEmitsGateEvent pins the check door: one gate event per
// invocation, the exit class as the outcome, no doors and no program text.
func TestM44CheckEmitsGateEvent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "telemetry.jsonl")
	t.Setenv(tel.EnvPath, path)

	code, _, stderr := runCLI(t, "", "check", fixture("laws.belay"))
	if code != 0 {
		t.Fatalf("check = %d, stderr %q", code, stderr)
	}
	events := readTel(t, path)
	if got := telOutcome(events, tel.ClassGate, "check", tel.OutcomeOK); got != 1 {
		t.Fatalf("gate check ok count = %d, want 1 (events %+v)", got, events)
	}
	for _, e := range events {
		if e.Event != tel.ClassGate || e.Door != "check" {
			t.Errorf("unexpected event %+v", e)
		}
		if len(e.RunID) != 16 {
			t.Errorf("run id %q is not a 16-char random id", e.RunID)
		}
		if e.TS == "" {
			t.Error("event has no timestamp")
		}
	}
}

// TestM44RejectClass pins that a refused program is recorded as `reject`
// (exit 2), not conflated with an I/O failure or a proof unknown.
func TestM44RejectClass(t *testing.T) {
	path := filepath.Join(t.TempDir(), "telemetry.jsonl")
	t.Setenv(tel.EnvPath, path)

	code, _, _ := runCLI(t, "", "check", fixture("holes.belay"))
	if code != 2 {
		t.Fatalf("check holes = %d, want 2", code)
	}
	events := readTel(t, path)
	if got := telOutcome(events, tel.ClassGate, "check", tel.OutcomeReject); got != 1 {
		t.Fatalf("gate check reject count = %d, want 1 (events %+v)", got, events)
	}
}

// TestM44OffSwitch pins the declared A2 knob through the real CLI: emission
// stops, the file is not created, and the startup line is loud.
func TestM44OffSwitch(t *testing.T) {
	path := filepath.Join(t.TempDir(), "telemetry.jsonl")
	t.Setenv(tel.EnvPath, path)
	t.Setenv(tel.EnvSwitch, "off")

	code, _, stderr := runCLI(t, "", "check", fixture("laws.belay"))
	if code != 0 {
		t.Fatalf("check = %d", code)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("store exists while off: err = %v", err)
	}
	if !strings.Contains(stderr, "disabled by BELAY_TELEMETRY=off") {
		t.Fatalf("stderr %q lacks the loud off line", stderr)
	}
}

// TestM44SweepBoundsThroughCLI pins the oldest-dropped sweep from the command
// surface: a store already above the sealed cap is trimmed on the next
// emission, and the newest event survives.
func TestM44SweepBoundsThroughCLI(t *testing.T) {
	path := filepath.Join(t.TempDir(), "telemetry.jsonl")
	t.Setenv(tel.EnvPath, path)

	line := []byte(`{"ts":"2026-11-30T00:00:00Z","run_id":"old","event":"gate","door":"check","outcome":"ok"}` + "\n")
	oversized := make([]byte, 0, tel.MaxBytes+int64(len(line))*4)
	for int64(len(oversized)) < tel.MaxBytes+int64(len(line))*2 {
		oversized = append(oversized, line...)
	}
	if err := os.WriteFile(path, oversized, 0o600); err != nil {
		t.Fatalf("prefill: %v", err)
	}

	code, _, _ := runCLI(t, "", "check", fixture("laws.belay"))
	if code != 0 {
		t.Fatalf("check = %d", code)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	if info.Size() > tel.MaxBytes {
		t.Fatalf("store size = %d, want <= sealed %d", info.Size(), tel.MaxBytes)
	}
	events := readTel(t, path)
	if len(events) == 0 {
		t.Fatal("sweep dropped every line")
	}
	last := events[len(events)-1]
	if last.Event != tel.ClassGate || last.Door != "check" || last.Outcome != tel.OutcomeOK || last.RunID == "old" {
		t.Fatalf("last event = %+v, want the fresh check/ok after the sweep", last)
	}
}

// TestM44SummaryShapes pins `belay telemetry` text and --json: counts by class
// and outcome, the last-run line, and an empty (never null) budget array.
func TestM44SummaryShapes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "telemetry.jsonl")
	t.Setenv(tel.EnvPath, path)

	if code, _, _ := runCLI(t, "", "check", fixture("laws.belay")); code != 0 {
		t.Fatalf("check ok = %d", code)
	}
	if code, _, _ := runCLI(t, "", "check", fixture("holes.belay")); code != 2 {
		t.Fatalf("check holes = %d, want 2", code)
	}

	code, out, stderr := runCLI(t, "", "telemetry")
	if code != 0 {
		t.Fatalf("telemetry = %d, stderr %q", code, stderr)
	}
	for _, want := range []string{"counts:", "gate", "check", "ok", "reject", "last run:"} {
		if !strings.Contains(out, want) {
			t.Errorf("text summary lacks %q:\n%s", want, out)
		}
	}

	code, js, stderr := runCLI(t, "", "telemetry", "--json")
	if code != 0 {
		t.Fatalf("telemetry --json = %d, stderr %q", code, stderr)
	}
	var sum telSummary
	if err := json.Unmarshal([]byte(js), &sum); err != nil {
		t.Fatalf("json summary: %v\n%s", err, js)
	}
	if sum.Path != path || sum.Events != 2 {
		t.Fatalf("summary path/events = %q/%d, want %q/2", sum.Path, sum.Events, path)
	}
	if sum.LastRun == nil || sum.LastRun.Event != tel.ClassGate || sum.LastRun.Outcome != tel.OutcomeReject {
		t.Fatalf("last run = %+v, want the reject event", sum.LastRun)
	}
	var sawOK, sawReject bool
	for _, c := range sum.Counts {
		if c.Event == tel.ClassGate && c.Door == "check" && c.Outcome == tel.OutcomeOK {
			sawOK = c.Count == 1
		}
		if c.Event == tel.ClassGate && c.Door == "check" && c.Outcome == tel.OutcomeReject {
			sawReject = c.Count == 1
		}
	}
	if !sawOK || !sawReject {
		t.Fatalf("counts = %+v, want gate/check ok and reject", sum.Counts)
	}
	if sum.Budget == nil {
		t.Fatal("budget is null; the JSON shape must always carry an array")
	}
	if len(sum.Budget) != 0 {
		t.Fatalf("budget = %+v, want empty for gate-only history", sum.Budget)
	}
}

// TestM44ServeClassesAndFlush pins serve's per-request outcome classes and the
// shutdown flush: requests increment in-memory counters, and one flush writes
// one event per outcome with the process run id.
func TestM44ServeClassesAndFlush(t *testing.T) {
	path := filepath.Join(t.TempDir(), "telemetry.jsonl")
	t.Setenv(tel.EnvPath, path)

	rt := newServeRuntime(t, "--listen")
	defer rt.gym.Close()
	base := startHandler(t, rt)
	client := jarClient(t)

	// 200: a seeded login.
	resp, body := login(t, client, base, "student@demo.belay", "demo-student")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("login = %d (body %q)", resp.StatusCode, body)
	}
	// 401: a wrong credential.
	bad, badBody := login(t, jarClient(t), base, "student@demo.belay", "wrong")
	if bad.StatusCode != http.StatusUnauthorized {
		t.Fatalf("denied login = %d (body %q)", bad.StatusCode, badBody)
	}
	// 404: an unknown route.
	notFound, err := client.Get(base + "/nope")
	if err != nil {
		t.Fatalf("GET /nope: %v", err)
	}
	_ = notFound.Body.Close()
	if notFound.StatusCode != http.StatusNotFound {
		t.Fatalf("unknown route = %d, want 404", notFound.StatusCode)
	}
	// 400: a client fault after authentication.
	badReq, err := client.Get(base + "/student/1/report?bogus=1")
	if err != nil {
		t.Fatalf("GET bad param: %v", err)
	}
	_ = badReq.Body.Close()
	if badReq.StatusCode != http.StatusBadRequest {
		t.Fatalf("bad param = %d, want 400", badReq.StatusCode)
	}

	rt.flushTelemetry()
	events := readTel(t, path)
	for _, outcome := range []string{tel.ServeOK, tel.ServeUnauthorized, tel.ServeNotFound, tel.ServeBadRequest} {
		if got := telOutcome(events, tel.ClassServe, "", outcome); got < 1 {
			t.Errorf("serve %s count = %d, want >= 1 (events %+v)", outcome, got, events)
		}
	}
	if got := telOutcome(events, tel.ClassServe, "", tel.ServeClientFault); got != 1 {
		t.Errorf("client_fault = %d, want 1", got)
	}
	for _, e := range events {
		if e.RunID != rt.telRunID {
			t.Errorf("event run id %q, want the process id %q", e.RunID, rt.telRunID)
		}
		if e.Event != tel.ClassServe || e.Count == 0 {
			t.Errorf("serve event %+v must carry a class and a count", e)
		}
	}
}
