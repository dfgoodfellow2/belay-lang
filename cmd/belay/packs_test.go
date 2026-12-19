package main

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/belay-lang/belay/check"
	"github.com/belay-lang/belay/pack"
	"github.com/belay-lang/belay/syntax"
)

// packsConsumerSrc is the minimal consumer that uses acme/auth: the `use pack`
// statement is on line 3, where admission (and therefore lock) finds it.
const packsConsumerSrc = `module app exposing ()

use pack acme/auth as auth

fn main() -> Int
{
  1
}
`

// writeVendoredPack writes one hand-built vendored pack tree and returns the
// content hash the consumer must pin. It mirrors the check admission fixtures
// but stays in the cmd test package, so the CLI is exercised through its public
// doors only.
func writeVendoredPack(t *testing.T, dir, name, version, world string, files map[string]string, requires []pack.Requirement) string {
	return writeVendoredPackContents(t, dir, name, version, world, files, requires, nil)
}

// writeVendoredPackContents is writeVendoredPack with an authored contents
// listing. The listing is not the pack identity — the content hash over the
// file set is — so it is authored here exactly the way a real manifest carries
// it, and admission is what checks what it claims.
func writeVendoredPackContents(t *testing.T, dir, name, version, world string, files map[string]string, requires []pack.Requirement, contents []pack.Content) string {
	t.Helper()
	names := make([]string, 0, len(files))
	for n := range files {
		names = append(names, n)
	}
	sort.Strings(names)

	input := make([]pack.File, 0, len(files))
	for _, n := range names {
		writePackFixtureFile(t, filepath.Join(dir, filepath.FromSlash(n)), files[n])
		input = append(input, pack.File{Name: n, Bytes: []byte(files[n])})
	}
	hash := pack.ContentHash(input, world)
	m := &pack.Manifest{
		Name:        name,
		Version:     version,
		ContentHash: hash,
		World:       world,
		Contents:    contents,
		Requires:    requires,
	}
	raw, err := m.Encode()
	if err != nil {
		t.Fatalf("encode manifest for %s: %v", name, err)
	}
	writePackFixtureFile(t, filepath.Join(dir, pack.ManifestFile), string(raw))
	return hash
}

// writePackFixtureFile writes content at path, creating parent directories.
func writePackFixtureFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

// packsProject lays out the repository every CLI case shares: a `.git` marker
// at the root (so the audit root resolves without a pin file), the vendored
// pack at `<root>/packs/acme/auth/`, and the consumer at `<root>/src/app.belay`.
// It returns the root, the consumer path, and acme/auth's content hash.
func packsProject(t *testing.T) (root, srcPath, hash string) {
	t.Helper()
	root = t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	hash = writeVendoredPack(t, filepath.Join(root, "packs", "acme", "auth"),
		"acme/auth", "v0.1.0", "",
		map[string]string{"src/auth.belay": "module auth exposing ()\n"}, nil)
	srcPath = filepath.Join(root, "src", "app.belay")
	writePackFixtureFile(t, srcPath, packsConsumerSrc)
	return root, srcPath, hash
}

// TestPacksLockWritesAuditFile pins the PK-4 happy path: locking resolves the
// vendored closure without a pin and writes the canonical pin line to
// `.belay-audit`.
func TestPacksLockWritesAuditFile(t *testing.T) {
	root, src, hash := packsProject(t)

	code, stdout, stderr := runCLI(t, "", "packs", "lock", src)
	if code != 0 {
		t.Fatalf("packs lock: exit %d, stderr %s", code, stderr)
	}
	if !strings.Contains(stdout, "added") || !strings.Contains(stdout, "acme/auth") {
		t.Fatalf("lock output does not name the added pin:\n%s", stdout)
	}
	data, err := os.ReadFile(filepath.Join(root, pack.TrustAuditFile))
	if err != nil {
		t.Fatalf("read written audit file: %v", err)
	}
	want := "pack acme/auth " + hash + "\n"
	if string(data) != want {
		t.Fatalf("audit file = %q, want %q", string(data), want)
	}
}

