package check_test

import (
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/belay-lang/belay/check"
	belayerr "github.com/belay-lang/belay/errors"
	"github.com/belay-lang/belay/pack"
)

// authPackSrc is a minimal pack module: the file's basename (auth.belay)
// matches its module header, so the M19 file-is-the-namespace rule holds for a
// pack source exactly as it does for a consumer file.
const authPackSrc = `module auth exposing (mint)

fn mint() -> Int
{
  1
}
`

// writeAdmissionPackTree writes a hand-written vendored pack tree: the given
// `.belay` files plus a canonical manifest whose content hash covers exactly
// those bytes. It mirrors pack/resolve_test.go's helper but stays in the check
// test package so the admission seam is exercised through public API only.
func writeAdmissionPackTree(t *testing.T, dir, name, version, world string, files map[string]string) string {
	t.Helper()
	names := make([]string, 0, len(files))
	for n := range files {
		names = append(names, n)
	}
	sort.Strings(names)

	input := make([]pack.File, 0, len(files))
	for _, n := range names {
		writeFile(t, filepath.Join(dir, n), files[n])
		input = append(input, pack.File{Name: n, Bytes: []byte(files[n])})
	}

	hash := pack.ContentHash(input, world)
	m := &pack.Manifest{
		Name:        name,
		Version:     version,
		ContentHash: hash,
		World:       world,
	}
	raw, err := m.Encode()
	if err != nil {
		t.Fatalf("encode manifest for %s: %v", name, err)
	}
	writeFile(t, filepath.Join(dir, pack.ManifestFile), string(raw))
	return hash
}

// admissionFixture lays out the repository the admission tests share: a `.git`
// marker at the root, the vendored pack at `<root>/packs/acme/auth/`, and the
// content hash the consumer must pin. The consumer and the pin file are
// written by each case, because their defects are what each case proves.
func admissionFixture(t *testing.T) (root, hash string) {
	t.Helper()
	root = t.TempDir()
	writeRepo(t, root)
	hash = writeAdmissionPackTree(t,
		filepath.Join(root, "packs", "acme", "auth"),
		"acme/auth", "v0.1.0", "",
		map[string]string{"src/auth.belay": authPackSrc})
	return root, hash
}

// consumerSource is the minimal consumer that admits acme/auth: one pack use in
// the header block on line 3. Every admission diagnostic is asserted at that
// statement, not at 1:1, because the seam knows the source position.
const consumerSource = `module app exposing ()

use pack acme/auth as auth

fn main() -> Int
{
  1
}
`

// loadAdmissionProject parses one inline consumer source with the helper's
// header normalization and checks it against the canonical audit anchor.
func loadAdmissionProject(t *testing.T, root, consumerSrc string) *check.Project {
	t.Helper()
	path := filepath.Join(root, "src", "app.belay")
	writeFile(t, path, consumerSrc)
	sources := normalizeSources([]check.Source{{Name: path, Src: []byte(consumerSrc)}})
	return check.LoadProjectWithOptions(sources, check.ProjectOptions{AuditAnchor: path})
}

func findCode(errs belayerr.List, code belayerr.Code) *belayerr.Err {
	for _, e := range errs {
		if e.Code == code {
			return e
		}
	}
	return nil
}

// TestAdmissionExpandsPinnedPack pins PK-3's happy path: a pinned pack resolves
// from `<audit root>/packs/<owner>/<ident>/`, its `.belay` files enter the
// construct, and each carries Pack/PackName provenance. The display name keeps
// the pack-relative path so the module basename still matches.
func TestAdmissionExpandsPinnedPack(t *testing.T) {
	root, hash := admissionFixture(t)
	writeFile(t, filepath.Join(root, ".belay-audit"), "pack acme/auth "+hash+"\n")

	p := loadAdmissionProject(t, root, consumerSource)
	if errs := p.AllErrors(); len(errs) != 0 {
		t.Fatalf("admission should be green, got:\n%s", errs)
	}

	name := "acme/auth/src/auth.belay"
	pf, ok := p.File(name)
	if !ok {
		var names []string
		for _, f := range p.Files {
			names = append(names, f.Name)
		}
		t.Fatalf("pack file %q missing from the construct; files = %v", name, names)
	}
	if pf.Pack != "acme/auth@v0.1.0" {
		t.Errorf("pack provenance = %q, want acme/auth@v0.1.0", pf.Pack)
	}
	if pf.PackName != "acme/auth" {
		t.Errorf("pack name provenance = %q, want acme/auth", pf.PackName)
	}
	if pf.AST == nil || pf.AST.Module == nil || pf.AST.Module.Name != "auth" {
		t.Errorf("pack file did not parse as module auth: %+v", pf.AST)
	}

	for _, f := range p.Files {
		if f.Name == name {
			continue
		}
		if f.Pack != "" || f.PackName != "" {
			t.Errorf("consumer file %q carries pack provenance %q/%q", f.Name, f.Pack, f.PackName)
		}
	}
}

