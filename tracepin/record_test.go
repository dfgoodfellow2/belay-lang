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