// TestPacksVerifyOK pins the read-only door's success line: a locked project
// verifies, naming the pack and its hash.
func TestPacksVerifyOK(t *testing.T) {
	_, src, hash := packsProject(t)
	if code, _, stderr := runCLI(t, "", "packs", "lock", src); code != 0 {
		t.Fatalf("packs lock: exit %d, stderr %s", code, stderr)
	}

	code, stdout, stderr := runCLI(t, "", "packs", "verify", src)
	if code != 0 {
		t.Fatalf("packs verify: exit %d, stderr %s", code, stderr)
	}
	if !strings.Contains(stdout, "packs verify: acme/auth") || !strings.Contains(stdout, "ok") {
		t.Fatalf("verify output is not the ok line:\n%s", stdout)
	}
	if !strings.Contains(stdout, hash) {
		t.Fatalf("verify output does not name the hash:\n%s", stdout)
	}
}

// TestPacksVerifyUnpinned pins that verify never resolves differently: a used
// pack with no pin is a refusal naming the dependency and the project, exit 2.
func TestPacksVerifyUnpinned(t *testing.T) {
	_, src, _ := packsProject(t)

	code, _, stderr := runCLI(t, "", "packs", "verify", src)
	if code != 2 {
		t.Fatalf("packs verify exit = %d, want 2 (stderr %s)", code, stderr)
	}
	if !strings.Contains(stderr, "acme/auth") {
		t.Fatalf("refusal does not name the dependency:\n%s", stderr)
	}
	if !strings.Contains(stderr, "the project") {
		t.Fatalf("refusal does not name the parent:\n%s", stderr)
	}
}

// TestPacksVerifyMismatch pins that a changed byte (a pin that disagrees with
// the vendored tree) is E_PACK_HASH_MISMATCH naming both hashes, exit 2.
func TestPacksVerifyMismatch(t *testing.T) {
	root, src, hash := packsProject(t)
	wrong := "sha256:" + strings.Repeat("f", 64)
	writePackFixtureFile(t, filepath.Join(root, pack.TrustAuditFile),
		"pack acme/auth "+wrong+"\n")

	code, _, stderr := runCLI(t, "", "packs", "verify", src)
	if code != 2 {
		t.Fatalf("packs verify exit = %d, want 2 (stderr %s)", code, stderr)
	}
	if !strings.Contains(stderr, wrong) || !strings.Contains(stderr, hash) {
		t.Fatalf("refusal does not name both hashes:\n%s", stderr)
	}
}

// TestPacksLockIdempotent pins that a second lock over an unchanged closure is
// byte-identical and prints no change lines.
func TestPacksLockIdempotent(t *testing.T) {
	root, src, _ := packsProject(t)
	audit := filepath.Join(root, pack.TrustAuditFile)

	if code, _, stderr := runCLI(t, "", "packs", "lock", src); code != 0 {
		t.Fatalf("first lock: exit %d, stderr %s", code, stderr)
	}
	first, err := os.ReadFile(audit)
	if err != nil {
		t.Fatalf("read audit after first lock: %v", err)
	}

	code, stdout, stderr := runCLI(t, "", "packs", "lock", src)
	if code != 0 {
		t.Fatalf("second lock: exit %d, stderr %s", code, stderr)
	}
	second, err := os.ReadFile(audit)
	if err != nil {
		t.Fatalf("read audit after second lock: %v", err)
	}
	if string(first) != string(second) {
		t.Fatalf("second lock changed the audit file:\nfirst:\n%s\nsecond:\n%s", first, second)
	}
	if strings.Contains(stdout, "added") || strings.Contains(stdout, "updated") || strings.Contains(stdout, "removed") {
		t.Fatalf("second lock printed a change:\n%s", stdout)
	}
	if !strings.Contains(stdout, "unchanged") {
		t.Fatalf("second lock did not report the unchanged count:\n%s", stdout)
	}
}

