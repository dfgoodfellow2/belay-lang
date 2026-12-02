package pack

import (
	"os"
	"path/filepath"
	"sort"
	"strings"

	belayerr "github.com/belay-lang/belay/errors"
)

// Pin is one consumer pin: a pack's two-segment name and the content hash the
// consumer chose. Line is the 1-based line in the pin file, kept so a resolver
// diagnostic can point at the exact spelling.
type Pin struct {
	Name string
	Hash string
	Line int
}

// PinSet is the consumer's pack pin surface, parsed from the `pack` lines of
// `.belay-audit`. It maps a pack name to exactly one content hash: R5's rule is
// that every node in the closure is pinned whole, and R3's rule is that a
// version label is never a second key. PinSet is the authority the resolver
// checks; the pack tree is never consulted for trust (R2).
//
// The zero value is not usable; use NewPinSet, ParsePins, or LoadPins.
type PinSet struct {
	pins   map[string]string
	lines  map[string]int
	Source string
}

// NewPinSet builds a PinSet from an explicit name -> content-hash map. It is
// the programmatic constructor for embedders and tests; the names and hashes
// are trusted to be already validated (the resolver still recomputes the pack
// hash before admitting anything).
func NewPinSet(pins map[string]string) *PinSet {
	set := &PinSet{pins: make(map[string]string, len(pins)), lines: make(map[string]int, len(pins))}
	for name, hash := range pins {
		set.pins[name] = hash
		set.lines[name] = 1
	}
	return set
}

// Lookup returns the pinned content hash for name, if the consumer pinned it.
func (p *PinSet) Lookup(name string) (string, bool) {
	if p == nil {
		return "", false
	}
	hash, ok := p.pins[name]
	return hash, ok
}

// LineOf returns the 1-based pin-file line that pinned name, or 0 when the
// name is unpinned or the set was built programmatically.
func (p *PinSet) LineOf(name string) int {
	if p == nil {
		return 0
	}
	return p.lines[name]
}

// Len reports how many distinct pack names are pinned.
func (p *PinSet) Len() int {
	if p == nil {
		return 0
	}
	return len(p.pins)
}

// Entries returns the pins sorted by pack name. It is the deterministic order
// PK-4 uses to render the lockfile-as-audit-file from a resolved closure.
func (p *PinSet) Entries() []Pin {
	if p == nil {
		return nil
	}
	out := make([]Pin, 0, len(p.pins))
	for name, hash := range p.pins {
		out = append(out, Pin{Name: name, Hash: hash, Line: p.lines[name]})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// Hashes returns a copy of the name -> content-hash map. The closure resolver
// and PK-4's lockfile writer consume this shape.
func (p *PinSet) Hashes() map[string]string {
	if p == nil {
		return nil
	}
	out := make(map[string]string, len(p.pins))
	for name, hash := range p.pins {
		out[name] = hash
	}
	return out
}

// ParsePins parses the `pack` lines of a `.belay-audit` file. The grammar
// follows the file's existing whitespace-separated, `#`-comment convention:
//
//	pack <owner/ident> sha256:<64 lowercase hex>
//
// The conventional `pack <owner/ident> hash sha256:<64 lowercase hex>` spelling
// is accepted too, mirroring the `trusted <name> hash <sha256>` line. Both
// parse to the same Pin. Every other directive (`trusted`, notes, blank lines)
// is ignored: the pin parser owns only the `pack` surface, exactly as the
// audit-grant parser owns only `trusted`.
//
// A malformed `pack` line is E_PACK_MANIFEST and names the offending line and
// value. Two `pack` lines that pin one name to different hashes are
// E_PACK_DUPLICATE; the second line is refused rather than winning, because a
// later line must never silently override an earlier pin. The same name pinned
// twice to the same hash is deduplicated.
func ParsePins(data []byte) (*PinSet, error) {
	set := &PinSet{pins: map[string]string{}, lines: map[string]int{}}
	for i, raw := range strings.Split(string(data), "\n") {
		lineNo := i + 1
		line := raw
		if idx := strings.IndexByte(line, '#'); idx >= 0 {
			line = line[:idx]
		}
		fields := strings.Fields(line)
		if len(fields) == 0 || fields[0] != "pack" {
			continue
		}
		name, hash, err := parsePinFields(lineNo, fields)
		if err != nil {
			return nil, err
		}
		if prev, ok := set.pins[name]; ok {
			if prev != hash {
				return nil, belayerr.PackDuplicate(lineNo, 1, name, prev, hash,
					"two `pack` lines pin one name to different hashes; leave exactly one line")
			}
			continue
		}
		set.pins[name] = hash
		set.lines[name] = lineNo
	}
	return set, nil
}

// parsePinFields validates one `pack` directive's fields. fields[0] is "pack".
func parsePinFields(lineNo int, fields []string) (string, string, error) {
	offending := strings.Join(fields, " ")
	rest := fields[1:]

	var name, hash string
	switch {
	case len(rest) == 2:
		name, hash = rest[0], rest[1]
	case len(rest) == 3 && rest[1] == "hash":
		name, hash = rest[0], rest[2]
	default:
		return "", "", belayerr.PackPinMalformed(lineNo, offending,
			"a pin line is `pack <owner/ident> sha256:<64 hex>`")
	}

	if !validName(name) {
		return "", "", belayerr.PackPinMalformed(lineNo, offending,
			"the pack name is exactly two segments, `owner/ident`, with lowercase identifiers (for example `acme/auth`)")
	}
	if !validHash(hash) {
		return "", "", belayerr.PackPinMalformed(lineNo, offending,
			"the pin is `sha256:` followed by 64 lowercase hex digits")
	}
	return name, hash, nil
}

// LoadPins reads the consumer's pin surface from dir's `.belay-audit`. A
// missing file yields an empty pin set (the safe default: every required pack
// is then unpinned and refused by the resolver). An unreadable file is a
// structured refusal rather than a silent empty set, because "I could not read
// the pins" must not look like "there are no pins".
func LoadPins(dir string) (*PinSet, error) {
	if dir == "" {
		dir = "."
	}
	path := filepath.Join(dir, TrustAuditFile)
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return NewPinSet(nil), nil
		}
		return nil, belayerr.PackManifest(1, 1, "path", TrustAuditFile,
			"cannot read the consumer's pin file: "+err.Error(),
			"the pin file is `.belay-audit` in the project root; it lists every transitive pack hash")
	}
	set, err := ParsePins(data)
	if err != nil {
		return nil, err
	}
	set.Source = path
	return set, nil
}
