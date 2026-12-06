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

func TestParseCapabilityNetConfig(t *testing.T) {
	src := `module app exposing ()

capability HttpNet: Net hosts ["api.github.com"] max_response_bytes 1048576 connect_timeout_ms 2000 total_timeout_ms 8000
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
	if got == nil || got.MaxResponseBytes != 1048576 || got.ConnectTimeoutMS != 2000 || got.TotalTimeoutMS != 8000 {
		t.Fatalf("config = %+v, want 1048576/2000/8000", got)
	}
}

func TestParseCapabilityNetConfigDiagnostics(t *testing.T) {
	cases := []struct{ name, clause, want string }{
		{"partial", "max_response_bytes 1000", "partial net config"},
		{"zero", "max_response_bytes 0 connect_timeout_ms 2000 total_timeout_ms 8000", "positive integer"},
		{"dup", "max_response_bytes 1000 max_response_bytes 2000 connect_timeout_ms 2000 total_timeout_ms 8000", "duplicate"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			src := "module app exposing ()\n\ncapability HttpNet: Net hosts [\"a.b\"] " + tc.clause + "\n"
			_, err := Parse("app.belay", []byte(src))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("parse error = %v, want it to mention %q", err, tc.want)
			}
		})
	}
}

func TestParseCapabilityNetConfigCeiling(t *testing.T) {
	// F-H: a max_response_bytes above the ceiling is refused at parse.
	src := "module app exposing ()\n\ncapability HttpNet: Net hosts [\"a.b\"] max_response_bytes 2000000000 connect_timeout_ms 100 total_timeout_ms 200\n"
	_, err := Parse("app.belay", []byte(src))
	if err == nil || !strings.Contains(err.Error(), "ceiling") {
		t.Fatalf("parse error = %v, want the ceiling refusal", err)
	}
}
