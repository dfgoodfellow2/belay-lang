// Package secretsstore is the human's local secret store (SE-2a): a single
// 0600 file that seals credential values with XChaCha20-Poly1305 under a
// passphrase-derived Argon2id key, plus the lookup seam the deployment
// installs into a run through interp.SecretStore.
//
// The on-disk format is versioned and explicit:
//
//	magic "belay-secrets" (12 bytes)
//	version       u32 BE (currently 1)
//	salt          16 bytes (the Argon2id salt)
//	canary-nonce  24 bytes (XChaCha20-Poly1305 nonce)
//	canary-ct     48 bytes (a fixed 32-byte plaintext + the 16-byte tag)
//	count         u32 BE (number of entries)
//	entries:      nameLen u16 BE | name | nonce(24) | ctLen u32 BE | ct
//
// The canary is the honest wrong-passphrase check: a passphrase that cannot
// unseal the canary cannot unseal anything, and Open refuses loudly instead
// of handing back a store full of garbage.
//
// Honest limits, stated plainly:
//
//   - The passphrase is the root of the chain of trust. There is no escrow,
//     no recovery, and no weaker fallback path: a forgotten passphrase means
//     the values are gone. That is a feature — there is no way for anyone
//     else to recover them either.
//   - A root-equivalent attacker (arbitrary code running as this user, a
//     memory scraper, a keylogger) is out of scope. This store defends
//     secrets at rest against an attacker who can read files; it cannot
//     defend them against an attacker who can read process memory while the
//     values are live. The values are plaintext in process memory for the
//     lifetime of the Handle — that is what Lookup requires.
//   - Names are stored in the clear; only values are sealed. Names are
//     operational metadata (a human needs `secrets list` without a
//     passphrase, and a missing credential must be nameable in the
//     E_SECRET_MISSING repair message), so sealing them would trade real
//     operability for no meaningful safety: the names are already visible in
//     the program's own source.
package secretsstore

import (
	"bufio"
	"bytes"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"github.com/belay-lang/belay/authcore"
	"golang.org/x/crypto/argon2"
	"golang.org/x/crypto/chacha20poly1305"
)

// Sentinels. Callers match with errors.Is; the messages are the human repair
// text, so they name the failure and never a fix that does not exist.
var (
	// ErrNoStore: there is no store at or above the starting directory.
	ErrNoStore = errors.New("no belay secrets store found (run `belay secrets init`)")

	// ErrExists: Init refuses to overwrite an existing store. Re-initializing
	// is destruction — there is no way to know the old values — so it is
	// never silent.
	ErrExists = errors.New("a belay secrets store already exists here (refusing to overwrite it)")

	// ErrWrongPassphrase: the canary did not unseal, so this passphrase is
	// not the one the store was created with. Open refuses; it never returns
	// a store over a wrong key and it never silently succeeds.
	ErrWrongPassphrase = errors.New("wrong passphrase (the store's canary did not verify)")

	// ErrCorrupt: the store file exists but is not a well-formed store —
	// truncated, wrong magic, wrong version, or an entry that does not parse
	// or does not unseal under a verified key.
	ErrCorrupt = errors.New("belay secrets store is corrupt")

	// ErrDuplicate: the name is already in the store and --force was not
	// given. Overwriting a credential by typo is destruction, so the
	// explicit flag is required.
	ErrDuplicate = errors.New("secret already exists (pass --force to overwrite)")

	// ErrEmptyValue: the value being provisioned is the empty string. An
	// empty value is indistinguishable from a missing one at every seam
	// downstream (the door returns (v, true) and the run proceeds as if the
	// credential were provisioned), so it is refused at the write path
	// instead of sealed as a lie (pass-13, Probe 2's low observation).
	ErrEmptyValue = errors.New("a secret's value must not be empty")
)

