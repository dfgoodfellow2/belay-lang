package pack

import (
	"bytes"
	"sort"
	"strconv"
	"strings"

	belayerr "github.com/belay-lang/belay/errors"
)

// ManifestDomain is the canonical header and signing domain of a pack
// manifest. It is a wire constant: changing it changes the bytes an author
// signs.
const ManifestDomain = "pack/v1"

// Content is one entry in a manifest's human-readable `contents` listing:
// a declared item's kind, its qualified name, and the SHA-256 of its canonical
// text. The listing is sorted by kind then name. It is not the pack identity;
// ContentHash is (pack-ecosystem-redesign §3.1).
type Content struct {
	Kind string
	Name string
	Hash string
}

// Requirement is one direct pack dependency. Resolution keys on
// `(Name, ContentHash)` only. Version is an optional human label carried for
// the install prompt and diffs; it is never a resolution key (R5).
type Requirement struct {
	Name        string
	ContentHash string
	Version     string
}

// Manifest is a parsed pack/v1 manifest. Its identity is
// `(Name, ContentHash)`; Version is a label (R3).
type Manifest struct {
	// Name is the pack's two-segment path, e.g. `acme/auth` (R7).
	Name string
	// Version is the vSEMVER label, e.g. `v0.4.1`. A label, not the identity.
	Version string
	// ContentHash is `sha256:<64 hex>` over the sorted `(file name, exact
	// bytes)` set plus World. The consumer's pin names this value.
	ContentHash string
	// World is the selected world name that participates in ContentHash. A
	// pack may select a world it declares; worlds stay consumer-owned (D-P-4).
	// Empty means no selection is bound into the hash.
	World string
	// Contents is the sorted human-readable listing of declared items.
	Contents []Content
	// Requires is the direct dependency set by `(name, content_hash)`.
	Requires []Requirement
}

// Validate checks every manifest field and every contents/requires entry. It
// names the field and the offending value. It does not compute ContentHash;
// the caller hashes the file set with ContentHash(files, World) and is
// responsible for comparing the result during pin resolution (PK-2).
func (m *Manifest) Validate() error {
	if m == nil {
		return belayerr.PackManifest(1, 1, "", "", "manifest is nil")
	}
	if err := validateName("name", m.Name); err != nil {
		return err
	}
	if m.Version == "" {
		return belayerr.PackManifest(1, 1, "version", "",
			"a version label is required")
	}
	if !validVersion(m.Version) {
		return belayerr.PackManifest(1, 1, "version", m.Version,
			"the version is a vSEMVER label: `v<major>.<minor>.<patch>`",
			"for example `v0.4.1`; the label is for humans and diffs, never a resolution key")
	}
	if err := validateHash("content_hash", m.ContentHash); err != nil {
		return err
	}
	if m.World != "" && !validSegment(m.World) {
		return belayerr.PackManifest(1, 1, "world", m.World,
			"the selected world is a lowercase identifier, e.g. `demo`",
			"a pack may select a world it declares; it may not declare or widen one (D-P-4)")
	}

	seenContent := make(map[string]bool, len(m.Contents))
	for _, c := range m.Contents {
		if !validKind(c.Kind) {
			return belayerr.PackManifest(1, 1, "contents.kind", c.Kind,
				"unknown content kind",
				"admitted content kinds: fn, type, enum, verb, law, route, foreign")
		}
		if !validItemName(c.Name) {
			return belayerr.PackManifest(1, 1, "contents.name", c.Name,
				"a contents entry name is a qualified declaration name",
				"it may use letters, digits, `_`, `-`, `.`, and `/`; not `:` or `;`")
		}
		if err := validateHash("contents.hash", c.Hash); err != nil {
			return err
		}
		key := c.Kind + "\x00" + c.Name
		if seenContent[key] {
			return belayerr.PackManifest(1, 1, "contents.name", c.Name,
				"the same "+c.Kind+" item is listed more than once",
				"a contents listing names each declared item exactly once")
		}
		seenContent[key] = true
	}

	seenRequire := make(map[string]bool, len(m.Requires))
	for _, r := range m.Requires {
		if err := validateName("requires.name", r.Name); err != nil {
			return err
		}
		if err := validateHash("requires.content_hash", r.ContentHash); err != nil {
			return err
		}
		if r.Version != "" && !validVersion(r.Version) {
			return belayerr.PackManifest(1, 1, "requires.version", r.Version,
				"a requirement's version label is vSEMVER",
				"the label is for humans and diffs; resolution uses only `(requires.name, requires.content_hash)`")
		}
		if r.Name == m.Name {
			return belayerr.PackManifest(1, 1, "requires.name", r.Name,
				"a pack cannot require itself",
				"a pack's dependency graph is a DAG; remove the self requirement")
		}
		if seenRequire[r.Name] {
			return belayerr.PackManifest(1, 1, "requires.name", r.Name,
				"the same dependency is required more than once",
				"one manifest names each direct dependency once; the consumer's pin file closes the graph (R5)")
		}
		seenRequire[r.Name] = true
	}
	return nil
}

