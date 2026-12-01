// Package telemetry is Belay's local measurement store (M44 / T10).
//
// The posture is ZERO EGRESS: this package imports nothing from `net`, and no
// code path in the tool uploads anything — not even behind an opt-in flag. The
// claim is the design statement:
//
//	the tool that checks everything sends nothing.
//
// What is recorded is deliberately narrow: event classes, outcome classes,
// integer counts, coarse durations, a random per-invocation run id, and a
// timestamp. Never paths, file content, credentials, or agent-authored text.
// The store is a local JSONL file at
//
//	$XDG_STATE_HOME/belay/telemetry.jsonl
//
// (default `~/.local/state/belay/telemetry.jsonl`), overridable with
// BELAY_TELEMETRY_PATH for tests. It is bounded at MaxBytes by dropping the
// oldest complete lines: the same "sealed cap plus oldest-dropped sweep" rule
// the gym applies to sessions, applied to ourselves.
//
// BELAY_TELEMETRY=off is the declared off knob (A2). It disables emission; the
// switch is documented and reported loudly at startup when set. There is no
// upload control because there is no upload code.
package telemetry

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	// MaxBytes is the sealed size cap for the local store. It is a maintainer
	// decision, not a tuning knob: at the cap the oldest complete lines are
	// dropped, so the file can never grow without a stated maximum. The value
	// is structurally pinned by telemetry_test.go.
	MaxBytes int64 = 5 << 20 // 5 MiB

	// EnvPath names the explicit store path. It exists for tests and for a
	// deployment that relocates its state directory; it is not an upload knob.
	EnvPath = "BELAY_TELEMETRY_PATH"

	// EnvSwitch is the declared off knob. The only recognized disabling value
	// is `off` (case-insensitive); any other non-empty value is reported
	// loudly and leaves emission on.
	EnvSwitch = "BELAY_TELEMETRY"

	// Event classes. These are counters and outcome classes only.
	ClassGate  = "gate"
	ClassRun   = "run"
	ClassServe = "serve"
)

// Outcome classes. Gate and run outcomes name exit classes; serve outcomes
// name response classes and bounded-map events. No outcome carries a message,
// path, or identity.
const (
	OutcomeOK      = "ok"      // exit 0
	OutcomeIO      = "io"      // exit 1: an I/O or compiler-probe failure
	OutcomeReject  = "reject"  // exit 2: a program error / gate refusal
	OutcomeUnknown = "unknown" // exit 3: the proof gate could not decide
	OutcomeStopped = "stopped" // exit 4: the program stopped at run time
	OutcomeFuel    = "fuel"    // exit 4 with E_FUEL: the step budget was spent
)

// Serve outcome classes. The numeric ones are the outward response statuses;
// the named ones are bounded-map and fault events counted per process.
const (
	ServeOK                   = "200"
	ServeBadRequest           = "400"
	ServeUnauthorized         = "401"
	ServeNotFound             = "404"
	ServePayloadTooLarge      = "413"
	ServeUnsupportedMediaType = "415"
	ServeInternal             = "500"
	ServeLoginBudgetTrip      = "login_budget_trip"
	ServeTokenEviction        = "token_eviction"
	ServeLoginEviction        = "login_client_eviction"
	ServeFrameRejection       = "frame_rejection"
	ServeClientFault          = "client_fault"
)

// Event is one local measurement record. The shape is the whole contract:
// when, which random run, which class, which outcome, how many, and (for a
// gate) a coarse duration. There is no field for a path, a message, a
// credential, or program text.
type Event struct {
	TS         string `json:"ts"`
	RunID      string `json:"run_id"`
	Event      string `json:"event"`
	Door       string `json:"door,omitempty"`
	Outcome    string `json:"outcome"`
	Count      int64  `json:"count,omitempty"`
	DurationMS int64  `json:"duration_ms,omitempty"`
}

// OutcomeForExit maps a CLI exit code to its outcome class. Exit 3 is the
// proof gate's "could not decide"; it is deliberately not a success.
func OutcomeForExit(code int) string {
	switch code {
	case 0:
		return OutcomeOK
	case 1:
		return OutcomeIO
	case 2:
		return OutcomeReject
	case 3:
		return OutcomeUnknown
	case 4:
		return OutcomeStopped
	default:
		return OutcomeStopped
	}
}

// NewRunID returns a random, per-invocation identifier. It is not a persistent
// identity: a new invocation gets a new value, and nothing links two runs.
func NewRunID() string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		// crypto/rand does not fail on supported platforms; keep the field
		// populated without inventing a persistent identifier.
		return fmt.Sprintf("t%x", time.Now().UnixNano())
	}
	return hex.EncodeToString(b[:])
}

// Enabled reports whether emission is on. The declared off knob is exact:
// BELAY_TELEMETRY=off (case-insensitive) disables emission. An unrecognized
// value is reported by OffNotice and leaves emission on.
func Enabled() bool {
	return !strings.EqualFold(strings.TrimSpace(os.Getenv(EnvSwitch)), "off")
}

