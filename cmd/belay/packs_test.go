package main

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/belay-lang/belay/pack"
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
