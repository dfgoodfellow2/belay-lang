package check

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"

	belayerr "github.com/belay-lang/belay/errors"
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
// unreadable file yields no grants (the safe default: trusted is denied). A name
// declared on more than one line grants nothing: the human line must be unique
// (M30, rule 10). Use ResolveAuditConfig for the canonical, upward-resolved
// lookup every subcommand shares.
func LoadAuditGrants(dir string) map[string]string {
	if dir == "" {
		dir = "."
	}
	data, err := os.ReadFile(filepath.Join(dir, AuditFile))
	if err != nil {
		return nil
	}
	grants, _ := parseAuditGrantsChecked(data)
	return grants
}

// auditDuplicate is one name granted by more than one line, with the position
// (1-based) of the second declaration.
type auditDuplicate struct {
	Name string
	Line int
}

// ParseAuditGrants parses the .belay-audit text into a name -> content-hash map.
// Blank lines and `#` comments are ignored. A `trusted <name>` entry grants only
// when an adjacent `hash <sha256>` field is present; an entry without a hash
// grants nothing (M26 hash-pinning). A duplicated name grants nothing (M30): the
// last line does not win, because a hidden appended grant is exactly the
// override the human-owned file must not permit.
func ParseAuditGrants(data []byte) map[string]string {
	out, _ := parseAuditGrantsChecked(data)
	return out
}

// parseAuditGrantsChecked parses the grant file and reports duplicate names.
// A duplicated name is removed from the grant set (fail closed) and returned so
// the caller can surface an E_FOREIGN ambiguity.
func parseAuditGrantsChecked(data []byte) (map[string]string, []auditDuplicate) {
	out := make(map[string]string)
	seen := make(map[string]int)
	dups := make(map[string]bool)
	var duplicates []auditDuplicate
	for i, line := range strings.Split(string(data), "\n") {
		lineNo := i + 1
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
		if _, ok := seen[name]; ok {
			if !dups[name] {
				dups[name] = true
				duplicates = append(duplicates, auditDuplicate{Name: name, Line: lineNo})
			}
			delete(out, name)
			continue
		}
		seen[name] = lineNo
		out[name] = strings.ToLower(hash)
	}
	return out, duplicates
}

// AuditConfig is the resolved audit input for one source: the canonical grant
// set, the root it came from, configuration diagnostics (a duplicated human
// line), and the sibling file that was refused as agent-writable territory.
type AuditConfig struct {
	Grants map[string]string
	// Root is the directory the canonical `.belay-audit` was read from ("" if
	// none was used).
	Root string
	// Diagnostics are enforcement failures in the grant file itself. A
	// duplicated name is E_FOREIGN: the human line must be unique (rule 10).
	Diagnostics belayerr.List
	// RefusedSibling is the path of a `.belay-audit` sitting in the source
	// file's own directory. It is agent-writable territory, so it is ignored
	// unless --allow-unaudited-trusted is the explicit escape.
	RefusedSibling string
}

// RefusalHint explains a refused sibling grant for a ForeignUnaudited
// diagnostic. Empty when no sibling file was refused.
func (c AuditConfig) RefusalHint() string {
	if c.RefusedSibling == "" {
		return ""
	}
	return "a `.belay-audit` beside the source (" + c.RefusedSibling + ") is in agent-writable territory and was refused; move the human grant above the source (project/repo root) or pass --allow-unaudited-trusted"
}

// ResolveAuditConfig resolves the canonical `.belay-audit` for sourcePath by
// walking UP from the source directory to the repo root (M30). The grant is
// human-owned territory: it must live strictly above the source, never beside
// it. The same resolver is used by check, proof, run, test, and build, so a
// verdict never depends on the caller's working directory.
//
// Rules:
//   - a `.belay-audit` in the source's own directory is agent-writable and is
//     ignored (and reported via RefusedSibling) unless allowSibling is set;
//   - candidates are ancestors of the source directory, bounded by the git root
//     (the nearest ancestor containing `.git`), or the filesystem root when no
//     repository is found;
//   - the repo root's file wins when present; otherwise the highest (outermost)
//     ancestor with a file is used;
//   - a name granted by more than one line is ambiguous and grants nothing.
func ResolveAuditConfig(sourcePath string, allowSibling bool) AuditConfig {
	cfg := AuditConfig{Grants: map[string]string{}}
	if sourcePath == "" || sourcePath == "<stdin>" {
		// No file location: there is no project root to resolve from. This is
		// the hermetic default (previously a stdin check read the CWD grant).
		return cfg
	}
	abs, err := filepath.Abs(sourcePath)
	if err != nil {
		return cfg
	}
	srcDir := filepath.Dir(abs)

	sibling := filepath.Join(srcDir, AuditFile)
	if fileExists(sibling) {
		if allowSibling {
			// The explicit escape: accept the operator's deliberate choice to
			// use a grant beside the source.
			return loadAuditConfig(sibling, srcDir)
		}
		cfg.RefusedSibling = sibling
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
		if fileExists(filepath.Join(d, AuditFile)) {
			chosen = d
		}
	}
	if chosen == "" {
		return cfg
	}
	loaded := loadAuditConfig(filepath.Join(chosen, AuditFile), chosen)
	loaded.RefusedSibling = cfg.RefusedSibling
	return loaded
}

// loadAuditConfig reads one grant file and turns duplicate names into E_FOREIGN
// ambiguity diagnostics.
func loadAuditConfig(path, root string) AuditConfig {
	cfg := AuditConfig{Grants: map[string]string{}, Root: root}
	data, err := os.ReadFile(path)
	if err != nil {
		return cfg
	}
	grants, dups := parseAuditGrantsChecked(data)
	cfg.Grants = grants
	for _, d := range dups {
		cfg.Diagnostics = append(cfg.Diagnostics, belayerr.ForeignAmbiguous(d.Line, 1, d.Name, path))
	}
	return cfg
}

// findRepoRoot returns the nearest ancestor of dir (including dir) that contains
// a `.git` entry, or "" when none is found.
func findRepoRoot(dir string) string {
	for {
		if fileExists(filepath.Join(dir, ".git")) {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
}

// fileExists reports whether path exists (a file or a directory).
func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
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
