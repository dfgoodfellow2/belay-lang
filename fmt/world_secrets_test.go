package fmt

import "testing"

// SE-1 layer (a): the world secrets clause formats canonically — bracket and
// unsorted inputs normalize to sorted per-entry `secrets: "name"` lines with
// the declared kind hint preserved — and is a fixed point.
func TestWorldSecretsCanonical(t *testing.T) {
	src := `world local {
  capability FsCapability: FsRead
  secrets ["stripe_api_key", "session-key" as generated]
  secrets: "a_session_key" as provided
  secrets: "alpha"
}
`
	want := `world local {
  capability FsCapability: FsRead
  secrets: "a_session_key" as provided
  secrets: "alpha"
  secrets: "session-key" as generated
  secrets: "stripe_api_key"
}
`
	out, err := FormatSource("app.belay", []byte(src))
	if err != nil {
		t.Fatalf("format: %v", err)
	}
	if string(out) != want {
		t.Fatalf("format not canonical:\n--- got ---\n%s\n--- want ---\n%s", out, want)
	}
	again, err := FormatSource("app.belay", out)
	if err != nil {
		t.Fatalf("reformat: %v", err)
	}
	if string(again) != string(out) {
		t.Fatalf("format is not a fixed point:\n%s\n%s", out, again)
	}
}
