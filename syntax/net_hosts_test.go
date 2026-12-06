package syntax

import (
	"strings"
	"testing"
)

// NET-1 layer (a): the capability `hosts [...]` allow-list clause.
func TestParseCapabilityHosts(t *testing.T) {
	src := `module app exposing ()

capability NetCapability: Net hosts ["api.github.com", "api.example.com"]
`
	f, err := Parse("app.belay", []byte(src))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	var got *CapabilityDecl
	for _, d := range f.Decls {
		if c, ok := d.(*CapabilityDecl); ok {
			got = c
		}
	}
	if got == nil {
		t.Fatal("no capability declaration parsed")
	}
	if got.Name != "NetCapability" || len(got.Interfaces) != 1 || got.Interfaces[0] != "Net" {
		t.Fatalf("capability = %+v, want NetCapability: Net", got)
	}
	want := []string{"api.github.com", "api.example.com"}
	if len(got.Hosts) != len(want) || got.Hosts[0] != want[0] || got.Hosts[1] != want[1] {
		t.Fatalf("hosts = %v, want %v", got.Hosts, want)
	}
}

func TestParseCapabilityHostsDiagnostics(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want string
	}{
		{"empty", `capability NetCapability: Net hosts []`, "empty host allow-list"},
		{"dup", `capability NetCapability: Net hosts ["a.b", "a.b"]`, "duplicate host"},
		{"nonliteral", `capability NetCapability: Net hosts [h]`, "clean string literal"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Parse("app.belay", []byte("module app exposing ()\n\n"+tc.src+"\n"))
			if err == nil {
				t.Fatalf("parse accepted %q, want a diagnostic mentioning %q", tc.src, tc.want)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %q, want it to mention %q", err.Error(), tc.want)
			}
		})
	}
}
