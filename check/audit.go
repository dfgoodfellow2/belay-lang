package check

import (
	"os"
	"path/filepath"
	"strings"
)

// AuditFile is the human-owned audited-foreigns settings file (M18b, enforced
// M22). It lives in the project root and grants the `trusted` tier to a foreign
// by canonical name. It is human-owned by convention: agents and tools must not
// edit it, because `trusted` removes the seam's sandboxing and makes the
// foreign's result statically clean. The design's monotonicity rule is exactly
// this: an agent cannot grant itself trust.
//
// Line format (whitespace-separated; `#` starts a comment):
//
//	trusted go.clean_attack   # auditor: alice  date: 2026-11-26  hash: abc123
//
// Only the `trusted <name>` pair is read by the checker. The trailing
// auditor/date/code-hash fields are the human record of why the grant exists.
const AuditFile = ".belay-audit"

// LoadAuditGrants reads the audit grants from dir's .belay-audit. A missing or
// unreadable file yields no grants (the safe default: trusted is denied).
func LoadAuditGrants(dir string) map[string]bool {
	if dir == "" {
		dir = "."
	}
	data, err := os.ReadFile(filepath.Join(dir, AuditFile))
	if err != nil {
		return nil
	}
	return ParseAuditGrants(data)
}

// ParseAuditGrants parses the .belay-audit text into a granted-name set. Blank
// lines and `#` comments are ignored; only `trusted <name>` grants.
func ParseAuditGrants(data []byte) map[string]bool {
	out := make(map[string]bool)
	for _, line := range strings.Split(string(data), "\n") {
		if i := strings.IndexByte(line, '#'); i >= 0 {
			line = line[:i]
		}
		fields := strings.Fields(line)
		if len(fields) >= 2 && fields[0] == "trusted" {
			out[fields[1]] = true
		}
	}
	return out
}