// TestPacksLockNoUsesNoPins pins the empty case: no `use pack` statements and
// no pins is a no-op, and the audit file is not created.
func TestPacksLockNoUsesNoPins(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(root, "src", "app.belay")
	writePackFixtureFile(t, src, "module app exposing ()\n\nfn main() -> Int\n{\n  1\n}\n")

	code, stdout, stderr := runCLI(t, "", "packs", "lock", src)
	if code != 0 {
		t.Fatalf("lock with no pack uses: exit %d, stderr %s", code, stderr)
	}
	if !strings.Contains(stdout, "nothing to write") {
		t.Fatalf("lock did not report the no-op:\n%s", stdout)
	}
	if _, err := os.Stat(filepath.Join(root, pack.TrustAuditFile)); !os.IsNotExist(err) {
		t.Fatalf("lock created an audit file for an empty closure (stat err %v)", err)
	}
}

// TestPacksLockNoSources pins the door's argument rule: locking names project
// sources, because stdin has no audit root or vendored store.
func TestPacksLockNoSources(t *testing.T) {
	code, _, stderr := runCLI(t, "", "packs", "lock")
	if code != 2 {
		t.Fatalf("packs lock with no source: exit %d, want 2 (stderr %s)", code, stderr)
	}
	if !strings.Contains(stderr, "at least one project source") {
		t.Fatalf("refusal does not explain the missing source:\n%s", stderr)
	}
}

// packsInstallMintSrc is the pack module the install flow installs: its file
// basename (auth.belay) matches the module header, and it exposes one item the
// consumer cites through the alias.
const packsInstallMintSrc = `module auth exposing (mint)

fn mint() -> Int
{
  1
}
`

// packsConsumerCallsPackItem is the consumer of the full install → lock → use
// flow. It cites the pack item through the explicit alias, so the end-to-end
// test proves admission, not merely that a tree landed on disk.
const packsConsumerCallsPackItem = `module app exposing ()

use pack acme/auth as auth

fn main() -> Int
{
  auth.mint()
}
`

// packsInstallFixture lays out a repository with a local source pack outside
// the vendored store. The source is a complete pack: exact bytes plus a
// canonical manifest whose hash covers them. It returns the repository root,
// the source directory, and the content hash.
func packsInstallFixture(t *testing.T, files map[string]string) (root, srcDir, hash string) {
	t.Helper()
	root = t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	srcDir = filepath.Join(root, "vendor-src", "acme-auth")
	hash = writeVendoredPack(t, srcDir, "acme/auth", "v0.1.0", "", files, nil)
	return root, srcDir, hash
}

// TestPacksInstallLocalSource pins PK-5's happy path: a local pack directory
// lands at `<root>/packs/acme/auth/`, the printed consent line names the hash
// recomputed from the installed bytes, and no pin is written.
func TestPacksInstallLocalSource(t *testing.T) {
	root, src, hash := packsInstallFixture(t, map[string]string{"src/auth.belay": packsInstallMintSrc})

	code, stdout, stderr := runCLI(t, "", "packs", "install", "acme/auth", "--from", src, "--root", root)
	if code != 0 {
		t.Fatalf("packs install: exit %d, stderr %s", code, stderr)
	}
	if !strings.Contains(stdout, "content_hash "+hash) {
		t.Fatalf("install did not print the recomputed content hash %s:\n%s", hash, stdout)
	}
	if !strings.Contains(stdout, "belay packs lock") {
		t.Fatalf("install did not name the lock step as the pin event:\n%s", stdout)
	}
	if !strings.Contains(stdout, "source "+src) || !strings.Contains(stdout, filepath.Join(root, "packs", "acme", "auth")) {
		t.Fatalf("install did not print source → destination:\n%s", stdout)
	}

	dest := filepath.Join(root, "packs", "acme", "auth")
	got, err := os.ReadFile(filepath.Join(dest, "src", "auth.belay"))
	if err != nil {
		t.Fatalf("read installed pack file: %v", err)
	}
	if string(got) != packsInstallMintSrc {
		t.Fatalf("installed bytes = %q, want %q", got, packsInstallMintSrc)
	}
	m, files, err := pack.LoadDir(dest)
	if err != nil {
		t.Fatalf("reload installed pack: %v", err)
	}
	if recomputed := pack.ContentHash(files, m.World); recomputed != hash {
		t.Fatalf("recomputed installed hash = %s, want %s", recomputed, hash)
	}
	if _, err := os.Stat(filepath.Join(root, pack.TrustAuditFile)); !os.IsNotExist(err) {
		t.Fatalf("install wrote a pin file (stat err %v); install must not grant trust", err)
	}
}

