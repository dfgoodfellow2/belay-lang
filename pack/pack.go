// Package pack implements the pack/v1 manifest: the content-addressed identity
// of a Belay pack, the canonical bytes an author signs, and the refusal of
// trust files smuggled into a pack tree.
//
// The design authority is `.redteam/pack-ecosystem-redesign.md` §3.1 (the trust
// unit), §3.2 (the admission seam), and §4 (the refusal catalogue). The short
// version:
//
//   - A pack's identity is `(name, content_hash)`. The name is a two-segment
//     path (`acme/auth`); the content hash covers the pack's file set plus the
//     selected world. The version is a human label and is never a resolution
//     key (R3).
//   - The manifest's `contents` listing is the human-readable companion to the
//     identity, not the identity itself (PK-1, §3.1).
//   - `requires` names direct dependencies by `(name, content_hash)` only.
//     A version label may travel beside a requirement for humans, but it is not
//     a key and is ignored by resolution (R5).
//   - The consumer's `.belay-audit` is both the audit file and the lockfile:
//     its canonical `pack <owner/ident> sha256:<hex>` lines pin the whole
//     closure (R5). `belay packs lock` (PK-4) is the only write path and the
//     explicit human-approved event; it authors those lines from the bytes the
//     human vendored. `check` never fetches and never auto-updates a pin (R3),
//     so a changed byte is E_PACK_HASH_MISMATCH, never a silent re-pin.
//   - Any `.belay-policy` or `.belay-audit` anywhere in the pack tree refuses
//     the pack as a hostile artifact (R2, E_PACK_TRUSTFILE). Nothing inside a
//     pack tree is trusted: the consumer's pin resolves from consumer config.
//   - An author signs the canonical `pack/v1` bytes. PK-1 defines those bytes
//     and the signature-verification seam; the verifier itself lands with PK-5
//     (install and consent), per the note's build order.
//
// The content hash mirrors construct.Digest's framing exactly: a domain label,
// the selected world, a NUL separator, then the sorted files, each with an
// 8-byte big-endian length-prefixed name and 8-byte big-endian length-prefixed
// exact bytes. It uses its own domain (`belay.pack.content.v1`) so a pack
// content hash can never be confused with a project digest. The manifest TLV
// encoder mirrors authcore's TR-2 encoder (`tag:decimal-length:value\n`,
// fixed field order, canonical re-encode check) with the new `pack/v1`
// domain; authcore's encoder is unexported, so the discipline is mirrored
// rather than imported.
package pack

import (
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	belayerr "github.com/belay-lang/belay/errors"
)

// ManifestFile is the pack manifest's file name at the pack root. It is
// excluded from the content hash: the manifest declares the hash, so it cannot
// be an input to it. Every other admitted file is hashed by exact bytes.
const ManifestFile = "pack.manifest"

// Content kinds admitted in a manifest's `contents` listing. The set is the
// redesign's content vocabulary: verbs, fns, types, enums, laws, routes, and
// foreign declarations. Refusals are by content type, never by pack kind
// (pack-ecosystem-redesign §0–§1).
const (
	KindFn      = "fn"
	KindType    = "type"
	KindEnum    = "enum"
	KindVerb    = "verb"
	KindLaw     = "law"
	KindRoute   = "route"
	KindForeign = "foreign"
)

// Trust file names refused anywhere in a pack tree (R2).
const (
	TrustPolicyFile = ".belay-policy"
	TrustAuditFile  = ".belay-audit"
)

// contentDomain separates the pack content hash from construct.Digest and from
// every other hash over source bytes. Changing the construction below is a
// deliberate content-hash-version change.
const contentDomain = "belay.pack.content.v1\x00"

// ContentHashPrefix is the canonical spelling of a SHA-256 digest in the
// manifest, a requirement, and a consumer pin (`sha256:<64 lowercase hex>`).
const ContentHashPrefix = "sha256:"

// File is one admitted pack file: a path relative to the pack root, with
// forward slashes, and its exact bytes. File order never matters; the hash
// sorts by name.
type File struct {
	Name  string
	Bytes []byte
}

