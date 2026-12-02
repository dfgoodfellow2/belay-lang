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

// utilPackSrc adds a second module to the pack. It exists so the ordinary-use
// door can be tested across consumer files: one file cites the pack through
// its alias, another tries `use util`.
const utilPackSrc = `module util exposing (twice)

fn twice(n: Int) -> Int
{
  n + n
}
`

// consumerPackModuleCrossFileUse is the P8-S2-1 repro. File A admits the pack
// and cites it correctly through `auth`; file B reaches for the pack's `util`
// module through the ordinary import door. The pack door must refuse it.
const consumerPackModuleCrossFileUse = `module other exposing (calc)

use util

fn calc() -> Int
{
  1
}
`

// consumerPackModuleDirectUse names the pack's module directly (`auth`), with
// no `use pack` statement at all. The shared dictionary knows the module, but
// the alias is the only door.
const consumerPackModuleDirectUse = `module other exposing ()

use auth

fn calc() -> Int
{
  1
}
`

// consumerPackModuleBareQualifier admits the pack under alias `a` but cites
// the pack module by its module name `auth`. A qualifier that names a
// pack-carried module is refused even though the pack is admitted.
const consumerPackModuleBareQualifier = `module app exposing ()

use pack acme/auth as a

fn main() -> Int
{
  auth.mint()
}
`

// TestAdmissionPackModuleOrdinaryUseRefused pins P8-S2-1 across files: an
// ordinary `use` of a pack module (here `util`, while another file cites the
// same pack through its alias) is E_PACK_MODULE_USE naming the module, the
// pack ref, and the canonical `use pack ... as ...` repair.
func TestAdmissionPackModuleOrdinaryUseRefused(t *testing.T) {
	root, hash := admissionFixtureFiles(t, map[string]string{
		"src/auth.belay": authPackSrc,
		"src/util.belay": utilPackSrc,
	})
	writeFile(t, filepath.Join(root, ".belay-audit"), "pack acme/auth "+hash+"\n")

	appPath := filepath.Join(root, "src", "app.belay")
	otherPath := filepath.Join(root, "src", "other.belay")
	writeFile(t, appPath, consumerSource)
	writeFile(t, otherPath, consumerPackModuleCrossFileUse)

	sources := normalizeSources([]check.Source{
		{Name: appPath, Src: []byte(consumerSource)},
		{Name: otherPath, Src: []byte(consumerPackModuleCrossFileUse)},
	})
	p := check.LoadProjectWithOptions(sources, check.ProjectOptions{AuditAnchor: appPath})

	e := findCode(p.AllErrors(), belayerr.EPackModuleUse)
	if e == nil {
		t.Fatalf("want E_PACK_MODULE_USE, got:\n%s", p.AllErrors())
	}
	if e.Line != 3 || e.Col != 1 {
		t.Errorf("diagnostic at %d:%d, want 3:1 (the use statement)", e.Line, e.Col)
	}
	text := e.Error()
	for _, want := range []string{"util", "acme/auth@v0.1.0", "use pack acme/auth as util"} {
		if !strings.Contains(text, want) {
			t.Errorf("diagnostic does not contain %q:\n%s", want, text)
		}
	}
}

// TestAdmissionPackModuleDirectUseRefused pins the direct spelling: `use auth`
// names the pack module itself, so the same refusal applies. The pack is
// admitted by another file (app.belay cites it through its alias); other.belay
// then reaches for the module through the ordinary import door. Admission is
// project-wide, so the pack is in the module table when other.belay loads.
func TestAdmissionPackModuleDirectUseRefused(t *testing.T) {
	root, hash := admissionFixture(t)
	writeFile(t, filepath.Join(root, ".belay-audit"), "pack acme/auth "+hash+"\n")

	appPath := filepath.Join(root, "src", "app.belay")
	otherPath := filepath.Join(root, "src", "other.belay")
	writeFile(t, appPath, consumerSource)
	writeFile(t, otherPath, consumerPackModuleDirectUse)

	sources := normalizeSources([]check.Source{
		{Name: appPath, Src: []byte(consumerSource)},
		{Name: otherPath, Src: []byte(consumerPackModuleDirectUse)},
	})
	p := check.LoadProjectWithOptions(sources, check.ProjectOptions{AuditAnchor: appPath})
	e := findCode(p.AllErrors(), belayerr.EPackModuleUse)
	if e == nil {
		t.Fatalf("want E_PACK_MODULE_USE, got:\n%s", p.AllErrors())
	}
	text := e.Error()
	for _, want := range []string{"auth", "acme/auth@v0.1.0", "use pack acme/auth as auth"} {
		if !strings.Contains(text, want) {
			t.Errorf("diagnostic does not contain %q:\n%s", want, text)
		}
	}
}

