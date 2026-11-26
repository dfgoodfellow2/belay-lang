package check

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"

	"github.com/belay-lang/belay/syntax"
)

// AuditFile is the human-owned audited-foreigns settings file (M18b, enforced
// M22, hash-pinned M26). It lives in the project root and grants the `trusted`
// tier to a foreign by canonical name AND by the content hash of the foreign
// declaration it audited. It is human-owned by convention: agents and tools
// must not edit it, because `trusted` removes the seam's sandboxing and makes
// the foreign's result statically clean. The design's monotonicity rule is
// exactly this: an agent cannot grant itself trust.
//
// Line format (whitespace-separated; `#` starts a comment):
//
//	trusted go.clean_attack hash 2c26b46b68ffc68ff99b453c1d30413413422d706483bfa0f98a5e886266e7ae
//
// The `hash` field is REQUIRED. It is the SHA-256 of the foreign declaration's
// canonical text (ForeignHash). A grant whose hash does not match the current
// declaration is denied: auditing binary A no longer trusts binary B. The
// `--allow-unaudited-trusted` escape remains the explicit way to accept a
// trusted-but-unaudited seam.
const AuditFile = ".belay-audit"

// LoadAuditGrants reads the audit grants from dir's .belay-audit. A missing or
// unreadable file yields no grants (the safe default: trusted is denied).
func LoadAuditGrants(dir string) map[string]string {
	if dir == "" {
		dir = "."
	}
	data, err := os.ReadFile(filepath.Join(dir, AuditFile))
	if err != nil {
		return nil
	}
	return ParseAuditGrants(data)
}

// ParseAuditGrants parses the .belay-audit text into a name -> content-hash map.
// Blank lines and `#` comments are ignored. A `trusted <name>` entry grants only
// when an adjacent `hash <sha256>` field is present; an entry without a hash
// grants nothing (M26 hash-pinning).
func ParseAuditGrants(data []byte) map[string]string {
	out := make(map[string]string)
	for _, line := range strings.Split(string(data), "\n") {
		if i := strings.IndexByte(line, '#'); i >= 0 {
			line = line[:i]
		}
		fields := strings.Fields(line)
		if len(fields) < 2 || fields[0] != "trusted" {
			continue
		}
		name := fields[1]
		hash := ""
		for i := 2; i < len(fields); i++ {
			f := fields[i]
			switch {
			case strings.HasPrefix(f, "hash:"):
				hash = strings.TrimPrefix(f, "hash:")
			case f == "hash" && i+1 < len(fields):
				hash = fields[i+1]
				i++
			}
		}
		if hash == "" {
			continue
		}
		out[name] = strings.ToLower(hash)
	}
	return out
}

// CanonicalForeignText is the stable text a content hash pins: the declaration's
// tier, name, parameter types, return type, bounds, and accepted risks, without
// source positions or formatting.
func CanonicalForeignText(d *syntax.ForeignDecl) string {
	if d == nil {
		return ""
	}
	var b strings.Builder
	tier := "sandboxed"
	if d.Trusted {
		tier = "trusted"
	}
	b.WriteString("foreign ")
	b.WriteString(tier)
	b.WriteString(" ")
	b.WriteString(d.Name)
	b.WriteString("(")
	for i, p := range d.Params {
		if i > 0 {
			b.WriteString(", ")
		}
		b.WriteString(p.Name + ": " + p.Type.String())
	}
	b.WriteString(") -> ")
	if d.Return != nil {
		b.WriteString(d.Return.String())
	}
	for _, bd := range d.Bounds {
		b.WriteString("\n  bounds " + bd.Canonical())
	}
	for _, r := range d.AcceptedRisk {
		b.WriteString("\n  accepted risk " + r)
	}
	return b.String()
}

// ForeignHash returns the SHA-256 (lowercase hex) of the foreign declaration's
// canonical text. `.belay-audit` grants pin this value.
func ForeignHash(d *syntax.ForeignDecl) string {
	sum := sha256.Sum256([]byte(CanonicalForeignText(d)))
	return hex.EncodeToString(sum[:])
}
