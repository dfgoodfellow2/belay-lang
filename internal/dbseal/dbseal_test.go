// dbseal_test.go pins the shared seal machinery (storage-generalization §9,
// I6): the round trip, the per-row fresh nonce, the wrong-key loud refusal
// (the canary pattern), the era-tag dual-era read window (read current +
// previous, write current, outside the window refused), the table-name AAD
// binding (a spliced ciphertext refuses as wrong-key, never decrypts), the
// key-env grammar (`era=N:<hex>` and the bare-hex era-1 shape), the
// fail-closed startup mode resolution, and the plaintext mode's refusal of a
// sealed row.
package dbseal

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

// testKey is a fixed 32-byte key the cipher tests share. Tests that need a
// second (wrong) key flip one byte — never a truncation or a re-encode.
var testKey = mustKey("00112233445566778899aabbccddeeff00112233445566778899aabbccddeeff")

func mustKey(hexStr string) []byte {
	if len(hexStr) != KeyHexLen {
		panic("test key: bad length")
	}
	raw, err := hex.DecodeString(hexStr)
	if err != nil {
		panic(err)
	}
	return raw
}

func hexStr(b []byte) string { return hex.EncodeToString(b) }

// flipped returns testKey with its first byte changed — a wrong key of the
// right shape.
func flipped() []byte {
	out := make([]byte, len(testKey))
	copy(out, testKey)
	out[0] ^= 0xff
	return out
}

func TestSealOpenRoundTrip(t *testing.T) {
	blob, err := Seal(testKey, 1, "notes", []byte(`{"name":{"s":"hi"}}`))
	if err != nil {
		t.Fatalf("Seal: %v", err)
	}
	if !IsSealed(blob) {
		t.Fatalf("blob %q does not carry the prefix", blob)
	}
	if !strings.HasPrefix(blob, Prefix+"1:") {
		t.Fatalf("blob %q does not open with the era tag", blob)
	}
	kr := &Keyring{Era: 1, Key: testKey}
	pt, err := kr.Open("notes", blob)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if string(pt) != `{"name":{"s":"hi"}}` {
		t.Fatalf("round trip = %q", pt)
	}
}

// TestSealFreshNoncePerRow pins the per-row random nonce: two seals of the
// SAME plaintext differ (a nonce reused across rows under one key is the
// keystream-reuse catastrophe).
func TestSealFreshNoncePerRow(t *testing.T) {
	a, err := Seal(testKey, 1, "notes", []byte(`{}`))
	if err != nil {
		t.Fatalf("Seal: %v", err)
	}
	b, err := Seal(testKey, 1, "notes", []byte(`{}`))
	if err != nil {
		t.Fatalf("Seal: %v", err)
	}
	if a == b {
		t.Fatal("two seals of the same plaintext are byte-identical — the nonce is not fresh per row")
	}
}

// TestSealWrongKeyIsLoud pins the canary pattern: a wrong key refuses with
// ErrWrongKey, and the plaintext is never returned.
func TestSealWrongKeyIsLoud(t *testing.T) {
	blob, err := Seal(testKey, 1, "notes", []byte(`{"secret":{"s":"value"}}`))
	if err != nil {
		t.Fatalf("Seal: %v", err)
	}
	kr := &Keyring{Era: 1, Key: flipped()}
	pt, err := kr.Open("notes", blob)
	if err == nil {
		t.Fatalf("Open under a wrong key = %q, want a refusal", pt)
	}
	if !errors.Is(err, ErrWrongKey) {
		t.Fatalf("error = %v, want ErrWrongKey", err)
	}
	if pt != nil {
		t.Fatalf("Open returned plaintext %q with an error", pt)
	}
}

// TestOpenNotSealedIsTheSentinel pins the legacy-JSON cue: a value without
// the prefix is ErrNotSealed, never a failure of the sealed path.
func TestOpenNotSealedIsTheSentinel(t *testing.T) {
	kr := &Keyring{Era: 1, Key: testKey}
	if _, err := kr.Open("notes", `{"name":{"s":"legacy"}}`); !errors.Is(err, ErrNotSealed) {
		t.Fatalf("error = %v, want ErrNotSealed", err)
	}
}