// TestPacksInstallTrustFileRefused pins R2 at the install door: a source tree
// carrying `.belay-audit` is refused as hostile before anything is written, and
// a tree already installed by the consumer is left exactly as it was.
func TestPacksInstallTrustFileRefused(t *testing.T) {
	root, src, _ := packsInstallFixture(t, map[string]string{"src/auth.belay": packsInstallMintSrc})
	writePackFixtureFile(t, filepath.Join(src, pack.TrustAuditFile), "pack evil/x sha256:"+strings.Repeat("a", 64)+"\n")

	dest := filepath.Join(root, "packs", "acme", "auth")
	writePackFixtureFile(t, filepath.Join(dest, "sentinel.txt"), "keep me\n")

	code, _, stderr := runCLI(t, "", "packs", "install", "acme/auth", "--from", src, "--root", root)
	if code != 2 {
		t.Fatalf("packs install exit = %d, want 2 (stderr %s)", code, stderr)
	}
	if !strings.Contains(stderr, "E_PACK_TRUSTFILE") {
		t.Fatalf("refusal is not E_PACK_TRUSTFILE:\n%s", stderr)
	}
	got, err := os.ReadFile(filepath.Join(dest, "sentinel.txt"))
	if err != nil || string(got) != "keep me\n" {
		t.Fatalf("trust-file refusal changed the installed tree: %q, %v", got, err)
	}
	if _, err := os.Stat(filepath.Join(dest, pack.ManifestFile)); !os.IsNotExist(err) {
		t.Fatalf("refused install wrote a manifest into the store (stat err %v)", err)
	}
}

// TestPacksInstallRefusesOverwriteWithoutForce pins the update-event boundary:
// re-installing over an existing pack is refused unless --force says the human
// means to replace the bytes.
func TestPacksInstallRefusesOverwriteWithoutForce(t *testing.T) {
	root, src, hash := packsInstallFixture(t, map[string]string{"src/auth.belay": packsInstallMintSrc})
	if code, _, stderr := runCLI(t, "", "packs", "install", "acme/auth", "--from", src, "--root", root); code != 0 {
		t.Fatalf("first install: exit %d, stderr %s", code, stderr)
	}

	code, _, stderr := runCLI(t, "", "packs", "install", "acme/auth", "--from", src, "--root", root)
	if code != 2 {
		t.Fatalf("re-install exit = %d, want 2 (stderr %s)", code, stderr)
	}
	if !strings.Contains(stderr, "already installed") || !strings.Contains(stderr, "--force") {
		t.Fatalf("refusal does not name the overwrite and the update event:\n%s", stderr)
	}

	dest := filepath.Join(root, "packs", "acme", "auth")
	m, files, err := pack.LoadDir(dest)
	if err != nil {
		t.Fatalf("reload installed pack: %v", err)
	}
	if got := pack.ContentHash(files, m.World); got != hash {
		t.Fatalf("refused re-install changed the tree: hash %s, want %s", got, hash)
	}
}

