package pack

import (
	"bytes"
	stdErrors "errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	belayerr "github.com/belay-lang/belay/errors"
)

func digest(fill byte) string {
	return ContentHashPrefix + strings.Repeat(string(fill), 64)
}

func sampleManifest() *Manifest {
	return &Manifest{
		Name:        "acme/auth",
		Version:     "v0.4.1",
		ContentHash: digest('a'),
		World:       "demo",
		Contents: []Content{
			{Kind: KindVerb, Name: "lawful_student_data_access", Hash: digest('b')},
			{Kind: KindFn, Name: "balance_of", Hash: digest('c')},
			{Kind: KindForeign, Name: "go.google_oauth", Hash: digest('d')},
		},
		Requires: []Requirement{
			{Name: "acme/http", ContentHash: digest('e'), Version: "v0.2.0"},
		},
	}
}

func requireCode(t *testing.T, err error, want belayerr.Code) *belayerr.Err {
	t.Helper()
	var e *belayerr.Err
	if !stdErrors.As(err, &e) {
		t.Fatalf("error %v is not a structured diagnostic", err)
	}
	if e.Code != want {
		t.Fatalf("code = %s, want %s (%s)", e.Code, want, e.Error())
	}
	return e
}

func writePackFile(t *testing.T, root, rel, content string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestManifestRoundTrip pins the canonical encoder/parser: the manifest
// re-encodes byte-identically, the contents listing is sorted by kind then
// name, and the wire form is the `pack/v1` TLV the author signs.
func TestManifestRoundTrip(t *testing.T) {
	m := sampleManifest()
	raw, err := m.Encode()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(raw, []byte(ManifestDomain+"\n")) {
		t.Fatalf("manifest does not start with %q:\n%s", ManifestDomain, raw)
	}
	parsed, err := ParseManifest(raw)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if parsed.Name != m.Name || parsed.Version != m.Version ||
		parsed.ContentHash != m.ContentHash || parsed.World != m.World {
		t.Fatalf("scalar fields changed: %+v", parsed)
	}
	if len(parsed.Contents) != 3 {
		t.Fatalf("contents = %d, want 3", len(parsed.Contents))
	}
	wantKinds := []string{KindFn, KindForeign, KindVerb}
	for i, want := range wantKinds {
		if parsed.Contents[i].Kind != want {
			t.Fatalf("contents[%d].Kind = %q, want %q (sorted by kind)", i, parsed.Contents[i].Kind, want)
		}
	}
	if len(parsed.Requires) != 1 || parsed.Requires[0].Name != "acme/http" ||
		parsed.Requires[0].ContentHash != digest('e') || parsed.Requires[0].Version != "v0.2.0" {
		t.Fatalf("requires = %+v", parsed.Requires)
	}
	again, err := parsed.CanonicalBytes()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(again, raw) {
		t.Fatalf("canonical bytes changed:\n%s\nwant:\n%s", again, raw)
	}

	// A leaf pack is valid with no contents and no requires.
	leaf := &Manifest{
		Name:        "acme/leaf",
		Version:     "v1.0.0",
		ContentHash: digest('f'),
		World:       "demo",
	}
	leafRaw, err := leaf.Encode()
	if err != nil {
		t.Fatalf("leaf encode: %v", err)
	}
	if _, err := ParseManifest(leafRaw); err != nil {
		t.Fatalf("leaf parse: %v", err)
	}
}

// TestManifestTwoSegmentName pins R7: a pack name is exactly `owner/ident`.
// Every refusal names the field and the offending value.
func TestManifestTwoSegmentName(t *testing.T) {
	bad := []string{
		"acme",
		"acme/auth/extra",
		"acme/",
		"/auth",
		"Acme/auth",
		"acme/au:th",
		"acme/auth/",
		"acme//auth",
	}
	for _, name := range bad {
		t.Run(name, func(t *testing.T) {
			m := sampleManifest()
			m.Name = name
			_, err := m.Encode()
			e := requireCode(t, err, belayerr.EPackManifest)
			if !strings.Contains(e.Msg, "`name`") {
				t.Fatalf("message %q does not name the field", e.Msg)
			}
			if !strings.Contains(e.Error(), strconv.Quote(name)) {
				t.Fatalf("diagnostic does not carry the offending value %q:\n%s", name, e.Error())
			}
		})
	}

	// The empty name is refused with an explicit "required" message.
	m := sampleManifest()
	m.Name = ""
	_, err := m.Encode()
	e := requireCode(t, err, belayerr.EPackManifest)
	if !strings.Contains(e.Msg, "`name`") || !strings.Contains(e.Msg, "required") {
		t.Fatalf("empty name diagnostic = %q", e.Msg)
	}

	for _, name := range []string{"acme/auth", "a/b2", "acme_1/auth-2"} {
		m := sampleManifest()
		m.Name = name
		if _, err := m.Encode(); err != nil {
			t.Fatalf("valid name %q refused: %v", name, err)
		}
	}
}

// TestContentHashStability pins the trust unit (§3.1): the hash is over the
// sorted `(name, exact bytes)` set plus the selected world, so file order does
// not matter and any changed byte (or name, or world) does.
func TestContentHashStability(t *testing.T) {
	a := File{Name: "src/a.belay", Bytes: []byte("module a exposing ()\n")}
	b := File{Name: "src/b.belay", Bytes: []byte("module b exposing ()\n")}

	one := ContentHash([]File{a, b}, "demo")
	two := ContentHash([]File{b, a}, "demo")
	same := ContentHash([]File{a, b}, "demo")
	if one != two || one != same {
		t.Fatalf("same file set hashed differently: %q %q %q", one, two, same)
	}
	if !strings.HasPrefix(one, ContentHashPrefix) || len(one) != len(ContentHashPrefix)+64 {
		t.Fatalf("hash = %q, want sha256:<64 hex>", one)
	}

	changed := File{Name: "src/b.belay", Bytes: []byte("module b exposing (x)\n")}
	if got := ContentHash([]File{a, changed}, "demo"); got == one {
		t.Fatalf("a changed byte kept the hash %q", one)
	}
	renamed := File{Name: "src/c.belay", Bytes: b.Bytes}
	if got := ContentHash([]File{a, renamed}, "demo"); got == one {
		t.Fatalf("a changed file name kept the hash %q", one)
	}
	if got := ContentHash([]File{a, b}, "local"); got == one {
		t.Fatalf("a changed world kept the hash %q", one)
	}
}

// TestTrustFileRefusal pins R2: any `.belay-policy` or `.belay-audit` at any
// depth makes the pack a hostile artifact, and the diagnostic names the file.
func TestTrustFileRefusal(t *testing.T) {
	t.Run("clean", func(t *testing.T) {
		root := t.TempDir()
		writePackFile(t, root, "src/main.belay", "module main exposing ()\n")
		writePackFile(t, root, "belay-audit.txt", "not a trust file\n")
		if err := ScanTrustFiles(root); err != nil {
			t.Fatalf("clean tree refused: %v", err)
		}
	})

	for _, rel := range []string{
		".belay-audit",
		".belay-policy",
		"vendor/.belay-policy",
		"a/b/c/.belay-audit",
	} {
		t.Run(rel, func(t *testing.T) {
			root := t.TempDir()
			writePackFile(t, root, rel, "grant --fs-real\n")
			err := ScanTrustFiles(root)
			e := requireCode(t, err, belayerr.EPackTrustFile)
			if !strings.Contains(e.Error(), filepath.ToSlash(rel)) {
				t.Fatalf("diagnostic does not name %q:\n%s", rel, e.Error())
			}
			if !strings.Contains(e.Msg, "trust file") {
				t.Fatalf("message = %q", e.Msg)
			}
		})
	}
}

// TestLoadDirRefusesTrustFile pins that the directory entry point refuses a
// nested trust file before it parses or hashes anything.
func TestLoadDirRefusesTrustFile(t *testing.T) {
	root := t.TempDir()
	writePackFile(t, root, "src/a.belay", "module a exposing ()\n")
	writePackFile(t, root, "nested/.belay-policy", "grant --fs-real\n")
	m := &Manifest{Name: "acme/auth", Version: "v0.4.1", ContentHash: digest('a'), World: "demo"}
	raw, err := m.Encode()
	if err != nil {
		t.Fatal(err)
	}
	writePackFile(t, root, ManifestFile, string(raw))

	_, _, err = LoadDir(root)
	e := requireCode(t, err, belayerr.EPackTrustFile)
	if !strings.Contains(e.Error(), "nested/.belay-policy") {
		t.Fatalf("diagnostic does not name the nested trust file:\n%s", e.Error())
	}
}

// TestUnsignedSeam pins the PK-1 signature seam: the canonical bytes are the
// signing input, an unsigned manifest is E_PACK_UNSIGNED, and a present
// signature without a verifier is an honest PK-5 refusal. No crypto is
// invented here.
func TestUnsignedSeam(t *testing.T) {
	m := sampleManifest()

	err := m.VerifySignature(nil, "")
	e := requireCode(t, err, belayerr.EPackUnsigned)
	if !strings.Contains(e.Msg, m.Name) || !strings.Contains(e.Msg, "not signed") {
		t.Fatalf("unsigned diagnostic = %q", e.Msg)
	}

	err = m.VerifySignature(nil, "author-signature")
	e = requireCode(t, err, belayerr.EPackManifest)
	if !strings.Contains(e.Error(), "PK-5") {
		t.Fatalf("unverified signature diagnostic does not name the PK-5 seam:\n%s", e.Error())
	}

	rec := &recordingVerifier{}
	if err := m.VerifySignature(rec, "author-signature"); err != nil {
		t.Fatalf("verifier seam: %v", err)
	}
	want, err := m.CanonicalBytes()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(rec.canonical, want) {
		t.Fatalf("verifier saw different canonical bytes:\n%s\nwant:\n%s", rec.canonical, want)
	}
	if rec.signature != "author-signature" {
		t.Fatalf("verifier saw signature %q", rec.signature)
	}
}

type recordingVerifier struct {
	canonical []byte
	signature string
}

func (r *recordingVerifier) Verify(canonical []byte, signature string) error {
	r.canonical = append([]byte(nil), canonical...)
	r.signature = signature
	return nil
}

// TestRequiresValidation pins R5's node type: dependencies are `(name,
// content_hash)` only; a version label may travel beside them but is not a key.
func TestRequiresValidation(t *testing.T) {
	cases := []struct {
		name     string
		requires []Requirement
		wantMsg  string
	}{
		{
			name:     "bad_dep_name",
			requires: []Requirement{{Name: "acme", ContentHash: digest('e')}},
			wantMsg:  "`requires.name`",
		},
		{
			name:     "bad_dep_hash",
			requires: []Requirement{{Name: "acme/http", ContentHash: "deadbeef"}},
			wantMsg:  "`requires.content_hash`",
		},
		{
			name: "duplicate_dep_name",
			requires: []Requirement{
				{Name: "acme/http", ContentHash: digest('e')},
				{Name: "acme/http", ContentHash: digest('f')},
			},
			wantMsg: "more than once",
		},
		{
			name:     "self_requirement",
			requires: []Requirement{{Name: "acme/auth", ContentHash: digest('e')}},
			wantMsg:  "cannot require itself",
		},
		{
			name:     "bad_dep_version",
			requires: []Requirement{{Name: "acme/http", ContentHash: digest('e'), Version: "0.2.0"}},
			wantMsg:  "`requires.version`",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := sampleManifest()
			m.Requires = tc.requires
			_, err := m.Encode()
			e := requireCode(t, err, belayerr.EPackManifest)
			if !strings.Contains(e.Error(), tc.wantMsg) {
				t.Fatalf("diagnostic %q does not contain %q", e.Error(), tc.wantMsg)
			}
		})
	}

	// A requirement resolves by name and hash; the version label is optional
	// and non-key.
	m := sampleManifest()
	m.Requires = []Requirement{{Name: "acme/http", ContentHash: digest('e')}}
	raw, err := m.Encode()
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := ParseManifest(raw)
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Requires[0].Name != "acme/http" || parsed.Requires[0].ContentHash != digest('e') {
		t.Fatalf("requires = %+v", parsed.Requires)
	}
}