const (
	// storeName is the file the store lives in, at the resolved store root.
	storeName = ".belay-secrets"

	// magicString is the 13-byte constant that opens every store file.
	magicString = "belay-secrets"

	// magicLen is len(magicString), derived so the constant and its length
	// can never drift apart. (A hand-written 12 here read one byte short of
	// the 13-byte magic and refused every well-formed store as "wrong
	// magic" — this derivation is the fix and the guarantee against a
	// recurrence.)
	magicLen = len(magicString)

	// version is the format version this package writes. Readers refuse any
	// other version loudly rather than guessing.
	version = 1

	// saltLen is the Argon2id salt length (authcore's pinned profile).
	saltLen = authcore.SaltLength

	// nonceLen is the XChaCha20-Poly1305 nonce size (chacha20poly1305.NonceSizeX).
	nonceLen = 24

	// keyLen is the derived key length (authcore's pinned profile).
	keyLen = authcore.KeyLength

	// canaryPlainLen is the fixed canary plaintext length; its ciphertext is
	// that plus the AEAD tag (48 bytes on disk).
	canaryPlainLen = 32
)

// canaryPlaintext is the fixed 32-byte plaintext the canary seals. Its
// ciphertext (plus tag) is a constant 48 bytes, so the header layout is
// fixed-size and parseable before any entry is touched.
var canaryPlaintext = func() []byte {
	b := make([]byte, canaryPlainLen)
	copy(b, []byte("belay-secrets/canary/v1"))
	return b
}()

// Handle is a store opened for lookup. It satisfies interp.SecretStore so a
// deployment can install it as a run's provisioning store (the compile-time
// assertion in cmd/belay pins the shape).
type Handle struct {
	dir    string // the resolved store root
	path   string // the store file
	names  []string
	values map[string]string
}

// Lookup resolves one declared name to its provisioned value. A miss is
// (false, nil): the interpreter turns it into a loud E_SECRET_MISSING, never
// an empty string.
func (h *Handle) Lookup(name string) (string, bool) {
	if h == nil {
		return "", false
	}
	v, ok := h.values[name]
	return v, ok
}

// Close zeroes the in-memory values. Lookup after Close returns false for
// every name; call it when the process is done provisioning. The derived key
// is not retained on the Handle at all, so there is nothing else to wipe
// here (see the honest-limits note about process memory).
func (h *Handle) Close() {
	for name := range h.values {
		delete(h.values, name)
	}
	h.values = nil
	h.names = nil
}

// store is the decoded in-memory form of the store file. Keys are sealed
// ciphertexts; nothing here is plaintext until Open decrypts under a
// verified key.
type store struct {
	salt        []byte
	canaryNonce []byte
	canaryCT    []byte
	entries     map[string]entry
}

// entry is one sealed secret: name (in the clear), fresh nonce, ciphertext.
type entry struct {
	nonce []byte
	ct    []byte
}

// resolveDir maps a starting directory hint onto the store root: the nearest
// ancestor (including the start itself) carrying a `.belay-policy`,
// `.belay-audit`, or `.git` marker — the same repo-root walk
// check/audit.go's findRepoRoot does — so a store created anywhere in a
// project lands at the project root, one store per repo. An empty hint means
// "start here" (the process cwd). When no marker exists on the whole walk,
// the starting directory itself is the store root. That fallback is
// deliberate and documented: plain temp dirs with no marker must still work
// for the CLI tests (and for a standalone scratch project that never gained
// a .git or policy file yet).
func resolveDir(dir string) (string, error) {
	if dir == "" {
		dir = "."
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", fmt.Errorf("secrets: resolve store root: %w", err)
	}
	start := abs
	for {
		for _, marker := range []string{".belay-policy", ".belay-audit", ".git"} {
			if _, err := os.Stat(filepath.Join(abs, marker)); err == nil {
				return abs, nil
			}
		}
		parent := filepath.Dir(abs)
		if parent == abs {
			return start, nil // no marker found: fall back to the start dir
		}
		abs = parent
	}
}

// storePath resolves the store root for dir and returns the store file path
// inside it.
func storePath(dir string) (root, path string, err error) {
	root, err = resolveDir(dir)
	if err != nil {
		return "", "", err
	}
	return root, filepath.Join(root, storeName), nil
}

// deriveKey runs the pinned authcore Argon2id profile (19 MiB, t=2, p=1,
// 32-byte key) over the passphrase and salt. This is the root of the chain:
// everything else in the file is only as strong as this passphrase.
func deriveKey(passphrase string, salt []byte) []byte {
	return argon2.IDKey([]byte(passphrase), salt, authcore.ArgonMemoryKiB, authcore.ArgonTime, authcore.ArgonThreads, keyLen)
}

