package check

import (
	"encoding/json"
	"strconv"
	"strings"
	"time"

	belayerr "github.com/belay-lang/belay/errors"
)

// GrantEnvVar is the per-run grant transport (M42 b3). It carries a JSON array
// of GrantToken values. It is deliberately dumb: who/what/where/until, with no
// policy grammar. The checker reads it from the run environment only; it never
// reads a grant from an agent-writable path. v1 transport is UNSIGNED; the
// signing service is a follow-up module arc (the authcore pattern).
const GrantEnvVar = "BELAY_GRANTS"

// GrantToken is one per-run grant. Capability and Scope say what authority
// covers where; Scope is an EXACT structural id (not a substring, not `*` — the
// standing tier owns wildcards). ExpiresAt (unix seconds) is the TTL-only
// revocation; Source is provenance for the human and the log. The standing
// `.belay-policy` tier is the "don't ask again" grant; a token is this run only.
type GrantToken struct {
	Capability string `json:"capability"`
	Scope      string `json:"scope"`
	ExpiresAt  int64  `json:"expires_at"`
	Source     string `json:"source"`
}

// ParseGrantTokens parses BELAY_GRANTS at now. A malformed payload or a token
// without a capability/expiry is absent and gets a specific E_POLICY
// diagnostic; an expired token is absent with its own diagnostic. Fail closed:
// a token that cannot be validated never grants anything.
func ParseGrantTokens(raw string, now time.Time) ([]GrantToken, belayerr.List) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	var tokens []GrantToken
	if err := json.Unmarshal([]byte(raw), &tokens); err != nil {
		return nil, belayerr.List{belayerr.GrantMalformed("BELAY_GRANTS is not a JSON array of grants: " + err.Error())}
	}
	out := make([]GrantToken, 0, len(tokens))
	var diags belayerr.List
	for i, t := range tokens {
		t.Capability = strings.TrimSpace(t.Capability)
		t.Scope = strings.TrimSpace(t.Scope)
		t.Source = strings.TrimSpace(t.Source)
		if t.Capability == "" {
			diags = append(diags, belayerr.GrantMalformed("BELAY_GRANTS token "+strconv.Itoa(i)+" has no capability"))
			continue
		}
		// S2: a per-run token binds to CONTENT, not to a wildcard spelling. A
		// `*`/empty scope would cover every need by assertion, which is the
		// standing `.belay-policy` tier's job, not a per-run token's. Refuse it
		// at parse, so it cannot sit in the resolved policy and match by luck.
		if t.Scope == "" || t.Scope == "*" {
			diags = append(diags, belayerr.GrantMalformed("BELAY_GRANTS token "+strconv.Itoa(i)+" ("+t.Capability+") names scope "+strconv.Quote(t.Scope)+"; a per-run grant must name an exact scope (only a standing .belay-policy grant may carry a wildcard)"))
			continue
		}
		if t.ExpiresAt <= 0 {
			diags = append(diags, belayerr.GrantMalformed("BELAY_GRANTS token "+strconv.Itoa(i)+" ("+t.Capability+") has no expires_at; a grant must say until"))
			continue
		}
		if t.ExpiresAt <= now.Unix() {
			diags = append(diags, belayerr.GrantExpired(t.Capability, t.Scope, t.ExpiresAt, t.Source))
			continue
		}
		out = append(out, t)
	}
	return out, diags
}

// applyEnvGrants merges the run environment's tokens into the resolved policy.
func applyEnvGrants(pol *Policy, raw string, now time.Time) {
	tokens, diags := ParseGrantTokens(raw, now)
	pol.Tokens = append(pol.Tokens, tokens...)
	pol.Diagnostics = append(pol.Diagnostics, diags...)
}

// Covers reports whether either tier covers a (capability, scope) need. The
// standing file grants any scope for its flag (that tier IS the operator's
// wildcard); a per-run token must match the scope structurally. Standing grants
// are the "don't ask again" tier; a token is per-run.
func (p Policy) Covers(capability, scope string) bool {
	if p.Grants[capability] {
		return true
	}
	for _, t := range p.Tokens {
		if tokenCovers(t, capability, scope) {
			return true
		}
	}
	return false
}

