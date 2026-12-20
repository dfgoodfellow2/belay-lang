package main

// Pack-ization increment 5: the belay/postgres engine pack through the real
// CLI doors. The test installs the SHIPPED pack tree (packs/belay/postgres/,
// the exact bytes a consumer would vendor), locks it, writes the human's
// trusted + binary lines, and proves the consumer's check admits the pack:
// the manifest's foreign hash matches the declaration the pack carries, the
// `engine: go.postgres` clause is admitted, and the three-pin audit story
// validates. No live Postgres is needed — this is the check surface.

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/belay-lang/belay/check"
	"github.com/belay-lang/belay/pack"
	"github.com/belay-lang/belay/syntax"
)

// belayPostgresPackDir is the real shipped pack tree this test installs, so
// the CLI flow exercises the exact bytes a consumer vendors.
const belayPostgresPackDir = "../../packs/belay/postgres"

// postgresConsumerSrc is the minimal consumer of the engine pack: the `use
// pack` statement is where admission finds it, and the pack's one declaration
// travels with the admitted closure.
const postgresConsumerSrc = `module app exposing ()

use pack belay/postgres as pg

fn main() -> Int
{
  1
}
`

// copyBelayPostgresPack copies the shipped tree to dst (a source outside the
// vendored store, the shape install expects), then re-reads the copy the way
// every pack consumer does: pack.LoadDir validates the manifest and the
// recomputed content hash must equal the declared one. It returns the pack's
// content hash (pin 1) and the declaration's ForeignHash (pin 2), both
// computed from the copied bytes the test actually installs.
func copyBelayPostgresPack(t *testing.T, dst string) (contentHash, foreignHash string) {
	t.Helper()
	err := filepath.WalkDir(belayPostgresPackDir, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(belayPostgresPackDir, path)
		if err != nil {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		writePackFixtureFile(t, filepath.Join(dst, rel), string(data))
		return nil
	})
	if err != nil {
		t.Fatalf("copy the shipped pack tree: %v", err)
	}

	m, files, err := pack.LoadDir(dst)
	if err != nil {
		t.Fatalf("load the copied pack tree: %v", err)
	}
	if m.Name != "belay/postgres" {
		t.Fatalf("copied manifest names %q, want belay/postgres", m.Name)
	}
	contentHash = pack.ContentHash(files, m.World)
	if contentHash != m.ContentHash {
		t.Fatalf("the shipped manifest's content hash does not match its bytes: declared %s, computed %s",
			m.ContentHash, contentHash)
	}

	foreignHash = ""
	for _, f := range files {
		if !strings.HasSuffix(f.Name, ".belay") {
			continue
		}
		f, err := syntax.Parse(f.Name, f.Bytes)
		if err != nil {
			t.Fatalf("parse the copied pack source: %v", err)
		}
		for _, d := range f.Decls {
			if fd, ok := d.(*syntax.ForeignDecl); ok && fd.Name == "go.postgres" {
				foreignHash = check.ForeignHash(fd)
			}
		}
	}
	if foreignHash == "" {
		t.Fatal("no go.postgres foreign declaration in the copied pack source")
	}
	// The authored claim and the declaration must already agree in the shipped
	// tree; the CLI doors below prove a consumer flow over that agreement.
	authored := ""
	for _, c := range m.Contents {
		if c.Kind == pack.KindForeign && c.Name == "go.postgres" {
			authored = c.Hash
		}
	}
	if authored != pack.ContentHashPrefix+foreignHash {
		t.Fatalf("shipped manifest foreign hash %s does not match the declaration %s",
			authored, pack.ContentHashPrefix+foreignHash)
	}
	return contentHash, foreignHash
}

// TestPacksPostgresInstallLockThenCheckGreen pins the engine pack's whole
// human flow in one test: install materializes the shipped bytes, lock records
// the pack pin (preserving the human's trusted line), and the consumer's check
// admits the pack — the manifest's foreign hash verified against the
// declaration, the engine clause inside the closed set, and the three-pin
// audit story intact in one `.belay-audit`.
func TestPacksPostgresInstallLockThenCheckGreen(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(root, "vendor-src", "belay-postgres")
	contentHash, foreignHash := copyBelayPostgresPack(t, src)

	consumer := filepath.Join(root, "src", "app.belay")
	writePackFixtureFile(t, consumer, postgresConsumerSrc)

	// Pins 2 and 3 are the human's own lines (check/audit.go's grammar): the
	// audited declaration's hash, and the binary_sha256 of the child the
	// operator built (`go build ./cmd/belay-db-pg`). A 64-hex digest stands in
	// for the build's digest — check never execs; the harness refuses a real
	// mismatch at run (interp's ForeignBinaryMismatch).
	binaryHash := strings.Repeat("ab", 32)
	writePackFixtureFile(t, filepath.Join(root, pack.TrustAuditFile),
		"trusted go.postgres hash "+foreignHash+" binary_sha256 "+binaryHash+"\n")

	if code, stdout, stderr := runCLI(t, "", "packs", "install", "belay/postgres", "--from", src, "--root", root); code != 0 {
		t.Fatalf("install: exit %d, stderr %s", code, stderr)
	} else if !strings.Contains(stdout, "content_hash "+contentHash) {
		t.Fatalf("install did not print the recomputed content hash %s:\n%s", contentHash, stdout)
	}
	if code, _, stderr := runCLI(t, "", "packs", "lock", consumer); code != 0 {
		t.Fatalf("lock: exit %d, stderr %s", code, stderr)
	}

	audit, err := os.ReadFile(filepath.Join(root, pack.TrustAuditFile))
	if err != nil {
		t.Fatalf("read pin file: %v", err)
	}
	// The three pins, two lines, one pack — all three must be present in the
	// same human-owned file after the flow.
	for _, want := range []string{
		"pack belay/postgres " + contentHash,
		"trusted go.postgres hash " + foreignHash,
		"binary_sha256 " + binaryHash,
	} {
		if !strings.Contains(string(audit), want) {
			t.Fatalf("audit file is missing the pin %q:\n%s", want, audit)
		}
	}

	// The same file's two surfaces agree: the grant parser and the pin parser.
	grants := check.ParseAuditEntries(audit)
	if g, ok := grants["go.postgres"]; !ok || g.DeclarationSHA256 != foreignHash {
		t.Fatalf("the written audit file does not grant go.postgres at its ForeignHash:\n%s", audit)
	}
	pins, err := check.ParseAuditPins(audit)
	if err != nil {
		t.Fatalf("parse the written pack pins: %v", err)
	}
	if hash, ok := pins.Lookup("belay/postgres"); !ok || hash != contentHash {
		t.Fatalf("the written audit file does not pin belay/postgres at %s:\n%s", contentHash, audit)
	}

	if code, _, stderr := runCLI(t, "", "check", consumer); code != 0 {
		t.Fatalf("consumer check after install+lock: exit %d, stderr %s", code, stderr)
	}
}