// TestManifestFieldValidation pins the honest field-level refusals for the
// remaining manifest fields.
func TestManifestFieldValidation(t *testing.T) {
	cases := []struct {
		name    string
		mutate  func(*Manifest)
		wantSub string
	}{
		{"bad_version", func(m *Manifest) { m.Version = "0.4.1" }, "`version`"},
		{"bad_content_hash", func(m *Manifest) { m.ContentHash = "sha256:abc" }, "`content_hash`"},
		{"bad_world", func(m *Manifest) { m.World = "Demo World" }, "`world`"},
		{"unknown_kind", func(m *Manifest) { m.Contents = []Content{{Kind: "binary", Name: "x", Hash: digest('b')}} }, "`contents.kind`"},
		{"bad_item_name", func(m *Manifest) { m.Contents = []Content{{Kind: KindFn, Name: "a:b", Hash: digest('b')}} }, "`contents.name`"},
		{"bad_item_hash", func(m *Manifest) { m.Contents = []Content{{Kind: KindFn, Name: "a", Hash: "sha256:zz"}} }, "`contents.hash`"},
		{"duplicate_item", func(m *Manifest) {
			m.Contents = []Content{
				{Kind: KindFn, Name: "a", Hash: digest('b')},
				{Kind: KindFn, Name: "a", Hash: digest('c')},
			}
		}, "more than once"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := sampleManifest()
			tc.mutate(m)
			_, err := m.Encode()
			e := requireCode(t, err, belayerr.EPackManifest)
			if !strings.Contains(e.Error(), tc.wantSub) {
				t.Fatalf("diagnostic %q does not contain %q", e.Error(), tc.wantSub)
			}
		})
	}
}

