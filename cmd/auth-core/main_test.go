package main

import (
	"encoding/json"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/belay-lang/belay/authcore"
)

// TestUnavailableCarriesReason pins M39: a configuration failure is still
// `unavailable` evidence (a value the caller handles), but it now carries WHY
// and writes why to stderr. The operator's next move is visible; the failure
// does not leak a secret.
func TestUnavailableCarriesReason(t *testing.T) {
	t.Setenv("BELAY_AUTH_USERS", "not a json array")
	old := os.Stderr
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stderr = w
	ev, derr := dispatch("login", map[string]json.RawMessage{})
	w.Close()
	os.Stderr = old
	if derr != nil {
		t.Fatalf("dispatch protocol error = %v, want evidence", derr)
	}
	if ev.Status != authcore.StatusUnavailable {
		t.Fatalf("status = %q, want unavailable", ev.Status)
	}
	if !strings.Contains(ev.Reason, "BELAY_AUTH_USERS") {
		t.Fatalf("reason = %q, want it to name BELAY_AUTH_USERS", ev.Reason)
	}
	stderr, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(stderr), "BELAY_AUTH_USERS") {
		t.Errorf("stderr = %q, want the configuration reason", stderr)
	}
}

// TestUnavailableMissingKey pins the second configuration failure: a missing
// session key is explained, not silently status-only.
func TestUnavailableMissingKey(t *testing.T) {
	t.Setenv("BELAY_AUTH_USERS", "")
	t.Setenv("BELAY_AUTH_KEY", "")
	ev, err := dispatch("validate", map[string]json.RawMessage{})
	if err != nil {
		t.Fatalf("dispatch = %v, want evidence", err)
	}
	if ev.Status != authcore.StatusUnavailable {
		t.Fatalf("status = %q, want unavailable", ev.Status)
	}
	if !strings.Contains(ev.Reason, "BELAY_AUTH_KEY") {
		t.Fatalf("reason = %q, want it to name BELAY_AUTH_KEY", ev.Reason)
	}
}
