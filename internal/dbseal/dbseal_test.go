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

// TestResolveMode pins the startup contract: the plain marker takes the mode
// (nil keyring); a key enables sealed mode with the optional previous-era key
// whose era must be exactly current−1; NEITHER is ErrNoMode; BOTH is
// ErrContradictory.
func TestResolveMode(t *testing.T) {
	hexKey := hexStr(testKey)

	kr, err := ResolveMode(true, "", "")
	if err != nil || kr != nil {
		t.Fatalf("plain resolution = %v, %v, want nil, nil", kr, err)
	}
	if _, err := ResolveMode(true, EnvKey+"-should-not-be-here="+hexKey, ""); !errors.Is(err, ErrContradictory) {
		t.Fatalf("contradictory resolution error = %v, want ErrContradictory", err)
	}
	if _, err := ResolveMode(false, "", ""); !errors.Is(err, ErrNoMode) {
		t.Fatalf("neither resolution error = %v, want ErrNoMode", err)
	}
	kr, err = ResolveMode(false, "era=2:"+hexKey, "")
	if err != nil || kr == nil || kr.Era != 2 || kr.PrevEra != 0 {
		t.Fatalf("sealed resolution = %+v, %v", kr, err)
	}
	if _, err := ResolveMode(false, "era=2:"+hexKey, "era=5:"+hexKey); err == nil || !strings.Contains(err.Error(), "exactly one era back") {
		t.Fatalf("mismatched prev era error = %v, want the window refusal", err)
	}
	kr, err = ResolveMode(false, "era=2:"+hexKey, "era=1:"+hexStr(flipped()))
	if err != nil || kr == nil || kr.PrevEra != 1 {
		t.Fatalf("dual-era resolution = %+v, %v", kr, err)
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
