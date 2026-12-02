package pack

import (
	"sort"

	belayerr "github.com/belay-lang/belay/errors"
)

// Locator finds the directory that holds a required pack at an exact content
// hash. The resolver is directory-driven in PK-2: the caller supplies the root
// pack's directory and a locator for its closure. PK-5 (install) will supply an
// on-disk store; PK-3 admission consumes the returned file set.
//
// A locator must not perform trust decisions. It answers only "where are these
// exact bytes?"; the resolver recomputes the hash and checks the consumer's pin
// (R2). A missing pack returns a structured diagnostic, never a nil directory.
type Locator interface {
	Locate(name, hash string) (dir string, err error)
}

// DirMap is a plain Locator over an explicit name -> directory map. It is the
// test and embedder form: the caller has already arranged the vendored trees.
type DirMap map[string]string

// Locate returns the directory mapped to name.
func (m DirMap) Locate(name, hash string) (string, error) {
	dir, ok := m[name]
	if !ok {
		return "", belayerr.PackManifest(1, 1, "path", name,
			"pack `"+name+"` is not available to the resolver",
			"provide the pack's directory; PK-5 (install) will supply an on-disk store")
	}
	return dir, nil
}

// ResolvedPack is one node in the resolved closure. It carries the exact bytes
// the construct will admit (Files), the manifest that declared them, and the
// verified content hash. PK-3 expands Files into the construct source set;
// PK-4 renders the lockfile-as-audit-file from Name and Hash.
type ResolvedPack struct {
	Name     string
	Version  string
	Hash     string
	Dir      string
	Manifest *Manifest
	Files    []File
}

// Closure is the resolved set of packs: the root plus every transitive node,
// sorted by name. ByName is the lookup PK-3 and PK-4 use.
type Closure struct {
	Packs  []*ResolvedPack
	ByName map[string]*ResolvedPack
}

// Hashes returns the closure as a name -> content-hash map, the shape PK-4
// writes as the lockfile-as-audit-file.
func (c *Closure) Hashes() map[string]string {
	if c == nil {
		return nil
	}
	out := make(map[string]string, len(c.Packs))
	for _, p := range c.Packs {
		out[p.Name] = p.Hash
	}
	return out
}

// Resolve resolves the consumer's pack closure given the root pack's directory,
// the consumer's pin set, and a locator for transitive dependencies. Every node
// must be pinned: the pin is authority (R2, R5).
//
// The walk follows R5 exactly:
//
//   - The root tree is loaded through LoadDir, so a trust file inside it is
//     refused first (E_PACK_TRUSTFILE), then a malformed manifest
//     (E_PACK_MANIFEST). Its content hash is recomputed over the admitted bytes
//     and selected world; the manifest's declared hash must agree.
//   - The pack's name must be pinned by the consumer. A direct requirement's
//     parent is "the project"; a transitive requirement's parent is the pack
//     that named it. An absent pin is E_PACK_UNPINNED naming both.
//   - The recomputed hash must equal the pin. A mismatch is
//     E_PACK_HASH_MISMATCH naming the pack and both hashes.
//   - Every `requires` entry resolves by `(name, content_hash)` against the
//     pin set. A requirement the consumer did not pin is E_PACK_UNPINNED. A
//     name already resolved at another hash, or a requirement that disagrees
//     with the consumer's pin, is E_PACK_DUPLICATE.
//
// The returned Closure is deterministic and sorted by pack name. Resolution
// performs no I/O beyond reading the pack trees through the locator; it never
// fetches (R3).
func Resolve(rootDir string, pins *PinSet, loc Locator) (*Closure, error) {
	if pins == nil {
		pins = NewPinSet(nil)
	}
	return resolve(rootDir, pins, loc, true)
}

// ResolveForLock resolves a root pack's closure from the consumer's vendored
// bytes WITHOUT consulting the consumer's pins. It is the read half of
// `belay packs lock` (PK-4), and its behavior is the honest one for writing a
// new pin:
//
//   - The manifest's declared `content_hash` must still equal the bytes
//     (loadResolved): a pack cannot lie about its own content.
//   - Every `requires` entry must name exactly the content hash of the child
//     bytes the locator returns: a parent cannot smuggle a different child
//     past the consumer by declaring one hash and vendoring another.
//   - The consumer's pin is not consulted. Locking is where the human creates
//     the pin from the bytes they vendored and approved; requiring a pin first
//     would make a fresh dependency impossible to lock, and requiring the old
//     pin to match would make an update impossible. The command prints the
//     hashes it writes, and the audit file is the record (R3: updates are
//     explicit human-approved events, never implicit in `check`).
//
// A chain that is internally inconsistent (manifest hash, required hash vs.
// vendored bytes) is refused with the same diagnostics strict resolution uses.
// Trust-file refusal and manifest parsing are identical to Resolve, because the
// admission seam is the same seam.
func ResolveForLock(rootDir string, loc Locator) (*Closure, error) {
	return resolve(rootDir, NewPinSet(nil), loc, false)
}