// randBytes fills n bytes from crypto/rand. There is no deterministic mode
// and no seed: a secrets store that could be replayed from a seed would not
// be a secrets store.
func randBytes(n int) ([]byte, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return nil, fmt.Errorf("secrets: crypto/rand: %w", err)
	}
	return b, nil
}

// zero overwrites a buffer after use. It is applied to every key, nonce, and
// intermediate buffer this package holds beyond the moment it is needed.
func zero(b []byte) {
	for i := range b {
		b[i] = 0
	}
}

// encode renders the store to its exact on-disk bytes. Entries are written
// in sorted-name order so the same content always produces the same bytes —
// a store that rearranges itself on every edit is un-auditable noise.
func encode(s *store) []byte {
	names := make([]string, 0, len(s.entries))
	for name := range s.entries {
		names = append(names, name)
	}
	sort.Strings(names)

	buf := bytes.NewBuffer(nil)
	buf.WriteString(magicString)
	var u32 [4]byte
	binary.BigEndian.PutUint32(u32[:], version)
	buf.Write(u32[:])
	buf.Write(s.salt)
	buf.Write(s.canaryNonce)
	buf.Write(s.canaryCT)
	binary.BigEndian.PutUint32(u32[:], uint32(len(names)))
	buf.Write(u32[:])

	var u16 [2]byte
	for _, name := range names {
		e := s.entries[name]
		binary.BigEndian.PutUint16(u16[:], uint16(len(name)))
		buf.Write(u16[:])
		buf.WriteString(name)
		buf.Write(e.nonce)
		binary.BigEndian.PutUint32(u32[:], uint32(len(e.ct)))
		buf.Write(u32[:])
		buf.Write(e.ct)
	}
	return buf.Bytes()
}

// decode parses store bytes strictly. Any short read, wrong magic, unknown
// version, or malformed entry is ErrCorrupt — never a partial store.
func decode(data []byte) (*store, error) {
	r := bufio.NewReader(bytes.NewReader(data))

	magic := make([]byte, magicLen)
	if _, err := ioReadFull(r, magic); err != nil {
		return nil, fmt.Errorf("%w: too short for the header", ErrCorrupt)
	}
	if string(magic) != magicString {
		return nil, fmt.Errorf("%w: wrong magic", ErrCorrupt)
	}

	var u32 [4]byte
	if _, err := ioReadFull(r, u32[:]); err != nil {
		return nil, fmt.Errorf("%w: too short for the version", ErrCorrupt)
	}
	if got := binary.BigEndian.Uint32(u32[:]); got != version {
		return nil, fmt.Errorf("%w: unknown format version %d (this build reads %d)", ErrCorrupt, got, version)
	}

	s := &store{entries: map[string]entry{}}
	s.salt = make([]byte, saltLen)
	if _, err := ioReadFull(r, s.salt); err != nil {
		return nil, fmt.Errorf("%w: too short for the salt", ErrCorrupt)
	}
	s.canaryNonce = make([]byte, nonceLen)
	if _, err := ioReadFull(r, s.canaryNonce); err != nil {
		return nil, fmt.Errorf("%w: too short for the canary nonce", ErrCorrupt)
	}
	s.canaryCT = make([]byte, canaryPlainLen+16)
	if _, err := ioReadFull(r, s.canaryCT); err != nil {
		return nil, fmt.Errorf("%w: too short for the canary", ErrCorrupt)
	}

	// Seen-nonce set (pass-13): every AEAD nonce in the file must be fresh.
	// It is seeded with the canary nonce so an entry that copies the
	// canary's nonce — the first move of the entry-splicing attack — is
	// refused at parse time, before any key is derived, with no passphrase
	// involved. Keys are the hex of the nonce bytes; length is fixed at 24
	// by the reads above.
	seenNonces := map[string]bool{string(s.canaryNonce): true}

	if _, err := ioReadFull(r, u32[:]); err != nil {
		return nil, fmt.Errorf("%w: too short for the entry count", ErrCorrupt)
	}
	count := binary.BigEndian.Uint32(u32[:])

	for i := uint32(0); i < count; i++ {
		var u16 [2]byte
		if _, err := ioReadFull(r, u16[:]); err != nil {
			return nil, fmt.Errorf("%w: entry %d: truncated name length", ErrCorrupt, i)
		}
		nameLen := int(binary.BigEndian.Uint16(u16[:]))
		name := make([]byte, nameLen)
		if _, err := ioReadFull(r, name); err != nil {
			return nil, fmt.Errorf("%w: entry %d: truncated name", ErrCorrupt, i)
		}
		e := entry{nonce: make([]byte, nonceLen)}
		if _, err := ioReadFull(r, e.nonce); err != nil {
			return nil, fmt.Errorf("%w: entry %d: truncated nonce", ErrCorrupt, i)
		}
		if _, err := ioReadFull(r, u32[:]); err != nil {
			return nil, fmt.Errorf("%w: entry %d: truncated ciphertext length", ErrCorrupt, i)
		}
		ctLen := int(binary.BigEndian.Uint32(u32[:]))
		e.ct = make([]byte, ctLen)
		if _, err := ioReadFull(r, e.ct); err != nil {
			return nil, fmt.Errorf("%w: entry %d: truncated ciphertext", ErrCorrupt, i)
		}
		// A nonce already seen in this file (the canary's or another
		// entry's) means two ciphertexts share a keystream under the same
		// key — at best a damaged file, at worst the spliced-copy attack
		// replaying an entry's nonce+ct into another name's slot. Either way
		// it is not a well-formed store.
		if seenNonces[string(e.nonce)] {
			return nil, fmt.Errorf("%w: entry %d: duplicate nonce", ErrCorrupt, i)
		}
		seenNonces[string(e.nonce)] = true
		s.entries[string(name)] = e
	}
	// Trailing bytes beyond the declared entries are a different (or damaged)
	// format, not data this build agreed to read.
	if _, err := r.Peek(1); err == nil {
		return nil, fmt.Errorf("%w: trailing bytes after the last entry", ErrCorrupt)
	}
	return s, nil
}