// ContentHash returns the pack content hash: `sha256:<64 hex>` over the
// canonical set of `(relative file name, exact bytes)` for every admitted file,
// sorted by name, plus the selected world name.
//
// The framing mirrors construct.Digest exactly: the domain, the world, a NUL,
// then each file's 8-byte big-endian length-prefixed name and bytes. The domain
// is pack-specific so a pack hash is never a project digest. The manifest file
// itself must not be passed: the manifest declares the hash, so it cannot be
// one of its inputs.
func ContentHash(files []File, world string) string {
	sorted := make([]File, len(files))
	copy(sorted, files)
	sort.Slice(sorted, func(i, j int) bool {
		if sorted[i].Name != sorted[j].Name {
			return sorted[i].Name < sorted[j].Name
		}
		return string(sorted[i].Bytes) < string(sorted[j].Bytes)
	})

	h := sha256.New()
	h.Write([]byte(contentDomain))
	h.Write([]byte(world))
	h.Write([]byte{0})
	for _, f := range sorted {
		// Length-prefix the name and the bytes so no concatenation of two
		// different file sets can collide with another.
		writeLenPrefixed(h, []byte(f.Name))
		writeLenPrefixed(h, f.Bytes)
	}
	return ContentHashPrefix + hex.EncodeToString(h.Sum(nil))
}

// writeLenPrefixed writes an 8-byte big-endian length followed by data,
// matching construct/digest.go's framing.
func writeLenPrefixed(h interface{ Write([]byte) (int, error) }, data []byte) {
	n := len(data)
	var lenBuf [8]byte
	for i := 0; i < 8; i++ {
		lenBuf[7-i] = byte(n >> (8 * i))
	}
	_, _ = h.Write(lenBuf[:])
	_, _ = h.Write(data)
}

// ScanTrustFiles walks root and refuses the pack if any file at any depth is
// named `.belay-policy` or `.belay-audit` (R2). The diagnostic names the
// offending path relative to root. A pack that carries a trust file is a
// hostile artifact: it is trying to bring its own authority.
//
// The walk does not follow symlinks (filepath.WalkDir uses Lstat). A symlink
// named like a trust file is still refused by name; LoadDir refuses every
// other symlink because a pack is a file set, not a set of links.
//
// The root itself is checked with Lstat: a symlinked root is refused rather
// than walked. WalkDir does not descend a symlinked root, and readFileSet
// treats it as a no-op, so without this check the pack would silently admit
// zero files and hash as the empty set (P8-S1-2).
func ScanTrustFiles(root string) error {
	// filepath.Clean strips a trailing separator, which os.Lstat would
	// otherwise follow through a symlinked directory.
	clean := filepath.Clean(root)
	info, lerr := os.Lstat(clean)
	if lerr != nil {
		return belayerr.PackManifest(1, 1, "path", root,
			"cannot read the pack tree: "+lerr.Error())
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return belayerr.PackRootSymlink(1, 1, root)
	}

	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		base := d.Name()
		if base == TrustPolicyFile || base == TrustAuditFile {
			return belayerr.PackTrustFile(1, 1, displayPath(root, path), "", "")
		}
		return nil
	})
	if err == nil {
		return nil
	}
	if _, ok := err.(*belayerr.Err); ok {
		return err
	}
	return belayerr.PackManifest(1, 1, "path", root,
		"cannot read the pack tree: "+err.Error())
}

// LoadDir reads a pack directory. It first refuses any trust file anywhere in
// the tree (E_PACK_TRUSTFILE), then parses `pack.manifest`, then returns the
// admitted file set with the manifest itself excluded from the hash inputs.
//
// Only ordinary files are admitted. Symlinks, FIFOs, sockets, and devices are
// refused: a pack is an exact-bytes file set, and following a link would let
// the tree escape its own boundary. A symlinked ROOT is refused too (by
// ScanTrustFiles), because the walk cannot descend it and the silent result
// would be an empty file set rather than an honest error.
func LoadDir(dir string) (*Manifest, []File, error) {
	if err := ScanTrustFiles(dir); err != nil {
		return nil, nil, err
	}

	raw, err := os.ReadFile(filepath.Join(dir, ManifestFile))
	if err != nil {
		return nil, nil, belayerr.PackManifest(1, 1, "path", ManifestFile,
			"cannot read the pack manifest: "+err.Error())
	}
	m, err := ParseManifest(raw)
	if err != nil {
		return nil, nil, err
	}
	files, err := readFileSet(dir)
	if err != nil {
		return nil, nil, err
	}
	return m, files, nil
}

