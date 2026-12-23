package authcore

// Claim signing (trust-arc TR-2).
//
// The session token in session.go binds identity facts to one process. The
// trust arc needs a second primitive that binds AUTHORITY facts — a data scope
// and a per-run grant — to a key the agent cannot read. This file is that
// primitive and nothing more: a canonical claim encoder, HMAC-SHA256 over the
// canonical bytes with a domain label, and a constant-time verifier. There is
// no wire consumer yet; TR-3 attaches the scope claim to `belay-db` and TR-4
// attaches the grant claim to the checker.
//
// Canonical form (TLV, fixed field order, length-prefixed values):
//
//	scope/v3\n
//	kind:5:owner\n
//	owner:2:s1\n
//	org:0:\n
//	write:1:0\n
//	expires_at:10:1790000000\n
//	scope_id:5:owner\n
//	clock:7:foreign\n
//	table:0:\n
//
// The header is the domain label and the claim kind. A field is
// `tag:decimal-length:value\n`; the length prefix means a value can never be
// confused with a separator. A value carrying a line break or NUL is refused
// (the canonical form is one line per field). Field order is fixed by the
// encoder and re-checked by the parser, so two encoders cannot disagree.
//
// The storage-generalization arc's claim changes land as ONE version bump
// (design-storage-generalization §8.4/§11.3): the `org` tenancy field (the
// atomic `school` → `org` rename), the Kind spelling `Org`, and the `table`
// selector field appended last. Every one of them changes the canonical bytes,
// so every MAC changes — the domain label bumps `scope/v1` → `scope/v2` with
// the wire `Scope.Version` in lockstep, and a child that meets a `scope/v1`
// claim refuses it loudly (the MAC cannot verify over the bumped domain; an
// old-spelling Kind fails the claim construction itself). There is no
// dual-accept: the MAC field list IS the version, and it is nameable.
//
// The indexer-prerequisites arc's I2 repeats the ruling for the tenancy-kind
// rename (design-tenancy-kinds §8.2): the kind tokens rename to the closed
// owner/org/admin set (`Student`→`owner`, `Org`→`org`, `Admin`→`admin`),
// which again changes the canonical bytes and every MAC — the domain bumps
// `scope/v2` → `scope/v3`, wire `Scope.Version` 3, no dual-accept. A
// `scope/v2` claim is refused two ways: the MAC cannot verify over the bumped
// domain, and an old-spelling kind token fails the claim construction itself.
//
// The MAC is `HMAC-SHA256(key, domain || "\n" || canonical_bytes)`, base64url
// on the wire. The domain is written twice on purpose (once as the canonical
// header, once as the MAC prefix): a verifier that is handed the wrong claim
// type fails on the explicit domain check before any comparison. A grant MAC
// therefore cannot verify as a scope MAC even with the same key and values.
//
// Key material is never logged, formatted, or placed in an error. `Sign` and
// `Verify` refuse a key shorter than MinKeyBytes with E_KEY, matching
// session.go's LoadKey floor.

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	stderrors "errors"
	"strconv"
	"strings"

	belayerr "github.com/belay-lang/belay/errors"
)

// MinKeyBytes is the signing-key floor. It matches authcore.LoadKey: a shorter
// HMAC key is a misconfiguration, not a choice.
const MinKeyBytes = 32

// Domain labels. They are part of the canonical header and the MAC input, so
// they are wire constants, not free-form strings.
const (
	GrantDomain = "grant/v1"
	ScopeDomain = "scope/v3"
)

// Clock values bound into a scope claim. The foreign's clock is authoritative;
// a caller-supplied `now` is deliberately not encodable (that field is the
// P6-001 resurrection vector).
const (
	ClockForeign = "foreign"
)

// ErrMACMismatch is the constant-time verification failure. It is a plain
// sentinel (not a diagnostic code) because a bad MAC is a refusal, not a
// repairable encoding error: the verifier must not tell an attacker which
// field differed.
var ErrMACMismatch = stderrors.New("authcore: claim MAC does not verify")

// Claim is a canonical, domain-labelled authority claim.
type Claim interface {
	// Canonical returns the deterministic TLV bytes, header included.
	Canonical() ([]byte, error)
	// Domain returns the claim's domain label (GrantDomain or ScopeDomain).
	Domain() string
}

