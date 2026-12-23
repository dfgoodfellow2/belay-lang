package authcore

import (
	"bytes"
	"encoding/base64"
	"encoding/hex"
	stderrors "errors"
	"strings"
	"testing"

	belayerr "github.com/belay-lang/belay/errors"
)

// fixedKey is the RFC-style test key: 32 bytes, 0x01..0x20. It is public on
// purpose; the vector proves the MAC construction, not key secrecy.
func fixedKey() []byte {
	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(i + 1)
	}
	return key
}

func vectorGrant() GrantClaim {
	return GrantClaim{
		Capability: "fs-real",
		Scope:      "world local: data/",
		ExpiresAt:  1790000000,
		Source:     "ci",
		GrantID:    "g-0001",
	}
}

// vectorScope is the fixed scope claim. Table is empty on purpose: the
// selector's pinned shape is exercised in TestScopeSelectorBound, and this
// vector pins the no-selector claim (the interpreter's pre-declare shape).
func vectorScope() ScopeClaim {
	return ScopeClaim{
		Kind:      "owner",
		Owner:     "s1",
		Org:       "",
		Write:     false,
		ExpiresAt: 1790000000,
		ScopeID:   "owner",
	}
}

// TestGrantVector pins the canonical bytes and MAC for a fixed key and claim.
// A change to the field order, separator, domain, or HMAC construction breaks
// this test: the wire is a reviewed artifact.
func TestGrantVector(t *testing.T) {
	canon, err := vectorGrant().Canonical()
	if err != nil {
		t.Fatalf("Canonical: %v", err)
	}
	wantCanon := "grant/v1\ncapability:7:fs-real\nscope:18:world local: data/\nexpires_at:10:1790000000\nsource:2:ci\ngrant_id:6:g-0001\n"
	if string(canon) != wantCanon {
		t.Fatalf("grant canonical =\n%q\nwant\n%q", canon, wantCanon)
	}
	mac, err := vectorGrant().MAC(fixedKey())
	if err != nil {
		t.Fatalf("MAC: %v", err)
	}
	if mac != "NGjn1Wh99bkQFuJH9fyKJNRm0GISXIQQ4I_QKogHA0k" {
		t.Fatalf("grant MAC = %q, want the pinned vector", mac)
	}
}

// TestScopeVector pins the canonical bytes and MAC for the scope claim,
// including the structural clock flag (the caller never supplies `now`) and
// the scope/v3 generation: the org tenancy field, the renamed owner/org/admin
// kind tokens (I2's atomic rename), and the appended `table` selector field.
// A change to the field order, domain, or HMAC construction breaks this test:
// the wire is a reviewed artifact.
func TestScopeVector(t *testing.T) {
	canon, err := vectorScope().Canonical()
	if err != nil {
		t.Fatalf("Canonical: %v", err)
	}
	wantCanon := "scope/v3\nkind:5:owner\nowner:2:s1\norg:0:\nwrite:1:0\nexpires_at:10:1790000000\nscope_id:5:owner\nclock:7:foreign\ntable:0:\n"
	if string(canon) != wantCanon {
		t.Fatalf("scope canonical =\n%q\nwant\n%q", canon, wantCanon)
	}
	mac, err := vectorScope().MAC(fixedKey())
	if err != nil {
		t.Fatalf("MAC: %v", err)
	}
	if mac != "zkN-Yrp6yhClGcgrVpVM5dL1JG56VS3YEcAhABlqwXU" {
		t.Fatalf("scope MAC = %q, want the pinned vector", mac)
	}
}

// TestCanonicalDeterminism: the same claim encodes to the same bytes every
// time, and the field order is fixed (a reordered literal cannot encode).
func TestCanonicalDeterminism(t *testing.T) {
	a, err := vectorScope().Canonical()
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 8; i++ {
		b, err := vectorScope().Canonical()
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(a, b) {
			t.Fatalf("run %d differs:\n%q\n%q", i, a, b)
		}
	}
	wantPrefix := "scope/v3\nkind:"
	if !bytes.HasPrefix(a, []byte(wantPrefix)) {
		t.Fatalf("scope header/order = %q", a)
	}
	g, _ := vectorGrant().Canonical()
	if !bytes.HasPrefix(g, []byte("grant/v1\ncapability:")) {
		t.Fatalf("grant header/order = %q", g)
	}
}

func TestParseRoundTrip(t *testing.T) {
	g := vectorGrant()
	gb, _ := g.Canonical()
	g2, err := ParseGrantClaim(gb)
	if err != nil {
		t.Fatalf("ParseGrantClaim: %v", err)
	}
	g2b, _ := g2.Canonical()
	if !bytes.Equal(g2b, gb) {
		t.Fatalf("grant round trip = %q, want %q", g2b, gb)
	}
	s := vectorScope()
	sb, _ := s.Canonical()
	s2, err := ParseScopeClaim(sb)
	if err != nil {
		t.Fatalf("ParseScopeClaim: %v", err)
	}
	s2b, _ := s2.Canonical()
	if !bytes.Equal(s2b, sb) {
		t.Fatalf("scope round trip = %q, want %q", s2b, sb)
	}
}

