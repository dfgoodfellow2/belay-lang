package secretsstore

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/crypto/chacha20poly1305"

	"github.com/belay-lang/belay/interp"
)

// Interface assertion: an opened store installs directly as a run's secret
// provisioning seam (interp.SecretStore), with no adapter and no cycle.
var _ interp.SecretStore = (*Handle)(nil)

// newStore initializes a store in a plain temp dir and returns (dir, path).
// The cwd fallback is what makes this work: a temp dir has no
// .belay-policy/.belay-audit/.git marker, so the store lands in the dir the
// caller named.
func newStore(t *testing.T, pass string) (dir, path string) {
	t.Helper()
	dir = t.TempDir()
	if err := Init(dir, pass); err != nil {
		t.Fatalf("Init: %v", err)
	}
	path = filepath.Join(dir, FileName)
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("store file missing after Init: %v", err)
	}
	return dir, path
}

// TestRoundTrip covers the whole lifecycle: init → set → open → lookup →
// list → close, in one plain temp dir.
func TestRoundTrip(t *testing.T) {
	dir, _ := newStore(t, "correct horse battery staple")

	if err := Set(dir, "correct horse battery staple", "api-key", "value-12345", false); err != nil {
		t.Fatalf("Set: %v", err)
	}

	h, err := Open(dir, "correct horse battery staple")
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	got, ok := h.Lookup("api-key")
	if !ok || got != "value-12345" {
		t.Fatalf("Lookup(api-key) = (%q, %v), want (%q, true)", got, ok, "value-12345")
	}
	if _, ok := h.Lookup("nope"); ok {
		t.Fatal("Lookup(nope) returned true; a miss must be false")
	}
	if names, err := List(dir); err != nil || len(names) != 1 || names[0] != "api-key" {
		t.Fatalf("List = %v, %v; want [api-key]", names, err)
	}
	h.Close()
	if _, ok := h.Lookup("api-key"); ok {
		t.Fatal("Lookup after Close returned true; Close must zero the values")
	}
}

// TestWrongPassphraseHonestRefusal: a wrong passphrase is a loud refusal —
// the canary did not unseal — never a garbage store, never silence.
func TestWrongPassphraseHonestRefusal(t *testing.T) {
	dir, _ := newStore(t, "right")
	if err := Set(dir, "right", "api-key", "value-12345", false); err != nil {
		t.Fatalf("Set: %v", err)
	}

	_, err := Open(dir, "wrong")
	if !errors.Is(err, ErrWrongPassphrase) {
		t.Fatalf("Open with wrong passphrase: err = %v, want ErrWrongPassphrase", err)
	}
	// Set is equally honest: it verifies through the canary before mutating.
	if err := Set(dir, "wrong", "other", "v", false); !errors.Is(err, ErrWrongPassphrase) {
		t.Fatalf("Set with wrong passphrase: err = %v, want ErrWrongPassphrase", err)
	}
	// The store is untouched by both refusals.
	names, err := List(dir)
	if err != nil || len(names) != 1 || names[0] != "api-key" {
		t.Fatalf("List after refusals = %v, %v; want [api-key] untouched", names, err)
	}
}