// GrantClaim is the signed per-run grant payload (trust-arc §4.2). `source`
// and `grant_id` are signed claims, not labels: an audit line can trace the
// MAC to the issuer's intent.
type GrantClaim struct {
	Capability string
	Scope      string
	ExpiresAt  int64
	Source     string
	GrantID    string
}

// Domain implements Claim.
func (GrantClaim) Domain() string { return GrantDomain }

// ScopeClaim is the signed data-scope payload (trust-arc §4.1). It binds
// exactly what the foreign uses to build its predicate and decide liveness,
// plus what it may reach: `Table` is the table/schema selector the
// storage-generalization arc adds (§3.2), MAC-bound with the rest so tenancy
// and reach are both facts about the signed token, never about the unsigned
// request. `now` is not a field: the foreign clock is authoritative and is
// represented by ClockForeign.
type ScopeClaim struct {
	Kind  string
	Owner string
	Org   string
	Write bool
	// Table is the MAC-bound table/schema selector. Empty means the claim
	// does not narrow reach beyond the scope itself (the interpreter's
	// pre-declare shape); a claim minted for one table cannot be replayed
	// against another, because the table is inside the MAC input.
	Table     string
	ExpiresAt int64
	ScopeID   string
	// Clock is the liveness authority. Empty selects ClockForeign; any other
	// value is refused by Canonical.
	Clock string
}

// Domain implements Claim.
func (ScopeClaim) Domain() string { return ScopeDomain }

// Canonical encodes a grant claim in the fixed grant/v1 field order:
// capability, scope, expires_at, source, grant_id.
func (c GrantClaim) Canonical() ([]byte, error) {
	capability := strings.TrimSpace(c.Capability)
	if capability == "" {
		return nil, belayerr.Canon(1, 1, "grant claim has no capability")
	}
	if c.ExpiresAt <= 0 {
		return nil, belayerr.Canon(1, 1, "grant claim has no expires_at; a grant must say until")
	}
	return encodeTLV(GrantDomain, []field{
		{"capability", capability},
		{"scope", c.Scope},
		{"expires_at", strconv.FormatInt(c.ExpiresAt, 10)},
		{"source", c.Source},
		{"grant_id", c.GrantID},
	})
}

// Canonical encodes a scope claim in the fixed scope/v3 field order:
// kind, owner, org, write, expires_at, scope_id, clock, table.
func (c ScopeClaim) Canonical() ([]byte, error) {
	switch c.Kind {
	case "admin", "owner", "org":
	default:
		return nil, belayerr.Canon(1, 1, "scope claim has unknown kind "+strconv.Quote(c.Kind))
	}
	switch c.Kind {
	case "owner":
		if c.Owner == "" {
			return nil, belayerr.Canon(1, 1, "owner scope claim has no owner")
		}
	case "org":
		if c.Org == "" {
			return nil, belayerr.Canon(1, 1, "org scope claim has no org")
		}
	}
	if c.ExpiresAt <= 0 {
		return nil, belayerr.Canon(1, 1, "scope claim has no expires_at")
	}
	scopeID := c.ScopeID
	if scopeID == "" {
		scopeID = c.Kind
	}
	if scopeID != c.Kind {
		return nil, belayerr.Canon(1, 1,
			"scope claim scope_id "+strconv.Quote(scopeID)+" does not match kind "+strconv.Quote(c.Kind))
	}
	clock := c.Clock
	if clock == "" {
		clock = ClockForeign
	}
	if clock != ClockForeign {
		return nil, belayerr.Canon(1, 1,
			"scope claim clock "+strconv.Quote(clock)+" is not encodable; the foreign clock is authoritative")
	}
	write := "0"
	if c.Write {
		write = "1"
	}
	return encodeTLV(ScopeDomain, []field{
		{"kind", c.Kind},
		{"owner", c.Owner},
		{"org", c.Org},
		{"write", write},
		{"expires_at", strconv.FormatInt(c.ExpiresAt, 10)},
		{"scope_id", scopeID},
		{"clock", clock},
		{"table", c.Table},
	})
}