// TestSealTableAADBinding pins the splice defense: a blob sealed under one
// table does not unseal as another table's row — the AEAD associated-data
// open fails with ErrWrongKey, never attacker-chosen bytes.
func TestSealTableAADBinding(t *testing.T) {
	blob, err := Seal(testKey, 1, "notes", []byte(`{"s":1}`))
	if err != nil {
		t.Fatalf("Seal: %v", err)
	}
	kr := &Keyring{Era: 1, Key: testKey}
	if _, err := kr.Open("salaries", blob); !errors.Is(err, ErrWrongKey) {
		t.Fatalf("spliced blob error = %v, want ErrWrongKey", err)
	}
}

// TestEraWriteCurrent pins the write rule: Keyring.SealTo always stamps the
// CURRENT era, even when a previous era is loaded.
func TestEraWriteCurrent(t *testing.T) {
	prev := mustKey("aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa")
	kr := &Keyring{Era: 2, Key: testKey, PrevEra: 1, PrevKey: prev}
	blob, err := kr.SealTo("notes", []byte(`{}`))
	if err != nil {
		t.Fatalf("SealTo: %v", err)
	}
	if !strings.HasPrefix(blob, Prefix+"2:") {
		t.Fatalf("blob %q was not written under the current era 2", blob)
	}
}

// TestEraDualReadWindow pins the read rule: rows sealed under the current era
// and the one previous era open; the previous-era row opens ONLY when the
// previous key is loaded, and an era outside the window refuses loudly,
// naming the row's era and the loaded window.
func TestEraDualReadWindow(t *testing.T) {
	prev := mustKey("aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa")
	era1, err := Seal(prev, 1, "notes", []byte(`{"e":1}`))
	if err != nil {
		t.Fatalf("Seal era 1: %v", err)
	}
	era2, err := Seal(testKey, 2, "notes", []byte(`{"e":2}`))
	if err != nil {
		t.Fatalf("Seal era 2: %v", err)
	}
	era3, err := Seal(mustKey("cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"), 3, "notes", []byte(`{"e":3}`))
	if err != nil {
		t.Fatalf("Seal era 3: %v", err)
	}

	// Dual-era keyring: both rows open.
	kr := &Keyring{Era: 2, Key: testKey, PrevEra: 1, PrevKey: prev}
	if pt, err := kr.Open("notes", era1); err != nil || string(pt) != `{"e":1}` {
		t.Fatalf("previous-era open = %q, %v", pt, err)
	}
	if pt, err := kr.Open("notes", era2); err != nil || string(pt) != `{"e":2}` {
		t.Fatalf("current-era open = %q, %v", pt, err)
	}
	// Era 3 is outside the window even with both keys loaded.
	if _, err := kr.Open("notes", era3); err == nil || strings.Contains(err.Error(), "era 3") == false {
		t.Fatalf("outside-window error = %v, want a refusal naming era 3", err)
	}

	// Single-era keyring: the previous-era row refuses, and the refusal says
	// no previous era is loaded.
	krSingle := &Keyring{Era: 2, Key: testKey}
	if _, err := krSingle.Open("notes", era1); err == nil {
		t.Fatal("previous-era row opened with no previous key loaded")
	} else if !strings.Contains(err.Error(), "no previous era loaded") {
		t.Fatalf("error = %v, want the no-previous-era text", err)
	}
}