// TestCiphertextOnlyOnDisk reads the store file and asserts the plaintext
// value is nowhere in it, while the format header (magic, version), the
// salt, and the name-in-clear are all present exactly as documented.
func TestCiphertextOnlyOnDisk(t *testing.T) {
	dir, path := newStore(t, "right")
	const secretValue = "sk-live-attacker-reads-nothing-here"
	if err := Set(dir, "right", "api-key", secretValue, false); err != nil {
		t.Fatalf("Set: %v", err)
	}

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read store: %v", err)
	}

	// The plaintext value is absent — every byte of the file, checked.
	if bytes.Contains(raw, []byte(secretValue)) {
		t.Fatal("the plaintext value appears in the store file on disk")
	}
	// The value is not even present encoded in the obvious reversible forms.
	if bytes.Contains(raw, []byte(strings.ReplaceAll(secretValue, "-", ""))) {
		t.Fatal("a variant of the plaintext value appears in the store file")
	}

	// Format header: magic at [0:13], version u32 BE = 1 at [13:17].
	if !bytes.HasPrefix(raw, []byte("belay-secrets")) {
		t.Fatal("store file does not begin with the belay-secrets magic")
	}
	version := uint32(raw[13])<<24 | uint32(raw[14])<<16 | uint32(raw[15])<<8 | uint32(raw[16])
	if version != 1 {
		t.Fatalf("on-disk version = %d, want 1", version)
	}
	// Salt present (non-zero 16 bytes at [17:33]).
	if bytes.Equal(raw[17:33], make([]byte, 16)) {
		t.Fatal("the salt is all zeros; Init must salt from crypto/rand")
	}
	// Names-in-clear: the entry name is readable without a passphrase, the
	// documented trade-off.
	if !bytes.Contains(raw, []byte("api-key")) {
		t.Fatal("the entry name is not in the clear; List-without-passphrase is the documented trade-off")
	}
	// The value's ciphertext is the sealed form: the file must be longer than
	// header+name alone and the sealed bytes must not be the plaintext.
	if len(raw) <= len("belay-secrets")+4+16+24+48+4+2+len("api-key") {
		t.Fatalf("store file is only %d bytes; the sealed value is missing", len(raw))
	}
}

// TestGenerate: fresh crypto/rand each call (no determinism), overwrite
// refusal without force, and force overwrite.
func TestGenerate(t *testing.T) {
	dir, _ := newStore(t, "right")

	v1, err := Generate(dir, "right", "token", false)
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if len(v1) != 64 {
		t.Fatalf("generated value length = %d, want 64 (32 rand bytes hex-encoded)", len(v1))
	}
	v2, err := Generate(dir, "right", "token2", false)
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if v1 == v2 {
		t.Fatal("two generated credentials are identical; generation must be non-deterministic")
	}

	// Overwrite refusal without force.
	if _, err := Generate(dir, "right", "token", false); !errors.Is(err, ErrDuplicate) {
		t.Fatalf("regenerate without force: err = %v, want ErrDuplicate", err)
	}
	// The original survives the refusal.
	h, err := Open(dir, "right")
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if got, _ := h.Lookup("token"); got != v1 {
		t.Fatalf("token changed by refused regenerate: %q != %q", got, v1)
	}
	h.Close()

	// Force overwrites with a new value.
	v3, err := Generate(dir, "right", "token", true)
	if err != nil {
		t.Fatalf("Generate force: %v", err)
	}
	if v3 == v1 {
		t.Fatal("forced regenerate produced the same value")
	}
	h, err = Open(dir, "right")
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if got, _ := h.Lookup("token"); got != v3 {
		t.Fatalf("token after force = %q, want %q", got, v3)
	}
	h.Close()
}

// TestInitRefusesExisting: re-initializing is destruction, so it is refused.
func TestInitRefusesExisting(t *testing.T) {
	dir, _ := newStore(t, "right")
	if err := Init(dir, "other"); !errors.Is(err, ErrExists) {
		t.Fatalf("second Init: err = %v, want ErrExists", err)
	}
	// The first store still opens.
	if _, err := Open(dir, "right"); err != nil {
		t.Fatalf("Open after refused re-init: %v", err)
	}
}

// TestNoStore: a directory with no store and no ancestor store is ErrNoStore.
func TestNoStore(t *testing.T) {
	dir := t.TempDir()
	if _, err := Open(dir, "right"); !errors.Is(err, ErrNoStore) {
		t.Fatalf("Open with no store: err = %v, want ErrNoStore", err)
	}
	if _, err := List(dir); !errors.Is(err, ErrNoStore) {
		t.Fatalf("List with no store: err = %v, want ErrNoStore", err)
	}
}