// ParseGrantClaim parses canonical grant/v1 bytes. It rejects an unknown,
// duplicate, or out-of-order field and any encoding the canonical encoder
// would not produce (E_CANON).
func ParseGrantClaim(raw []byte) (GrantClaim, error) {
	values, err := parseTLV(raw, GrantDomain,
		[]string{"capability", "scope", "expires_at", "source", "grant_id"})
	if err != nil {
		return GrantClaim{}, err
	}
	expires, err := parseInt64Field(values[2], "expires_at")
	if err != nil {
		return GrantClaim{}, err
	}
	c := GrantClaim{
		Capability: values[0],
		Scope:      values[1],
		ExpiresAt:  expires,
		Source:     values[3],
		GrantID:    values[4],
	}
	if err := roundTrip(c, raw); err != nil {
		return GrantClaim{}, err
	}
	return c, nil
}

// ParseScopeClaim parses canonical scope/v3 bytes with the same strictness as
// ParseGrantClaim. The fixed field order includes the MAC-bound `table`
// selector; a claim bytes-shaped for an older generation (scope/v1, scope/v2)
// is refused by the header check before any field is read.
func ParseScopeClaim(raw []byte) (ScopeClaim, error) {
	values, err := parseTLV(raw, ScopeDomain,
		[]string{"kind", "owner", "org", "write", "expires_at", "scope_id", "clock", "table"})
	if err != nil {
		return ScopeClaim{}, err
	}
	switch values[3] {
	case "0", "1":
	default:
		return ScopeClaim{}, belayerr.Canon(1, 1, "scope claim write is not 0 or 1")
	}
	expires, err := parseInt64Field(values[4], "expires_at")
	if err != nil {
		return ScopeClaim{}, err
	}
	c := ScopeClaim{
		Kind:      values[0],
		Owner:     values[1],
		Org:       values[2],
		Write:     values[3] == "1",
		ExpiresAt: expires,
		ScopeID:   values[5],
		Clock:     values[6],
		Table:     values[7],
	}
	if err := roundTrip(c, raw); err != nil {
		return ScopeClaim{}, err
	}
	return c, nil
}

// Sign returns the base64url MAC of a claim. The key must be at least
// MinKeyBytes; a weaker key is E_KEY, never a silent hash.
func Sign(key []byte, claim Claim) (string, error) {
	sum, err := macBytes(key, claim)
	if err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(sum), nil
}

// VerifyClaim recomputes the claim's MAC and compares in constant time. A malformed
// encoding is E_CANON; a well-formed MAC that differs is ErrMACMismatch. The
// verifier never falls back to unauthenticated fields.
func VerifyClaim(key []byte, claim Claim, mac string) error {
	want, err := macBytes(key, claim)
	if err != nil {
		return err
	}
	got, err := base64.RawURLEncoding.DecodeString(mac)
	if err != nil {
		return belayerr.Canon(1, 1, "claim MAC is not base64url")
	}
	if !hmac.Equal(got, want) {
		return ErrMACMismatch
	}
	return nil
}

// MAC signs a grant claim with the deployment key.
func (c GrantClaim) MAC(key []byte) (string, error) { return Sign(key, c) }

// MAC signs a scope claim with the process key.
func (c ScopeClaim) MAC(key []byte) (string, error) { return Sign(key, c) }

// VerifyGrantMAC verifies a grant claim's MAC. A scope MAC presented here fails
// cross-domain before any value is compared.
func VerifyGrantMAC(key []byte, c GrantClaim, mac string) error { return VerifyClaim(key, c, mac) }

// VerifyScopeMAC verifies a scope claim's MAC.
func VerifyScopeMAC(key []byte, c ScopeClaim, mac string) error { return VerifyClaim(key, c, mac) }

// macBytes is the one MAC construction: domain, newline, canonical bytes.
func macBytes(key []byte, claim Claim) ([]byte, error) {
	if len(key) < MinKeyBytes {
		return nil, belayerr.Key(1, 1, "", "signing key is too weak",
			"got "+strconv.Itoa(len(key))+" bytes; need at least "+strconv.Itoa(MinKeyBytes))
	}
	if claim == nil {
		return nil, belayerr.Canon(1, 1, "nil claim")
	}
	domain := claim.Domain()
	if domain != GrantDomain && domain != ScopeDomain {
		return nil, belayerr.Canon(1, 1, "unknown claim domain "+strconv.Quote(domain))
	}
	canon, err := claim.Canonical()
	if err != nil {
		return nil, err
	}
	header := domain + "\n"
	if !bytes.HasPrefix(canon, []byte(header)) {
		return nil, belayerr.Canon(1, 1,
			"claim canonical bytes do not start with the "+domain+" header")
	}
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(domain))
	mac.Write([]byte{'\n'})
	mac.Write(canon)
	return mac.Sum(nil), nil
}

