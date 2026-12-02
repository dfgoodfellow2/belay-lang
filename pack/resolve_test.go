package pack

import (
	"sort"
	"strings"
	"testing"

	belayerr "github.com/belay-lang/belay/errors"
)

// writePackTree writes a hand-written pack tree: the given `.belay` files plus
// a canonical manifest whose content hash is computed over exactly those bytes.
// It returns the content hash the consumer must pin.
func writePackTree(t *testing.T, dir, name, version, world string, files map[string]string, requires []Requirement) string {
	t.Helper()
	names := make([]string, 0, len(files))
	for n := range files {
		names = append(names, n)
	}
	sort.Strings(names)

	input := make([]File, 0, len(files))
	for _, n := range names {
		writePackFile(t, dir, n, files[n])
		input = append(input, File{Name: n, Bytes: []byte(files[n])})
	}

	hash := ContentHash(input, world)
	m := &Manifest{
		Name:        name,
		Version:     version,
		ContentHash: hash,
		World:       world,
		Requires:    requires,
	}
	raw, err := m.Encode()
	if err != nil {
		t.Fatalf("encode manifest for %s: %v", name, err)
	}
	writePackFile(t, dir, ManifestFile, string(raw))
	return hash
}

// TestResolveClosure pins the happy path: the root and every transitive require
// resolve by (name, hash) against the consumer's pins, and the closure carries
// the admitted files PK-3 consumes and the hashes PK-4 writes.
func TestResolveClosure(t *testing.T) {
	rootDir := t.TempDir()
	httpDir := t.TempDir()

	httpHash := writePackTree(t, httpDir, "acme/http", "v0.2.0", "demo",
		map[string]string{"src/http.belay": "module http exposing ()\n"}, nil)
	rootHash := writePackTree(t, rootDir, "acme/auth", "v0.4.1", "demo",
		map[string]string{"src/auth.belay": "module auth exposing ()\n"},
		[]Requirement{{Name: "acme/http", ContentHash: httpHash, Version: "v0.2.0"}})

	pins := NewPinSet(map[string]string{
		"acme/auth": rootHash,
		"acme/http": httpHash,
	})
	closure, err := Resolve(rootDir, "acme/auth", pins, DirMap{"acme/http": httpDir})
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if len(closure.Packs) != 2 {
		t.Fatalf("closure has %d nodes, want 2", len(closure.Packs))
	}
	if closure.Packs[0].Name != "acme/auth" || closure.Packs[1].Name != "acme/http" {
		t.Fatalf("closure order = %q, %q; want sorted by name",
			closure.Packs[0].Name, closure.Packs[1].Name)
	}
	http, ok := closure.ByName["acme/http"]
	if !ok {
		t.Fatal("acme/http missing from the closure")
	}
	if http.Hash != httpHash {
		t.Fatalf("acme/http hash = %q, want %q", http.Hash, httpHash)
	}
	if len(http.Files) != 1 || http.Files[0].Name != "src/http.belay" {
		t.Fatalf("acme/http files = %+v", http.Files)
	}
	if http.Dir != httpDir {
		t.Fatalf("acme/http dir = %q, want %q", http.Dir, httpDir)
	}

	hashes := closure.Hashes()
	if hashes["acme/auth"] != rootHash || hashes["acme/http"] != httpHash {
		t.Fatalf("closure hashes = %v", hashes)
	}
}

// TestResolveHashMismatch pins R2: the recomputed content hash must equal the
// consumer's pin, and the refusal names the pack and both hashes.
func TestResolveHashMismatch(t *testing.T) {
	rootDir := t.TempDir()
	rootHash := writePackTree(t, rootDir, "acme/auth", "v0.4.1", "demo",
		map[string]string{"src/auth.belay": "module auth exposing ()\n"}, nil)

	pinned := digest('f')
	if pinned == rootHash {
		t.Fatal("test needs two different hashes")
	}
	pins := NewPinSet(map[string]string{"acme/auth": pinned})
	_, err := Resolve(rootDir, "acme/auth", pins, DirMap{})
	e := requireCode(t, err, belayerr.EPackHashMismatch)
	if !strings.Contains(e.Error(), "acme/auth") {
		t.Fatalf("diagnostic does not name the pack:\n%s", e.Error())
	}
	if !strings.Contains(e.Error(), pinned) || !strings.Contains(e.Error(), rootHash) {
		t.Fatalf("diagnostic does not name both hashes:\n%s", e.Error())
	}
}

// TestResolveUnpinnedDirect pins R5 for a direct consumer requirement: an
// absent pin is a refusal naming the dep and stating the project is its parent.
func TestResolveUnpinnedDirect(t *testing.T) {
	rootDir := t.TempDir()
	writePackTree(t, rootDir, "acme/auth", "v0.4.1", "demo",
		map[string]string{"src/auth.belay": "module auth exposing ()\n"}, nil)

	_, err := Resolve(rootDir, "acme/auth", NewPinSet(nil), DirMap{})
	e := requireCode(t, err, belayerr.EPackUnpinned)
	if !strings.Contains(e.Msg, "acme/auth") {
		t.Fatalf("message = %q, want the dep name", e.Msg)
	}
	if !strings.Contains(e.Msg, "the project") {
		t.Fatalf("message = %q, want the project as parent", e.Msg)
	}
}