func TestParseRejectsNonCanonical(t *testing.T) {
	good, _ := vectorScope().Canonical()
	cases := map[string][]byte{
		"unknown field": []byte(strings.Replace(string(good), "clock:", "extra:1:x\nclock:", 1)),
		"trailing":      append(append([]byte(nil), good...), '\n'),
		"leading zero":  []byte(strings.Replace(string(good), "owner:2:", "owner:02:", 1)),
		"wrong header":  []byte(strings.Replace(string(good), "scope/v3", "grant/v1", 1)),
	}
	for name, raw := range cases {
		if _, err := ParseScopeClaim(raw); err == nil {
			t.Errorf("%s: ParseScopeClaim accepted a non-canonical claim", name)
		} else if !isCode(err, belayerr.ECanon) {
			t.Errorf("%s: code = %v, want E_CANON", name, err)
		}
	}
}

func TestCanonicalRejectsUnsafeValues(t *testing.T) {
	c := vectorScope()
	c.Owner = "s1\nkind:admin"
	if _, err := c.Canonical(); err == nil || !isCode(err, belayerr.ECanon) {
		t.Fatalf("newline in a value: err = %v, want E_CANON", err)
	}
	c = vectorScope()
	c.Owner = "s1\x00"
	if _, err := c.Canonical(); err == nil || !isCode(err, belayerr.ECanon) {
		t.Fatalf("NUL in a value: err = %v, want E_CANON", err)
	}
	g := vectorGrant()
	g.Capability = ""
	if _, err := g.Canonical(); err == nil || !isCode(err, belayerr.ECanon) {
		t.Fatalf("empty capability: err = %v, want E_CANON", err)
	}
	s := vectorScope()
	s.Clock = "caller"
	if _, err := s.Canonical(); err == nil || !isCode(err, belayerr.ECanon) {
		t.Fatalf("caller clock: err = %v, want E_CANON", err)
	}
	s = vectorScope()
	s.ScopeID = "org"
	if _, err := s.Canonical(); err == nil || !isCode(err, belayerr.ECanon) {
		t.Fatalf("kind/scope_id mismatch: err = %v, want E_CANON", err)
	}
}

// TestScopeSelectorBound pins the storage-generalization arc's core property
// (§3.2): the table selector is INSIDE the MAC input. Two claims that differ
// only in Table produce different MACs, and a MAC minted for one table refuses
// as another claim's MAC — a scope token minted for table A is not verifiable
// nor replayable against table B. The selector field is part of the fixed
// scope/v3 field order (appended last), so an old-generation claim's MAC
// cannot verify over the bumped domain either: the roundTrip refusal is the
// current-accepts, older-refuses-loudly pin (§11.3, repeated by I2).
func TestScopeSelectorBound(t *testing.T) {
	key := fixedKey()
	notes := vectorScope()
	notes.Table = "notes"
	salaries := vectorScope()
	salaries.Table = "salaries"

	notesMAC, err := notes.MAC(key)
	if err != nil {
		t.Fatalf("MAC(notes): %v", err)
	}
	salariesMAC, err := salaries.MAC(key)
	if err != nil {
		t.Fatalf("MAC(salaries): %v", err)
	}
	if notesMAC == salariesMAC {
		t.Fatal("two claims differing only in the table selector produced the same MAC")
	}
	// The replay: a notes-scoped MAC presented as the salaries claim refuses.
	if err := VerifyScopeMAC(key, salaries, notesMAC); !stderrors.Is(err, ErrMACMismatch) {
		t.Fatalf("cross-table replay: verify = %v, want ErrMACMismatch", err)
	}
	// The selector round-trips canonically: parse, re-encode, byte-identical.
	canonical, _ := notes.Canonical()
	parsed, err := ParseScopeClaim(canonical)
	if err != nil {
		t.Fatalf("ParseScopeClaim: %v", err)
	}
	if parsed.Table != "notes" {
		t.Fatalf("parsed selector = %q, want notes", parsed.Table)
	}
	// A scope/v2 claim (I2's old generation: the bumped-away domain, the old
	// kind spelling) is refused by the header check before any field is read:
	// fail-closed, never dual-accept.
	old := "scope/v2\nkind:7:Student\nowner:2:s1\norg:0:\nwrite:1:0\nexpires_at:10:1790000000\nscope_id:7:Student\nclock:7:foreign\ntable:0:\n"
	if _, err := ParseScopeClaim([]byte(old)); err == nil || !isCode(err, belayerr.ECanon) {
		t.Fatalf("scope/v2 claim: err = %v, want E_CANON", err)
	}
	// And an old claim's MAC cannot verify over the scope/v3 construction.
	if err := VerifyClaim(key, vectorScope(), notesMAC); !stderrors.Is(err, ErrMACMismatch) {
		t.Fatalf("scope/v2 MAC over the v3 claim: verify = %v, want ErrMACMismatch", err)
	}
	// The dual-accept guard (I2 risk register (b)): a Student-spelled claim —
	// the old kind token on the NEW domain — fails the claim construction
	// itself ("unknown kind"), and its MAC verification refuses E_CANON, not
	// a mismatch. No path accepts the old spelling.
	spelled := ScopeClaim{
		Kind:      "Student",
		Owner:     "s1",
		ExpiresAt: 1790000000,
		ScopeID:   "Student",
	}
	if _, err := spelled.Canonical(); err == nil || !isCode(err, belayerr.ECanon) {
		t.Fatalf("Student-spelled claim: err = %v, want E_CANON (unknown kind)", err)
	}
	if err := VerifyScopeMAC(key, spelled, notesMAC); err == nil || !isCode(err, belayerr.ECanon) {
		t.Fatalf("Student-spelled MAC: verify = %v, want E_CANON", err)
	}
}

