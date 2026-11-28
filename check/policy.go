package check

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"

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

// GovernedFlags is the closed inventory of dangerous-operation flags that a
// `.belay-policy` grant must pre-authorize. It is ordered for deterministic
// preamble output. Adding a flag here is a design decision, not a local change:
// the inventory is the whole trusted surface (M39).
var GovernedFlags = []string{
	"--allow-unaudited-trusted",
	"--fs-real",
	"--foreign-env",
	"--as",
	"--no-enforce",
}

// IsGoverned reports whether flag is in the policy inventory. The leading `--`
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
	// Root is the directory the canonical `.belay-policy` was read from ("" if
	// none was used).
	Root string
	// RefusedSibling is the path of a `.belay-policy` sitting in the source
	// file's own directory. It is agent-writable territory and is always
	// ignored; unlike `.belay-audit` there is no flag escape, because the
	// escape itself would need policy authorization.
	RefusedSibling string
	// Diagnostics are enforcing defects in the policy file itself.
	Diagnostics belayerr.List
}

// GrantsFlag reports whether the human pre-authorized one governed flag.
func (p Policy) GrantsFlag(flag string) bool {
	return p.Grants[flag]
}

// RefusalHint explains a refused sibling policy for an E_POLICY diagnostic.
// Empty when no sibling file was refused.
func (p Policy) RefusalHint() string {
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
		}
	}
	return pol
}

// parseArgonMaxMiB validates one `argon_max_mib` value against the same floor
// and cap authcore enforces. It returns the value in MiB, or the raw text and
// false.
func parseArgonMaxMiB(raw string) (int, string, bool) {
	const (
		minMiB = 19   // the OWASP profile's memory floor
		maxMiB = 1024 // the hard cap; per-verification DoS ceiling
	)
	n, err := strconv.Atoi(raw)
	if err != nil || n < minMiB || n > maxMiB {
		return 0, raw, false
	}
	return n, raw, true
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
// the repo root, and refuse a file in the source's own directory. The policy is
// human-owned territory, so the canonical file must live strictly above the
// source.
//
// Rules:
//   - a `.belay-policy` in the source's own directory is agent-writable and is
//     always refused (reported via RefusedSibling);
//   - candidates are ancestors of the source directory, bounded by the git root
//     (the nearest ancestor containing `.git`), or the filesystem root when no
//     repository is found;
//   - the repo root's file wins when present; otherwise the highest (outermost)
//     ancestor with a file is used.
func ResolvePolicy(sourcePath string) Policy {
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

	sibling := filepath.Join(srcDir, PolicyFile)
	if fileExists(sibling) {
		empty.RefusedSibling = sibling
	}

	repoRoot := findRepoRoot(srcDir)
	var candidates []string
	dir := srcDir
	for {
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
		candidates = append(candidates, dir)
		if repoRoot != "" && dir == repoRoot {
			break
		}
	}
	chosen := ""
	for _, d := range candidates { // nearest -> outermost
		if fileExists(filepath.Join(d, PolicyFile)) {
			chosen = d
		}
	}
	if chosen == "" {
		return empty
	}
	pol := LoadPolicy(chosen)
	pol.RefusedSibling = empty.RefusedSibling
	return pol
}
