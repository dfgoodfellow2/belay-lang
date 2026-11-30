package check

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/belay-lang/belay/authcore"
	belayerr "github.com/belay-lang/belay/errors"
)

// PolicyFile is the human-owned dangerous-operation policy file (M39, S2). It
// lives above the source, at the project root, exactly like `.belay-audit`. A
// governed flag is a SELECTION among the grants a human pre-authorized here; the
// flag alone is not authority. The file is human-owned by convention: agents
// and tools must not create or edit it, because a grant in agent-writable
// territory is self-service authority.
//
// Line format (whitespace-separated; `#` starts a comment):
//
//	grant --allow-unaudited-trusted
//	grant --fs-real
//	grant --foreign-env
//	grant --as
//	grant --no-enforce
//	argon_max_mib 256
//
// A `grant` line names exactly one governed flag; an unknown name grants
// nothing (fail closed). `argon_max_mib` sets the Argon2 memory ceiling the
// driver forwards to the trusted auth foreign. Its value is validated: below
// the 19 MiB policy floor or above the 1 GiB hard cap is rejected loudly and the
// 128 MiB default stays in force.
const PolicyFile = ".belay-policy"

// IsGoverned reports whether flag is in the sealed governed-flag inventory
// (GovernedFlags in defaults.go). The leading `--`
// is required, matching the flag's spelling on the command line.
func IsGoverned(flag string) bool {
	for _, f := range GovernedFlags {
		if f == flag {
			return true
		}
	}
	return false
}

// Policy is the resolved dangerous-operation policy for one source: the
// pre-authorized grant set, the optional Argon2 ceiling override, the root the
// canonical file came from, and the sibling file that was refused as
// agent-writable territory.
type Policy struct {
	// Grants is the set of governed flags the human pre-authorized.
	Grants map[string]bool
	// ArgonMaxMiB is the validated Argon2 memory ceiling in MiB. Zero means
	// the policy did not set one (the auth core's 128 MiB default applies).
	ArgonMaxMiB int
	// InvalidArgon is the raw `argon_max_mib` value when it failed validation.
	// The driver reports it loudly and leaves the default in force.
	InvalidArgon string
	// DuplicateArgon is true when more than one `argon_max_mib` line appeared.
	// The first line wins and the driver reports the duplicate loudly: a later
	// line must never silently raise the reviewed budget.
	DuplicateArgon bool
	// SessionTTLSeconds is the policy-owned auth session lifetime (T7). Zero
	// means the auth core's default applies. It replaces the ambient
	// BELAY_AUTH_TTL_SECONDS knob; the driver forwards this value to the
	// trusted auth foreign.
	SessionTTLSeconds int
	// InvalidSessionTTL is the raw `session_ttl_seconds` value when it failed
	// validation; InvalidSessionTTLReason carries the validation clause.
	InvalidSessionTTL       string
	InvalidSessionTTLReason string
	// DuplicateSessionTTL is true when more than one `session_ttl_seconds`
	// line appeared. The first reviewed value stays in force.
	DuplicateSessionTTL bool
	// Tokens are the valid per-run grants resolved from BELAY_GRANTS (M42 b3).
	// They are merged with the standing file grants by GrantsFlag/Covers; an
	// expired or malformed token is absent and recorded in Diagnostics.
	Tokens []GrantToken
	// Root is the directory the canonical `.belay-policy` was read from ("" if
	// none was used).
	Root string
	// RefusedSibling is the path of a `.belay-policy` sitting in the source
	// file's own directory. It is agent-writable territory and is always
	// ignored; unlike `.belay-audit` there is no flag escape, because the
	// escape itself would need policy authorization.
	RefusedSibling string
	// NoRepo is true when the source has no repository boundary: no ancestor
	// contains `.git`. A human-owned policy must live inside a repository, so
	// the resolver refuses outright rather than walking into agent-writable
	// territory above it (M40 batch 2).
	NoRepo bool
	// Diagnostics are enforcing defects in the policy file itself.
	Diagnostics belayerr.List
}

// GrantsFlag reports whether either tier pre-authorized one governed flag. The
// standing file is exact; a per-run token may spell the capability with or
// without the leading `--`.
func (p Policy) GrantsFlag(flag string) bool {
	if p.Grants[flag] {
		return true
	}
	for _, t := range p.Tokens {
		if grantCapabilityMatch(t.Capability, flag) {
			return true
		}
	}
	return false
}