// resolve is the one closure walk. requirePins selects strict resolution
// (Resolve) or the pin-free lock read (ResolveForLock); every other step is
// shared so the two doors cannot disagree about a tree.
func resolve(rootDir string, pins *PinSet, loc Locator, requirePins bool) (*Closure, error) {
	if pins == nil {
		pins = NewPinSet(nil)
	}
	if loc == nil {
		loc = DirMap(nil)
	}

	root, err := loadResolved(rootDir)
	if err != nil {
		return nil, err
	}
	if requirePins {
		if err := checkPin(pins, root, "the project"); err != nil {
			return nil, err
		}
	}

	closure := &Closure{ByName: make(map[string]*ResolvedPack)}
	closure.add(root)

	// Breadth-first closure walk. parent is the pack that owns the requirements
	// currently being visited, rendered for the E_PACK_UNPINNED diagnostic.
	type pending struct {
		node   *ResolvedPack
		parent string
	}
	queue := []pending{{node: root, parent: "the project"}}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		parent := packRef(cur.node.Name, cur.node.Version)

		for _, r := range sortedRequirements(cur.node.Manifest.Requires) {
			if existing, ok := closure.ByName[r.Name]; ok {
				if existing.Hash != r.ContentHash {
					return nil, belayerr.PackDuplicate(1, 1, r.Name, existing.Hash, r.ContentHash,
						"required by "+parent+" at "+r.ContentHash)
				}
				continue // already resolved at this exact hash
			}

			if requirePins {
				pinHash, ok := pins.Lookup(r.Name)
				if !ok {
					return nil, belayerr.PackUnpinned(1, 1, r.Name, r.Version, parent)
				}
				if pinHash != r.ContentHash {
					return nil, belayerr.PackDuplicate(pins.LineOf(r.Name), 1, r.Name, pinHash, r.ContentHash,
						"required by "+parent+" at "+r.ContentHash,
						"the consumer's pin and the parent requirement disagree on the content hash")
				}
			}

			dir, err := loc.Locate(r.Name, r.ContentHash)
			if err != nil {
				return nil, err
			}
			child, err := loadResolved(dir)
			if err != nil {
				return nil, err
			}
			if child.Name != r.Name {
				return nil, belayerr.PackManifest(1, 1, "name", child.Name,
					"the located pack is `"+child.Name+"`, but `"+r.Name+"` was required",
					"a requirement resolves by `(name, content_hash)`; the directory must hold that pack")
			}
			if requirePins {
				if err := checkPin(pins, child, parent); err != nil {
					return nil, err
				}
			} else if child.Hash != r.ContentHash {
				// Locking has no pin to compare against, so the requirement's
				// declared hash IS the expectation. A parent that declares one
				// child hash and vendors another is refused, never locked.
				return nil, belayerr.PackHashMismatch(1, 1, r.Name, child.Version, r.ContentHash, child.Hash)
			}
			closure.add(child)
			queue = append(queue, pending{node: child, parent: parent})
		}
	}

	sort.Slice(closure.Packs, func(i, j int) bool {
		return closure.Packs[i].Name < closure.Packs[j].Name
	})
	return closure, nil
}

// loadResolved reads one pack directory and verifies its manifest's declared
// content hash against the bytes. It does not consult the pin set; the caller
// does. LoadDir is the entry point, so the trust-file refusal stays first.
func loadResolved(dir string) (*ResolvedPack, error) {
	m, files, err := LoadDir(dir)
	if err != nil {
		return nil, err
	}
	computed := ContentHash(files, m.World)
	if m.ContentHash != computed {
		return nil, belayerr.PackManifest(1, 1, "content_hash", m.ContentHash,
			"the manifest's content_hash does not match the pack's bytes",
			"declared: "+m.ContentHash,
			"computed: "+computed,
			"recompute with pack.ContentHash over every admitted file and the selected world")
	}
	return &ResolvedPack{
		Name:     m.Name,
		Version:  m.Version,
		Hash:     computed,
		Dir:      dir,
		Manifest: m,
		Files:    files,
	}, nil
}

// checkPin compares one resolved node against the consumer's pin. parent is the
// requiring pack (or "the project" for the root).
func checkPin(pins *PinSet, node *ResolvedPack, parent string) error {
	pinHash, ok := pins.Lookup(node.Name)
	if !ok {
		return belayerr.PackUnpinned(1, 1, node.Name, node.Version, parent)
	}
	if pinHash != node.Hash {
		return belayerr.PackHashMismatch(pins.LineOf(node.Name), 1, node.Name, node.Version, pinHash, node.Hash)
	}
	return nil
}

// sortedRequirements returns a copy of requires sorted by (name, content hash)
// so a closure walk produces the same refusal for the same tree regardless of
// the manifest's in-memory order. The canonical encoding already sorts; this
// keeps a hand-built manifest honest too.
func sortedRequirements(requires []Requirement) []Requirement {
	sorted := make([]Requirement, len(requires))
	copy(sorted, requires)
	sort.Slice(sorted, func(i, j int) bool {
		if sorted[i].Name != sorted[j].Name {
			return sorted[i].Name < sorted[j].Name
		}
		return sorted[i].ContentHash < sorted[j].ContentHash
	})
	return sorted
}

// add records a node in the closure.
func (c *Closure) add(p *ResolvedPack) {
	c.ByName[p.Name] = p
	c.Packs = append(c.Packs, p)
}

// packRef renders a node for a diagnostic's parent clause: `name@version`, or
// just the name when no label is available (D-P-6; the label is for humans).
func packRef(name, version string) string {
	if version == "" {
		return name
	}
	return name + "@" + version
}