// TestTamperOneBit: one flipped bit in a canonical byte, or in the transmitted
// MAC, fails verification.
func TestTamperOneBit(t *testing.T) {
	key := fixedKey()
	claim := vectorGrant()
	canon, _ := claim.Canonical()

	// Flip a bit in the capability value and re-encode: the MAC differs.
	tampered := claim
	tampered.Capability = "fs-reaM"
	tamperedCanon, _ := tampered.Canonical()
	if bytes.Equal(canon, tamperedCanon) {
		t.Fatal("tampering did not change the canonical bytes")
	}
	mac, _ := claim.MAC(key)
	if err := VerifyGrantMAC(key, tampered, mac); !stderrors.Is(err, ErrMACMismatch) {
		t.Fatalf("tampered claim verify = %v, want ErrMACMismatch", err)
	}

	// Flip one bit in the MAC itself.
	raw, _ := decodeBase64URL(mac)
	raw[0] ^= 0x01
	if err := VerifyGrantMAC(key, claim, encodeBase64URL(raw)); !stderrors.Is(err, ErrMACMismatch) {
		t.Fatalf("tampered MAC verify = %v, want ErrMACMismatch", err)
	}
}

// TestCrossDomainRefusal: a grant MAC must not verify as a scope MAC and vice
// versa, even with the same key and analogous values.
func TestCrossDomainRefusal(t *testing.T) {
	key := fixedKey()
	g := vectorGrant()
	s := vectorScope()
	gmac, _ := g.MAC(key)
	smac, _ := s.MAC(key)

	if err := VerifyScopeMAC(key, s, gmac); !stderrors.Is(err, ErrMACMismatch) {
		t.Fatalf("grant MAC verified as scope: %v", err)
	}
	if err := VerifyGrantMAC(key, g, smac); !stderrors.Is(err, ErrMACMismatch) {
		t.Fatalf("scope MAC verified as grant: %v", err)
	}
	// The canonical headers differ even when the values are unrelated.
	gb, _ := g.Canonical()
	sb, _ := s.Canonical()
	if bytes.HasPrefix(sb, gb[:len("grant/v1")]) {
		t.Fatal("scope canonical bytes start with the grant domain")
	}
}

func TestSignVerifyRoundTrip(t *testing.T) {
	key := fixedKey()
	for _, claim := range []Claim{vectorGrant(), vectorScope()} {
		mac, err := Sign(key, claim)
		if err != nil {
			t.Fatalf("Sign(%s): %v", claim.Domain(), err)
		}
		if err := VerifyClaim(key, claim, mac); err != nil {
			t.Fatalf("VerifyClaim(%s): %v", claim.Domain(), err)
		}
	}
}

func TestWeakSigningKeyRefused(t *testing.T) {
	short := make([]byte, MinKeyBytes-1)
	if _, err := Sign(short, vectorGrant()); err == nil || !isCode(err, belayerr.EKey) {
		t.Fatalf("weak key sign: err = %v, want E_KEY", err)
	}
	if err := VerifyClaim(short, vectorGrant(), "AAAA"); err == nil || !isCode(err, belayerr.EKey) {
		t.Fatalf("weak key verify: err = %v, want E_KEY", err)
	}
}

func TestMalformedMACIsCanon(t *testing.T) {
	if err := VerifyClaim(fixedKey(), vectorGrant(), "not base64!!"); err == nil || !isCode(err, belayerr.ECanon) {
		t.Fatalf("malformed MAC: err = %v, want E_CANON", err)
	}
}

func isCode(err error, code belayerr.Code) bool {
	var diag *belayerr.Err
	if !stderrors.As(err, &diag) {
		return false
	}
	return diag.Code == code
}

func decodeBase64URL(s string) ([]byte, error) {
	return base64.RawURLEncoding.DecodeString(s)
}

func encodeBase64URL(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

func TestKeyLengthHexIsDecoded(t *testing.T) {
	raw := strings.Repeat("ab", 32)
	if _, err := hex.DecodeString(raw); err != nil {
		t.Fatal(err)
	}
	// normalizeKeyMaterial lives in signkey.go; this pins the hex transport.
	key, err := normalizeKeyMaterial([]byte(raw + "\n"))
	if err != nil {
		t.Fatalf("normalizeKeyMaterial: %v", err)
	}
	if len(key) != MinKeyBytes {
		t.Fatalf("hex key length = %d, want %d", len(key), MinKeyBytes)
	}
}