// RefusalHint explains why no human-owned policy could be used. It reports the
// no-repository refusal first: with no trust-root boundary at all, moving a
// grant "above the source" would only reach agent-writable territory. Empty
// when a canonical policy was resolved and no sibling was refused.
func (p Policy) RefusalHint() string {
	if p.NoRepo {
		return belayerr.NoRepoHint
	}
	if p.RefusedSibling == "" {
		return ""
	}
	return "a `.belay-policy` beside the source (" + p.RefusedSibling + ") is in agent-writable territory and was refused; move the human grant above the source (the project root)"
}

// PolicyPath returns the canonical file path the policy was loaded from, or ""
// when no policy was resolved.
func (p Policy) PolicyPath() string {
	if p.Root == "" {
		return ""
	}
	return filepath.Join(p.Root, PolicyFile)
}

// ParsePolicy parses `.belay-policy` text. Blank lines and `#` comments are
// ignored. Unknown `grant` names are ignored (they grant nothing), which is the
// fail-closed direction: a typo cannot widen authority. A duplicated
// `argon_max_mib` keeps the first value and is recorded loudly.
func ParsePolicy(data []byte) Policy {
	pol := Policy{Grants: map[string]bool{}}
	for _, line := range strings.Split(string(data), "\n") {
		if j := strings.IndexByte(line, '#'); j >= 0 {
			line = line[:j]
		}
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		switch fields[0] {
		case "grant":
			if len(fields) != 2 || !IsGoverned(fields[1]) {
				continue
			}
			pol.Grants[fields[1]] = true
		case "argon_max_mib":
			if len(fields) != 2 {
				continue
			}
			if pol.ArgonMaxMiB != 0 || pol.InvalidArgon != "" || pol.DuplicateArgon {
				pol.DuplicateArgon = true
				continue
			}
			mib, raw, ok := parseArgonMaxMiB(fields[1])
			if !ok {
				pol.InvalidArgon = raw
				continue
			}
			pol.ArgonMaxMiB = mib
		case "session_ttl_seconds":
			if len(fields) != 2 {
				continue
			}
			if pol.SessionTTLSeconds != 0 || pol.InvalidSessionTTL != "" || pol.DuplicateSessionTTL {
				pol.DuplicateSessionTTL = true
				continue
			}
			secs, raw, reason, ok := parseSessionTTL(fields[1])
			if !ok {
				pol.InvalidSessionTTL = raw
				pol.InvalidSessionTTLReason = reason
				continue
			}
			pol.SessionTTLSeconds = secs
		}
	}
	return pol
}

// parseArgonMaxMiB validates one `argon_max_mib` value against the same floor
// and cap authcore enforces. It returns the value in MiB, or the raw text and
// false.
func parseArgonMaxMiB(raw string) (int, string, bool) {
	n, err := strconv.Atoi(raw)
	// ArgonMinMiB and ArgonMaxMiB are the M42-sealed ceilings (defaults.go).
	if err != nil || n < ArgonMinMiB || n > ArgonMaxMiB {
		return 0, raw, false
	}
	return n, raw, true
}

// parseSessionTTL validates one `session_ttl_seconds` value. The range
// mirrors authcore's 24-hour hard cap; a zero/negative or unparseable value is
// reported loudly and the auth core's default stays in force.
func parseSessionTTL(raw string) (int, string, string, bool) {
	n, err := strconv.Atoi(raw)
	if err != nil {
		return 0, raw, "want a positive whole number of seconds", false
	}
	if n <= 0 {
		return 0, raw, "want a positive whole number of seconds", false
	}
	if n > SessionTTLMaxSeconds {
		return 0, raw, "above the 86400-second (24h) hard cap", false
	}
	return n, raw, "", true
}

// LoadPolicy reads one `.belay-policy` from dir. A missing or unreadable file
// yields no grants (the safe default: every governed flag is refused).
func LoadPolicy(dir string) Policy {
	if dir == "" {
		dir = "."
	}
	data, err := os.ReadFile(filepath.Join(dir, PolicyFile))
	if err != nil {
		return Policy{Grants: map[string]bool{}}
	}
	parsed := ParsePolicy(data)
	parsed.Root = dir
	return parsed
}