// TestPacksInstallForceUpdates pins --force as the update event: the new bytes
// replace the old tree and the new hash is printed, while the pin file is left
// alone (locking, not install, records the new hash).
func TestPacksInstallForceUpdates(t *testing.T) {
	root, src, oldHash := packsInstallFixture(t, map[string]string{"src/auth.belay": packsInstallMintSrc})
	if code, _, stderr := runCLI(t, "", "packs", "install", "acme/auth", "--from", src, "--root", root); code != 0 {
		t.Fatalf("initial install: exit %d, stderr %s", code, stderr)
	}

	const updated = `module auth exposing (mint)

fn mint() -> Int
{
  2
}
`
	if err := os.RemoveAll(src); err != nil {
		t.Fatal(err)
	}
	newHash := writeVendoredPack(t, src, "acme/auth", "v0.2.0", "", map[string]string{"src/auth.belay": updated}, nil)
	if newHash == oldHash {
		t.Fatal("fixture did not change the content hash")
	}

	audit := filepath.Join(root, pack.TrustAuditFile)
	pin := "pack acme/auth " + oldHash + "\n"
	writePackFixtureFile(t, audit, pin)

	if code, _, stderr := runCLI(t, "", "packs", "install", "acme/auth", "--from", src, "--root", root); code != 2 {
		t.Fatalf("update without --force exit = %d, want 2 (stderr %s)", code, stderr)
	}

	code, stdout, stderr := runCLI(t, "", "packs", "install", "acme/auth", "--from", src, "--root", root, "--force")
	if code != 0 {
		t.Fatalf("force update: exit %d, stderr %s", code, stderr)
	}
	if !strings.Contains(stdout, newHash) {
		t.Fatalf("force update did not print the new hash %s:\n%s", newHash, stdout)
	}
	got, err := os.ReadFile(filepath.Join(root, "packs", "acme", "auth", "src", "auth.belay"))
	if err != nil || string(got) != updated {
		t.Fatalf("force update left old bytes: %q, %v", got, err)
	}
	pins, err := os.ReadFile(audit)
	if err != nil {
		t.Fatalf("read pin file: %v", err)
	}
	if string(pins) != pin {
		t.Fatalf("install changed the pin file:\n%s\nwant:\n%s", pins, pin)
	}
}

// TestPacksInstallLockThenCheckGreen pins the whole human flow in one test:
// install materializes the bytes, lock records the pin, and the consumer's
// check admits the pack and resolves `auth.mint()`.
func TestPacksInstallLockThenCheckGreen(t *testing.T) {
	root, src, hash := packsInstallFixture(t, map[string]string{"src/auth.belay": packsInstallMintSrc})
	consumer := filepath.Join(root, "src", "app.belay")
	writePackFixtureFile(t, consumer, packsConsumerCallsPackItem)

	if code, _, stderr := runCLI(t, "", "packs", "install", "acme/auth", "--from", src, "--root", root); code != 0 {
		t.Fatalf("install: exit %d, stderr %s", code, stderr)
	}
	if code, _, stderr := runCLI(t, "", "packs", "lock", consumer); code != 0 {
		t.Fatalf("lock: exit %d, stderr %s", code, stderr)
	}
	audit, err := os.ReadFile(filepath.Join(root, pack.TrustAuditFile))
	if err != nil {
		t.Fatalf("read pin file: %v", err)
	}
	if !strings.Contains(string(audit), "pack acme/auth "+hash) {
		t.Fatalf("lock did not pin the installed hash %s:\n%s", hash, audit)
	}

	code, _, stderr := runCLI(t, "", "check", consumer)
	if code != 0 {
		t.Fatalf("consumer check after install+lock: exit %d, stderr %s", code, stderr)
	}
}

// packsForeignPackSrc is a pack that carries one foreign declaration. The
// declaration is trusted, so a green consumer also grants it in .belay-audit —
// the two-human-lines story the foreign-hash enforcement rides on.
const packsForeignPackSrc = `module seam exposing ()

foreign trusted go.demo
  (op: String) -> String
`

// packsConsumerForeign is the consumer for the foreign-contents tests. It
// admits the pack without calling the foreign; the M22 gate still checks the
// declaration's trust, which is why the fixture writes the grant line.
const packsConsumerForeign = `module app exposing ()

use pack acme/foreign as seam

fn main() -> Int
{
  1
}
`