// TestAdmissionUnpinnedRefused pins the pre-pin check: an absent pin is
// E_PACK_UNPINNED at the `use pack` statement, naming the project as parent.
// The check runs before Resolve loads the tree, so the refusal cannot be
// mistaken for a missing pack.
func TestAdmissionUnpinnedRefused(t *testing.T) {
	root, _ := admissionFixture(t)
	writeFile(t, filepath.Join(root, ".belay-audit"), "# no pack pins yet\n")

	p := loadAdmissionProject(t, root, consumerSource)
	e := findCode(p.AllErrors(), belayerr.EPackUnpinned)
	if e == nil {
		t.Fatalf("want E_PACK_UNPINNED, got:\n%s", p.AllErrors())
	}
	if e.Line != 3 || e.Col != 1 {
		t.Errorf("diagnostic at %d:%d, want 3:1 (the use pack statement)", e.Line, e.Col)
	}
	text := e.Error()
	if !strings.Contains(text, "acme/auth") {
		t.Errorf("diagnostic does not name the pack:\n%s", text)
	}
	if !strings.Contains(text, "the project") {
		t.Errorf("diagnostic does not name the project as parent:\n%s", text)
	}
}

// TestAdmissionHashMismatchRefused pins R2 at the seam: a pin that disagrees
// with the recomputed content hash is E_PACK_HASH_MISMATCH attached to the
// statement that required the root, naming both hashes.
func TestAdmissionHashMismatchRefused(t *testing.T) {
	root, hash := admissionFixture(t)
	wrong := hash[:len(hash)-1] + "0"
	if wrong == hash {
		wrong = hash[:len(hash)-1] + "1"
	}
	writeFile(t, filepath.Join(root, ".belay-audit"), "pack acme/auth "+wrong+"\n")

	p := loadAdmissionProject(t, root, consumerSource)
	e := findCode(p.AllErrors(), belayerr.EPackHashMismatch)
	if e == nil {
		t.Fatalf("want E_PACK_HASH_MISMATCH, got:\n%s", p.AllErrors())
	}
	if e.Line != 3 || e.Col != 1 {
		t.Errorf("diagnostic at %d:%d, want 3:1 (the use pack statement)", e.Line, e.Col)
	}
	text := e.Error()
	if !strings.Contains(text, "acme/auth") || !strings.Contains(text, hash) || !strings.Contains(text, wrong) {
		t.Errorf("diagnostic must name the pack and both hashes:\n%s", text)
	}
}

// TestAdmissionAliasCollision pins the qualifier namespace: a pack alias may
// not shadow an explicitly declared consumer module, because the alias is how
// the pack's items are cited. The refusal is E_COLLISION naming both sites.
func TestAdmissionAliasCollision(t *testing.T) {
	root, hash := admissionFixture(t)
	writeFile(t, filepath.Join(root, ".belay-audit"), "pack acme/auth "+hash+"\n")

	consumer := filepath.Join(root, "src", "app.belay")
	writeFile(t, consumer, consumerSource)
	modulePath := filepath.Join(root, "src", "auth.belay")
	writeFile(t, modulePath, "module auth exposing ()\n")

	sources := normalizeSources([]check.Source{
		{Name: consumer, Src: []byte(consumerSource)},
		{Name: modulePath, Src: []byte("module auth exposing ()\n")},
	})
	p := check.LoadProjectWithOptions(sources, check.ProjectOptions{AuditAnchor: consumer})

	e := findCode(p.AllErrors(), belayerr.ECollision)
	if e == nil {
		t.Fatalf("want E_COLLISION, got:\n%s", p.AllErrors())
	}
	if e.Line != 3 || e.Col != 1 {
		t.Errorf("diagnostic at %d:%d, want 3:1 (the use pack statement)", e.Line, e.Col)
	}
	text := e.Error()
	if !strings.Contains(text, "use pack alias") || !strings.Contains(text, "auth") {
		t.Errorf("diagnostic does not name the alias collision:\n%s", text)
	}
	if !strings.Contains(text, modulePath+":1:") {
		t.Errorf("diagnostic does not name the module's first site %s:1:*:\n%s", modulePath, text)
	}
}