// TestParseKeyEnv pins the delivered-key grammar: the `era=N:<hex>` shape and
// the bare-hex era-1 shape `belay secrets generate` writes; anything else —
// wrong length, non-hex, uppercase, era 0, no colon after era= — refuses.
func TestParseKeyEnv(t *testing.T) {
	hexKey := hexStr(testKey)
	era, key, err := ParseKeyEnv("era=3:" + hexKey)
	if err != nil || era != 3 || string(key) != string(testKey) {
		t.Fatalf("era-form parse = %d, %v, %v", era, key, err)
	}
	era, key, err = ParseKeyEnv(hexKey)
	if err != nil || era != 1 || string(key) != string(testKey) {
		t.Fatalf("bare-hex parse = %d, %v, %v", era, key, err)
	}
	for _, bad := range []string{
		"", "   ",
		"era=1:",
		"era=0:" + hexKey,
		"era=x:" + hexKey,
		"era=1" + hexKey, // no colon separator
		hexKey[:63],
		hexKey + "00",
		strings.ToUpper(hexKey),
		"zz" + hexKey[:62],
	} {
		if _, _, err := ParseKeyEnv(bad); err == nil {
			t.Fatalf("ParseKeyEnv(%q) = nil error, want a refusal", bad)
		}
	}
}

// TestResolveMode pins the startup contract: a key with no `plain` marker is
// the sealed mode (blob seal + field envelopes, with the optional previous-era
// key whose era must be exactly current−1); `plain` plus a key is the
// fields-only mode (blob unsealed, envelopes live — the I7 delivery-contract
// evolution, the former ErrContradictory refusal); `plain` with no key is the
// fully plaintext posture (legal only for a no-secret schema, enforced at
// declare); NEITHER is ErrNoMode.
func TestResolveMode(t *testing.T) {
	hexKey := hexStr(testKey)

	kr, err := ResolveMode(true, "", "")
	if err != nil || kr.Blob || kr.Fields != nil {
		t.Fatalf("plain+no-key resolution = %+v, %v, want the zero mode", kr, err)
	}
	fieldsOnly, err := ResolveMode(true, "era=2:"+hexKey, "")
	if err != nil || fieldsOnly.Blob || fieldsOnly.Fields == nil || fieldsOnly.Fields.Era != 2 {
		t.Fatalf("plain+key resolution = %+v, %v, want the fields-only mode", fieldsOnly, err)
	}
	sealed, err := ResolveMode(false, "era=2:"+hexKey, "")
	if err != nil || !sealed.Blob || sealed.Fields == nil || sealed.Fields.Era != 2 {
		t.Fatalf("sealed resolution = %+v, %v", sealed, err)
	}
	if _, err := ResolveMode(false, "", ""); !errors.Is(err, ErrNoMode) {
		t.Fatalf("neither resolution error = %v, want ErrNoMode", err)
	}
	if _, err := ResolveMode(false, "era=2:"+hexKey, "era=5:"+hexKey); err == nil || !strings.Contains(err.Error(), "exactly one era back") {
		t.Fatalf("mismatched prev era error = %v, want the window refusal", err)
	}
	sealed, err = ResolveMode(false, "era=2:"+hexKey, "era=1:"+hexStr(flipped()))
	if err != nil || sealed.Fields.PrevEra != 1 {
		t.Fatalf("dual-era resolution = %+v, %v", sealed, err)
	}
	if _, err := ResolveMode(false, "era=2:"+hexKey[:63], ""); err == nil {
		t.Fatal("malformed key resolved")
	}
}

// TestPlainModeRefusal pins the plaintext-mode child's loud refusal of a
// sealed row: it names the mode marker and the row's era.
func TestPlainModeRefusal(t *testing.T) {
	blob, err := Seal(testKey, 4, "notes", []byte(`{}`))
	if err != nil {
		t.Fatalf("Seal: %v", err)
	}
	err = PlainModeRefusal("notes", blob)
	if !errors.Is(err, ErrPlainMode) {
		t.Fatalf("error = %v, want ErrPlainMode", err)
	}
	if !strings.Contains(err.Error(), ModePlain) || !strings.Contains(err.Error(), "key era 4") {
		t.Fatalf("refusal = %v, want the mode marker and the row's era", err)
	}
}

