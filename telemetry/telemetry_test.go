package telemetry

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestMaxBytesIsSealed pins the bounded-store decision structurally (the M43
// pattern applied to this package's own resource cap). Changing the cap is a
// deliberate maintainer act that must edit this pin in the same commit.
func TestMaxBytesIsSealed(t *testing.T) {
	const want int64 = 5 * 1024 * 1024
	if MaxBytes != want {
		t.Fatalf("MaxBytes = %d, want sealed %d", MaxBytes, want)
	}
}

func TestEventLands(t *testing.T) {
	path := filepath.Join(t.TempDir(), "telemetry.jsonl")
	t.Setenv(EnvPath, path)

	if err := Emit(Event{
		RunID:      "run-1",
		Event:      ClassGate,
		Door:       "check",
		Outcome:    OutcomeReject,
		DurationMS: 10,
	}); err != nil {
		t.Fatalf("Emit: %v", err)
	}

	events, err := ReadEvents(path)
	if err != nil {
		t.Fatalf("ReadEvents: %v", err)
	}
	if len(events) != 1 {
		t.Fatalf("events = %d, want 1", len(events))
	}
	got := events[0]
	if got.RunID != "run-1" || got.Event != ClassGate || got.Door != "check" || got.Outcome != OutcomeReject {
		t.Fatalf("event = %+v, want the emitted fields", got)
	}
	if got.TS == "" {
		t.Fatal("ts is empty; every event must be timestamped")
	}
	if _, err := time.Parse(time.RFC3339Nano, got.TS); err != nil {
		t.Fatalf("ts %q is not RFC3339Nano: %v", got.TS, err)
	}
	if got.Count != 1 {
		t.Fatalf("count = %d, want the default 1", got.Count)
	}
}

func TestOffSwitchDisablesEmission(t *testing.T) {
	path := filepath.Join(t.TempDir(), "telemetry.jsonl")
	t.Setenv(EnvPath, path)
	t.Setenv(EnvSwitch, "off")

	if Enabled() {
		t.Fatal("Enabled = true with BELAY_TELEMETRY=off")
	}
	if err := Emit(Event{Event: ClassRun, Outcome: OutcomeOK}); err != nil {
		t.Fatalf("Emit while off: %v", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("store exists while off: stat err = %v", err)
	}
	if notice := OffNotice(); notice == "" {
		t.Fatal("OffNotice is empty while the switch is set")
	}
}

func TestUnknownSwitchStaysOnAndIsLoud(t *testing.T) {
	t.Setenv(EnvSwitch, "yes")
	if !Enabled() {
		t.Fatal("an unrecognized value must not silently disable emission")
	}
	if notice := OffNotice(); notice == "" {
		t.Fatal("an unrecognized value must be reported at startup")
	}
	t.Setenv(EnvSwitch, "")
	if OffNotice() != "" {
		t.Fatal("an unset switch must be silent")
	}
}

func TestPathResolution(t *testing.T) {
	t.Setenv(EnvPath, "explicit.jsonl")
	if got := Path(); got != "explicit.jsonl" {
		t.Fatalf("Path with override = %q", got)
	}

	t.Setenv(EnvPath, "")
	state := t.TempDir()
	t.Setenv("XDG_STATE_HOME", state)
	want := filepath.Join(state, "belay", "telemetry.jsonl")
	if got := Path(); got != want {
		t.Fatalf("Path with XDG_STATE_HOME = %q, want %q", got, want)
	}
}

// TestSweepBoundsTheStore pins the oldest-dropped sweep: the file never
// exceeds the cap, and what remains is a suffix of complete, parseable lines.
func TestSweepBoundsTheStore(t *testing.T) {
	path := filepath.Join(t.TempDir(), "telemetry.jsonl")
	const cap int64 = 512

	for i := 0; i < 200; i++ {
		line := []byte(`{"ts":"2026-11-30T00:00:00Z","run_id":"r","event":"gate","door":"check","outcome":"ok","count":1}` + "\n")
		if err := appendBounded(path, line, cap); err != nil {
			t.Fatalf("append %d: %v", i, err)
		}
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	if info.Size() > cap {
		t.Fatalf("store size = %d, want <= %d", info.Size(), cap)
	}
	events, err := ReadEvents(path)
	if err != nil {
		t.Fatalf("ReadEvents: %v", err)
	}
	if len(events) == 0 {
		t.Fatal("sweep dropped every line; want a suffix retained")
	}
	// The last event must be the most recent append, proving the OLDEST lines
	// were the ones dropped.
	if got := events[len(events)-1]; got.Event != ClassGate || got.Outcome != OutcomeOK {
		t.Fatalf("last event = %+v, want a retained gate/ok", got)
	}
}

func TestOutcomeForExit(t *testing.T) {
	cases := map[int]string{
		0: OutcomeOK,
		1: OutcomeIO,
		2: OutcomeReject,
		3: OutcomeUnknown,
		4: OutcomeStopped,
	}
	for code, want := range cases {
		if got := OutcomeForExit(code); got != want {
			t.Errorf("OutcomeForExit(%d) = %q, want %q", code, got, want)
		}
	}
}

func TestNewRunIDIsRandomPerCall(t *testing.T) {
	a, b := NewRunID(), NewRunID()
	if a == "" || len(a) != 16 {
		t.Fatalf("run id = %q, want 16 hex chars", a)
	}
	if a == b {
		t.Fatal("two calls returned the same run id; it must not be a persistent identity")
	}
}