// TestPacksPostgresWrongForeignHashRefused pins the authored-claim refusal for
// the engine pack specifically: a vendored tree whose manifest lies about the
// declaration's ForeignHash (a hand-edited byte-level forgery of the shipped
// manifest) is refused at check with E_PACK_MANIFEST naming go.postgres and
// BOTH hashes — authored == declaration is enforced, not decorative.
func TestPacksPostgresWrongForeignHashRefused(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(root, "vendor-src", "belay-postgres")
	_, foreignHash := copyBelayPostgresPack(t, src)

	// Forge the authored foreign hash in the copied tree's manifest: the
	// contents listing no longer matches the declaration the pack carries.
	// The content hash must be re-declared over the forged bytes, so this is
	// exactly the tamper a malicious vendor can perform — and admission must
	// catch it at the foreign claim, not only at the file set.
	manifestPath := filepath.Join(src, pack.ManifestFile)
	manifestRaw, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatalf("read manifest: %v", err)
	}
	wrong := strings.Repeat("f", 64)
	forged := strings.Replace(string(manifestRaw), foreignHash, wrong, 1)
	if forged == string(manifestRaw) {
		t.Fatal("forging the manifest changed nothing")
	}
	writePackFixtureFile(t, manifestPath, forged)

	// The forged tree needs a self-consistent content hash so the refusal is
	// the foreign claim's, not the file set's.
	rebuildShippedPackManifest(t, src, wrong)

	consumer := filepath.Join(root, "src", "app.belay")
	writePackFixtureFile(t, consumer, postgresConsumerSrc)
	writePackFixtureFile(t, filepath.Join(root, pack.TrustAuditFile),
		"trusted go.postgres hash "+foreignHash+"\n")

	if code, _, stderr := runCLI(t, "", "packs", "install", "belay/postgres", "--from", src, "--root", root); code != 0 {
		t.Fatalf("install of the self-consistent forged tree: exit %d, stderr %s", code, stderr)
	}
	if code, _, stderr := runCLI(t, "", "packs", "lock", consumer); code != 0 {
		t.Fatalf("lock: exit %d, stderr %s", code, stderr)
	}

	code, _, stderr := runCLI(t, "", "check", consumer)
	if code != 2 {
		t.Fatalf("check with a lying foreign hash: exit %d, want 2 (stderr %s)", code, stderr)
	}
	if !strings.Contains(stderr, "E_PACK_MANIFEST") {
		t.Fatalf("refusal is not E_PACK_MANIFEST:\n%s", stderr)
	}
	if !strings.Contains(stderr, "go.postgres") || !strings.Contains(stderr, wrong) || !strings.Contains(stderr, foreignHash) {
		t.Fatalf("refusal does not name the entry and both hashes:\n%s", stderr)
	}
}

// rebuildShippedPackManifest re-encodes the copied tree's pack.manifest with a
// new contents hash for go.postgres and a recomputed content hash over the
// tree's files, keeping the forgery self-consistent the way a real vendor
// would have to. (The manifest is canonical pack/v1; this helper is the
// test-only author the shipped tree does not need.)
func rebuildShippedPackManifest(t *testing.T, dir, foreignHash string) {
	t.Helper()
	m, files, err := pack.LoadDir(dir)
	if err != nil {
		t.Fatalf("reload the forged tree: %v", err)
	}
	contents := make([]pack.Content, 0, len(m.Contents))
	for _, c := range m.Contents {
		if c.Kind == pack.KindForeign && c.Name == "go.postgres" {
			c.Hash = pack.ContentHashPrefix + foreignHash
		}
		contents = append(contents, c)
	}
	built := &pack.Manifest{
		Name:        m.Name,
		Version:     m.Version,
		ContentHash: pack.ContentHash(files, m.World),
		World:       m.World,
		Contents:    contents,
		Requires:    m.Requires,
	}
	raw, err := built.Encode()
	if err != nil {
		t.Fatalf("encode the forged manifest: %v", err)
	}
	writePackFixtureFile(t, filepath.Join(dir, pack.ManifestFile), string(raw))
}