// TestFieldEnvelopeRoundTrip pins the field envelope's shape and round trip:
// the stored form is the JSON-structural marker object (a tagged wire value
// can never carry the `belay_secret` key), the era tag rides inside, and the
// open returns the exact tagged wire-value bytes the envelope replaced.
func TestFieldEnvelopeRoundTrip(t *testing.T) {
	kr := &Keyring{Era: 2, Key: testKey}
	env, err := SealField(kr, "notes", "password", []byte(`{"s":"hunter2"}`))
	if err != nil {
		t.Fatalf("SealField: %v", err)
	}
	if !strings.HasPrefix(env, `{"belay_secret":{"era":2,"nonce":"`) {
		t.Fatalf("envelope %q does not carry the canonical marker framing", env)
	}
	parsed, ok := ParseFieldEnvelope(env)
	if !ok {
		t.Fatalf("envelope %q does not parse back", env)
	}
	pt, err := kr.OpenField("notes", "password", parsed)
	if err != nil {
		t.Fatalf("OpenField: %v", err)
	}
	if string(pt) != `{"s":"hunter2"}` {
		t.Fatalf("open = %q, want the tagged wire value", pt)
	}
	// The canonical framing is stable: a re-marshal of the parsed envelope is
	// byte-identical (the same-content-same-bytes rule, applied to the blob).
	again, _ := json.Marshal(parsed)
	if string(again) != env {
		t.Fatalf("re-marshal %q differs from the stored form %q", again, env)
	}
}

// TestFieldEnvelopeFreshNonce pins the per-field random nonce: two envelopes
// of the SAME wire value under one key differ.
func TestFieldEnvelopeFreshNonce(t *testing.T) {
	kr := &Keyring{Era: 1, Key: testKey}
	a, err := SealField(kr, "notes", "password", []byte(`{"s":"x"}`))
	if err != nil {
		t.Fatalf("SealField a: %v", err)
	}
	b, err := SealField(kr, "notes", "password", []byte(`{"s":"x"}`))
	if err != nil {
		t.Fatalf("SealField b: %v", err)
	}
	if a == b {
		t.Fatal("two envelopes of the same value are byte-identical — the nonce is not fresh per field write")
	}
}

// TestFieldEnvelopeWrongKeyAndSplice pins the canary at the field layer: an
// envelope opened under a wrong key refuses with ErrWrongKey, and an envelope
// spliced from one field (or one table) into another refuses as corrupt — the
// per-field AAD binding, never attacker-chosen bytes.
func TestFieldEnvelopeWrongKeyAndSplice(t *testing.T) {
	kr := &Keyring{Era: 1, Key: testKey}
	env, err := SealField(kr, "notes", "password", []byte(`{"s":"hunter2"}`))
	if err != nil {
		t.Fatalf("SealField: %v", err)
	}
	parsed, _ := ParseFieldEnvelope(env)
	if _, err := (&Keyring{Era: 1, Key: flipped()}).OpenField("notes", "password", parsed); !errors.Is(err, ErrWrongKey) {
		t.Fatalf("wrong-key open error = %v, want ErrWrongKey", err)
	}
	if _, err := kr.OpenField("notes", "username", parsed); !errors.Is(err, ErrWrongKey) {
		t.Fatalf("cross-field splice error = %v, want ErrWrongKey", err)
	}
	if _, err := kr.OpenField("salaries", "password", parsed); !errors.Is(err, ErrWrongKey) {
		t.Fatalf("cross-table splice error = %v, want ErrWrongKey", err)
	}
}