type field struct{ tag, value string }

// encodeTLV renders the domain header and the fixed field sequence.
func encodeTLV(domain string, fields []field) ([]byte, error) {
	var b bytes.Buffer
	b.WriteString(domain)
	b.WriteByte('\n')
	for _, f := range fields {
		if f.tag == "" || strings.ContainsAny(f.tag, ":\n\x00") {
			return nil, belayerr.Canon(1, 1, "invalid claim field tag")
		}
		if strings.ContainsAny(f.value, "\n\x00") {
			return nil, belayerr.Canon(1, 1,
				"claim field "+f.tag+" contains a line break or NUL")
		}
		b.WriteString(f.tag)
		b.WriteByte(':')
		b.WriteString(strconv.Itoa(len(f.value)))
		b.WriteByte(':')
		b.WriteString(f.value)
		b.WriteByte('\n')
	}
	return b.Bytes(), nil
}

// parseTLV reads exactly the expected header and tags, in order, with no
// trailing bytes. Values are length-prefixed; a length that runs past the
// frame is E_CANON.
func parseTLV(raw []byte, domain string, tags []string) ([]string, error) {
	header := domain + "\n"
	if !bytes.HasPrefix(raw, []byte(header)) {
		return nil, belayerr.Canon(1, 1, "claim header is not "+domain)
	}
	rest := raw[len(header):]
	values := make([]string, 0, len(tags))
	for _, tag := range tags {
		// tag ":"
		if !bytes.HasPrefix(rest, []byte(tag+":")) {
			return nil, belayerr.Canon(1, 1,
				"claim field order mismatch: expected "+tag)
		}
		rest = rest[len(tag)+1:]
		colon := bytes.IndexByte(rest, ':')
		if colon < 0 {
			return nil, belayerr.Canon(1, 1, "claim field "+tag+" has no length")
		}
		lengthText := string(rest[:colon])
		if lengthText == "" || (len(lengthText) > 1 && lengthText[0] == '0') {
			return nil, belayerr.Canon(1, 1, "claim field "+tag+" has a non-canonical length")
		}
		n, err := strconv.Atoi(lengthText)
		if err != nil || n < 0 {
			return nil, belayerr.Canon(1, 1, "claim field "+tag+" has an invalid length")
		}
		rest = rest[colon+1:]
		if n > len(rest) {
			return nil, belayerr.Canon(1, 1, "claim field "+tag+" length runs past the frame")
		}
		values = append(values, string(rest[:n]))
		rest = rest[n:]
		if len(rest) == 0 || rest[0] != '\n' {
			return nil, belayerr.Canon(1, 1, "claim field "+tag+" is not newline-terminated")
		}
		rest = rest[1:]
	}
	if len(rest) != 0 {
		return nil, belayerr.Canon(1, 1, "claim has trailing bytes")
	}
	return values, nil
}

func parseInt64Field(text, tag string) (int64, error) {
	n, err := strconv.ParseInt(text, 10, 64)
	if err != nil || strconv.FormatInt(n, 10) != text {
		return 0, belayerr.Canon(1, 1, "claim field "+tag+" is not a canonical integer")
	}
	return n, nil
}

// roundTrip refuses an input the canonical encoder would not reproduce, so a
// lenient parse can never become a second wire format.
func roundTrip(claim Claim, raw []byte) error {
	again, err := claim.Canonical()
	if err != nil {
		return err
	}
	if !bytes.Equal(again, raw) {
		return belayerr.Canon(1, 1, "claim does not re-encode canonically")
	}
	return nil
}

// String reports the claim kind without values. It exists so an accidental
// %v of a claim in a log cannot print a capability, scope, or owner.
func (c GrantClaim) String() string { return "GrantClaim" }

// String reports the claim kind without values.
func (c ScopeClaim) String() string { return "ScopeClaim" }

// GoString mirrors String for %#v.
func (c GrantClaim) GoString() string { return "GrantClaim" }

// GoString mirrors String for %#v.
func (c ScopeClaim) GoString() string { return "ScopeClaim" }
