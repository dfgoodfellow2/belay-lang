package tracepin

import (
	"strings"
	"testing"
)

func TestParseRejectsUnknownEventKeys(t *testing.T) {
	state := StateDigest("x")
	good, err := Encode([]Event{{Index: 0, Variant: "Placed", State: state}}, state)
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	if _, err := Parse(good); err != nil {
		t.Fatalf("valid record: %v", err)
	}
	smuggled := strings.Replace(string(good), `"variant":"Placed"`, `"variant":"Placed","smuggled":1`, 1)
	if _, err := Parse([]byte(smuggled)); err == nil {
		t.Fatal("record with an unknown event key parsed, want a format refusal")
	}
	missing := strings.Replace(string(good), `"index":0,`, "", 1)
	if _, err := Parse([]byte(missing)); err == nil {
		t.Fatal("record without an event index parsed, want a format refusal")
	}
}

func TestParseRequiresVersionHeader(t *testing.T) {
	state := StateDigest("x")
	good, err := Encode([]Event{{Index: 0, Variant: "Placed", State: state}}, state)
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	if !strings.HasPrefix(string(good), `{"v":1}`+"\n") {
		t.Fatalf("record does not begin with the version header:\n%s", good)
	}
	headerless := strings.SplitN(string(good), "\n", 2)[1]
	if _, err := Parse([]byte(headerless)); err == nil {
		t.Fatal("headerless record parsed, want a format refusal")
	} else if !strings.Contains(err.Error(), "belay pin --update") {
		t.Fatalf("headerless refusal = %q, want the regeneration hint", err)
	}
	v2 := strings.Replace(string(good), `{"v":1}`, `{"v":2}`, 1)
	if _, err := Parse([]byte(v2)); err == nil {
		t.Fatal("v2 record parsed, want a forward-compatibility refusal")
	} else if !strings.Contains(err.Error(), "version 2 is newer") {
		t.Fatalf("v2 refusal = %q, want the version named", err)
	} else if !strings.Contains(err.Error(), "belay") {
		t.Fatalf("v2 refusal = %q, want the refusal to name the toolchain (belay)", err)
	} else if !strings.Contains(err.Error(), "record format version 1") {
		t.Fatalf("v2 refusal = %q, want the supported format version named", err)
	}
	// The refusal is a clean typed error, not a crash: an older-than-supported
	// version is refused the same way, naming the regeneration path.
	v0 := strings.Replace(string(good), `{"v":1}`, `{"v":0}`, 1)
	if _, err := Parse([]byte(v0)); err == nil {
		t.Fatal("v0 record parsed, want a format refusal")
	} else if !strings.Contains(err.Error(), "version 0 is older") || !strings.Contains(err.Error(), "belay pin --update") {
		t.Fatalf("v0 refusal = %q, want the version and the regeneration hint", err)
	}
}

// TestVersionOneRecordIsRead is the old-record reads pin: the current binary
// reads a version-1 record exactly as the toolchains that shipped the format
// wrote it. The bytes are hand-crafted literals, NOT produced by Encode, so a
// generator change cannot redefine what "the record format already shipped"
// means — Parse must accept the historical wire shape as it stands.
func TestVersionOneRecordIsRead(t *testing.T) {
	state := StateDigest("x")
	record := `{"v":1}` + "\n" +
		`{"index":0,"variant":"Placed","fields":{"n":1},"state":"` + state + `"}` + "\n" +
		`{"index":1,"variant":"Placed","state":"` + state + `"}` + "\n" +
		`{"final":"` + state + `"}` + "\n"
	rec, err := Parse([]byte(record))
	if err != nil {
		t.Fatalf("the version-1 record is refused by this toolchain: %v", err)
	}
	if len(rec.Events) != 2 {
		t.Fatalf("events = %d, want 2", len(rec.Events))
	}
	if rec.Events[0].Variant != "Placed" {
		t.Fatalf("event 0 variant = %q, want Placed", rec.Events[0].Variant)
	}
	// encoding/json decodes a JSON number into any as float64.
	if got, _ := rec.Events[0].Fields["n"].(float64); got != 1 {
		t.Fatalf("event 0 fields.n = %v, want 1", rec.Events[0].Fields["n"])
	}
	if rec.Final != state {
		t.Fatalf("final digest = %q, want %q", rec.Final, state)
	}
}

// R1: a record's event fields are opaque JSON, so an enum payload (the wire
// carries the variant NAME string) round-trips with NO format-version bump.
func TestRecordEnumPayloadRoundTrip(t *testing.T) {
	state := StateDigest("attendance")
	events := []Event{
		{Index: 0, Variant: "Judged", Fields: map[string]any{"code": "Late"}, State: state},
		{Index: 1, Variant: "Judged", Fields: map[string]any{"code": "Absent"}, State: state},
	}
	data, err := Encode(events, state)
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	if !strings.HasPrefix(string(data), `{"v":1}`) {
		t.Fatalf("version header changed: %q", strings.SplitN(string(data), "\n", 2)[0])
	}
	rec, err := Parse(data)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(rec.Events) != 2 {
		t.Fatalf("events = %d, want 2", len(rec.Events))
	}
	if got, _ := rec.Events[0].Fields["code"].(string); got != "Late" {
		t.Fatalf("event 0 code = %v, want the string Late", rec.Events[0].Fields["code"])
	}
	if got, _ := rec.Events[1].Fields["code"].(string); got != "Absent" {
		t.Fatalf("event 1 code = %v, want the string Absent", rec.Events[1].Fields["code"])
	}
}