// TestCorrupt: a truncated or mangled store is ErrCorrupt, never a partial
// store and never a wrong-passphrase report.
func TestCorrupt(t *testing.T) {
	dir, path := newStore(t, "right")
	if err := Set(dir, "right", "api-key", "value-12345", false); err != nil {
		t.Fatalf("Set: %v", err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read store: %v", err)
	}

	// Truncated.
	if err := os.WriteFile(path, raw[:len(raw)-8], 0600); err != nil {
		t.Fatalf("truncate: %v", err)
	}
	if _, err := Open(dir, "right"); !errors.Is(err, ErrCorrupt) {
		t.Fatalf("Open truncated store: err = %v, want ErrCorrupt", err)
	}

	// Wrong magic.
	bad := append([]byte("belay-bananas "), raw[13:]...)
	if err := os.WriteFile(path, bad, 0600); err != nil {
		t.Fatalf("rewrite: %v", err)
	}
	if _, err := Open(dir, "right"); !errors.Is(err, ErrCorrupt) {
		t.Fatalf("Open wrong-magic store: err = %v, want ErrCorrupt", err)
	}

	// Restore: the still-valid prefix bytes are gone, so re-init a fresh one
	// and flip a version byte instead.
	os.Remove(path)
	if err := Init(dir, "right"); err != nil {
		t.Fatalf("re-init: %v", err)
	}
	raw, err = os.ReadFile(path)
	if err != nil {
		t.Fatalf("read store: %v", err)
	}
	raw[15] = 2 // version u32 BE: 1 → 2
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatalf("rewrite: %v", err)
	}
	if _, err := Open(dir, "right"); !errors.Is(err, ErrCorrupt) {
		t.Fatalf("Open future-version store: err = %v, want ErrCorrupt", err)
	}
}

// TestDuplicateSetRefusal: Set mirrors Generate's overwrite discipline.
func TestDuplicateSetRefusal(t *testing.T) {
	dir, _ := newStore(t, "right")
	if err := Set(dir, "right", "api-key", "one", false); err != nil {
		t.Fatalf("Set: %v", err)
	}
	if err := Set(dir, "right", "api-key", "two", false); !errors.Is(err, ErrDuplicate) {
		t.Fatalf("duplicate Set: err = %v, want ErrDuplicate", err)
	}
	h, _ := Open(dir, "right")
	if got, _ := h.Lookup("api-key"); got != "one" {
		t.Fatalf("api-key = %q after refused duplicate; the original must survive", got)
	}
	h.Close()
	if err := Set(dir, "right", "api-key", "two", true); err != nil {
		t.Fatalf("forced Set: %v", err)
	}
	h, _ = Open(dir, "right")
	if got, _ := h.Lookup("api-key"); got != "two" {
		t.Fatalf("api-key = %q after forced overwrite, want two", got)
	}
	h.Close()
}

// TestResolveDirMarkerAndFallback: the store root is the nearest ancestor
// with a marker; with no marker anywhere, the starting dir is the fallback
// (documented, and what makes the CLI tests work in plain temp dirs).
func TestResolveDirMarkerAndFallback(t *testing.T) {
	base := t.TempDir()
	markerDir := filepath.Join(base, "proj")
	sub := filepath.Join(markerDir, "src", "deep")
	if err := os.MkdirAll(sub, 0755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}

	// With a .belay-policy marker at proj/, the store root is proj/.
	if err := os.WriteFile(filepath.Join(markerDir, ".belay-policy"), []byte("policy\n"), 0644); err != nil {
		t.Fatalf("write marker: %v", err)
	}
	if got, err := resolveDir(sub); err != nil || got != markerDir {
		t.Fatalf("resolveDir(sub) with marker = %q, %v; want %q", got, err, markerDir)
	}

	// The store created from a deep subdirectory lands at the marker root.
	if err := Init(sub, "right"); err != nil {
		t.Fatalf("Init from subdirectory: %v", err)
	}
	if _, err := os.Stat(filepath.Join(markerDir, FileName)); err != nil {
		t.Fatalf("store not at marker root: %v", err)
	}
	if _, err := os.Stat(filepath.Join(sub, FileName)); !os.IsNotExist(err) {
		t.Fatalf("store must not be created in the subdirectory (err = %v)", err)
	}

	// With no marker anywhere up the tree, the fallback is the start dir.
	plain := t.TempDir()
	got, err := resolveDir(plain)
	if err != nil || got != plain {
		t.Fatalf("resolveDir(plain) fallback = %q, %v; want %q", got, err, plain)
	}
}

