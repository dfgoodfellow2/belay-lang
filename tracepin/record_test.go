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