// OffNotice returns the loud startup line for a set switch, or "" when the
// switch is unset. The off state is declared, not silent.
func OffNotice() string {
	value := strings.TrimSpace(os.Getenv(EnvSwitch))
	if value == "" {
		return ""
	}
	if strings.EqualFold(value, "off") {
		return "belay: telemetry: disabled by " + EnvSwitch + "=off — local counters are not written; this tool has no upload path and sends nothing"
	}
	return fmt.Sprintf("belay: telemetry: %s=%q is not a recognized value; emission stays on (write `off` to disable local measurement)", EnvSwitch, value)
}

// Path returns the resolved store path. BELAY_TELEMETRY_PATH wins; otherwise
// the file lives under XDG_STATE_HOME, or under ~/.local/state when that
// variable is unset. An empty result means no home directory could be found;
// emission then becomes a no-op rather than a failure.
func Path() string {
	if p := strings.TrimSpace(os.Getenv(EnvPath)); p != "" {
		return p
	}
	base := strings.TrimSpace(os.Getenv("XDG_STATE_HOME"))
	if base == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return ""
		}
		base = filepath.Join(home, ".local", "state")
	}
	return filepath.Join(base, "belay", "telemetry.jsonl")
}

// Emit appends one event. Emission is best-effort by design: telemetry must
// never change a command's behaviour or exit code, so callers ignore the
// error. A disabled switch, an unresolvable path, or an I/O failure is a
// no-op from the caller's perspective.
func Emit(e Event) error { return EmitAll([]Event{e}) }

// EmitAll appends a batch of events, trimming the oldest complete lines first
// when the write would cross MaxBytes. All events in the batch share the
// caller's run id (serve uses one per process).
func EmitAll(events []Event) error {
	if len(events) == 0 || !Enabled() {
		return nil
	}
	path := Path()
	if path == "" {
		return nil
	}

	now := time.Now().UTC().Format(time.RFC3339Nano)
	var buf strings.Builder
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	for i := range events {
		e := events[i]
		if e.TS == "" {
			e.TS = now
		}
		if e.RunID == "" {
			e.RunID = NewRunID()
		}
		if e.Count == 0 {
			e.Count = 1
		}
		if err := enc.Encode(e); err != nil {
			return err
		}
	}
	return appendBounded(path, []byte(buf.String()), MaxBytes)
}

// ReadEvents returns the local store's events in file order. A missing store
// is an empty history, not an error.
func ReadEvents(path string) ([]Event, error) {
	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	defer f.Close()

	var events []Event
	dec := json.NewDecoder(f)
	for {
		var e Event
		err := dec.Decode(&e)
		if err == io.EOF {
			break
		}
		if err != nil {
			// A partial trailing line can exist only if a writer died mid-line.
			// Stop at the readable prefix instead of failing the summary.
			break
		}
		events = append(events, e)
	}
	return events, nil
}

// appendBounded appends data to path, dropping the oldest complete lines when
// the result would exceed cap. The directory is created with owner-only
// permissions; the file is owner-readable and owner-writable.
func appendBounded(path string, data []byte, cap int64) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	if info, err := os.Stat(path); err == nil && info.Size()+int64(len(data)) > cap {
		if err := trimOldest(path, cap-int64(len(data))); err != nil {
			return err
		}
	} else if err != nil && !os.IsNotExist(err) {
		return err
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.Write(data)
	return err
}

// trimOldest keeps at most room bytes from the tail of path, starting at a
// complete-line boundary. A reader therefore never sees half an event, and
// the store's maximum size stays the sealed cap plus at most one event.
func trimOldest(path string, room int64) error {
	old, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	if room < 0 {
		room = 0
	}
	if int64(len(old)) <= room {
		return nil
	}
	start := int64(len(old)) - room
	if i := indexByte(old[start:], '\n'); i >= 0 {
		start += int64(i) + 1
	} else {
		// No complete line fits in the remaining room: drop everything. The
		// next append adds one bounded event.
		start = int64(len(old))
	}
	kept := old[start:]
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, kept, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// indexByte is bytes.IndexByte kept local so the import list stays minimal and
// auditable; the package deliberately has no net-adjacent dependency.
func indexByte(b []byte, c byte) int {
	for i := range b {
		if b[i] == c {
			return i
		}
	}
	return -1
}

// mu serialises writers inside this process. Cross-process appends are
// line-sized and bounded; a torn line at a crash boundary is skipped by
// ReadEvents rather than corrupting the history.
var mu sync.Mutex

// Write is Emit with in-process serialisation for callers that emit from more
// than one goroutine. serve aggregates counters and flushes once, so it uses
// EmitAll; this exists for the general contract.
func Write(e Event) error {
	mu.Lock()
	defer mu.Unlock()
	return Emit(e)
}