// TestAtomicRewriteLeavesNoTemp: after any mutation the sibling temp file is
// gone — the rename either committed or did not.
func TestAtomicRewriteLeavesNoTemp(t *testing.T) {
	dir, path := newStore(t, "right")
	if err := Set(dir, "right", "api-key", "value-12345", false); err != nil {
		t.Fatalf("Set: %v", err)
	}
	if _, err := os.Stat(path + ".tmp"); !os.IsNotExist(err) {
		t.Fatalf("temp file survived the atomic rewrite (err = %v)", err)
	}
}

// loadStore reads and decodes the store file for in-place surgery by the
// splicing tests. The file must decode cleanly at this point; if it does
// not, the setup itself is broken and the test must not continue.
func loadStore(t *testing.T, path string) *store {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read store: %v", err)
	}
	s, err := decode(raw)
	if err != nil {
		t.Fatalf("decode valid store: %v", err)
	}
	return s
}

// TestSpliceRenameRefused (the pure AAD pin, pass-13 Probe 3): an attacker
// with write access to the file alone renames an entry — keeping its
// nonce+ciphertext byte-for-byte — so `Open` under the correct passphrase
// hands back admin's value under a low-privilege name. The name is bound as
// AEAD associated data, so the copied ciphertext does not verify under the
// new name and Open refuses with ErrCorrupt. Before the AAD binding this
// exact file opened green and Lookup("low_key") returned admin's value.
func TestSpliceRenameRefused(t *testing.T) {
	dir, path := newStore(t, "right")
	if err := Set(dir, "right", "admin_key", "admin-secret-0001", false); err != nil {
		t.Fatalf("Set admin_key: %v", err)
	}

	s := loadStore(t, path)
	if len(s.entries) != 1 {
		t.Fatalf("setup: %d entries, want 1", len(s.entries))
	}
	e, ok := s.entries["admin_key"]
	if !ok {
		t.Fatal("setup: admin_key missing")
	}
	// The splice: same nonce, same ciphertext, different name.
	delete(s.entries, "admin_key")
	s.entries["low_key"] = e

	if err := os.WriteFile(path, encode(s), 0600); err != nil {
		t.Fatalf("write spliced store: %v", err)
	}
	if _, err := Open(dir, "right"); !errors.Is(err, ErrCorrupt) {
		t.Fatalf("Open spliced (renamed-entry) store: err = %v, want ErrCorrupt", err)
	}
}

// TestSpliceCopyRefused (the full splice, pass-13 Probe 3): the attacker
// copies admin_key's nonce+ciphertext into low_key's slot — equal-length
// values make the ctLen patch a no-op — keeping both entries. The duplicate
// nonce is refused at parse time (the seen-nonce set, seeded with the
// canary's), and even without that gate the AAD binding would refuse the
// unseal. Either way: ErrCorrupt, never low_key returning admin's value.
func TestSpliceCopyRefused(t *testing.T) {
	dir, path := newStore(t, "right")
	// Equal-length values: the splice needs no length surgery, matching the
	// executed reproduction in the pass-13 findings.
	if err := Set(dir, "right", "admin_key", "admin-secret-0001", false); err != nil {
		t.Fatalf("Set admin_key: %v", err)
	}
	if err := Set(dir, "right", "low_key", "low-secret-00001", false); err != nil {
		t.Fatalf("Set low_key: %v", err)
	}

	// Sanity: the untouched store still opens — the surgery below, not the
	// round-trip, is what makes it corrupt.
	s := loadStore(t, path)
	if err := os.WriteFile(path, encode(s), 0600); err != nil {
		t.Fatalf("write unmodified store: %v", err)
	}
	h, err := Open(dir, "right")
	if err != nil {
		t.Fatalf("Open unmodified re-encoded store: %v", err)
	}
	if got, _ := h.Lookup("low_key"); got != "low-secret-00001" {
		t.Fatalf("low_key = %q before splicing; setup broken", got)
	}
	h.Close()

	// The splice: low_key inherits admin_key's nonce+ciphertext wholesale.
	s = loadStore(t, path)
	admin, ok := s.entries["admin_key"]
	if !ok {
		t.Fatal("setup: admin_key missing")
	}
	low, ok := s.entries["low_key"]
	if !ok {
		t.Fatal("setup: low_key missing")
	}
	low.nonce = admin.nonce
	low.ct = admin.ct
	s.entries["low_key"] = low

	if err := os.WriteFile(path, encode(s), 0600); err != nil {
		t.Fatalf("write spliced store: %v", err)
	}
	if _, err := Open(dir, "right"); !errors.Is(err, ErrCorrupt) {
		t.Fatalf("Open spliced (nonce+ct copy) store: err = %v, want ErrCorrupt", err)
	}
}