// Encode returns the canonical `pack/v1` bytes: the domain header, then the
// six fields in fixed order with `tag:decimal-length:value` framing. Contents
// are sorted by kind then name; requires by name then content hash then
// version. These are the bytes an author signs.
func (m *Manifest) Encode() ([]byte, error) {
	if err := m.Validate(); err != nil {
		return nil, err
	}
	return encodeTLV(ManifestDomain, []field{
		{"name", m.Name},
		{"version", m.Version},
		{"content_hash", m.ContentHash},
		{"world", m.World},
		{"contents", contentsValue(m.Contents)},
		{"requires", requiresValue(m.Requires)},
	})
}

// CanonicalBytes returns the exact bytes an author signature covers. It is the
// canonical manifest encoding; the content hash inside it binds the file set.
func (m *Manifest) CanonicalBytes() ([]byte, error) { return m.Encode() }

// ParseManifest parses canonical pack/v1 bytes. It rejects an unknown,
// duplicate, or out-of-order field, an invalid name/version/hash/kind, and any
// encoding the canonical encoder would not reproduce (E_PACK_MANIFEST). A
// lenient parse can never become a second manifest format.
func ParseManifest(raw []byte) (*Manifest, error) {
	values, err := parseTLV(raw, ManifestDomain,
		[]string{"name", "version", "content_hash", "world", "contents", "requires"})
	if err != nil {
		return nil, err
	}
	contents, err := parseContents(values[4])
	if err != nil {
		return nil, err
	}
	requires, err := parseRequires(values[5])
	if err != nil {
		return nil, err
	}
	m := &Manifest{
		Name:        values[0],
		Version:     values[1],
		ContentHash: values[2],
		World:       values[3],
		Contents:    contents,
		Requires:    requires,
	}
	if err := m.Validate(); err != nil {
		return nil, err
	}
	again, err := m.Encode()
	if err != nil {
		return nil, err
	}
	if !bytes.Equal(again, raw) {
		return nil, belayerr.PackManifest(1, 1, "manifest", "",
			"the manifest does not re-encode canonically",
			"contents entries are sorted by kind then name; requires by name, content hash, then version",
			"encode with Manifest.Encode; the canonical bytes are what the author signs")
	}
	return m, nil
}

// SignatureVerifier verifies an author signature over a manifest's canonical
// bytes. PK-1 defines the seam; PK-5 (install and consent) supplies the
// verifier (Ed25519 for cross-party publishing, or the deployment-keyed HMAC
// form). The verifier must not mutate canonical.
type SignatureVerifier interface {
	Verify(canonical []byte, signature string) error
}

// VerifySignature applies v to the manifest's canonical bytes. An absent
// signature is refused with E_PACK_UNSIGNED. A present signature with no
// verifier is refused with E_PACK_MANIFEST naming the PK-1/PK-5 seam: PK-1
// does not invent crypto beyond defining the signed bytes.
//
// A signature is provenance; the consumer's pin is authority. This method
// says nothing about whether the consumer may use the pack.
func (m *Manifest) VerifySignature(v SignatureVerifier, signature string) error {
	signature = strings.TrimSpace(signature)
	if signature == "" {
		return belayerr.PackUnsigned(1, 1, m.Name, m.Version,
			"no author signature is attached to the manifest")
	}
	canonical, err := m.CanonicalBytes()
	if err != nil {
		return err
	}
	if v == nil {
		return belayerr.PackManifest(1, 1, "signature", "",
			"signature verification is not implemented in PK-1; the canonical pack/v1 bytes are the signature input",
			"PK-5 (install and consent) attaches the author-signature verifier; PK-1 only defines the seam")
	}
	return v.Verify(canonical, signature)
}