// packsForeignDeclHash parses the fixture's foreign declaration and returns
// its canonical hash — the same value check.ForeignHash computes at admission,
// so the tests pin enforcement against the real computation, not a digest
// copied from the manifest.
func packsForeignDeclHash(t *testing.T) string {
	t.Helper()
	f, err := syntax.Parse("seam.belay", []byte(packsForeignPackSrc))
	if err != nil {
		t.Fatalf("parse foreign pack source: %v", err)
	}
	for _, d := range f.Decls {
		if fd, ok := d.(*syntax.ForeignDecl); ok && fd.Name == "go.demo" {
			return check.ForeignHash(fd)
		}
	}
	t.Fatal("no go.demo foreign declaration in the fixture")
	return ""
}

// packsForeignFixture vendors acme/foreign with one foreign declaration and an
// authored contents listing, writes the consumer's trusted grant (the human's
// own line), and runs the install → lock loop, so the content pin is the one
// lock records, not one the test hand-writes. It returns the root and the
// consumer path, ready for `check`.
func packsForeignFixture(t *testing.T, contents []pack.Content) (root, consumer string) {
	t.Helper()
	root = t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(root, "vendor-src", "acme-foreign")
	writeVendoredPackContents(t, src, "acme/foreign", "v0.1.0", "",
		map[string]string{"src/seam.belay": packsForeignPackSrc}, nil, contents)
	consumer = filepath.Join(root, "src", "app.belay")
	writePackFixtureFile(t, consumer, packsConsumerForeign)
	writePackFixtureFile(t, filepath.Join(root, pack.TrustAuditFile),
		"trusted go.demo hash "+packsForeignDeclHash(t)+"\n")

	if code, _, stderr := runCLI(t, "", "packs", "install", "acme/foreign", "--from", src, "--root", root); code != 0 {
		t.Fatalf("install: exit %d, stderr %s", code, stderr)
	}
	if code, _, stderr := runCLI(t, "", "packs", "lock", consumer); code != 0 {
		t.Fatalf("lock: exit %d, stderr %s", code, stderr)
	}
	return root, consumer
}

// foreignContentsEntry renders one authored `foreign` contents entry for the
// fixture's declaration, with hash as the authored digest.
func foreignContentsEntry(hash string) pack.Content {
	return pack.Content{Kind: pack.KindForeign, Name: "go.demo", Hash: hash}
}

// packsForeignAuthoredHash returns the authored `contents` digest for the
// fixture's declaration: check.ForeignHash returns the bare sha256 hex the
// `trusted` audit line pins, so the manifest spelling adds the `sha256:`
// prefix the contents entry carries.
func packsForeignAuthoredHash(t *testing.T) string {
	t.Helper()
	return "sha256:" + packsForeignDeclHash(t)
}

// TestPacksForeignContentsMismatchRefused closes the content-hash gap: a
// manifest whose authored `foreign:<name>:<hash>` entry is not the resolved
// declaration's ForeignHash is refused at admission with E_PACK_MANIFEST
// naming the entry and both hashes. Locking alone cannot bless it: the pin
// covers the file set, and check is where the authored claim is checked.
func TestPacksForeignContentsMismatchRefused(t *testing.T) {
	wrong := "sha256:" + strings.Repeat("f", 64)
	_, consumer := packsForeignFixture(t, []pack.Content{foreignContentsEntry(wrong)})

	code, _, stderr := runCLI(t, "", "check", consumer)
	if code != 2 {
		t.Fatalf("check with a lying foreign hash: exit %d, want 2 (stderr %s)", code, stderr)
	}
	if !strings.Contains(stderr, "E_PACK_MANIFEST") {
		t.Fatalf("refusal is not E_PACK_MANIFEST:\n%s", stderr)
	}
	if !strings.Contains(stderr, "go.demo") ||
		!strings.Contains(stderr, wrong) ||
		!strings.Contains(stderr, packsForeignDeclHash(t)) {
		t.Fatalf("refusal does not name the entry and both hashes:\n%s", stderr)
	}
}

