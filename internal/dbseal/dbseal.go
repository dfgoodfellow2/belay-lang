// Package dbseal is the shared at-rest sealing machinery for the db foreign
// children (storage-generalization §9, sealed-at-rest I6): XChaCha20-Poly1305
// around the fields blob, a per-row random nonce stored with the ciphertext,
// an era tag on every sealed row, and the loud wrong-key refusal (the canary
// pattern — the child never decrypts to silent garbage). Both dialect children
// import it, so the seal format and every per-row refusal text are
// proven-once, used-twice (the same extraction logic that produced
// internal/dbproto).
//
// The stored form of a sealed fields blob is a TEXT value the engine holds
// beside the plaintext tenancy columns (§9.1 — the scope predicate stays on
// plaintext id/owner/org/created_at; only the fields blob is opaque):
//
//	sealed:<era>:<hex nonce>:<hex ciphertext>
//
// A JSON fields object can never carry that prefix (it starts with `{`), so
// the discrimination on read is a prefix check, not a guess. The era tag is
// the key era the row was sealed under; the child reads current + previous era
// (the dual-era window) and writes the current era (§9.2.4 — rotation is a
// deployment-run re-encrypt; no online rotation in v1).
//
// The key rides the spawn environment, never argv (the Landlock shim drops
// argv) and never the wire (the child protocol has no op for it) — the same
// channel contract as BELAY_DB_DSN:
//
//	BELAY_DB_SEAL_KEY       the current-era key, `era=<n>:<64 hex>` (a bare
//	                        64-hex value is accepted as era 1, the shape
//	                        `belay secrets generate` writes)
//	BELAY_DB_SEAL_KEY_PREV  the optional previous-era key, same grammar, era
//	                        must be exactly current−1
//	BELAY_DB_SEAL=plain     the DECLARED plaintext opt-out (§9.2.2 — the
//	                        engine declaration's `plain` word, delivered by
//	                        the interpreter)
//
// A child started with NEITHER refuses at startup, fail-closed: a missing
// delivery must never become a silent plaintext store (risk register (c) —
// the refusal is loud and specific, never a hang).
//
// Associated data: every sealed blob binds its TABLE NAME as AEAD additional
// data (the secrets store's era-discrimination pattern, applied at row
// granularity) — a ciphertext spliced from one table's row into another
// refuses to unseal as corrupt rather than decrypting to attacker-chosen
// bytes.
//
// Honest limits, stated plainly (the secrets store's own header carries the
// same ones): the seal defends the fields blob at rest against a file-reader.
// A root-equivalent attacker (arbitrary code as the user, a memory scraper)
// is out of scope — the key is plaintext in the child's memory for the life
// of the process, exactly as the unlock requires. The key's own threat
// surface is the DELIVERY channel: spawn env, same-UID unchanged — the same
// cost BELAY_DB_DSN already carries (documented, not fixed; fd-passing is the
// hardening path).
//
// A pre-I6 database (unsealed JSON fields) still reads under sealed mode:
// the rows were already plaintext at rest, so refusing them would break every
// existing store with no migration to offer (there is no re-encrypt tool in
// v1). The row's NEXT write seals it — the migration-on-write pattern the
// secrets store's AAD binding uses.
package dbseal

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"golang.org/x/crypto/chacha20poly1305"
)

// The spawn-environment contract. The names live here so the interpreter's
// delivery (interp/dbcore.go) and both children's readers cannot drift.
const (
	// EnvMode carries the DECLARED plaintext opt-out: ModePlain. The
	// interpreter sets it exactly when the foreign declaration said `plain`.
	EnvMode = "BELAY_DB_SEAL"

	// EnvKey carries the current-era seal key (the `db.key` secret's value).
	EnvKey = "BELAY_DB_SEAL_KEY"

	// EnvKeyPrev carries the optional previous-era seal key (the
	// `db.key.prev` secret's value).
	EnvKeyPrev = "BELAY_DB_SEAL_KEY_PREV"

	// ModePlain is the plaintext opt-out marker (the `plain` declaration
	// word, delivered as an env value).
	ModePlain = "plain"

	// Prefix opens every sealed blob on disk.
	Prefix = "sealed:"

	// KeyHexLen is the hex length of a 32-byte key.
	KeyHexLen = 64

	keyLen   = chacha20poly1305.KeySize
	nonceLen = chacha20poly1305.NonceSizeX

	// aadPrefix namespaces the row's AEAD associated data. The table name
	// rides after it (aad below), so a ciphertext is bound to the table it
	// was sealed under.
	aadPrefix = "belay-db-seal/v1 "
)