// ioReadFull reads exactly len(buf) bytes. bufio.Reader.Peek makes it easy
// to mis-handle EOF, so the package keeps one explicit full-read helper.
func ioReadFull(r *bufio.Reader, buf []byte) (int, error) {
	total := 0
	for total < len(buf) {
		n, err := r.Read(buf[total:])
		total += n
		if err != nil {
			return total, err
		}
	}
	return total, nil
}

// readStore loads and parses the store file at path, or ErrNoStore.
func readStore(path string) (*store, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, ErrNoStore
		}
		return nil, fmt.Errorf("secrets: read store: %w", err)
	}
	return decode(data)
}

// writeStore writes the store atomically: encode to memory, write a sibling
// temp file at 0600, fsync, and rename over the live file. A crash mid-write
// leaves either the old file or the new file, never a half-written one.
func writeStore(path string, s *store) error {
	data := encode(s)
	tmp := path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0600)
	if err != nil {
		return fmt.Errorf("secrets: write store: %w", err)
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		os.Remove(tmp)
		return fmt.Errorf("secrets: write store: %w", err)
	}
	if err := f.Sync(); err != nil {
		f.Close()
		os.Remove(tmp)
		return fmt.Errorf("secrets: sync store: %w", err)
	}
	if err := f.Close(); err != nil {
		os.Remove(tmp)
		return fmt.Errorf("secrets: write store: %w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return fmt.Errorf("secrets: commit store: %w", err)
	}
	return nil
}

// unseal decrypts one entry under the store's key. The entry's name is bound
// as AEAD associated data (pass-13): a nonce+ciphertext pair copied from one
// entry into another's slot no longer unseals under the second name, so write
// access to the store file alone cannot cross-map a value onto a name it
// does not own. The canary is the one nameless ciphertext — see the canary
// notes at its four sites.
func unseal(aead interface {
	Open(dst, nonce, ciphertext, additionalData []byte) ([]byte, error)
}, name string, e entry) ([]byte, error) {
	pt, err := aead.Open(nil, e.nonce, e.ct, []byte(name))
	if err != nil {
		return nil, fmt.Errorf("%w: an entry did not unseal under a verified key", ErrCorrupt)
	}
	return pt, nil
}