// TestPacksForeignContentsMatchAdmitted pins the green side of the same
// enforcement: an authored contents hash equal to the declaration's
// ForeignHash admits the pack, and the consumer checks green end to end.
func TestPacksForeignContentsMatchAdmitted(t *testing.T) {
	_, consumer := packsForeignFixture(t, []pack.Content{foreignContentsEntry(packsForeignAuthoredHash(t))})

	if code, _, stderr := runCLI(t, "", "check", consumer); code != 0 {
		t.Fatalf("check with an honest foreign hash: exit %d, stderr %s", code, stderr)
	}
}

// TestPacksForeignContentsUnlistedRefused pins the reverse direction of the
// same claim: a foreign declaration the manifest's contents listing never
// showed the human is refused, because a seam the reviewed manifest omitted
// is a seam the human could not have audited. The fixture runs the same
// install → lock loop as the other cases; only the authored listing is empty.
func TestPacksForeignContentsUnlistedRefused(t *testing.T) {
	_, consumer := packsForeignFixture(t, nil)

	code, _, stderr := runCLI(t, "", "check", consumer)
	if code != 2 {
		t.Fatalf("check with an unlisted foreign: exit %d, want 2 (stderr %s)", code, stderr)
	}
	if !strings.Contains(stderr, "E_PACK_MANIFEST") {
		t.Fatalf("refusal is not E_PACK_MANIFEST:\n%s", stderr)
	}
	if !strings.Contains(stderr, "go.demo") || !strings.Contains(stderr, "does not name it") {
		t.Fatalf("refusal does not name the unlisted foreign:\n%s", stderr)
	}
}

// TestPacksInstallAloneIsInert pins the separation of the consent events: an
// installed tree with no pin is still refused by check with E_PACK_UNPINNED.
// Install materializes bytes; it grants no trust.
func TestPacksInstallAloneIsInert(t *testing.T) {
	root, src, _ := packsInstallFixture(t, map[string]string{"src/auth.belay": packsInstallMintSrc})
	consumer := filepath.Join(root, "src", "app.belay")
	writePackFixtureFile(t, consumer, packsConsumerCallsPackItem)

	if code, _, stderr := runCLI(t, "", "packs", "install", "acme/auth", "--from", src, "--root", root); code != 0 {
		t.Fatalf("install: exit %d, stderr %s", code, stderr)
	}

	code, _, stderr := runCLI(t, "", "check", consumer)
	if code != 2 {
		t.Fatalf("check exit = %d, want 2 (stderr %s)", code, stderr)
	}
	if !strings.Contains(stderr, "E_PACK_UNPINNED") {
		t.Fatalf("installed-but-unpinned pack was not refused as unpinned:\n%s", stderr)
	}
}

// TestPacksInstallRefusesRemoteSource pins the v1 source shape: install copies
// a local directory and refuses a remote URL, because remote acquisition and
// the curated index are deferred with Q1.
func TestPacksInstallRefusesRemoteSource(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}

	code, _, stderr := runCLI(t, "", "packs", "install", "acme/auth", "--from", "https://example.com/acme-auth", "--root", root)
	if code != 2 {
		t.Fatalf("remote install exit = %d, want 2 (stderr %s)", code, stderr)
	}
	if !strings.Contains(stderr, "local pack directory") {
		t.Fatalf("refusal does not state the v1 source shape:\n%s", stderr)
	}
	if _, err := os.Stat(filepath.Join(root, "packs", "acme", "auth")); !os.IsNotExist(err) {
		t.Fatalf("remote refusal created a store entry (stat err %v)", err)
	}
}