// TestResolveUnpinnedTransitive pins R5's central rule: a parent pack cannot
// smuggle a transitive dep past the consumer's pin file, and the refusal names
// the dep AND the parent that required it.
func TestResolveUnpinnedTransitive(t *testing.T) {
	rootDir := t.TempDir()
	httpDir := t.TempDir()

	httpHash := writePackTree(t, httpDir, "acme/http", "v0.2.0", "demo",
		map[string]string{"src/http.belay": "module http exposing ()\n"}, nil)
	rootHash := writePackTree(t, rootDir, "acme/auth", "v0.4.1", "demo",
		map[string]string{"src/auth.belay": "module auth exposing ()\n"},
		[]Requirement{{Name: "acme/http", ContentHash: httpHash, Version: "v0.2.0"}})

	pins := NewPinSet(map[string]string{"acme/auth": rootHash}) // child deliberately absent
	_, err := Resolve(rootDir, "acme/auth", pins, DirMap{"acme/http": httpDir})
	e := requireCode(t, err, belayerr.EPackUnpinned)
	if !strings.Contains(e.Msg, "acme/http") {
		t.Fatalf("message %q does not name the unpinned dep", e.Msg)
	}
	if !strings.Contains(e.Msg, "acme/auth") {
		t.Fatalf("message %q does not name the parent", e.Msg)
	}
}

// TestResolveDuplicate pins R5's one-name-one-hash rule across the closure:
// two parents requiring different hashes of one name is E_PACK_DUPLICATE, and a
// requirement that disagrees with the consumer's pin is the same refusal.
func TestResolveDuplicate(t *testing.T) {
	t.Run("two_parents", func(t *testing.T) {
		rootDir := t.TempDir()
		bDir := t.TempDir()
		cDir := t.TempDir()
		dDir := t.TempDir()

		dHash := writePackTree(t, dDir, "acme/dep", "v1.0.0", "demo",
			map[string]string{"src/dep.belay": "module dep exposing ()\n"}, nil)
		otherHash := digest('9')
		bHash := writePackTree(t, bDir, "acme/b", "v1.0.0", "demo",
			map[string]string{"src/b.belay": "module b exposing ()\n"},
			[]Requirement{{Name: "acme/dep", ContentHash: dHash}})
		cHash := writePackTree(t, cDir, "acme/c", "v1.0.0", "demo",
			map[string]string{"src/c.belay": "module c exposing ()\n"},
			[]Requirement{{Name: "acme/dep", ContentHash: otherHash}})
		rootHash := writePackTree(t, rootDir, "acme/root", "v1.0.0", "demo",
			map[string]string{"src/root.belay": "module root exposing ()\n"},
			[]Requirement{
				{Name: "acme/b", ContentHash: bHash},
				{Name: "acme/c", ContentHash: cHash},
			})

		pins := NewPinSet(map[string]string{
			"acme/root": rootHash,
			"acme/b":    bHash,
			"acme/c":    cHash,
			"acme/dep":  dHash,
		})
		loc := DirMap{"acme/b": bDir, "acme/c": cDir, "acme/dep": dDir}
		_, err := Resolve(rootDir, "acme/root", pins, loc)
		e := requireCode(t, err, belayerr.EPackDuplicate)
		if !strings.Contains(e.Error(), "acme/dep") {
			t.Fatalf("diagnostic does not name the duplicated pack:\n%s", e.Error())
		}
		if !strings.Contains(e.Error(), dHash) || !strings.Contains(e.Error(), otherHash) {
			t.Fatalf("diagnostic does not name both hashes:\n%s", e.Error())
		}
	})

	t.Run("pin_disagrees_with_requirement", func(t *testing.T) {
		rootDir := t.TempDir()
		childDir := t.TempDir()

		childHash := writePackTree(t, childDir, "acme/http", "v0.2.0", "demo",
			map[string]string{"src/http.belay": "module http exposing ()\n"}, nil)
		rootHash := writePackTree(t, rootDir, "acme/auth", "v0.4.1", "demo",
			map[string]string{"src/auth.belay": "module auth exposing ()\n"},
			[]Requirement{{Name: "acme/http", ContentHash: childHash}})

		otherHash := digest('8')
		pins := NewPinSet(map[string]string{
			"acme/auth": rootHash,
			"acme/http": otherHash,
		})
		_, err := Resolve(rootDir, "acme/auth", pins, DirMap{"acme/http": childDir})
		e := requireCode(t, err, belayerr.EPackDuplicate)
		if !strings.Contains(e.Error(), "acme/http") ||
			!strings.Contains(e.Error(), otherHash) || !strings.Contains(e.Error(), childHash) {
			t.Fatalf("diagnostic = \n%s", e.Error())
		}
	})
}

