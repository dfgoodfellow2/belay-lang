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
