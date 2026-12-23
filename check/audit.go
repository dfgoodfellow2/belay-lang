package check

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"

	belayerr "github.com/belay-lang/belay/errors"
	"github.com/belay-lang/belay/pack"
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
//	trusted go.clean_attack hash <sha256-of-canonical-declaration> [binary_sha256 <sha256-of-binary>]
//	pack acme/auth sha256:<pack-content-hash>
//
// The `pack` line is the consumer's explicit pin for one pack (PK-2, R5). It
// names the pack's two-segment path and the content hash the consumer chose;
// the resolver checks every node in the closure against these lines. A pin line
// is not a grant: it confers no trust inside the pack, it is the trust root
// outside it. See pack.ParsePins for the line grammar.
//
// The `hash` field is REQUIRED. It is the SHA-256 of the foreign declaration's
// canonical text (ForeignHash). A grant whose hash does not match the current
// declaration is denied: auditing binary A no longer trusts binary B. The
// `--allow-unaudited-trusted` escape remains the explicit way to accept a
// trusted-but-unaudited seam.
//
// The optional `binary_sha256` field (M37) pins the RESOLVED executable, not
// just the declaration. The harness hashes the binary it is about to exec and
// refuses a mismatch with E_FOREIGN. This closes the substitution gap: a
// declaration hash alone lets a different binary stand behind identical
// source text. A grant without the field still works, but the run preamble says
// loudly that the binary is not pinned ("declaration-only grant").
const AuditFile = ".belay-audit"

// AuditGrant is one parsed human grant. DeclarationSHA256 pins the canonical
// foreign declaration; BinarySHA256 is optional and pins the executable.
type AuditGrant struct {
	DeclarationSHA256 string
	BinarySHA256      string
}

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
	out := make(map[string]string, len(grants))
	for name, g := range grants {
		out[name] = g.DeclarationSHA256
	}
	return out
}

// auditDuplicate is one name granted by more than one line, with the position
// (1-based) of the second declaration.
type auditDuplicate struct {
	Name string
	Line int
}

// ParseAuditGrants parses the .belay-audit text into a name -> declaration-hash
// map. Blank lines and `#` comments are ignored. A `trusted <name>` entry grants
// only when an adjacent `hash <sha256>` field is present; an entry without a
// hash grants nothing (M26 hash-pinning). A duplicated name grants nothing
// (M30): the last line does not win, because a hidden appended grant is exactly
// the override the human-owned file must not permit.
//
// The optional `binary_sha256 <hex>` field is parsed too; use ParseAuditEntries
// (or AuditConfig.BinaryPins) when the caller needs the binary pin.
func ParseAuditGrants(data []byte) map[string]string {
	entries, _ := parseAuditGrantsChecked(data)
	out := make(map[string]string, len(entries))
	for name, g := range entries {
		out[name] = g.DeclarationSHA256
	}
	return out
}

// ParseAuditEntries is the full parser: it returns the declaration hash and the
// optional binary pin for every valid grant. Duplicate names are omitted (fail
// closed), matching ParseAuditGrants.
func ParseAuditEntries(data []byte) map[string]AuditGrant {
	entries, _ := parseAuditGrantsChecked(data)
	return entries
}

// ParseAuditPins parses the `pack` lines of the same `.belay-audit` file into
// the consumer's pack pin set (PK-2, R5). The pin grammar lives in the pack
// package so the resolver and the audit surface cannot disagree about it. A
// malformed `pack` line is E_PACK_MANIFEST; two lines pinning one name to
// different hashes is E_PACK_DUPLICATE. Other directives are ignored, matching
// the audit file's tolerant line convention.
func ParseAuditPins(data []byte) (*pack.PinSet, error) {
	return pack.ParsePins(data)
}