// TestEmptyValueRefused (pass-13 Probe 2's low observation): an empty value
// would seal as a found credential the door cannot distinguish from a real
// one, so Set refuses it before touching the store. The refusal leaves the
// store byte-identical.
func TestEmptyValueRefused(t *testing.T) {
	dir, path := newStore(t, "right")
	if err := Set(dir, "right", "api-key", "value-12345", false); err != nil {
		t.Fatalf("Set: %v", err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read store: %v", err)
	}

	if err := Set(dir, "right", "empty", "", false); !errors.Is(err, ErrEmptyValue) {
		t.Fatalf("Set with empty value: err = %v, want ErrEmptyValue", err)
	}
	// Even with --force the empty value is refused: force consents to
	// overwriting a live credential, not to sealing a lie.
	if err := Set(dir, "right", "empty", "", true); !errors.Is(err, ErrEmptyValue) {
		t.Fatalf("forced Set with empty value: err = %v, want ErrEmptyValue", err)
	}
	// The store is untouched and the empty name was never provisioned.
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read store after refusal: %v", err)
	}
	if !bytes.Equal(before, after) {
		t.Fatal("the store file changed across an empty-value refusal")
	}
	names, err := List(dir)
	if err != nil || len(names) != 1 || names[0] != "api-key" {
		t.Fatalf("List after empty-value refusals = %v, %v; want [api-key] untouched", names, err)
	}
}

// writeLegacyEraStore builds a store exactly as a pre-AAD belay wrote it:
// the canary nil-AAD (unchanged across the eras — it is this build's own
// Init output) and one entry sealed with no associated data at all, which is
// how every entry was sealed before the pass-13 AAD binding. The result is
// byte-layout-identical to a current store (same magic, same version byte 1,
// same sizes) and differs only in what the entry ciphertext is bound to.
func writeLegacyEraStore(t *testing.T, dir, pass, name, value string) {
	t.Helper()
	if err := Init(dir, pass); err != nil {
		t.Fatalf("Init: %v", err)
	}
	_, path, err := storePath(dir)
	if err != nil {
		t.Fatalf("storePath: %v", err)
	}
	s := loadStore(t, path)
	key := deriveKey(pass, s.salt)
	defer zero(key)
	aead, err := chacha20poly1305.NewX(key)
	if err != nil {
		t.Fatalf("aead: %v", err)
	}
	nonce, err := randBytes(nonceLen)
	if err != nil {
		t.Fatalf("nonce: %v", err)
	}
	// The pre-AAD seal: nil associated data.
	ct := aead.Seal(nil, nonce, []byte(value), nil)
	s.entries[name] = entry{nonce: nonce, ct: ct}
	if err := os.WriteFile(path, encode(s), 0600); err != nil {
		t.Fatalf("write legacy store: %v", err)
	}
}