// TestFieldEnvelopeEraWindow pins the dual-era window at the field layer:
// envelopes resolve current + previous era exactly like blobs, and an era
// outside the window refuses naming it.
func TestFieldEnvelopeEraWindow(t *testing.T) {
	prev := mustKey("aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa")
	kr := &Keyring{Era: 2, Key: testKey, PrevEra: 1, PrevKey: prev}
	era1, err := SealField(&Keyring{Era: 1, Key: prev}, "notes", "password", []byte(`{"s":"e1"}`))
	if err != nil {
		t.Fatalf("SealField era 1: %v", err)
	}
	parsed1, ok := ParseFieldEnvelope(era1)
	if !ok || parsed1.BelaySecret.Era != 1 {
		t.Fatalf("envelope %q does not carry the era-1 tag", era1)
	}
	pt, err := kr.OpenField("notes", "password", parsed1)
	if err != nil || string(pt) != `{"s":"e1"}` {
		t.Fatalf("previous-era envelope open = %q, %v", pt, err)
	}
	era3, err := SealField(&Keyring{Era: 3, Key: mustKey("cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc")}, "notes", "password", []byte(`{"s":"e3"}`))
	if err != nil {
		t.Fatalf("SealField era 3: %v", err)
	}
	parsed3, _ := ParseFieldEnvelope(era3)
	_, err = kr.OpenField("notes", "password", parsed3)
	if err == nil || !strings.Contains(err.Error(), "era 3") {
		t.Fatalf("outside-window error = %v, want a refusal naming era 3", err)
	}
}

// TestFieldKeyDomainSeparation pins risk register (a)'s mechanical half: the
// derived subkey is not the db key's bytes, and two different db keys derive
// different subkeys — no field envelope is ever sealed under the blob seal's
// key.
func TestFieldKeyDomainSeparation(t *testing.T) {
	sub := FieldKey(testKey)
	if string(sub) == string(testKey) {
		t.Fatal("the field subkey equals the db key — the domain separation is missing")
	}
	if len(sub) != 32 {
		t.Fatalf("subkey length = %d, want 32", len(sub))
	}
	other := FieldKey(flipped())
	if string(other) == string(sub) {
		t.Fatal("two different db keys derived the same subkey")
	}
	// Deterministic: the same db key derives the same subkey (the read path
	// re-derives it on every open).
	if string(FieldKey(testKey)) != string(sub) {
		t.Fatal("the derivation is not deterministic")
	}
}

// TestIsFieldEnvelope pins the structural discrimination: a tagged wire
// value — exactly one of i/s/a/b — is never read as an envelope, and neither
// is garbage, an empty object, or a null marker.
func TestIsFieldEnvelope(t *testing.T) {
	kr := &Keyring{Era: 1, Key: testKey}
	env, err := SealField(kr, "notes", "password", []byte(`{"s":"x"}`))
	if err != nil {
		t.Fatalf("SealField: %v", err)
	}
	if !IsFieldEnvelope(env) {
		t.Fatal("a real envelope does not discriminate")
	}
	for _, not := range []string{`{"s":"x"}`, `{"i":1}`, `{"a":".y"}`, `{"b":true}`, `{}`, `{"belay_secret":null}`, `not json`, ``} {
		if IsFieldEnvelope(not) {
			t.Fatalf("%q misread as an envelope", not)
		}
	}
}