// TestParseRefusesNonCanonical pins the no-lenient-parse rule: an unordered
// contents listing is refused even though every entry is individually valid.
func TestParseRefusesNonCanonical(t *testing.T) {
	raw, err := encodeTLV(ManifestDomain, []field{
		{"name", "acme/auth"},
		{"version", "v0.4.1"},
		{"content_hash", digest('a')},
		{"world", "demo"},
		{"contents", "verb:z:" + digest('b') + ";" + "fn:a:" + digest('c')},
		{"requires", ""},
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = ParseManifest(raw)
	e := requireCode(t, err, belayerr.EPackManifest)
	if !strings.Contains(e.Error(), "canonically") {
		t.Fatalf("diagnostic = %q", e.Error())
	}

	badHeader := append([]byte("pack/v2\n"), raw[len(ManifestDomain)+1:]...)
	_, err = ParseManifest(badHeader)
	requireCode(t, err, belayerr.EPackManifest)

	_, err = ParseManifest(append(append([]byte(nil), raw...), []byte("extra")...))
	requireCode(t, err, belayerr.EPackManifest)
}

// TestLoadDir pins the directory entry point: the manifest is parsed, the
// manifest file is excluded from the content hash inputs, and the returned
// files are sorted and hash to the manifest's declared content hash.
func TestLoadDir(t *testing.T) {
	root := t.TempDir()
	writePackFile(t, root, "src/a.belay", "module a exposing ()\n")
	writePackFile(t, root, "src/b.belay", "module b exposing (n)\n")

	files := []File{
		{Name: "src/a.belay", Bytes: []byte("module a exposing ()\n")},
		{Name: "src/b.belay", Bytes: []byte("module b exposing (n)\n")},
	}
	m := &Manifest{
		Name:        "acme/auth",
		Version:     "v0.4.1",
		ContentHash: ContentHash(files, "demo"),
		World:       "demo",
		Contents: []Content{
			{Kind: KindFn, Name: "a", Hash: digest('b')},
		},
	}
	raw, err := m.Encode()
	if err != nil {
		t.Fatal(err)
	}
	writePackFile(t, root, ManifestFile, string(raw))

	parsed, gotFiles, err := LoadDir(root)
	if err != nil {
		t.Fatalf("LoadDir: %v", err)
	}
	if parsed.Name != m.Name || parsed.ContentHash != m.ContentHash {
		t.Fatalf("parsed = %+v", parsed)
	}
	if len(gotFiles) != 2 || gotFiles[0].Name != "src/a.belay" || gotFiles[1].Name != "src/b.belay" {
		t.Fatalf("files = %+v", gotFiles)
	}
	if got := ContentHash(gotFiles, parsed.World); got != parsed.ContentHash {
		t.Fatalf("recomputed content hash = %q, want %q", got, parsed.ContentHash)
	}
	for _, f := range gotFiles {
		if f.Name == ManifestFile {
			t.Fatal("manifest file was included in the content hash inputs")
		}
	}
}

// TestScanTrustFilesRefusesSymlinkRoot pins P8-S1-2: a pack root that is a
// symlink is refused rather than walked. filepath.WalkDir does not descend a
// symlinked root, so admitting one would silently hash an empty file set.
func TestScanTrustFilesRefusesSymlinkRoot(t *testing.T) {
	real := t.TempDir()
	writePackFile(t, real, "src/a.belay", "module a exposing ()\n")
	link := filepath.Join(t.TempDir(), "linked-pack")
	if err := os.Symlink(real, link); err != nil {
		t.Skipf("symlinks unsupported here: %v", err)
	}

	err := ScanTrustFiles(link)
	e := requireCode(t, err, belayerr.EPackManifest)
	if !strings.Contains(e.Error(), "symlink") {
		t.Fatalf("diagnostic does not say symlink:\n%s", e.Error())
	}
}

// TestLoadDirRefusesSymlinkRoot pins the same refusal through the directory
// entry point: a valid tree reached through a symlink is refused before it is
// hashed, never admitted as the empty file set.
func TestLoadDirRefusesSymlinkRoot(t *testing.T) {
	real := t.TempDir()
	writePackFile(t, real, "src/a.belay", "module a exposing ()\n")
	m := &Manifest{Name: "acme/auth", Version: "v0.4.1", ContentHash: digest('a'), World: "demo"}
	raw, err := m.Encode()
	if err != nil {
		t.Fatal(err)
	}
	writePackFile(t, real, ManifestFile, string(raw))

	link := filepath.Join(t.TempDir(), "linked-pack")
	if err := os.Symlink(real, link); err != nil {
		t.Skipf("symlinks unsupported here: %v", err)
	}

	_, _, err = LoadDir(link)
	e := requireCode(t, err, belayerr.EPackManifest)
	if !strings.Contains(e.Error(), "symlink") {
		t.Fatalf("diagnostic does not say symlink:\n%s", e.Error())
	}
}