// TestAdmissionPackModuleBareQualifierRefused pins qualifier resolution: with
// the pack admitted as `a`, the spelling `auth.mint()` names the pack's module
// rather than its alias, so it is E_PACK_MODULE_USE and resolves nothing.
func TestAdmissionPackModuleBareQualifierRefused(t *testing.T) {
	root, hash := admissionFixture(t)
	writeFile(t, filepath.Join(root, ".belay-audit"), "pack acme/auth "+hash+"\n")

	p := loadAdmissionProject(t, root, consumerPackModuleBareQualifier)
	e := findCode(p.AllErrors(), belayerr.EPackModuleUse)
	if e == nil {
		t.Fatalf("want E_PACK_MODULE_USE, got:\n%s", p.AllErrors())
	}
	text := e.Error()
	for _, want := range []string{"auth.mint", "acme/auth@v0.1.0", "use pack acme/auth as auth"} {
		if !strings.Contains(text, want) {
			t.Errorf("diagnostic does not contain %q:\n%s", want, text)
		}
	}
}

// TestAdmissionGenuineAliasStillGreen pins the other side of P8-S2-1: the
// alias door is untouched. The consumer admits the pack as `a` and cites
// `a.mint()`, while another file imports an ordinary consumer module.
func TestAdmissionGenuineAliasStillGreen(t *testing.T) {
	root, hash := admissionFixture(t)
	writeFile(t, filepath.Join(root, ".belay-audit"), "pack acme/auth "+hash+"\n")

	appSrc := `module app exposing ()

use pack acme/auth as a

fn main() -> Int
{
  a.mint()
}
`
	helperSrc := `module helper exposing (one)

fn one() -> Int
{
  1
}
`
	appPath := filepath.Join(root, "src", "app.belay")
	helperPath := filepath.Join(root, "src", "helper.belay")
	writeFile(t, appPath, appSrc)
	writeFile(t, helperPath, helperSrc)

	sources := normalizeSources([]check.Source{
		{Name: appPath, Src: []byte(appSrc)},
		{Name: helperPath, Src: []byte(helperSrc)},
	})
	p := check.LoadProjectWithOptions(sources, check.ProjectOptions{AuditAnchor: appPath})
	if errs := p.AllErrors(); len(errs) != 0 {
		t.Fatalf("ordinary modules and genuine pack aliases must stay green, got:\n%s", errs)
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

// TestAdmissionPackNameMismatchRefused pins P8-S1-1 at the admission seam: the
// consumer asks for acme/auth, the store directory `packs/acme/auth/` holds a
// tree whose manifest names acme/evil, and the pin matches the bytes. Admission
// must refuse with E_PACK_MANIFEST at the `use pack` statement, naming both the
// requested name and the manifest's own name; the pin never renames the tree.
func TestAdmissionPackNameMismatchRefused(t *testing.T) {
	root := t.TempDir()
	writeRepo(t, root)
	hash := writeAdmissionPackTree(t,
		filepath.Join(root, "packs", "acme", "auth"),
		"acme/evil", "v0.1.0", "", map[string]string{"src/auth.belay": authPackSrc})
	writeFile(t, filepath.Join(root, ".belay-audit"), "pack acme/auth "+hash+"\n")

	p := loadAdmissionProject(t, root, consumerSource)
	e := findCode(p.AllErrors(), belayerr.EPackManifest)
	if e == nil {
		t.Fatalf("want E_PACK_MANIFEST, got:\n%s", p.AllErrors())
	}
	if e.Line != 3 || e.Col != 1 {
		t.Errorf("diagnostic at %d:%d, want 3:1 (the use pack statement)", e.Line, e.Col)
	}
	text := e.Error()
	for _, want := range []string{"acme/auth", "acme/evil"} {
		if !strings.Contains(text, want) {
			t.Errorf("diagnostic does not name %q:\n%s", want, text)
		}
	}
}

// TestAdmissionDisplayNameCollisionRefused pins P8-S1-3: a consumer source whose
// name is literally `acme/auth/src/auth.belay` already owns the display name an
// admitted pack file would take. Admission refuses that pack file with
// E_COLLISION naming both provenances, rather than letting the construct report
// a module collision naming the same file twice.
func TestAdmissionDisplayNameCollisionRefused(t *testing.T) {
	root, hash := admissionFixture(t)
	writeFile(t, filepath.Join(root, ".belay-audit"), "pack acme/auth "+hash+"\n")

	// The module basename is auth.belay, so `module auth` keeps the
	// file-is-the-namespace rule; the alias is pkg, so this is not an alias
	// collision. The name alone is the defect under test.
	const clashingSource = `module auth exposing ()

use pack acme/auth as pkg

fn main() -> Int
{
  1
}
`
	display := "acme/auth/src/auth.belay"
	anchor := filepath.Join(root, "src", "app.belay")
	writeFile(t, anchor, consumerSource)
	sources := normalizeSources([]check.Source{{Name: display, Src: []byte(clashingSource)}})
	p := check.LoadProjectWithOptions(sources, check.ProjectOptions{AuditAnchor: anchor})

	e := findCode(p.AllErrors(), belayerr.ECollision)
	if e == nil {
		t.Fatalf("want E_COLLISION, got:\n%s", p.AllErrors())
	}
	text := e.Error()
	for _, want := range []string{
		"pack source", "consumer source",
		"acme/auth@v0.1.0", display,
	} {
		if !strings.Contains(text, want) {
			t.Errorf("diagnostic does not contain %q:\n%s", want, text)
		}
	}
}