// The startup and per-row refusals. Callers match with errors.Is; the texts
// are the human repair, so they name the failure and never a fallback that
// does not exist.
var (
	// ErrNoMode: the child was started with neither the plaintext opt-out
	// marker nor a seal key. Fail-closed: the at-rest format must never be
	// guessed.
	ErrNoMode = errors.New("no at-rest seal mode: set " + EnvMode + "=" + ModePlain + " (the declared `plain` opt-out) or " + EnvKey + "=<key> (the sealed mode); the interpreter delivers one of the two")

	// ErrContradictory: both the opt-out marker and a key were delivered.
	ErrContradictory = errors.New("both " + EnvMode + "=" + ModePlain + " and a seal key were delivered; the at-rest mode is one or the other")

	// ErrNotSealed is the sentinel Open returns for a stored value that is
	// not a sealed blob — the caller's cue to decode it as (legacy) JSON.
	// It never reaches a response as a failure.
	ErrNotSealed = errors.New("not a sealed blob")

	// ErrPlainMode: a SEALED row met a child started in plaintext mode. The
	// sealed store is unreadable without the key — by design (§9.1 fixed
	// point) — and the refusal says exactly that, never silent garbage.
	ErrPlainMode = errors.New("the row's fields are sealed but the foreign was started with " + EnvMode + "=" + ModePlain + "; the sealed store is unreadable without the key, and a plaintext foreign never reads one")

	// ErrWrongKey: the AEAD open failed under a loaded key — a wrong key or
	// a tampered/spliced row. The canary pattern: loud, specific, never
	// silent garbage.
	ErrWrongKey = errors.New("the sealed fields blob did not unseal under the loaded db key (wrong key, or the row was tampered with or spliced)")
)

// Keyring is the loaded seal state: the current-era key plus the optional
// previous-era key of the dual-era read window (§9.2.4). Era numbering starts
// at 1; a nil *Keyring means the DECLARED plaintext mode.
type Keyring struct {
	Era     int
	Key     []byte
	PrevEra int // 0 = no previous era loaded
	PrevKey []byte
}

// ResolveMode resolves the child's at-rest mode from its delivered
// configuration: plain takes the mode; a key enables sealed mode with the
// optional previous-era key; NEITHER is ErrNoMode (fail-closed). The returned
// *Keyring is nil exactly for the plaintext mode.
func ResolveMode(plain bool, keyEnv, prevEnv string) (*Keyring, error) {
	if plain {
		if strings.TrimSpace(keyEnv) != "" {
			return nil, ErrContradictory
		}
		return nil, nil
	}
	if strings.TrimSpace(keyEnv) == "" {
		return nil, ErrNoMode
	}
	era, key, err := ParseKeyEnv(keyEnv)
	if err != nil {
		return nil, fmt.Errorf("bad %s: %w", EnvKey, err)
	}
	kr := &Keyring{Era: era, Key: key}
	if strings.TrimSpace(prevEnv) != "" {
		prevEra, prevKey, err := ParseKeyEnv(prevEnv)
		if err != nil {
			return nil, fmt.Errorf("bad %s: %w", EnvKeyPrev, err)
		}
		// The dual-era window is exactly one era back (§9.2.4): a wider
		// window would silently extend how long a retired key keeps
		// opening rows. The deployment re-encrypts instead.
		if prevEra != era-1 {
			return nil, fmt.Errorf("bad %s: its era %d is not the current era %d minus one; the dual-era read window is exactly one era back", EnvKeyPrev, prevEra, era)
		}
		kr.PrevEra, kr.PrevKey = prevEra, prevKey
	}
	return kr, nil
}

// ParseKeyEnv parses one delivered key value: `era=<n>:<64 hex>` or a bare
// 64-hex value (era 1 — the shape `belay secrets generate` writes). Any other
// shape is a loud parse error; a malformed provisioned key is a refusal at
// the door or the child's startup, never a runtime surprise.
func ParseKeyEnv(value string) (era int, key []byte, err error) {
	v := strings.TrimSpace(value)
	if v == "" {
		return 0, nil, errors.New("empty seal key")
	}
	if strings.HasPrefix(v, "era=") {
		eraPart, hexPart, ok := strings.Cut(strings.TrimPrefix(v, "era="), ":")
		if !ok {
			return 0, nil, fmt.Errorf("want era=<n>:<%d hex digits>, got %q", KeyHexLen, value)
		}
		era, err = strconv.Atoi(eraPart)
		if err != nil || era < 1 {
			return 0, nil, fmt.Errorf("the era must be a positive integer, got %q", eraPart)
		}
		v = hexPart
	} else {
		era = 1
	}
	if len(v) != KeyHexLen || !isLowerHex(v) {
		return 0, nil, fmt.Errorf("the key must be %d hex digits, got %d characters", KeyHexLen, len(v))
	}
	key, err = hex.DecodeString(v)
	if err != nil {
		return 0, nil, fmt.Errorf("the key must be hex: %v", err)
	}
	return era, key, nil
}