// validateName refuses a name that is not a two-segment pack path. field is
// the manifest field (`name` or `requires.name`) so the diagnostic points at
// the exact entry.
func validateName(field, name string) error {
	if name == "" {
		return belayerr.PackManifest(1, 1, field, "", "a pack name is required")
	}
	if !validName(name) {
		return belayerr.PackManifest(1, 1, field, name,
			"a pack name is exactly two segments, `owner/ident`, with lowercase identifiers",
			"for example `acme/auth`",
			"a three-segment citation is not a pack path; cite a pack item as `alias.verb` (R7)")
	}
	return nil
}

// validateHash refuses a digest that is not `sha256:<64 lowercase hex>`.
func validateHash(field, hash string) error {
	if hash == "" {
		return belayerr.PackManifest(1, 1, field, "", "a sha256 content hash is required")
	}
	if !validHash(hash) {
		return belayerr.PackManifest(1, 1, field, hash,
			"a content hash is `sha256:` followed by 64 lowercase hex digits",
			"hash the sorted `(file name, exact bytes)` set plus the selected world")
	}
	return nil
}

// contentsValue renders the canonical, sorted contents listing. Entries are
// `kind:name:sha256:<hex>` separated by `;`.
func contentsValue(contents []Content) string {
	sorted := make([]Content, len(contents))
	copy(sorted, contents)
	sortContents(sorted)
	entries := make([]string, len(sorted))
	for i, c := range sorted {
		entries[i] = c.Kind + ":" + c.Name + ":" + c.Hash
	}
	return strings.Join(entries, ";")
}

// requiresValue renders the canonical, sorted requirement list. An entry is
// `name:sha256:<hex>`; a human version label, when present, follows as
// `:vSEMVER` but is not part of resolution.
func requiresValue(requires []Requirement) string {
	sorted := make([]Requirement, len(requires))
	copy(sorted, requires)
	sortRequirements(sorted)
	entries := make([]string, len(sorted))
	for i, r := range sorted {
		entry := r.Name + ":" + r.ContentHash
		if r.Version != "" {
			entry += ":" + r.Version
		}
		entries[i] = entry
	}
	return strings.Join(entries, ";")
}

func sortContents(contents []Content) {
	sort.Slice(contents, func(i, j int) bool {
		if contents[i].Kind != contents[j].Kind {
			return contents[i].Kind < contents[j].Kind
		}
		if contents[i].Name != contents[j].Name {
			return contents[i].Name < contents[j].Name
		}
		return contents[i].Hash < contents[j].Hash
	})
}

func sortRequirements(requires []Requirement) {
	sort.Slice(requires, func(i, j int) bool {
		if requires[i].Name != requires[j].Name {
			return requires[i].Name < requires[j].Name
		}
		if requires[i].ContentHash != requires[j].ContentHash {
			return requires[i].ContentHash < requires[j].ContentHash
		}
		return requires[i].Version < requires[j].Version
	})
}

// parseContents reads the `;`-separated contents listing. Each entry is
// `kind:name:sha256:<hex>`; the colon in the hash prefix is part of the hash,
// so the entry splits into exactly four colon-separated parts.
func parseContents(value string) ([]Content, error) {
	if value == "" {
		return nil, nil
	}
	entries := strings.Split(value, ";")
	out := make([]Content, 0, len(entries))
	for _, entry := range entries {
		parts := strings.Split(entry, ":")
		if len(parts) != 4 || parts[2] != "sha256" {
			return nil, belayerr.PackManifest(1, 1, "contents", entry,
				"each contents entry is `kind:name:sha256:<64 hex>`")
		}
		out = append(out, Content{Kind: parts[0], Name: parts[1], Hash: parts[2] + ":" + parts[3]})
	}
	return out, nil
}

