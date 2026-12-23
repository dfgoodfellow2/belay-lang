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
//
// ---------------------------------------------------------------------------
// The field envelope (storage-generalization §9.2.3, I7 — the Secret<String>
// field layer)
//
// A declared `Secret<String>` field is INDIVIDUALLY enveloped inside the
// fields blob, FIRST, before the whole-blob seal — so ciphertext survives the
// engine-level opt-out. The envelope is JSON-structural: it replaces the
// field's tagged wire value with a marker object the tagged codec can never
// produce (a tagged value is exactly one of i/s/a/b; the envelope is a
// different key), so the discrimination on read is a structural decode, not a
// guess:
//
//	{"belay_secret":{"era":<n>,"nonce":"<hex>","ct":"<hex>"}}
//
// The envelope seals the field's tagged wire-value bytes (canonical
// `{"s":...}`), so it opens to exactly the value it replaced. The read rule
// mirrors the blob's: any envelope inside a row's fields opens before the row
// answers, and an envelope that fails to open under the loaded key is the loud
// wrong-key canary — never silent garbage. A legacy plaintext value under a
// secret field (a row written before the field was declared Secret) reads
// as-is; the row's next write envelopes it (the same migration-on-write
// pattern).
//
// RISK REGISTER (a) — the key/nonce-space separation is mechanical and
// documented here. The blob seal uses the raw db key with the row AAD
// `belay-db-seal/v1 <table>`. The field envelopes use a DERIVED SUBKEY:
//
//	FieldKey(dbKey) = SHA-256("belay-db-seal-field-key/v1" || dbKey)
//
// so no field envelope is ever sealed under the blob seal's key bytes, and the
// AEAD associated data is a disjoint domain (`belay-db-seal-field/v1
// <table>.<field>`, per FIELD rather than per table — a field envelope spliced
// from one field into another refuses as corrupt). Two independent separations
// (key bytes and AAD domain) mean a nonce collision across the two layers is
// not a cross-protocol forgery: each layer only opens its own AAD under its
// own key.
//
// The delivered-mode contract EVOLVES with the field layer (I7): `plain` plus
// a key is now the legal FIELDS-ONLY mode — the blob is not sealed, but the
// declared Secret fields still envelope, so ciphertext survives the opt-out
// exactly as ruling 3 demands. `plain` with NO key stays legal only for a
// schema with no Secret field — a declare carrying one is refused by both
// children (a `plain` foreign that carries a Secret field is not a plaintext
// store), and a keyless child that meets a stored envelope refuses loudly
// (ErrFieldNoKey). Residually: both is no longer a contradiction to refuse —
// it is the fields-only mode — and `ErrContradictory` is gone.
package dbseal

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"golang.org/x/crypto/chacha20poly1305"

	"github.com/belay-lang/belay/internal/dbproto"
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

	// fieldKeyDomain namespaces the per-field SUBKEY derivation (I7, risk
	// register (a)): SHA-256(fieldKeyDomain || dbKey). A derived key means no
	// field envelope is ever sealed under the blob seal's key bytes.
	fieldKeyDomain = "belay-db-seal-field-key/v1"

	// fieldAADPrefix namespaces the FIELD-envelope AEAD associated data. The
	// qualified field name (`table.field`) rides after it, so a ciphertext is
	// bound to the exact declared field it sealed under — a splice across
	// fields (or tables) refuses as corrupt.
	fieldAADPrefix = "belay-db-seal-field/v1 "

	// FieldEnvelopeKey is the marker key of the JSON-structural field
	// envelope. A tagged wire value is exactly one of i/s/a/b, so no field
	// value a program sent can ever carry this key: the discrimination on
	// read is a structural decode, not a guess.
	FieldEnvelopeKey = "belay_secret"
)