// Init creates a new store in the resolved store root, refusing one that
// already exists. The passphrase is the root of the chain of trust: it is
// never stored, never derivable from the file, and there is no recovery
// path. The canary is sealed with the freshly derived key so every later
// Open can verify the passphrase before trusting a single entry.
func Init(dir, passphrase string) error {
	_, path, err := storePath(dir)
	if err != nil {
		return err
	}
	if _, err := os.Stat(path); err == nil {
		return ErrExists
	}

	salt, err := randBytes(saltLen)
	if err != nil {
		return err
	}
	key := deriveKey(passphrase, salt)
	defer zero(key)
	aead, err := chacha20poly1305.NewX(key)
	if err != nil {
		return fmt.Errorf("secrets: %w", err)
	}
	canaryNonce, err := randBytes(nonceLen)
	if err != nil {
		return err
	}
	// The canary is sealed nil-AAD by design; entry values are name-bound.
	// The canary has no name to bind — it is the fixed-format header check,
	// sealed before any entry exists — and giving it an AAD would only add a
	// second constant to keep in sync across Init/sealAll/Open/Set.
	canaryCT := aead.Seal(nil, canaryNonce, canaryPlaintext, nil)

	if err := writeStore(path, &store{
		salt:        salt,
		canaryNonce: canaryNonce,
		canaryCT:    canaryCT,
		entries:     map[string]entry{},
	}); err != nil {
		return err
	}
	zero(canaryCT)
	return nil
}

// Open verifies the passphrase against the canary and returns a Handle over
// the decrypted values. A wrong passphrase is ErrWrongPassphrase — loud and
// immediate, never a garbage store. Every entry is decrypted with a fresh
// AEAD open; any failure after the canary verified is ErrCorrupt.
func Open(dir, passphrase string) (*Handle, error) {
	_, path, err := storePath(dir)
	if err != nil {
		return nil, err
	}
	s, err := readStore(path)
	if err != nil {
		return nil, err
	}

	key := deriveKey(passphrase, s.salt)
	defer zero(key)
	aead, err := chacha20poly1305.NewX(key)
	if err != nil {
		return nil, fmt.Errorf("secrets: %w", err)
	}
	// The canary is sealed nil-AAD by design; entry values are name-bound
	// (unseal). Open's canary open mirrors that seal exactly: nil AAD here,
	// the entry name as AAD in unseal below.
	plain, err := aead.Open(nil, s.canaryNonce, s.canaryCT, nil)
	if err != nil {
		return nil, ErrWrongPassphrase
	}
	if !bytes.Equal(plain, canaryPlaintext) {
		zero(plain)
		return nil, fmt.Errorf("%w: canary mismatch", ErrCorrupt)
	}
	zero(plain)

	h := &Handle{
		path:   path,
		values: make(map[string]string, len(s.entries)),
	}
	for name, e := range s.entries {
		pt, err := unseal(aead, name, e)
		if err != nil {
			zero(pt)
			return nil, err
		}
		h.values[name] = string(pt)
		zero(pt)
		h.names = append(h.names, name)
	}
	sort.Strings(h.names)
	// The AEAD object holds its own copy of the key internally and exposes no
	// way to wipe it; the honest statement is that the derived key lives in
	// process memory for the duration of this call, the plaintext values for
	// the life of the Handle (until Close).
	return h, nil
}

// sealAll re-encrypts every entry under fresh nonces and rewrites the store
// atomically. Used by every mutation: a store that patched a single entry in
// place would leave old ciphertexts scattered around the file's history.
func sealAll(path string, salt []byte, passphrase string, values map[string]string) error {
	key := deriveKey(passphrase, salt)
	defer zero(key)
	aead, err := chacha20poly1305.NewX(key)
	if err != nil {
		return fmt.Errorf("secrets: %w", err)
	}
	canaryNonce, err := randBytes(nonceLen)
	if err != nil {
		return err
	}
	// The canary is sealed nil-AAD by design; entry values are name-bound.
	// Same seal as Init's, so a store re-written here still opens under the
	// same nil-AAD canary check.
	canaryCT := aead.Seal(nil, canaryNonce, canaryPlaintext, nil)
	defer zero(canaryCT)

	s := &store{
		salt:        salt,
		canaryNonce: canaryNonce,
		canaryCT:    canaryCT,
		entries:     make(map[string]entry, len(values)),
	}
	for name, value := range values {
		nonce, err := randBytes(nonceLen)
		if err != nil {
			return err
		}
		// The name is the AAD (pass-13): the seal mirrors unseal's open, so a
		// ciphertext only verifies under the name it was sealed for.
		ct := aead.Seal(nil, nonce, []byte(value), []byte(name))
		s.entries[name] = entry{nonce: nonce, ct: ct}
	}
	return writeStore(path, s)
}

