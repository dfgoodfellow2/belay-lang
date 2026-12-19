package syntax

import (
	"strings"
	"testing"
)

// SE-1 layer (a): the world `secrets: "name"` clause. Each entry declares one
// provisioned secret name, with an optional `as provided | as generated` kind
// hint (absent means the default provided hint).
func TestParseWorldSecrets(t *testing.T) {
	src := []byte(`world local {
  secrets: "stripe_api_key"
  secrets: "session-key" as generated
  capability FsCapability: FsRead
}
`)
	f, err := Parse("test.belay", src)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	w, ok := f.Decls[0].(*WorldDecl)
	if !ok {
		t.Fatalf("decl = %T, want *WorldDecl", f.Decls[0])
	}
	want := []SecretDecl{
		{Name: "stripe_api_key"},
		{Name: "session-key", Kind: "generated"},
	}
	if len(w.Secrets) != len(want) {
		t.Fatalf("secrets = %+v, want %+v", w.Secrets, want)
	}
	for i, d := range want {
		if w.Secrets[i] != d {
			t.Errorf("secrets[%d] = %+v, want %+v", i, w.Secrets[i], d)
		}
	}
}

// SE-1 layer (a): secret entries coexist with `capability` and `deployment`
// entries in the world body, in declaration order for each entry kind.
func TestParseWorldSecretsMixed(t *testing.T) {
	src := []byte(`world local {
  deployment: local
  secrets: "stripe_api_key"
  capability FsCapability: FsRead
  secrets: "session-key" as generated
  fs_root: "./data"
}
`)
	f, err := Parse("test.belay", src)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	w, ok := f.Decls[0].(*WorldDecl)
	if !ok {
		t.Fatalf("decl = %T, want *WorldDecl", f.Decls[0])
	}
	if w.Deployment != "local" || len(w.Capabilities) != 1 || len(w.FSRoots) != 1 {
		t.Fatalf("world = %+v, want its capability/fs_root/deployment entries intact", w)
	}
	want := []SecretDecl{
		{Name: "stripe_api_key"},
		{Name: "session-key", Kind: "generated"},
	}
	if len(w.Secrets) != len(want) {
		t.Fatalf("secrets = %+v, want %+v", w.Secrets, want)
	}
	for i, d := range want {
		if w.Secrets[i] != d {
			t.Errorf("secrets[%d] = %+v, want %+v", i, w.Secrets[i], d)
		}
	}
}

// SE-1 layer (a): the design note's bracketed list is accepted as an alias for
// the per-entry form and parses to the same SecretDecls.
func TestParseWorldSecretsBracketAlias(t *testing.T) {
	src := []byte(`world local {
  secrets ["stripe_api_key", "session-key" as generated]
  capability FsCapability: FsRead
}
`)
	f, err := Parse("test.belay", src)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	w, ok := f.Decls[0].(*WorldDecl)
	if !ok {
		t.Fatalf("decl = %T, want *WorldDecl", f.Decls[0])
	}
	want := []SecretDecl{
		{Name: "stripe_api_key"},
		{Name: "session-key", Kind: "generated"},
	}
	if len(w.Secrets) != len(want) {
		t.Fatalf("secrets = %+v, want %+v", w.Secrets, want)
	}
	for i, d := range want {
		if w.Secrets[i] != d {
			t.Errorf("secrets[%d] = %+v, want %+v", i, w.Secrets[i], d)
		}
	}
}

func TestParseWorldSecretsDiagnostics(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want string
	}{
		{"interpolation", `secrets: "${name}"`, "clean string literal"},
		{"dup per-entry", "secrets: \"stripe_api_key\"\n  secrets: \"stripe_api_key\"", "duplicate secret"},
		{"dup bracket", `secrets ["stripe_api_key", "stripe_api_key"]`, "duplicate secret"},
		{"dup across forms", "secrets [\"stripe_api_key\"]\n  secrets: \"stripe_api_key\"", "duplicate secret"},
		{"empty name", `secrets: ""`, "must not be empty"},
		{"empty list", `secrets []`, "empty secret list"},
		{"bad kind", `secrets: "stripe_api_key" as magic`, "unknown secret kind"},
		{"not a string", `secrets: stripe_api_key`, "expected a string literal name"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			src := "module app exposing ()\n\nworld local {\n  capability FsCapability: FsRead\n  " +
				tc.src + "\n}\n"
			_, err := Parse("app.belay", []byte(src))
			if err == nil {
				t.Fatalf("parse accepted %q, want a diagnostic mentioning %q", tc.src, tc.want)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %q, want it to mention %q", err.Error(), tc.want)
			}
		})
	}
}