// parseRequires reads the `;`-separated requirement list. Each entry is
// `name:sha256:<hex>` with an optional trailing `:vSEMVER` human label.
func parseRequires(value string) ([]Requirement, error) {
	if value == "" {
		return nil, nil
	}
	entries := strings.Split(value, ";")
	out := make([]Requirement, 0, len(entries))
	for _, entry := range entries {
		parts := strings.Split(entry, ":")
		if len(parts) != 3 && len(parts) != 4 {
			return nil, belayerr.PackManifest(1, 1, "requires", entry,
				"each requirement is `name:sha256:<64 hex>` with an optional `:vSEMVER` label")
		}
		if parts[1] != "sha256" {
			return nil, belayerr.PackManifest(1, 1, "requires", entry,
				"a requirement's content hash is `sha256:<64 hex>`",
				"versions are labels; requirements resolve by `(name, content_hash)` only")
		}
		r := Requirement{Name: parts[0], ContentHash: parts[1] + ":" + parts[2]}
		if len(parts) == 4 {
			r.Version = parts[3]
		}
		out = append(out, r)
	}
	return out, nil
}

type field struct{ tag, value string }

// encodeTLV renders the domain header and the fixed field sequence. It
// mirrors authcore's TR-2 encoder: `tag:decimal-length:value\n`, values may not
// carry a line break or NUL, and the length prefix makes the value unambiguous.
func encodeTLV(domain string, fields []field) ([]byte, error) {
	var b bytes.Buffer
	b.WriteString(domain)
	b.WriteByte('\n')
	for _, f := range fields {
		if f.tag == "" || strings.ContainsAny(f.tag, ":\n\x00") {
			return nil, belayerr.PackManifest(1, 1, "", "", "invalid manifest field tag")
		}
		if strings.ContainsAny(f.value, "\n\x00") {
			return nil, belayerr.PackManifest(1, 1, f.tag, "",
				"a manifest field contains a line break or NUL")
		}
		b.WriteString(f.tag)
		b.WriteByte(':')
		b.WriteString(strconv.Itoa(len(f.value)))
		b.WriteByte(':')
		b.WriteString(f.value)
		b.WriteByte('\n')
	}
	return b.Bytes(), nil
}

// parseTLV reads exactly the expected header and tags, in order, with no
// trailing bytes. Values are length-prefixed; a length that runs past the
// frame is refused.
func parseTLV(raw []byte, domain string, tags []string) ([]string, error) {
	header := domain + "\n"
	if !bytes.HasPrefix(raw, []byte(header)) {
		return nil, belayerr.PackManifest(1, 1, "", "",
			"manifest header is not "+domain,
			"the first line must be `pack/v1`")
	}
	rest := raw[len(header):]
	values := make([]string, 0, len(tags))
	for _, tag := range tags {
		if !bytes.HasPrefix(rest, []byte(tag+":")) {
			return nil, belayerr.PackManifest(1, 1, tag, "",
				"manifest field is missing or out of order",
				"the canonical order is name, version, content_hash, world, contents, requires")
		}
		rest = rest[len(tag)+1:]
		colon := bytes.IndexByte(rest, ':')
		if colon < 0 {
			return nil, belayerr.PackManifest(1, 1, tag, "",
				"manifest field has no length prefix")
		}
		lengthText := string(rest[:colon])
		if lengthText == "" || (len(lengthText) > 1 && lengthText[0] == '0') {
			return nil, belayerr.PackManifest(1, 1, tag, lengthText,
				"manifest field has a non-canonical length prefix")
		}
		n, err := strconv.Atoi(lengthText)
		if err != nil || n < 0 {
			return nil, belayerr.PackManifest(1, 1, tag, lengthText,
				"manifest field has an invalid length prefix")
		}
		rest = rest[colon+1:]
		if n > len(rest) {
			return nil, belayerr.PackManifest(1, 1, tag, "",
				"manifest field length runs past the frame")
		}
		values = append(values, string(rest[:n]))
		rest = rest[n:]
		if len(rest) == 0 || rest[0] != '\n' {
			return nil, belayerr.PackManifest(1, 1, tag, "",
				"manifest field is not newline-terminated")
		}
		rest = rest[1:]
	}
	if len(rest) != 0 {
		return nil, belayerr.PackManifest(1, 1, "", "",
			"manifest has trailing bytes")
	}
	return values, nil
}
