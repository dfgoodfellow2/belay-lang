package main

// The belay/htmx pack through the real CLI doors. The test installs the
// SHIPPED pack tree (packs/belay/htmx/, the exact bytes a consumer would
// vendor), locks it, proves the consumer's check admits it (zero foreign
// entries — the pack carries Belay source only, so admission's
// verifyManifestForeigns has nothing to flag), and pins the example routes'
// run verdicts: the fragment door with the html escape, the four-slot HX-*
// header channel, and the fragment+count pattern — byte-for-byte, the way
// testdata/redteam/hx_fragment_route.belay pins the fragment.

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/belay-lang/belay/pack"
)

// belayHtmxPackDir is the real shipped pack tree this test installs, so the
// CLI flow exercises the exact bytes a consumer vendors.
const belayHtmxPackDir = "../../packs/belay/htmx"

// htmxConsumerSrc is the minimal consumer of the htmx pack: the `use pack`
// statement is where admission finds it, and the pack's three example routes
// travel with the admitted closure.
const htmxConsumerSrc = `module app exposing ()

use pack belay/htmx as htx

fn main() -> Int
{
  1
}
`

// copyBelayHtmxPack copies the shipped tree to dst (a source outside the
// vendored store, the shape install expects), then re-reads the copy the way
// every pack consumer does: pack.LoadDir validates the manifest and the
// recomputed content hash must equal the declared one. It returns the pack's
// content hash (the one pin line this pack needs — it has no foreign seam).
func copyBelayHtmxPack(t *testing.T, dst string) string {
	t.Helper()
	err := filepath.WalkDir(belayHtmxPackDir, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(belayHtmxPackDir, path)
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
	if m.Name != "belay/htmx" {
		t.Fatalf("copied manifest names %q, want belay/htmx", m.Name)
	}
	hash := pack.ContentHash(files, m.World)
	if hash != m.ContentHash {
		t.Fatalf("the shipped manifest's content hash does not match its bytes: declared %s, computed %s",
			m.ContentHash, hash)
	}
	if len(m.Contents) != 0 {
		t.Fatalf("copied manifest carries %d contents entries, want 0 (no foreign seam)", len(m.Contents))
	}
	return hash
}

// htmxProject lays out the project every htmx CLI case shares: a `.git`
// marker, the vendored pack source outside the store, the consumer at
// `<root>/src/app.belay`, and the human's `--as` grant (the fragment routes
// run anonymous; the fragment+count route takes a Principal).
func htmxProject(t *testing.T) (root, srcPath, hash string) {
	t.Helper()
	root = t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	hash = copyBelayHtmxPack(t, filepath.Join(root, "vendor-src", "belay-htmx"))
	srcPath = filepath.Join(root, "src", "app.belay")
	writePackFixtureFile(t, srcPath, htmxConsumerSrc)
	writePackFixtureFile(t, filepath.Join(root, ".belay-policy"), "grant --as\n")
	return root, srcPath, hash
}

// htmxPinnedProject is htmxProject with the CLI doors already walked: the
// shipped tree installed into the project's vendored store and the consumer
// locked against it. The run door (like check) admits packs only through a
// consumer pin, so every run-verdict case goes through the real flow.
func htmxPinnedProject(t *testing.T) (root, srcPath, hash string) {
	t.Helper()
	root, srcPath, hash = htmxProject(t)
	if code, _, stderr := runCLI(t, "", "packs", "install", "belay/htmx", "--from", filepath.Join(root, "vendor-src", "belay-htmx"), "--root", root); code != 0 {
		t.Fatalf("install: exit %d, stderr %s", code, stderr)
	}
	if code, _, stderr := runCLI(t, "", "packs", "lock", srcPath); code != 0 {
		t.Fatalf("lock: exit %d, stderr %s", code, stderr)
	}
	return root, srcPath, hash
}

// TestPacksHtmxInstallLockThenCheckGreen pins the vocabulary pack's whole
// human flow in one test: install materializes the shipped bytes and prints
// the recomputed content hash (the consent line), lock records the pack pin
// (the only audit line a no-foreign pack needs), and the consumer's check
// admits the pack with zero foreign entries flagged.
func TestPacksHtmxInstallLockThenCheckGreen(t *testing.T) {
	root, srcPath, hash := htmxProject(t)

	if code, stdout, stderr := runCLI(t, "", "packs", "install", "belay/htmx", "--from", filepath.Join(root, "vendor-src", "belay-htmx"), "--root", root); code != 0 {
		t.Fatalf("install: exit %d, stderr %s", code, stderr)
	} else if !strings.Contains(stdout, "content_hash "+hash) {
		t.Fatalf("install did not print the recomputed content hash %s:\n%s", hash, stdout)
	}
	if code, _, stderr := runCLI(t, "", "packs", "lock", srcPath); code != 0 {
		t.Fatalf("lock: exit %d, stderr %s", code, stderr)
	}

	audit, err := os.ReadFile(filepath.Join(root, pack.TrustAuditFile))
	if err != nil {
		t.Fatalf("read pin file: %v", err)
	}
	want := "pack belay/htmx " + hash + "\n"
	if !strings.Contains(string(audit), want) {
		t.Fatalf("audit file is missing the pack pin %q:\n%s", want, audit)
	}
	// Zero foreign entries means zero trusted lines: the pack's whole audit
	// story is the one pack pin.
	if strings.Contains(string(audit), "trusted ") {
		t.Fatalf("a no-foreign pack must carry no trusted line:\n%s", audit)
	}

	if code, _, stderr := runCLI(t, "", "check", srcPath); code != 0 {
		t.Fatalf("consumer check after install+lock: exit %d, stderr %s", code, stderr)
	}
}

// TestPacksHtmxExampleRouteVerdicts pins the example routes' verdicts through
// the run door, over the pack-admitted closure: the fragment door's escaped
// body, the header channel's body, and the fragment+count fragment — the
// verdict bytes the pack's README tells an adopter to expect.
func TestPacksHtmxExampleRouteVerdicts(t *testing.T) {
	_, srcPath, _ := htmxPinnedProject(t)

	code, stdout, stderr := runCLI(t, "", "run", "--route", "GET /note", "--json-body", `{"text":"a<b>&c>d"}`, srcPath)
	if code != 0 {
		t.Fatalf("GET /note: exit %d, stderr %s", code, stderr)
	}
	if !strings.Contains(stdout, "routes: 3 checked and dispatchable [GET /note, GET /note/refresh, GET /notes/count]\n") {
		t.Fatalf("preamble does not account the pack's three routes:\n%s", stdout)
	}
	if !strings.HasSuffix(stdout, "<ul class=\"notes\"><li>a&lt;b&gt;&amp;c&gt;d</li></ul>\n") {
		t.Fatalf("GET /note verdict not the escaped fragment:\n%s", stdout)
	}

	code, stdout, _ = runCLI(t, "", "run", "--route", "GET /note/refresh", "--json-body", `{"text":"<script>"}`, srcPath)
	if code != 0 {
		t.Fatalf("GET /note/refresh: exit %d, stderr %s", code, stderr)
	}
	if !strings.HasSuffix(stdout, "<span class=\"notes\">&lt;script&gt;</span>\n") {
		t.Fatalf("GET /note/refresh verdict not the escaped span:\n%s", stdout)
	}

	code, stdout, stderr = runCLI(t, "", "run", "--route", "GET /notes/count", "--as", "student", srcPath)
	if code != 0 {
		t.Fatalf("GET /notes/count: exit %d, stderr %s", code, stderr)
	}
	if !strings.HasSuffix(stdout, "<span class=\"note-count\">4</span>\n") {
		t.Fatalf("GET /notes/count verdict not the count fragment:\n%s", stdout)
	}
}

// TestPacksHtmxByteDriftRefused is the drift guard at the CLI door: one
// changed byte in the vendored tree after lock is refused at the consumer's
// check with the content-hash refusal naming the declared and the recomputed
// hashes — a changed byte is a re-hash event, never a silent admission.
func TestPacksHtmxByteDriftRefused(t *testing.T) {
	root, srcPath, hash := htmxPinnedProject(t)

	installed := filepath.Join(root, "packs", "belay", "htmx", "src", "htmx.belay")
	src, err := os.ReadFile(installed)
	if err != nil {
		t.Fatalf("read the installed pack source: %v", err)
	}
	writePackFixtureFile(t, installed, string(src)+"\n# drift\n")

	code, _, stderr := runCLI(t, "", "check", srcPath)
	if code != 2 {
		t.Fatalf("check with a drifted pack byte: exit %d, want 2 (stderr %s)", code, stderr)
	}
	if !strings.Contains(stderr, "E_PACK_MANIFEST") {
		t.Fatalf("refusal is not E_PACK_MANIFEST:\n%s", stderr)
	}
	if !strings.Contains(stderr, hash) {
		t.Fatalf("refusal does not name the declared hash %s:\n%s", hash, stderr)
	}
}
