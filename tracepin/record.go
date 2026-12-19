// Package tracepin defines the committed replay record for a pinned runloop.
//
// The record is deliberately the same wire shape as the interpreter's gym
// trace (`{"variant":...,"fields":{...}}`) plus two additions: an event index
// and the state digest after that event. A terminal line carries the final
// state digest. Keeping the event lines trace-compatible means the two formats
// cannot drift into separate vocabularies: a record's event lines are what
// `run --events` already replays.
//
// The format is line-oriented JSONL so a regeneration diff is reviewable. Each
// line is one JSON object, fields are sorted by encoding/json, and a trailing
// newline is required. The format is pinned by a corpus fixture and by the
// generator's determinism test.
package tracepin

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
)

// StateDomain separates a state digest from any other use of the same bytes
// (a source digest, a file hash). Changing the digest is a deliberate format
// version change, exactly like construct's digest domain.
const StateDomain = "belay.pin.state.v1\x00"

// FormatVersion is the record format this toolchain writes and accepts. A
// record is versioned explicitly because Parse is deliberately strict (a hand
// edit must not pass); the header is the honest evolution path, not a
// loosening of the event shape.
const FormatVersion = 1

// Event is one committed event line: the trace event plus its index and the
// canonical state digest after the event.
type Event struct {
	Index   int            `json:"index"`
	Variant string         `json:"variant"`
	Fields  map[string]any `json:"fields,omitempty"`
	State   string         `json:"state"`
}

// Record is a parsed committed record: the event lines in order and the final
// state digest.
type Record struct {
	Events []Event
	Final  string
}

// StateDigest hashes a canonical rendered state. The caller renders through
// interp.Render (or the compiled tier's identical rendering), so the digest is
// stable across the interpreter and the emitted loop.
func StateDigest(rendered string) string {
	h := sha256.Sum256([]byte(StateDomain + rendered))
	return hex.EncodeToString(h[:])
}

// Encode renders a record deterministically: one event line per event, then
// the terminal final-digest line. encoding/json sorts map keys, so two runs
// over the same events produce byte-identical bytes.
func Encode(events []Event, final string) ([]byte, error) {
	var b bytes.Buffer
	b.WriteString(fmt.Sprintf("{\"v\":%d}", FormatVersion))
	b.WriteByte('\n')
	for _, ev := range events {
		if ev.Variant == "" {
			return nil, fmt.Errorf("record event %d has no constructor", ev.Index)
		}
		if err := validateDigest(ev.State); err != nil {
			return nil, fmt.Errorf("record event %d state: %w", ev.Index, err)
		}
		line, err := json.Marshal(ev)
		if err != nil {
			return nil, fmt.Errorf("record event %d: %w", ev.Index, err)
		}
		b.Write(line)
		b.WriteByte('\n')
	}
	if err := validateDigest(final); err != nil {
		return nil, fmt.Errorf("record final state: %w", err)
	}
	finalLine, err := json.Marshal(struct {
		Final string `json:"final"`
	}{Final: final})
	if err != nil {
		return nil, err
	}
	b.Write(finalLine)
	b.WriteByte('\n')
	return b.Bytes(), nil
}

// Parse decodes a committed record and enforces the format: contiguous event
// indices from zero, a constructor on every event, a 64-hex state digest on
// every event, exactly one terminal final digest, and no content after it.
// Blank lines are ignored, matching the gym trace reader.
func Parse(data []byte) (*Record, error) {
	var rec Record
	lines := strings.Split(string(data), "\n")
	seenFinal := false
	headerSeen := false
	for i, raw := range lines {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		if !headerSeen {
			var h struct {
				V *int `json:"v"`
			}
			if err := json.Unmarshal([]byte(line), &h); err != nil || h.V == nil {
				return nil, fmt.Errorf("line %d: missing version header: the record must begin with {\"v\":%d}; regenerate it with `belay pin --update`", i+1, FormatVersion)
			}
			var obj map[string]json.RawMessage
			if err := json.Unmarshal([]byte(line), &obj); err != nil || len(obj) != 1 {
				return nil, fmt.Errorf("line %d: the version header carries only `v`", i+1)
			}
			switch {
			case *h.V > FormatVersion:
				return nil, fmt.Errorf("line %d: record version %d is newer than this toolchain (belay) supports (record format version %d)", i+1, *h.V, FormatVersion)
			case *h.V < FormatVersion:
				return nil, fmt.Errorf("line %d: record version %d is older than this toolchain supports (%d); regenerate it with `belay pin --update`", i+1, *h.V, FormatVersion)
			}
			headerSeen = true
			continue
		}
		if seenFinal {
			return nil, fmt.Errorf("line %d: content after the final state digest", i+1)
		}
		var obj map[string]json.RawMessage
		if err := json.Unmarshal([]byte(line), &obj); err != nil {
			return nil, fmt.Errorf("line %d: %v", i+1, err)
		}
		if finalRaw, ok := obj["final"]; ok {
			if len(obj) != 1 {
				return nil, fmt.Errorf("line %d: the final line carries only `final`", i+1)
			}
			if err := json.Unmarshal(finalRaw, &rec.Final); err != nil {
				return nil, fmt.Errorf("line %d: final digest is not a string", i+1)
			}
			if err := validateDigest(rec.Final); err != nil {
				return nil, fmt.Errorf("line %d: final %w", i+1, err)
			}
			seenFinal = true
			continue
		}

		var ev Event
		// P9-TP-1: the event shape is closed. A hand-edited extra key must be
		// visible, not silently carried into a future consumer.
		for k := range obj {
			switch k {
			case "index", "variant", "fields", "state":
			default:
				return nil, fmt.Errorf("line %d: unknown event key %q", i+1, k)
			}
		}
		for _, required := range []string{"index", "variant", "state"} {
			if _, ok := obj[required]; !ok {
				return nil, fmt.Errorf("line %d: event is missing %q", i+1, required)
			}
		}
		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			return nil, fmt.Errorf("line %d: %v", i+1, err)
		}
		if ev.Variant == "" {
			return nil, fmt.Errorf("line %d: event has no `variant`", i+1)
		}
		if ev.Index != len(rec.Events) {
			return nil, fmt.Errorf("line %d: event index %d, want %d", i+1, ev.Index, len(rec.Events))
		}
		if err := validateDigest(ev.State); err != nil {
			return nil, fmt.Errorf("line %d: event state %w", i+1, err)
		}
		rec.Events = append(rec.Events, ev)
	}
	if !headerSeen {
		return nil, fmt.Errorf("missing version header: the record must begin with {\"v\":%d}; regenerate it with `belay pin --update`", FormatVersion)
	}
	if !seenFinal {
		return nil, fmt.Errorf("no final state digest line")
	}
	if len(rec.Events) == 0 {
		return nil, fmt.Errorf("record carries no events")
	}
	return &rec, nil
}

// Variants returns the distinct constructors the record exercises. It is the
// static input to the arm-coverage row.
func (r *Record) Variants() map[string]bool {
	out := make(map[string]bool, len(r.Events))
	if r == nil {
		return out
	}
	for _, ev := range r.Events {
		out[ev.Variant] = true
	}
	return out
}

// validateDigest accepts exactly the lowercase 64-hex sha256 shape the
// generator emits. A different spelling is a hand edit, not a digest.
func validateDigest(d string) error {
	if len(d) != 64 {
		return fmt.Errorf("digest is %d hex characters, want 64", len(d))
	}
	for _, c := range d {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return fmt.Errorf("digest is not lowercase hex")
		}
	}
	return nil
}
