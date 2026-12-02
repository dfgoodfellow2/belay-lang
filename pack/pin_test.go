package pack

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	belayerr "github.com/belay-lang/belay/errors"
)

// TestParsePinsValid pins the consumer pin grammar: `pack <owner/ident>
// sha256:<64 hex>`, with the conventional `hash` keyword accepted too. Other
// directives are ignored, matching the audit file's line convention.
func TestParsePinsValid(t *testing.T) {
	a := digest('a')
	b := digest('b')
	data := []byte(`# consumer pack pins
trusted host.clean_attack hash abcdef
pack acme/auth ` + a + `
pack acme/http hash ` + b + `  # label: http
untrusted_note ignored
`)
	set, err := ParsePins(data)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if set.Len() != 2 {
		t.Fatalf("pins = %d, want 2", set.Len())
	}
	if got, ok := set.Lookup("acme/auth"); !ok || got != a {
		t.Fatalf("acme/auth = %q, %v; want %q", got, ok, a)
	}
	if got, ok := set.Lookup("acme/http"); !ok || got != b {
		t.Fatalf("acme/http = %q, %v; want %q", got, ok, b)
	}
	if _, ok := set.Lookup("acme/missing"); ok {
		t.Fatal("an absent name reported as pinned")
	}
	if set.LineOf("acme/auth") != 3 {
		t.Fatalf("LineOf(acme/auth) = %d, want 3", set.LineOf("acme/auth"))
	}

	entries := set.Entries()
	if len(entries) != 2 || entries[0].Name != "acme/auth" || entries[1].Name != "acme/http" {
		t.Fatalf("entries = %+v, want sorted by name", entries)
	}
	hashes := set.Hashes()
	if hashes["acme/auth"] != a || hashes["acme/http"] != b {
		t.Fatalf("hashes = %v", hashes)
	}
	hashes["acme/auth"] = "mutated"
	if got, _ := set.Lookup("acme/auth"); got != a {
		t.Fatal("Hashes returned the live map")
	}
}

// TestParsePinsMalformed pins the honest refusals: a bad name, a bad hash, a
// missing hash, and extra fields are all E_PACK_MANIFEST naming the line.
func TestParsePinsMalformed(t *testing.T) {
	cases := []struct {
		name string
		line string
		want string
	}{
		{"one_segment_name", "pack acme " + digest('a'), "two segments"},
		{"three_segment_name", "pack acme/auth/x " + digest('a'), "two segments"},
		{"short_hash", "pack acme/auth sha256:deadbeef", "64 lowercase hex"},
		{"uppercase_hash", "pack acme/auth " + strings.ToUpper(digest('a')), "64 lowercase hex"},
		{"missing_hash", "pack acme/auth", "pin line is"},
		{"extra_fields", "pack acme/auth " + digest('a') + " extra", "pin line is"},
		{"bad_keyword", "pack acme/auth md5 " + digest('a'), "pin line is"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ParsePins([]byte("trusted ok hash abc\n" + tc.line + "\n"))
			e := requireCode(t, err, belayerr.EPackManifest)
			if !strings.Contains(e.Msg, "pack pin") {
				t.Fatalf("message = %q, want a pack-pin refusal", e.Msg)
			}
			if !strings.Contains(strings.Join(e.Hints, "\n"), tc.want) {
				t.Fatalf("hints do not contain %q:\n%s", tc.want, e.Error())
			}
		})
	}
}

// TestParsePinsDuplicate pins R5's one-name-one-hash rule at parse time: two
// lines that disagree are E_PACK_DUPLICATE, and the second line never wins.
func TestParsePinsDuplicate(t *testing.T) {
	a := digest('a')
	b := digest('b')
	_, err := ParsePins([]byte("pack acme/auth " + a + "\npack acme/auth " + b + "\n"))
	e := requireCode(t, err, belayerr.EPackDuplicate)
	if !strings.Contains(e.Error(), "acme/auth") ||
		!strings.Contains(e.Error(), a) || !strings.Contains(e.Error(), b) {
		t.Fatalf("diagnostic does not name the pack and both hashes:\n%s", e.Error())
	}

	// The same pin twice is not a conflict; it is one pin.
	set, err := ParsePins([]byte("pack acme/auth " + a + "\npack acme/auth " + a + "\n"))
	if err != nil {
		t.Fatalf("identical duplicate refused: %v", err)
	}
	if set.Len() != 1 {
		t.Fatalf("pins = %d, want 1", set.Len())
	}
}

// TestLoadPins pins the file entry point: a missing `.belay-audit` is an empty
// pin set (every required pack then refuses as unpinned), and a present file is
// parsed through the same grammar.
func TestLoadPins(t *testing.T) {
	missing := t.TempDir()
	set, err := LoadPins(missing)
	if err != nil {
		t.Fatalf("missing file: %v", err)
	}
	if set.Len() != 0 {
		t.Fatalf("missing file pins = %d, want 0", set.Len())
	}

	dir := t.TempDir()
	hash := digest('c')
	path := filepath.Join(dir, TrustAuditFile)
	if err := os.WriteFile(path, []byte("pack acme/auth "+hash+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	set, err = LoadPins(dir)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if got, ok := set.Lookup("acme/auth"); !ok || got != hash {
		t.Fatalf("pin = %q, %v; want %q", got, ok, hash)
	}
	if set.Source != path {
		t.Fatalf("Source = %q, want %q", set.Source, path)
	}
}
