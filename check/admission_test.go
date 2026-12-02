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
	return admissionFixtureFiles(t, map[string]string{"src/auth.belay": authPackSrc})
}

// admissionFixtureFiles is admissionFixture with the pack's file set chosen by
// the case. The manifest hash is recomputed over exactly those bytes, so a case
// may add a second source (a private item, a world) without hand-maintaining a
// pin.
func admissionFixtureFiles(t *testing.T, files map[string]string) (root, hash string) {
	t.Helper()
	root = t.TempDir()
	writeRepo(t, root)
	hash = writeAdmissionPackTree(t,
		filepath.Join(root, "packs", "acme", "auth"),
		"acme/auth", "v0.1.0", "", files)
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

// consumerCallsPackItem cites an exposed pack item through the alias: the
// citation door PK-3 opens.
const consumerCallsPackItem = `module app exposing ()

use pack acme/auth as auth

fn main() -> Int
{
  auth.mint()
}
`

// authPackPrivateSrc adds a declaration the pack module does not expose.
const authPackPrivateSrc = `module auth exposing (mint)

fn mint() -> Int
{
  1
}

fn secret() -> Int
{
  2
}
`

// consumerCallsPrivatePackItem cites the unexposed declaration through the
// alias, so the diagnostic is the pack's E_PRIVATE.
const consumerCallsPrivatePackItem = `module app exposing ()

use pack acme/auth as auth

fn main() -> Int
{
  auth.secret()
}
`

// consumerCallsPackItemBare drops the alias qualifier. A pack item never
// resolves unqualified, even though the shared dictionary knows the name.
const consumerCallsPackItemBare = `module app exposing ()

use pack acme/auth as auth

fn main() -> Int
{
  mint()
}
`

// consumerDeclaresPackItemName makes the consumer's fn share the pack fn's
// name: one dictionary, so the collision names both provenances.
const consumerDeclaresPackItemName = `module app exposing ()

use pack acme/auth as auth

fn mint() -> Int
{
  9
}

fn main() -> Int
{
  auth.mint()
}
`

// packWorldSrc is a pack source that ships a world. Worlds are consumer-owned,
// so admission keeps the file but the construct refuses the declaration.
const packWorldSrc = `module auth exposing (mint)

fn mint() -> Int
{
  1
}

world local {
  fs_root: "./data"
}
`

// TestAdmissionPackCitationIsGreen pins the alias citation happy path: a
// consumer that calls an exposed pack item through `alias.item` checks clean.
func TestAdmissionPackCitationIsGreen(t *testing.T) {
	root, hash := admissionFixture(t)
	writeFile(t, filepath.Join(root, ".belay-audit"), "pack acme/auth "+hash+"\n")

	p := loadAdmissionProject(t, root, consumerCallsPackItem)
	if errs := p.AllErrors(); len(errs) != 0 {
		t.Fatalf("exposed pack citation should be green, got:\n%s", errs)
	}
}

// TestAdmissionPackCitationPrivate pins the expose boundary across the alias:
// an item the pack module does not expose is E_PRIVATE, and the diagnostic
// names the pack provenance the consumer cannot change.
func TestAdmissionPackCitationPrivate(t *testing.T) {
	root, hash := admissionFixtureFiles(t, map[string]string{"src/auth.belay": authPackPrivateSrc})
	writeFile(t, filepath.Join(root, ".belay-audit"), "pack acme/auth "+hash+"\n")

	p := loadAdmissionProject(t, root, consumerCallsPrivatePackItem)
	e := findCode(p.AllErrors(), belayerr.EPrivate)
	if e == nil {
		t.Fatalf("want E_PRIVATE, got:\n%s", p.AllErrors())
	}
	text := e.Error()
	if !strings.Contains(text, "acme/auth@v0.1.0") {
		t.Errorf("diagnostic does not name the pack provenance:\n%s", text)
	}
	if !strings.Contains(text, "auth.secret") {
		t.Errorf("diagnostic does not name the qualified citation:\n%s", text)
	}
}

// TestAdmissionPackItemUnqualified pins the alias as the only door: a bare
// reference to a pack item keeps E_PRIVATE and the hint names the exact
// `alias.item` repair.
func TestAdmissionPackItemUnqualified(t *testing.T) {
	root, hash := admissionFixture(t)
	writeFile(t, filepath.Join(root, ".belay-audit"), "pack acme/auth "+hash+"\n")

	p := loadAdmissionProject(t, root, consumerCallsPackItemBare)
	e := findCode(p.AllErrors(), belayerr.EPrivate)
	if e == nil {
		t.Fatalf("want E_PRIVATE, got:\n%s", p.AllErrors())
	}
	text := e.Error()
	if !strings.Contains(text, "auth.mint") {
		t.Errorf("hint does not name the alias citation `auth.mint`:\n%s", text)
	}
	if !strings.Contains(text, "acme/auth@v0.1.0") {
		t.Errorf("diagnostic does not name the pack provenance:\n%s", text)
	}
}

// TestAdmissionPackCollisionNamesBoth pins the one-dictionary rule: a consumer
// fn that shares a pack fn's name is E_COLLISION, and both provenances (the
// consumer file and the pack ref) appear in the diagnostic.
func TestAdmissionPackCollisionNamesBoth(t *testing.T) {
	root, hash := admissionFixture(t)
	writeFile(t, filepath.Join(root, ".belay-audit"), "pack acme/auth "+hash+"\n")

	p := loadAdmissionProject(t, root, consumerDeclaresPackItemName)
	e := findCode(p.AllErrors(), belayerr.ECollision)
	if e == nil {
		t.Fatalf("want E_COLLISION, got:\n%s", p.AllErrors())
	}
	text := e.Error()
	if !strings.Contains(text, "acme/auth@v0.1.0") {
		t.Errorf("diagnostic does not name the pack provenance:\n%s", text)
	}
	if !strings.Contains(text, "app.belay") {
		t.Errorf("diagnostic does not name the consumer file:\n%s", text)
	}
	if !strings.Contains(text, "one dictionary") {
		t.Errorf("diagnostic does not state the one-dictionary rule:\n%s", text)
	}
}

// TestAdmissionPackWorldRefused pins D-P-4: a pack that ships a world is
// E_WORLD_DECLARED_IN_PACK, because worlds are consumer-owned deployment
// choices.
func TestAdmissionPackWorldRefused(t *testing.T) {
	root, hash := admissionFixtureFiles(t, map[string]string{"src/auth.belay": packWorldSrc})
	writeFile(t, filepath.Join(root, ".belay-audit"), "pack acme/auth "+hash+"\n")

	p := loadAdmissionProject(t, root, consumerSource)
	e := findCode(p.AllErrors(), belayerr.EWorldDeclaredInPack)
	if e == nil {
		t.Fatalf("want E_WORLD_DECLARED_IN_PACK, got:\n%s", p.AllErrors())
	}
	text := e.Error()
	if !strings.Contains(text, "acme/auth@v0.1.0") {
		t.Errorf("diagnostic does not name the pack provenance:\n%s", text)
	}
	if !strings.Contains(text, "local") {
		t.Errorf("diagnostic does not name the world:\n%s", text)
	}
}