// The startup and per-row refusals. Callers match with errors.Is; the texts
// are the human repair, so they name the failure and never a fallback that
// does not exist.
var (
	// ErrNoMode: the child was started with neither the plaintext opt-out
	// marker nor a seal key. Fail-closed: the at-rest format must never be
	// guessed.
	ErrNoMode = errors.New("no at-rest seal mode: set " + EnvMode + "=" + ModePlain + " (the declared `plain` opt-out) or " + EnvKey + "=<key> (the sealed mode); the interpreter delivers one of the two")

	// ErrNotSealed is the sentinel Open returns for a stored value that is
	// not a sealed blob — the caller's cue to decode it as (legacy) JSON.
	// It never reaches a response as a failure.
	ErrNotSealed = errors.New("not a sealed blob")

	// ErrPlainMode: a SEALED row met a child started in plaintext mode. The
	// sealed store is unreadable without the key — by design (§9.1 fixed
	// point) — and the refusal says exactly that, never silent garbage.
	ErrPlainMode = errors.New("the row's fields are sealed but the foreign was started with " + EnvMode + "=" + ModePlain + "; the sealed store is unreadable without the key, and a plaintext foreign never reads one")

	// ErrFieldNoKey: a stored FIELD envelope met a child with no seal key
	// (the declared `plain` opt-out with no db.key). The envelope is
	// unreadable without the key — the same canary rule as ErrPlainMode —
	// and the declare gate refuses a Secret field into exactly this posture,
	// so the arm is the belt, not the gate.
	ErrFieldNoKey = errors.New("the row carries an individually sealed Secret field but the foreign was started with no seal key; the field envelope is unreadable without " + EnvKey + ", and a keyless plaintext foreign never opens one")

	// ErrWrongKey: the AEAD open failed under a loaded key — a wrong key or
	// a tampered/spliced row, blob or field envelope alike. The canary
	// pattern: loud, specific, never silent garbage.
	ErrWrongKey = errors.New("the sealed fields did not unseal under the loaded db key (wrong key, or the row was tampered with or spliced)")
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

// Mode is the resolved at-rest state (I7): Blob reports whether the whole
// fields blob is sealed per row (the sealed default), and Fields is the
// dual-era keyring the field envelopes derive their subkeys from — non-nil
// exactly when a key was delivered, in BOTH the sealed and the fields-only
// mode. A zero Mode is the fully plaintext posture: legal only for a schema
// with no declared Secret field (the children's declare gate enforces that),
// and a stored blob or envelope it meets refuses loudly (ErrPlainMode /
// ErrFieldNoKey).
type Mode struct {
	Blob   bool
	Fields *Keyring
}

// ResolveMode resolves the child's at-rest mode from its delivered
// configuration (storage-generalization §9, I6; the I7 field-layer
// evolution). The returned Mode carries the resolved state:
//
//   - a key with no `plain` marker: sealed mode — Blob true, and Fields is
//     the dual-era keyring (blob seal plus field envelopes);
//   - `plain` plus a key: the FIELDS-ONLY mode — Blob false, Fields is the
//     keyring. The declared Secret fields still envelope (ruling 3:
//     ciphertext survives the engine-level opt-out); the blob does not;
//   - `plain` with no key: the fully plaintext mode (zero Mode). It is legal
//     ONLY for a schema with no Secret field — a declare carrying one is
//     refused by both children, so a missing delivery can never become a
//     silent store of an individually sealed field;
//   - neither marker nor key: ErrNoMode, fail-closed.
//
// `plain` plus a key is no longer a contradiction: it IS the fields-only
// mode, so the former ErrContradictory refusal is gone (I7).
func ResolveMode(plain bool, keyEnv, prevEnv string) (Mode, error) {
	if strings.TrimSpace(keyEnv) == "" {
		if !plain {
			return Mode{}, ErrNoMode
		}
		return Mode{}, nil
	}
	kr, err := buildKeyring(keyEnv, prevEnv)
	if err != nil {
		return Mode{}, err
	}
	return Mode{Blob: !plain, Fields: kr}, nil
}

// buildKeyring parses the delivered current-era key plus the optional
// previous-era key and returns the dual-era keyring.
func buildKeyring(keyEnv, prevEnv string) (*Keyring, error) {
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

// ---------------------------------------------------------------------------
// The field envelope (I7, §9.2.3)
// ---------------------------------------------------------------------------

// FieldEnvelope is the JSON-structural marker one declared Secret field's
// value carries inside the fields blob. The bytes are exactly:
//
//	{"belay_secret":{"era":<n>,"nonce":"<hex>","ct":"<hex>"}}
//
// Struct order is the canonical byte order: a re-marshal of a parsed envelope
// is byte-identical, and the field keys sort as declared (era, nonce, ct), so
// the stored form is stable across children and Go versions.
type FieldEnvelope struct {
	BelaySecret EnvelopeBody `json:"belay_secret"`
}

// EnvelopeBody is the envelope's inner object: the key era the field sealed
// under (resolved against the same dual-era window as the blob seal), the
// fresh random nonce, and the AEAD ciphertext of the field's tagged wire
// value.
type EnvelopeBody struct {
	Era   int    `json:"era"`
	Nonce string `json:"nonce"`
	Ct    string `json:"ct"`
}

// ParseFieldEnvelope decodes one stored field value into an envelope. ok is
// true exactly when the value IS an envelope (a JSON object carrying the
// marker key); every other stored shape — a tagged wire value above all — is
// false, the caller's cue to decode the value as-is.
func ParseFieldEnvelope(stored string) (FieldEnvelope, bool) {
	var probe struct {
		BelaySecret *EnvelopeBody `json:"belay_secret"`
	}
	if err := json.Unmarshal([]byte(stored), &probe); err != nil || probe.BelaySecret == nil {
		return FieldEnvelope{}, false
	}
	return FieldEnvelope{BelaySecret: *probe.BelaySecret}, true
}

// IsFieldEnvelope reports whether one stored field value is an envelope.
func IsFieldEnvelope(stored string) bool {
	_, ok := ParseFieldEnvelope(stored)
	return ok
}

// FieldKey derives the per-field envelope SUBKEY from one db key:
// SHA-256(fieldKeyDomain || dbKey). The derivation is the mechanical half of
// risk register (a): a field envelope is never sealed under the blob seal's
// key bytes, so the two AEAD layers cannot collude even if a nonce ever
// repeated across them — each layer opens only under its own key.
func FieldKey(dbKey []byte) []byte {
	h := sha256.New()
	_, _ = h.Write([]byte(fieldKeyDomain))
	_, _ = h.Write(dbKey)
	return h.Sum(nil)
}

// fieldAAD binds a field envelope to its qualified field (`table.field`) —
// the per-field analog of the blob seal's table AAD. A ciphertext spliced
// from one field (or one table's field) into another refuses as corrupt.
func fieldAAD(table, field string) []byte {
	return []byte(fieldAADPrefix + table + "." + field)
}

// SealField envelopes one declared Secret field's stored value: the plaintext
// is the field's tagged wire-value bytes (the canonical `{"s":...}` the wire
// carried), sealed under the DERIVED subkey of the CURRENT era with a fresh
// random nonce (the per-row rule, applied per field — a reused nonce is the
// keystream-reuse catastrophe), and framed as the marker object. The stored
// form is the canonical JSON text.
func SealField(kr *Keyring, table, field string, wireValue []byte) (string, error) {
	sub := FieldKey(kr.Key)
	aead, err := chacha20poly1305.NewX(sub)
	if err != nil {
		return "", fmt.Errorf("seal field: %w", err)
	}
	nonce := make([]byte, nonceLen)
	if _, err := rand.Read(nonce); err != nil {
		return "", fmt.Errorf("seal field: crypto/rand: %w", err)
	}
	ct := aead.Seal(nil, nonce, wireValue, fieldAAD(table, field))
	env := FieldEnvelope{BelaySecret: EnvelopeBody{
		Era:   kr.Era,
		Nonce: hex.EncodeToString(nonce),
		Ct:    hex.EncodeToString(ct),
	}}
	b, err := json.Marshal(env)
	if err != nil {
		return "", fmt.Errorf("seal field: %w", err)
	}
	return string(b), nil
}

// OpenField opens one parsed envelope against the dual-era window: the
// envelope's era resolves exactly like a blob's (current or the one previous
// era, anything else a loud refusal naming both), the DERIVED subkey of that
// era's key opens the AEAD under the field AAD, and the plaintext is the
// tagged wire value the envelope replaced. A failed open is ErrWrongKey —
// the canary, never silent garbage.
func (kr *Keyring) OpenField(table, field string, env FieldEnvelope) ([]byte, error) {
	key, kerr := kr.keyFor(env.BelaySecret.Era)
	if kerr != nil {
		return nil, kerr
	}
	nonce, err := hex.DecodeString(env.BelaySecret.Nonce)
	if err != nil || len(nonce) != nonceLen {
		return nil, fmt.Errorf("malformed field envelope: the nonce is not %d hex-encoded bytes", nonceLen)
	}
	ct, err := hex.DecodeString(env.BelaySecret.Ct)
	if err != nil {
		return nil, fmt.Errorf("malformed field envelope: the ciphertext is not hex")
	}
	aead, err := chacha20poly1305.NewX(FieldKey(key))
	if err != nil {
		return nil, fmt.Errorf("seal field: %w", err)
	}
	pt, err := aead.Open(nil, nonce, ct, fieldAAD(table, field))
	if err != nil {
		return nil, ErrWrongKey
	}
	return pt, nil
}

// ---------------------------------------------------------------------------
// The children's shared write/read row rules (I7, §9.2.3)
// ---------------------------------------------------------------------------

// StoreRow is the WRITE rule both dialect children apply to one row's fields
// under the resolved Mode: the declared Secret fields envelope FIRST (their
// tagged wire values replaced by the marker envelope), then the whole payload
// blob-seals unless the mode is the fields-only/plaintext posture — the
// envelope-first-then-blob-seal order, so ciphertext survives the engine-level
// opt-out. fields maps every field name to its tagged wire value (the
// request's row); secrecy names the declared Secret fields the table's
// metadata carried. The returned string is the stored payload: under Blob the
// `sealed:` framing; otherwise the canonical JSON object (with envelopes
// inside for Secret fields). The marshal is over a map, so Go's sorted-key
// JSON order makes the stored form deterministic.
//
// A nil Fields keyring with a non-empty secrecy set is the belt behind the
// declare gate (SealStoredFields refuses ErrFieldNoKey): a keyless child can
// never store a Secret field's plaintext.
func (m Mode) StoreRow(table string, fields map[string]dbproto.Value, secrecy []string) (string, error) {
	raw := make(map[string]json.RawMessage, len(fields))
	for k, v := range fields {
		b, err := json.Marshal(v)
		if err != nil {
			return "", fmt.Errorf("field %q: %w", k, err)
		}
		raw[k] = b
	}
	payloadBytes, err := SealStoredFields(m.Fields, table, raw, secrecy)
	if err != nil {
		return "", err
	}
	payload := string(payloadBytes)
	if m.Blob {
		if m.Fields == nil {
			return "", fmt.Errorf("the sealed mode resolved with no keyring")
		}
		blob, serr := m.Fields.SealTo(table, []byte(payload))
		if serr != nil {
			return "", serr
		}
		payload = blob
	}
	return payload, nil
}

// OpenRow is the READ rule both dialect children apply to one stored fields
// value: a sealed blob opens FIRST (only a Blob-mode child reads one — a
// `plain`-declared child meeting a sealed row is the loud ErrPlainMode
// canary, the sealed store is unreadable without the declared key posture),
// then every field envelope inside the payload opens against the dual-era
// window, and the result is the row's tagged wire values. A keyless child
// that meets an envelope is ErrFieldNoKey; a failed AEAD open is ErrWrongKey
// — loud, specific, never silent garbage.
func (m Mode) OpenRow(table, stored string) (map[string]dbproto.Value, error) {
	raw := stored
	if IsSealed(stored) {
		if !m.Blob {
			return nil, PlainModeRefusal(table, stored)
		}
		pt, err := m.Fields.Open(table, stored)
		if err != nil {
			return nil, err
		}
		raw = string(pt)
	}
	fields := make(map[string]dbproto.Value)
	if strings.TrimSpace(raw) == "" || raw == "{}" {
		return fields, nil
	}
	var raws map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &raws); err != nil {
		return nil, fmt.Errorf("decode fields: %w", err)
	}
	raws, err := OpenStoredFields(m.Fields, table, raws)
	if err != nil {
		return nil, err
	}
	for name, v := range raws {
		var w dbproto.Value
		if err := json.Unmarshal(v, &w); err != nil {
			return nil, fmt.Errorf("field %q: %w", name, err)
		}
		fields[name] = w
	}
	return fields, nil
}

// SecretFieldNames lists one declare metadata's Secrecy-flagged field names,
// in declaration order (the same order the DDL and the payload marshal use).
func SecretFieldNames(meta *dbproto.SchemaMeta) []string {
	if meta == nil {
		return nil
	}
	var out []string
	for _, f := range meta.Fields {
		if meta.Secrecy[f.Name] {
			out = append(out, f.Name)
		}
	}
	return out
}

// SealStoredFields envelopes the declared Secret fields inside one row's
// fields payload BEFORE the whole-blob seal (envelope-first-then-blob-seal,
// the §9.2.3 double-seal resolution). raw maps every field name to its
// tagged wire-value JSON; secret names the declared Secret fields. A secret
// field's entry is replaced by the marker envelope; every other entry rides
// unchanged. The returned bytes are the payload the caller stores (or
// blob-seals). The marshal is over a map, so Go's sorted-key JSON order makes
// the stored form deterministic — the canonical-Map semantic, applied to the
// blob.
//
// A nil kr is a caller-contract violation (the children gate a Secret field
// declare against exactly this posture); it returns ErrFieldNoKey rather
// than storing a plaintext secret value.
func SealStoredFields(kr *Keyring, table string, raw map[string]json.RawMessage, secret []string) ([]byte, error) {
	if kr == nil {
		for _, name := range secret {
			return nil, fmt.Errorf("field %q: %w", name, ErrFieldNoKey)
		}
	}
	for _, name := range secret {
		v, ok := raw[name]
		if !ok {
			continue
		}
		env, err := SealField(kr, table, name, v)
		if err != nil {
			return nil, fmt.Errorf("field %q: %w", name, err)
		}
		raw[name] = json.RawMessage(env)
	}
	return json.Marshal(raw)
}

// OpenStoredFields opens every field envelope inside one row's decoded
// fields JSON (the read half of the envelope-first-then-blob-seal order: the
// caller opens the whole-blob seal FIRST, then this). An entry whose value is
// an envelope opens against the dual-era window and is replaced by its tagged
// wire-value bytes; every other entry rides unchanged — including a legacy
// plaintext value under a declared Secret field (the migration-on-write
// pattern). A keyless kr that meets an envelope refuses loudly (ErrFieldNoKey
// — the belt behind the declare gate); a failed open is ErrWrongKey, the
// canary.
func OpenStoredFields(kr *Keyring, table string, raw map[string]json.RawMessage) (map[string]json.RawMessage, error) {
	for name, v := range raw {
		env, ok := ParseFieldEnvelope(string(v))
		if !ok {
			continue
		}
		if kr == nil {
			return nil, fmt.Errorf("field %q: %w", name, ErrFieldNoKey)
		}
		pt, err := kr.OpenField(table, name, env)
		if err != nil {
			return nil, fmt.Errorf("field %q: %w", name, err)
		}
		// The decrypted bytes ARE a wire value, so they re-validate against
		// the same exactly-one-tag codec the wire enforces (the belt against
		// a malformed envelope that somehow parsed; the AEAD open already
		// refused a tampered one).
		if err := json.Unmarshal(pt, new(dbproto.Value)); err != nil {
			return nil, fmt.Errorf("field %q: the envelope did not decode to a tagged wire value: %w", name, err)
		}
		raw[name] = json.RawMessage(pt)
	}
	return raw, nil
}