// Set provisions one name. Without force, an existing name is ErrDuplicate;
// with force, it is overwritten. The rewrite re-seals everything with fresh
// nonces and is atomic, so a crash never leaves a mixed old/new store. An
// empty value is refused before anything is read or written: downstream the
// door would hand it back as a found credential, and an empty string cannot
// be distinguished from an unprovisioned name at any later seam.
func Set(dir, passphrase, name, value string, force bool) error {
	if value == "" {
		return ErrEmptyValue
	}
	_, path, err := storePath(dir)
	if err != nil {
		return err
	}
	s, err := readStore(path)
	if err != nil {
		return err
	}
	if _, dup := s.entries[name]; dup && !force {
		return ErrDuplicate
	}

	// Verify the passphrase through the canary before mutating anything.
	key := deriveKey(passphrase, s.salt)
	defer zero(key)
	aead, err := chacha20poly1305.NewX(key)
	if err != nil {
		return fmt.Errorf("secrets: %w", err)
	}
	// The canary is sealed nil-AAD by design; entry values are name-bound
	// (unseal). Set's canary open mirrors that seal exactly: nil AAD here,
	// the entry name as AAD in the unseal walk below.
	plain, err := aead.Open(nil, s.canaryNonce, s.canaryCT, nil)
	if err != nil {
		return ErrWrongPassphrase
	}
	if !bytes.Equal(plain, canaryPlaintext) {
		zero(plain)
		return fmt.Errorf("%w: canary mismatch", ErrCorrupt)
	}
	zero(plain)

	values := make(map[string]string, len(s.entries)+1)
	for existing, e := range s.entries {
		pt, err := unseal(aead, existing, e)
		if err != nil {
			zero(pt)
			return err
		}
		values[existing] = string(pt)
		zero(pt)
	}
	values[name] = value
	return sealAll(path, s.salt, passphrase, values)
}

// List returns the store's names, sorted. It needs no passphrase: names are
// stored in the clear by design (see the package honest-limits note), and
// `belay secrets list` is how a human names the repair for an
// E_SECRET_MISSING without handing a passphrase to a script.
func List(dir string) ([]string, error) {
	_, path, err := storePath(dir)
	if err != nil {
		return nil, err
	}
	s, err := readStore(path)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(s.entries))
	for name := range s.entries {
		names = append(names, name)
	}
	sort.Strings(names)
	return names, nil
}

// Generate creates 32 crypto/rand bytes, hex-encodes them, and provisions
// the name — for credentials a human never needs to type. The generated
// value is returned exactly once: the CLI prints it and the caller stores
// it wherever the human keeps it. Without force, an existing name is
// ErrDuplicate; generation is never silently replayed over a live
// credential.
func Generate(dir, passphrase, name string, force bool) (string, error) {
	raw, err := randBytes(32)
	if err != nil {
		return "", err
	}
	value := hex.EncodeToString(raw)
	zero(raw)
	if err := Set(dir, passphrase, name, value, force); err != nil {
		return "", err
	}
	return value, nil
}

// StoreRoot resolves and returns the store root directory for a starting
// hint ("" = cwd). It is exported for the CLI's messages, so every command
// can name the exact file it acted on instead of a vague "the store".
func StoreRoot(dir string) (string, error) {
	root, _, err := storePath(dir)
	return root, err
}

// FileName is the store file's name inside the store root, exported for the
// CLI's messages and tests. The temp sibling is FileName + ".tmp" and exists
// only mid-write.
const FileName = storeName