// isLowerHex accepts exactly 64 lowercase hex digits. Uppercase is refused so
// a provisioned value's bytes are the bytes the audit sees (the secrets CLI
// generates lowercase).
func isLowerHex(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

// aad binds the blob to its table (the row-granularity analog of the secrets
// store's name-bound entries).
func aad(table string) []byte { return []byte(aadPrefix + table) }

// IsSealed reports whether a stored fields value is a sealed blob (a JSON
// fields object can never carry the prefix — it starts with `{`).
func IsSealed(stored string) bool {
	return strings.HasPrefix(stored, Prefix)
}

// Seal produces the stored blob for one row's fields plaintext under key and
// era: a fresh random nonce per row (never a counter, never derived — a
// nonce reused across rows under the same key is the keystream-reuse
// catastrophe), the AEAD ciphertext, and the framing above.
func Seal(key []byte, era int, table string, plaintext []byte) (string, error) {
	aead, err := chacha20poly1305.NewX(key)
	if err != nil {
		return "", fmt.Errorf("seal: %w", err)
	}
	nonce := make([]byte, nonceLen)
	if _, err := rand.Read(nonce); err != nil {
		return "", fmt.Errorf("seal: crypto/rand: %w", err)
	}
	ct := aead.Seal(nil, nonce, plaintext, aad(table))
	return Prefix + strconv.Itoa(era) + ":" + hex.EncodeToString(nonce) + ":" + hex.EncodeToString(ct), nil
}

// SealTo is Seal for a caller that already holds a Keyring: it seals under
// the CURRENT era (the write rule — a row is always written in the era the
// child will keep sealing with, §9.2.4).
func (kr *Keyring) SealTo(table string, plaintext []byte) (string, error) {
	return Seal(kr.Key, kr.Era, table, plaintext)
}

// Open unseals one stored fields blob. A value without the prefix is
// ErrNotSealed (the caller's legacy-JSON cue, never a failure). Sealed values
// resolve their era against the keyring — current or the one previous era —
// and anything outside the window is a loud refusal: reading beyond the
// window would mean a retired key is still trusted.
func (kr *Keyring) Open(table, stored string) ([]byte, error) {
	if !IsSealed(stored) {
		return nil, ErrNotSealed
	}
	eraPart, tail, ok := strings.Cut(strings.TrimPrefix(stored, Prefix), ":")
	if !ok {
		return nil, fmt.Errorf("malformed sealed blob (want era:nonce:ct)")
	}
	era, err := strconv.Atoi(eraPart)
	if err != nil || era < 1 {
		return nil, fmt.Errorf("malformed sealed blob: the era %q is not a positive integer", eraPart)
	}
	nonceHex, ctHex, ok := strings.Cut(tail, ":")
	if !ok {
		return nil, fmt.Errorf("malformed sealed blob (want era:nonce:ct)")
	}
	nonce, err := hex.DecodeString(nonceHex)
	if err != nil || len(nonce) != nonceLen {
		return nil, fmt.Errorf("malformed sealed blob: the nonce is not %d hex-encoded bytes", nonceLen)
	}
	ct, err := hex.DecodeString(ctHex)
	if err != nil {
		return nil, fmt.Errorf("malformed sealed blob: the ciphertext is not hex")
	}
	key, kerr := kr.keyFor(era)
	if kerr != nil {
		return nil, kerr
	}
	aead, err := chacha20poly1305.NewX(key)
	if err != nil {
		return nil, fmt.Errorf("seal: %w", err)
	}
	pt, err := aead.Open(nil, nonce, ct, aad(table))
	if err != nil {
		return nil, ErrWrongKey
	}
	return pt, nil
}

// keyFor resolves the key for a row's era. Current era → the current key;
// the previous era (when loaded) → the previous key; anything else refuses
// loudly, naming both the row's era and the loaded window.
func (kr *Keyring) keyFor(era int) ([]byte, error) {
	switch {
	case era == kr.Era:
		return kr.Key, nil
	case kr.PrevEra != 0 && era == kr.PrevEra:
		return kr.PrevKey, nil
	case kr.PrevEra == 0:
		return nil, fmt.Errorf("the row is sealed under key era %d, outside the loaded keyring (current era %d, no previous era loaded); rotation re-encrypts rows, it does not widen this window", era, kr.Era)
	default:
		return nil, fmt.Errorf("the row is sealed under key era %d, outside the loaded keyring (current era %d, previous era %d); rotation re-encrypts rows, it does not widen this window", era, kr.Era, kr.PrevEra)
	}
}

// PlainModeRefusal is the plaintext-mode child's answer to a SEALED row: loud
// and specific (the canary rule), naming the era the row carries so the
// operator knows exactly which key the store was sealed under.
func PlainModeRefusal(table, stored string) error {
	era := "an unknown"
	if eraPart, _, ok := strings.Cut(strings.TrimPrefix(stored, Prefix), ":"); ok {
		if _, err := strconv.Atoi(eraPart); err == nil {
			era = "key era " + eraPart
		}
	}
	return fmt.Errorf("%w (table %s, %s)", ErrPlainMode, table, era)
}

// GenerateKey produces a fresh 32-byte key as the provisioned secret value
// (`era=1:<64 hex>`) — the shape the door writes when auto-generating `db.key`
// on first sealed use (§9.2.1). There is no deterministic mode and no seed.
func GenerateKey() (string, error) {
	raw := make([]byte, keyLen)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("seal: crypto/rand: %w", err)
	}
	value := "era=1:" + hex.EncodeToString(raw)
	for i := range raw {
		raw[i] = 0
	}
	return value, nil
}
