package fmt

import "testing"

// NET-1 layer (a): the capability hosts clause formats canonically and is a
// fixed point (the canonical bytes parse back to the same bytes).
func TestCapabilityHostsCanonical(t *testing.T) {
	src := `module app exposing ()

capability NetCapability: Net hosts ["api.github.com", "api.example.com"]
`
	out, err := FormatSource("app.belay", []byte(src))
	if err != nil {
		t.Fatalf("format: %v", err)
	}
	if string(out) != src {
		t.Fatalf("format not canonical:\n--- got ---\n%s\n--- want ---\n%s", out, src)
	}
	again, err := FormatSource("app.belay", out)
	if err != nil {
		t.Fatalf("reformat: %v", err)
	}
	if string(again) != string(out) {
		t.Fatalf("format is not a fixed point:\n%s\n%s", out, again)
	}
}