// readFileSet reads every ordinary file below root except the manifest.
func readFileSet(root string) ([]File, error) {
	var files []File
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if path == root || d.IsDir() {
			return nil
		}
		rel := displayPath(root, path)
		if d.Type()&os.ModeSymlink != 0 {
			return belayerr.PackManifest(1, 1, "path", rel,
				"pack tree contains a symlink; a pack is a file set, not a set of links")
		}
		if !d.Type().IsRegular() {
			return belayerr.PackManifest(1, 1, "path", rel,
				"pack tree contains a non-regular file; only ordinary files are admitted")
		}
		if rel == ManifestFile {
			return nil
		}
		b, readErr := os.ReadFile(path)
		if readErr != nil {
			return belayerr.PackManifest(1, 1, "path", rel,
				"cannot read the pack file: "+readErr.Error())
		}
		files = append(files, File{Name: rel, Bytes: b})
		return nil
	})
	if err != nil {
		if _, ok := err.(*belayerr.Err); ok {
			return nil, err
		}
		return nil, belayerr.PackManifest(1, 1, "path", root,
			"cannot read the pack tree: "+err.Error())
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Name < files[j].Name })
	return files, nil
}

// displayPath renders path relative to root with forward slashes. A root that
// is itself the matched file is rendered by its base name.
func displayPath(root, path string) string {
	rel, err := filepath.Rel(root, path)
	if err != nil || rel == "." {
		rel = filepath.Base(path)
	}
	return filepath.ToSlash(rel)
}

// ValidName reports whether name is a canonical two-segment pack path, e.g.
// `acme/auth`. It is the one name rule the manifest, the pin parser, and the
// install door share, so an installed directory and a pinned line cannot
// disagree about what a pack is called.
func ValidName(name string) bool { return validName(name) }

// validName reports whether name is a canonical two-segment pack path, e.g.
// `acme/auth`. Each segment is a lowercase identifier: a lowercase letter
// first, then lowercase letters, digits, `_`, or `-`. The two-segment shape is
// R7's notation rule; a pack is a path, not a flat id.
func validName(name string) bool {
	parts := strings.Split(name, "/")
	if len(parts) != 2 {
		return false
	}
	return validSegment(parts[0]) && validSegment(parts[1])
}

func validSegment(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= 'a' && c <= 'z':
		case c >= '0' && c <= '9' && i > 0:
		case (c == '_' || c == '-') && i > 0:
		default:
			return false
		}
	}
	return true
}

// validVersion reports whether v is the canonical vSEMVER label the manifest
// carries (`v<major>.<minor>.<patch>`). It is validated for shape only: the
// label is never a resolution key (R3).
func validVersion(v string) bool {
	if len(v) < 2 || v[0] != 'v' {
		return false
	}
	parts := strings.Split(v[1:], ".")
	if len(parts) != 3 {
		return false
	}
	for _, part := range parts {
		if part == "" {
			return false
		}
		for i := 0; i < len(part); i++ {
			if part[i] < '0' || part[i] > '9' {
				return false
			}
		}
	}
	return true
}

// validHash reports whether h is `sha256:<64 lowercase hex>`.
func validHash(h string) bool {
	if !strings.HasPrefix(h, ContentHashPrefix) {
		return false
	}
	body := h[len(ContentHashPrefix):]
	if len(body) != 64 {
		return false
	}
	for i := 0; i < len(body); i++ {
		c := body[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return false
		}
	}
	return true
}

// validItemName reports whether a contents entry's qualified name is a plain
// listing name. The listing is human-facing; it is not resolved. It refuses
// the entry separators (`:`, `;`) and whitespace so the listing stays one
// length-prefixed line.
func validItemName(name string) bool {
	if name == "" {
		return false
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		switch {
		case c >= 'a' && c <= 'z':
		case c >= 'A' && c <= 'Z':
		case c >= '0' && c <= '9':
		case c == '_' || c == '-' || c == '.' || c == '/':
		default:
			return false
		}
	}
	if strings.HasPrefix(name, ".") || strings.HasPrefix(name, "/") ||
		strings.HasSuffix(name, ".") || strings.HasSuffix(name, "/") {
		return false
	}
	return true
}

// validKind reports whether kind is one of the admitted content kinds.
func validKind(kind string) bool {
	switch kind {
	case KindFn, KindType, KindEnum, KindVerb, KindLaw, KindRoute, KindForeign:
		return true
	}
	return false
}