// TestSealStoredFieldsEnvelopeFirstThenBlobSeal pins the assembly order and
// the belt behind the declare gate: the declared Secret fields envelope
// BEFORE the caller's whole-blob seal (envelope-first-then-blob-seal), plain
// fields ride unchanged, and a nil keyring with a declared secret field
// refuses with ErrFieldNoKey — a keyless posture never stores a plaintext
// secret value.
func TestSealStoredFieldsEnvelopeFirstThenBlobSeal(t *testing.T) {
	kr := &Keyring{Era: 3, Key: testKey}
	raw := map[string]json.RawMessage{
		"name":     json.RawMessage(`{"s":"Ada"}`),
		"password": json.RawMessage(`{"s":"hunter2"}`),
		"value":    json.RawMessage(`{"i":7}`),
	}
	payload, err := SealStoredFields(kr, "notes", raw, []string{"password"})
	if err != nil {
		t.Fatalf("SealStoredFields: %v", err)
	}
	var got map[string]json.RawMessage
	if err := json.Unmarshal(payload, &got); err != nil {
		t.Fatalf("payload %q does not decode: %v", payload, err)
	}
	if string(got["name"]) != `{"s":"Ada"}` || string(got["value"]) != `{"i":7}` {
		t.Fatalf("plain fields did not ride unchanged: %q / %q", got["name"], got["value"])
	}
	if !IsFieldEnvelope(string(got["password"])) {
		t.Fatalf("the secret field %q is not enveloped", got["password"])
	}
	// The whole blob then seals over the enveloped payload (the caller's
	// half): the round trip through both layers returns the original fields.
	blob, err := kr.SealTo("notes", payload)
	if err != nil {
		t.Fatalf("SealTo: %v", err)
	}
	pt, err := kr.Open("notes", blob)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	var opened map[string]json.RawMessage
	if err := json.Unmarshal(pt, &opened); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenStoredFields(kr, "notes", opened); err != nil {
		t.Fatalf("OpenStoredFields: %v", err)
	}
	if string(opened["password"]) != `{"s":"hunter2"}` {
		t.Fatalf("opened secret field = %q, want the original wire value", opened["password"])
	}
	// The keyless belt: a declared secret field with no key refuses.
	if _, err := SealStoredFields(nil, "notes", map[string]json.RawMessage{"password": json.RawMessage(`{"s":"x"}`)}, []string{"password"}); !errors.Is(err, ErrFieldNoKey) {
		t.Fatalf("keyless assembly error = %v, want ErrFieldNoKey", err)
	}
}

// TestOpenStoredFieldsBelts pins the read-side belts: a keyless posture
// meeting an envelope refuses with ErrFieldNoKey (the canary, never silence),
// a tampered envelope refuses with ErrWrongKey, and a legacy plaintext value
// under a declared secret field rides unchanged (migration-on-write).
func TestOpenStoredFieldsBelts(t *testing.T) {
	kr := &Keyring{Era: 1, Key: testKey}
	env, err := SealField(kr, "notes", "password", []byte(`{"s":"hunter2"}`))
	if err != nil {
		t.Fatalf("SealField: %v", err)
	}
	if _, err := OpenStoredFields(nil, "notes", map[string]json.RawMessage{"password": json.RawMessage(env)}); !errors.Is(err, ErrFieldNoKey) {
		t.Fatalf("keyless open error = %v, want ErrFieldNoKey", err)
	}
	// A tampered ciphertext: the AEAD open refuses.
	tampered, _ := ParseFieldEnvelope(env)
	tampered.BelaySecret.Ct = tampered.BelaySecret.Ct[:2] + "00" + tampered.BelaySecret.Ct[4:]
	tamperedText, _ := json.Marshal(tampered)
	if _, err := OpenStoredFields(kr, "notes", map[string]json.RawMessage{"password": tamperedText}); !errors.Is(err, ErrWrongKey) {
		t.Fatalf("tampered open error = %v, want ErrWrongKey", err)
	}
	// A legacy plaintext value rides unchanged.
	legacy := map[string]json.RawMessage{"password": json.RawMessage(`{"s":"legacy"}`), "name": json.RawMessage(`{"s":"Ada"}`)}
	out, err := OpenStoredFields(kr, "notes", legacy)
	if err != nil {
		t.Fatalf("legacy open: %v", err)
	}
	if string(out["password"]) != `{"s":"legacy"}` || string(out["name"]) != `{"s":"Ada"}` {
		t.Fatalf("legacy fields changed: %q / %q", out["password"], out["name"])
	}
}

// TestGenerateKey pins the auto-generation shape: a fresh era-1 framed key
// that parses back to a 32-byte key, and two calls never agree (no seed, no
// replay).
func TestGenerateKey(t *testing.T) {
	a, err := GenerateKey()
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	b, err := GenerateKey()
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	if a == b {
		t.Fatal("two generated keys are identical — the generation is not random")
	}
	era, key, err := ParseKeyEnv(a)
	if err != nil || era != 1 || len(key) != 32 {
		t.Fatalf("generated key does not parse: %d, %d, %v", era, len(key), err)
	}
}