// TestLegacyEraStoreEraMismatchNotCorrupt (the pass-13 follow-up pin): a
// pre-AAD v1 store opens with the honest era-mismatch sentinel — NOT
// ErrCorrupt ("an entry did not unseal under a verified key"), which read as
// a corrupt-store report for what is really a format-era mismatch. The
// canary's own unseal result discriminates the eras from a wrong passphrase:
// the canary is nil-AAD in both eras, so a wrong passphrase still refuses
// with ErrWrongPassphrase, and only a canary-verified key reaches the entry
// walk where the era surfaces.
func TestLegacyEraStoreEraMismatchNotCorrupt(t *testing.T) {
	dir := t.TempDir()
	writeLegacyEraStore(t, dir, "right", "api-key", "legacy-value")

	_, err := Open(dir, "right")
	if err == nil {
		t.Fatal("Open succeeded over a legacy-era store; it must refuse with the era mismatch")
	}
	if !errors.Is(err, ErrLegacyStore) {
		t.Fatalf("Open legacy store: err = %v, want ErrLegacyStore", err)
	}
	if errors.Is(err, ErrCorrupt) || errors.Is(err, ErrWrongPassphrase) {
		t.Fatalf("Open legacy store: err = %v; the era mismatch is neither corruption nor a wrong passphrase", err)
	}
	// The message names the era and the repair, so a human upgrading belay
	// can act on it instead of reporting a corrupt store.
	if !strings.Contains(err.Error(), "format era 1") || !strings.Contains(err.Error(), "belay secrets set") {
		t.Fatalf("ErrLegacyStore message does not name the era and the repair: %q", err.Error())
	}

	// The same legacy store under a wrong passphrase: the canary fails
	// first, so it is ErrWrongPassphrase — the eras never launder a wrong
	// key.
	if _, err := Open(dir, "wrong"); !errors.Is(err, ErrWrongPassphrase) {
		t.Fatalf("Open legacy store with wrong passphrase: err = %v, want ErrWrongPassphrase", err)
	}
}

// TestLegacyEraStoreSetMigrates: the repair named in ErrLegacyStore's
// message actually works. `belay secrets set` on a legacy store recovers the
// values under the canary-verified key (the nil-AAD retry) and sealAll
// re-seals every entry name-bound, so the store file leaves the call in the
// current era — no version bump, no separate migration command.
func TestLegacyEraStoreSetMigrates(t *testing.T) {
	dir := t.TempDir()
	writeLegacyEraStore(t, dir, "right", "api-key", "legacy-value")

	if err := Set(dir, "right", "extra", "new-value", false); err != nil {
		t.Fatalf("Set over a legacy store: %v", err)
	}

	// The migrated store opens cleanly and both values survive.
	h, err := Open(dir, "right")
	if err != nil {
		t.Fatalf("Open after migration: %v", err)
	}
	if got, ok := h.Lookup("api-key"); !ok || got != "legacy-value" {
		t.Fatalf("Lookup(api-key) after migration = (%q, %v), want (%q, true)", got, ok, "legacy-value")
	}
	if got, ok := h.Lookup("extra"); !ok || got != "new-value" {
		t.Fatalf("Lookup(extra) after migration = (%q, %v), want (%q, true)", got, ok, "new-value")
	}
	h.Close()
}

// TestCurrentEraStoreOpensCleanly pins the other side of the era
// discrimination: a store written by this build opens without error — the
// era-mismatch refusal must never leak onto a current-era store, and a
// current-era store must never be asked to re-provision.
func TestCurrentEraStoreOpensCleanly(t *testing.T) {
	dir, _ := newStore(t, "right")
	if err := Set(dir, "right", "api-key", "value-12345", false); err != nil {
		t.Fatalf("Set: %v", err)
	}
	h, err := Open(dir, "right")
	if err != nil {
		t.Fatalf("Open a current-era store: %v", err)
	}
	if got, ok := h.Lookup("api-key"); !ok || got != "value-12345" {
		t.Fatalf("Lookup(api-key) = (%q, %v), want (%q, true)", got, ok, "value-12345")
	}
	h.Close()
}