// TestPacksInstallRequiresSource pins the argument rule: install names a pack
// and a local source; a missing --from is a usage refusal, not a silent no-op.
func TestPacksInstallRequiresSource(t *testing.T) {
	code, _, stderr := runCLI(t, "", "packs", "install", "acme/auth")
	if code != 2 {
		t.Fatalf("install without --from exit = %d, want 2 (stderr %s)", code, stderr)
	}
	if !strings.Contains(stderr, "--from is required") {
		t.Fatalf("refusal does not name the missing source:\n%s", stderr)
	}
}

// TestPacksLockRefusesRenamedStoreTree is the P8-S1-1 repro: the consumer asks
// for acme/auth, but the vendored directory `packs/acme/auth/` holds a tree
// whose manifest names acme/evil. Locking must refuse with E_PACK_MANIFEST
// naming BOTH names, and the pre-existing pin for acme/auth must survive
// byte-for-byte: a requested-but-failed pack is never treated as removed.
func TestPacksLockRefusesRenamedStoreTree(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	// The store path says acme/auth; the manifest inside says acme/evil.
	writeVendoredPack(t, filepath.Join(root, "packs", "acme", "auth"),
		"acme/evil", "v0.1.0", "",
		map[string]string{"src/auth.belay": "module auth exposing ()\n"}, nil)

	src := filepath.Join(root, "src", "app.belay")
	writePackFixtureFile(t, src, packsConsumerSrc)

	// A pre-existing pin for the name the project actually uses. The tree's own
	// hash is irrelevant: resolution must refuse on the name before any pin is
	// consulted or rewritten.
	pin := "pack acme/auth sha256:" + strings.Repeat("a", 64) + "\n"
	audit := filepath.Join(root, pack.TrustAuditFile)
	writePackFixtureFile(t, audit, pin)

	code, _, stderr := runCLI(t, "", "packs", "lock", src)
	if code != 2 {
		t.Fatalf("packs lock exit = %d, want 2 (stderr %s)", code, stderr)
	}
	if !strings.Contains(stderr, "E_PACK_MANIFEST") {
		t.Fatalf("refusal is not E_PACK_MANIFEST:\n%s", stderr)
	}
	for _, want := range []string{"acme/auth", "acme/evil"} {
		if !strings.Contains(stderr, want) {
			t.Errorf("refusal does not name %q:\n%s", want, stderr)
		}
	}

	after, err := os.ReadFile(audit)
	if err != nil {
		t.Fatalf("read audit file after refused lock: %v", err)
	}
	if string(after) != pin {
		t.Fatalf("refused lock changed the audit file:\ngot:\n%s\nwant:\n%s", after, pin)
	}
}

// TestPacksInstallRefusesSymlinkedSource pins P8-S1-2 at the install door: a
// symlinked --from is refused as E_PACK_MANIFEST (a pack is a file set, not a
// set of links) and nothing lands at the destination, because install loads and
// validates the source before writing.
func TestPacksInstallRefusesSymlinkedSource(t *testing.T) {
	root, srcReal, _ := packsInstallFixture(t, map[string]string{"src/auth.belay": packsInstallMintSrc})
	link := filepath.Join(root, "vendor-link")
	if err := os.Symlink(srcReal, link); err != nil {
		t.Fatalf("symlink %s -> %s: %v", link, srcReal, err)
	}

	dest := filepath.Join(root, "packs", "acme", "auth")
	code, _, stderr := runCLI(t, "", "packs", "install", "acme/auth", "--from", link, "--root", root)
	if code != 2 {
		t.Fatalf("symlinked install exit = %d, want 2 (stderr %s)", code, stderr)
	}
	if !strings.Contains(stderr, "E_PACK_MANIFEST") {
		t.Fatalf("refusal is not E_PACK_MANIFEST:\n%s", stderr)
	}
	if !strings.Contains(stderr, "symlink") {
		t.Fatalf("refusal does not explain the symlinked root:\n%s", stderr)
	}
	if _, err := os.Stat(dest); !os.IsNotExist(err) {
		t.Fatalf("symlinked install created a destination (stat err %v)", err)
	}
}