// parseAuditGrantsChecked parses the grant file and reports duplicate names.
// A duplicated name is removed from the grant set (fail closed) and returned so
// the caller can surface an E_FOREIGN ambiguity.
func parseAuditGrantsChecked(data []byte) (map[string]AuditGrant, []auditDuplicate) {
	out := make(map[string]AuditGrant)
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
		binary := ""
		for i := 2; i < len(fields); i++ {
			f := fields[i]
			switch {
			case strings.HasPrefix(f, "hash:"):
				hash = strings.TrimPrefix(f, "hash:")
			case f == "hash" && i+1 < len(fields):
				hash = fields[i+1]
				i++
			case strings.HasPrefix(f, "binary_sha256:"):
				binary = strings.TrimPrefix(f, "binary_sha256:")
			case f == "binary_sha256" && i+1 < len(fields):
				binary = fields[i+1]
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
		out[name] = AuditGrant{
			DeclarationSHA256: strings.ToLower(hash),
			BinarySHA256:      strings.ToLower(binary),
		}
	}
	return out, duplicates
}

// AuditConfig is the resolved audit input for one source: the canonical grant
// set, the root it came from, configuration diagnostics (a duplicated human
// line), and the sibling file that was refused as agent-writable territory.
type AuditConfig struct {
	Grants map[string]string
	// BinaryPins maps a foreign name to the SHA-256 of the executable the
	// human pinned with `binary_sha256`. Absent means the grant is
	// declaration-only (the harness records that loudly).
	BinaryPins map[string]string
	// PackPins is the consumer's pack pin set from the same file's `pack`
	// lines (PK-2, R5). It is nil when the file could not be read or a pin
	// line was malformed (the malformation is in Diagnostics).
	PackPins *pack.PinSet
	// Root is the directory the canonical `.belay-audit` was read from ("" if
	// none was used).
	Root string
	// Diagnostics are enforcement failures in the grant file itself. A
	// duplicated name is E_FOREIGN: the human line must be unique (rule 10).
	// A malformed `pack` pin line is E_PACK_MANIFEST (PK-2).
	Diagnostics belayerr.List
	// RefusedSibling is the path of a `.belay-audit` sitting in the source
	// file's own directory. It is agent-writable territory, so it is ignored
	// unless --allow-unaudited-trusted is the explicit escape.
	RefusedSibling string
	// NoRepo is true when the source has no repository boundary: no ancestor
	// contains `.git`. A human-owned grant must live inside a repository, so
	// the resolver refuses outright rather than reading a grant from
	// agent-writable territory above it (M40 batch 2).
	NoRepo bool
}

// RefusalHint explains why no human-owned audit grant could be used. The
// no-repository refusal comes first: with no trust-root boundary, moving a
// grant "above the source" would only reach agent-writable territory. Empty
// when a canonical grant file was resolved and no sibling was refused.
func (c AuditConfig) RefusalHint() string {
	if c.NoRepo {
		return belayerr.NoRepoHint
	}
	if c.RefusedSibling == "" {
		return ""
	}
	return "a `.belay-audit` beside the source (" + c.RefusedSibling + ") is in agent-writable territory and was refused; move the human grant above the source (project/repo root) or pass --allow-unaudited-trusted"
}

// ResolveAuditConfig resolves the canonical `.belay-audit` for sourcePath by
// walking UP from the source directory to the repository root (M30). The grant
// is human-owned territory: it must live inside the repository and strictly
// above the source (except when the source sits at the repository root itself).
// The same resolver is used by check, proof, run, test, and build, so a verdict
// never depends on the caller's working directory.
//
// Rules (M40 batch 2):
//   - a source with no repository root (no ancestor holds `.git`) is refused
//     outright, BEFORE the sibling escape: NoRepo is set and no grant is read;
//   - a `.belay-audit` in the source's own directory is agent-writable and is
//     ignored (and reported via RefusedSibling) unless allowSibling is set, or
//     unless that directory IS the repository root;
//   - candidates are the ancestors of the source directory, nearest first,
//     bounded by the repository root (inclusive);
//   - the FIRST candidate carrying a file wins: the nearest human-owned grant is
//     canonical, so a nested grant cannot be overridden by an outer one;
//   - a name granted by more than one line is ambiguous and grants nothing.
func ResolveAuditConfig(sourcePath string, allowSibling bool) AuditConfig {
	cfg := AuditConfig{Grants: map[string]string{}, BinaryPins: map[string]string{}}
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

	repoRoot := findRepoRoot(srcDir)
	if repoRoot == "" {
		// No repository boundary: refuse outright. This check comes before the
		// allowSibling escape: an escape is authority the human grant system
		// can offer only inside a repository, never outside one.
		cfg.NoRepo = true
		if sibling := filepath.Join(srcDir, AuditFile); fileExists(sibling) {
			cfg.RefusedSibling = sibling
		}
		return cfg
	}

	// A file in the source's own directory is agent-writable territory. It is
	// refused unless that directory is the repository root or the explicit
	// escape is set.
	if srcDir != repoRoot {
		sibling := filepath.Join(srcDir, AuditFile)
		if fileExists(sibling) {
			if allowSibling {
				// The explicit escape: accept the operator's deliberate choice
				// to use a grant beside the source.
				return loadAuditConfig(sibling, srcDir)
			}
			cfg.RefusedSibling = sibling
		}
	}

	chosen := ""
	for _, d := range rootCandidates(srcDir, repoRoot) { // nearest -> outermost
		if fileExists(filepath.Join(d, AuditFile)) {
			chosen = d
			break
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
	cfg := AuditConfig{Grants: map[string]string{}, BinaryPins: map[string]string{}, Root: root}
	data, err := os.ReadFile(path)
	if err != nil {
		return cfg
	}
	entries, dups := parseAuditGrantsChecked(data)
	for name, g := range entries {
		cfg.Grants[name] = g.DeclarationSHA256
		if g.BinarySHA256 != "" {
			cfg.BinaryPins[name] = g.BinarySHA256
		}
	}
	for _, d := range dups {
		cfg.Diagnostics = append(cfg.Diagnostics, belayerr.ForeignAmbiguous(d.Line, 1, d.Name, path))
	}
	if pins, pinErr := pack.ParsePins(data); pinErr != nil {
		if e, ok := pinErr.(*belayerr.Err); ok {
			cfg.Diagnostics = append(cfg.Diagnostics, e)
		}
	} else {
		cfg.PackPins = pins
		pins.Source = path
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
	// Pack-ization increment 2: the engine clause is part of the audited
	// declaration. A renamed engine changes the hash, so the human grant must
	// be renewed — an agent cannot retarget the db foreign after the audit
	// without re-audit. Empty (the default) writes nothing, so every pre-pack
	// declaration hashes byte-identically.
	if d.Engine != "" {
		b.WriteString("\n  engine " + d.Engine)
		// Sealed-at-rest I6 (storage-generalization §9.2.2): the `plain`
		// opt-out is part of the audited declaration. Flipping the at-rest
		// protection level changes the hash, so the human grant must be
		// renewed — an agent cannot switch a store to plaintext after the
		// audit without re-audit. Opted-in (the default) writes nothing.
		if d.Plain {
			b.WriteString(" plain")
		}
	}
	for _, bd := range d.Bounds {
		b.WriteString("\n  bounds " + bd.Canonical())
	}
	for _, r := range d.AcceptedRisk {
		b.WriteString("\n  accepted risk " + r)
	}
	// TF-1: the seam contract is part of the audited declaration. A later
	// `ensures` edit changes the hash, so the human grant must be renewed — an
	// agent cannot add a promise after the audit without re-audit.
	for _, ct := range d.Contracts {
		b.WriteString("\n  " + ct.Kind.String() + " " + ct.Canonical())
	}
	return b.String()
}

// ForeignHash returns the SHA-256 (lowercase hex) of the foreign declaration's
// canonical text. `.belay-audit` grants pin this value.
func ForeignHash(d *syntax.ForeignDecl) string {
	sum := sha256.Sum256([]byte(CanonicalForeignText(d)))
	return hex.EncodeToString(sum[:])
}