// tokenCovers is the one grant/need matcher. Capability aliases are normalized
// (`--fs-real`, `fs-real`, `FsCapability`); the scope match is STRUCTURAL
// (normalized exact equality), never a substring or a per-run wildcard.
func tokenCovers(t GrantToken, capability, scope string) bool {
	if !grantCapabilityMatch(t.Capability, capability) {
		return false
	}
	return grantScopeMatch(t.Scope, scope)
}

func grantCapabilityMatch(got, want string) bool {
	return normalizeGrantCapability(got) == normalizeGrantCapability(want)
}

func normalizeGrantCapability(c string) string {
	c = strings.TrimSpace(strings.ToLower(strings.TrimPrefix(strings.TrimSpace(c), "--")))
	switch c {
	case "fs-real", "fscapability", "fsreadcapability", "fswritecapability", "real-fs", "filesystem":
		return "fs-real"
	case "trusted foreign", "foreign trusted", "trusted-foreign", "audit", ".belay-audit", "audit-grant":
		return "trusted foreign"
	case "fs_root", "fs-root", "fsroot", "root":
		return "fs_root"
	default:
		return c
	}
}

// normalizeGrantScope canonicalizes a scope for structural comparison: case and
// runs of whitespace are normalized, but the CONTENT is preserved exactly.
func normalizeGrantScope(s string) string {
	return strings.Join(strings.Fields(strings.ToLower(s)), " ")
}

// grantScopeMatch is the S2 fix (TR-1): a token's scope must equal the need's
// scope after normalization. The old implementation used a case-insensitive
// BIDIRECTIONAL SUBSTRING plus a bare `*` wildcard, which bound a trust decision
// to spelling: a token for `data` matched the need `world local: data/`, a token
// for `local` matched it too, and a broader need could match a narrower token.
// Structural equality means two grants that merely share a substring have
// nothing to do with each other. `*` is meaningful only in the standing
// `.belay-policy` tier (Covers returns early on `p.Grants[capability]`); a
// per-run token containing `*` is refused at parse.
func grantScopeMatch(got, want string) bool {
	got, want = normalizeGrantScope(got), normalizeGrantScope(want)
	if got == "" || want == "" {
		return false
	}
	return got == want
}

// tokenCoversForeign reports whether a per-run token grants the trusted tier
// to one foreign name. The token is per-run and unsigned in v1, so it carries
// no declaration hash; the standing `.belay-audit` remains the pinned tier.
func tokenCoversForeign(tokens []GrantToken, name string) bool {
	for _, t := range tokens {
		if tokenCovers(t, "trusted foreign", name) {
			return true
		}
	}
	return false
}

// TokensForFlags returns the per-run tokens that cover one of the governed
// flags the invocation selected, in environment order. The run preamble uses
// it to record the per-run tier as loudly as the standing file tier.
func (p Policy) TokensForFlags(flags []string) []GrantToken {
	var out []GrantToken
	for _, t := range p.Tokens {
		for _, flag := range flags {
			if grantCapabilityMatch(t.Capability, flag) {
				out = append(out, t)
				break
			}
		}
	}
	return out
}

// UnusedGrantTokens reports per-run tokens that match no real need. standing
// file grants are not reported: they are the reusable "don't ask again" tier
// and may cover other programs. usedFlags are the governed flags this
// invocation actually selected, so a `--as` token is not called unused.
func UnusedGrantTokens(p *Project, pol Policy, usedFlags []string) []GrantToken {
	needs := grantNeeds(p)
	var out []GrantToken
	for _, t := range pol.Tokens {
		used := false
		for _, flag := range usedFlags {
			if grantCapabilityMatch(t.Capability, flag) {
				used = true
				break
			}
		}
		if !used {
			for _, n := range needs {
				if tokenCovers(t, n.Capability, n.Scope) {
					used = true
					break
				}
			}
		}
		if !used {
			out = append(out, t)
		}
	}
	return out
}