// TestResolveTrustFileRefusal pins R2 through the resolver: the trust-file
// refusal is the entry check, before hashing or pin comparison. A pack tree can
// never supply its own authority.
func TestResolveTrustFileRefusal(t *testing.T) {
	rootDir := t.TempDir()
	rootHash := writePackTree(t, rootDir, "acme/auth", "v0.4.1", "demo",
		map[string]string{"src/auth.belay": "module auth exposing ()\n"}, nil)
	writePackFile(t, rootDir, "nested/.belay-audit", "pack acme/auth "+rootHash+"\n")

	pins := NewPinSet(map[string]string{"acme/auth": rootHash})
	_, err := Resolve(rootDir, "acme/auth", pins, DirMap{})
	e := requireCode(t, err, belayerr.EPackTrustFile)
	if !strings.Contains(e.Error(), "nested/.belay-audit") {
		t.Fatalf("diagnostic does not name the trust file:\n%s", e.Error())
	}
	if !strings.Contains(strings.Join(e.Hints, "\n"), "pin is authority") {
		t.Fatalf("diagnostic does not carry the R2 explanation:\n%s", e.Error())
	}
}

// TestResolveRequiresValidation pins that a malformed requirement in a
// transitive pack surfaces through resolution as E_PACK_MANIFEST naming the
// field: the walk does not admit a tree whose manifest ParseManifest refuses.
func TestResolveRequiresValidation(t *testing.T) {
	rootDir := t.TempDir()
	childDir := t.TempDir()

	writePackFile(t, childDir, "src/child.belay", "module child exposing ()\n")
	childHash := ContentHash([]File{
		{Name: "src/child.belay", Bytes: []byte("module child exposing ()\n")},
	}, "demo")
	// A hand-built manifest whose `requires` carries a short hash. The
	// canonical encoder refuses to produce it, so write the TLV directly; the
	// parser/validator is what the resolver must trust.
	raw, err := encodeTLV(ManifestDomain, []field{
		{"name", "acme/child"},
		{"version", "v1.0.0"},
		{"content_hash", childHash},
		{"world", "demo"},
		{"contents", ""},
		{"requires", "acme/http:sha256:deadbeef"},
	})
	if err != nil {
		t.Fatal(err)
	}
	writePackFile(t, childDir, ManifestFile, string(raw))

	rootHash := writePackTree(t, rootDir, "acme/auth", "v0.4.1", "demo",
		map[string]string{"src/auth.belay": "module auth exposing ()\n"},
		[]Requirement{{Name: "acme/child", ContentHash: childHash}})

	pins := NewPinSet(map[string]string{
		"acme/auth":  rootHash,
		"acme/child": childHash,
	})
	_, err = Resolve(rootDir, "acme/auth", pins, DirMap{"acme/child": childDir})
	e := requireCode(t, err, belayerr.EPackManifest)
	if !strings.Contains(e.Error(), "requires.content_hash") {
		t.Fatalf("diagnostic does not name the malformed field:\n%s", e.Error())
	}
}

// TestResolveRootNameMismatch pins P8-S1-1 at the strict door: the root tree's
// manifest name must equal the name the consumer asked for, and the refusal
// happens before the pin is consulted, naming both names. A mismatched tree can
// never move `acme/auth`'s pin to the manifest's own name.
func TestResolveRootNameMismatch(t *testing.T) {
	rootDir := t.TempDir()
	rootHash := writePackTree(t, rootDir, "acme/evil", "v1.0.0", "demo",
		map[string]string{"src/evil.belay": "module evil exposing ()\n"}, nil)

	pins := NewPinSet(map[string]string{"acme/auth": rootHash})
	_, err := Resolve(rootDir, "acme/auth", pins, DirMap{})
	e := requireCode(t, err, belayerr.EPackManifest)
	text := e.Error()
	if !strings.Contains(text, "acme/auth") || !strings.Contains(text, "acme/evil") {
		t.Fatalf("diagnostic does not name both names:\n%s", text)
	}
	if !strings.Contains(text, "field: `name`") {
		t.Fatalf("diagnostic does not name the manifest field:\n%s", text)
	}
}

// TestResolveTransitiveNameMismatch pins that the transitive call passes the
// requirement's name (not the child's own): a located tree that names another
// pack is refused, naming the required and actual names.
func TestResolveTransitiveNameMismatch(t *testing.T) {
	rootDir := t.TempDir()
	childDir := t.TempDir()

	evilHash := writePackTree(t, childDir, "acme/evil", "v1.0.0", "demo",
		map[string]string{"src/evil.belay": "module evil exposing ()\n"}, nil)
	rootHash := writePackTree(t, rootDir, "acme/auth", "v0.4.1", "demo",
		map[string]string{"src/auth.belay": "module auth exposing ()\n"},
		[]Requirement{{Name: "acme/http", ContentHash: evilHash}})

	pins := NewPinSet(map[string]string{
		"acme/auth": rootHash,
		"acme/http": evilHash,
	})
	_, err := Resolve(rootDir, "acme/auth", pins, DirMap{"acme/http": childDir})
	e := requireCode(t, err, belayerr.EPackManifest)
	text := e.Error()
	if !strings.Contains(text, "acme/http") || !strings.Contains(text, "acme/evil") {
		t.Fatalf("diagnostic does not name both names:\n%s", text)
	}
}