// ResolvePolicy resolves the canonical `.belay-policy` for sourcePath, using
// the same shape as `.belay-audit` (M30): walk UP from the source directory to
// the repository root, and refuse a file in the source's own directory. The
// policy is human-owned territory, so the canonical file must live inside the
// repository and strictly above the source (except when the source sits at the
// repository root itself).
//
// Rules (M40 batch 2):
//   - a source with no repository root (no ancestor holds `.git`) is refused
//     outright: NoRepo is set and no grant is read. Walking past the repository
//     would search agent-writable territory for a human grant;
//   - a `.belay-policy` in the source's own directory is agent-writable and is
//     always refused (reported via RefusedSibling), unless that directory IS the
//     repository root, where the file is the human-owned root policy;
//   - candidates are the ancestors of the source directory, nearest first,
//     bounded by the repository root (inclusive);
//   - the FIRST candidate carrying a file wins: the nearest human-owned policy
//     is canonical, so a nested policy cannot be overridden by an outer one.
func ResolvePolicy(sourcePath string) Policy {
	// The compatibility resolver has no declared tier: it assumes the local gym
	// default. Callers that know the declared deployment tier must use
	// ResolvePolicyWithGrants so a plain token cannot survive into ci/shared.
	return ResolvePolicyWithGrants(sourcePath, GrantConfig{Tier: authcore.TierLocal})
}

// ResolvePolicyWithGrants resolves the standing file policy and then verifies
// the run environment's BELAY_GRANTS tokens under cfg. The tier decides whether
// the plain v1 wire is acceptable; the key verifies a signed token. A forged,
// expired, unsigned-in-attested, or wrong-key token is absent and recorded in
// Diagnostics, which the gate refuses.
func ResolvePolicyWithGrants(sourcePath string, cfg GrantConfig) Policy {
	pol := resolveFilePolicy(sourcePath)
	applyEnvGrants(&pol, os.Getenv(GrantEnvVar), time.Now(), cfg)
	return pol
}

// resolveFilePolicy resolves only the standing `.belay-policy` tier. It is the
// pre-M42 resolver; ResolvePolicy wraps it with the per-run BELAY_GRANTS
// environment tier. Nothing here reads a grant from a source-directory path:
// the canonical file must be human-owned above the source (or the repo root).
func resolveFilePolicy(sourcePath string) Policy {
	empty := Policy{Grants: map[string]bool{}}
	if sourcePath == "" || sourcePath == "<stdin>" {
		// No file location: there is no project root to resolve from. A run
		// that passes a governed flag from stdin is refused with E_POLICY.
		return empty
	}
	abs, err := filepath.Abs(sourcePath)
	if err != nil {
		return empty
	}
	srcDir := filepath.Dir(abs)

	repoRoot := findRepoRoot(srcDir)
	if repoRoot == "" {
		// No repository boundary: refuse outright. A policy found above would
		// live in territory the agent can write to, which is not authority.
		empty.NoRepo = true
		if sibling := filepath.Join(srcDir, PolicyFile); fileExists(sibling) {
			empty.RefusedSibling = sibling
		}
		return empty
	}

	// A file in the source's own directory is agent-writable territory and is
	// refused, unless that directory is the repository root itself.
	if srcDir != repoRoot {
		if sibling := filepath.Join(srcDir, PolicyFile); fileExists(sibling) {
			empty.RefusedSibling = sibling
		}
	}

	chosen := ""
	for _, d := range rootCandidates(srcDir, repoRoot) { // nearest -> outermost
		if fileExists(filepath.Join(d, PolicyFile)) {
			chosen = d
			break
		}
	}
	if chosen == "" {
		return empty
	}
	pol := LoadPolicy(chosen)
	pol.RefusedSibling = empty.RefusedSibling
	return pol
}

// rootCandidates returns the directories that may hold the canonical trust
// root for srcDir, nearest first, bounded by repoRoot. A file in srcDir itself
// is agent-writable territory and is never a candidate, so the walk starts at
// srcDir's parent. When srcDir IS repoRoot, the root's own file is the
// human-owned root file and is the sole candidate. An empty repoRoot (no
// repository) yields no candidates; callers refuse before walking.
func rootCandidates(srcDir, repoRoot string) []string {
	if repoRoot == "" {
		return nil
	}
	if srcDir == repoRoot {
		return []string{repoRoot}
	}
	var out []string
	dir := srcDir
	for {
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
		out = append(out, dir)
		if dir == repoRoot {
			break
		}
	}
	return out
}
