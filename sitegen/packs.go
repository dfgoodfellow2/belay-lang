package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/belay-lang/belay/pack"
)

// Pack discovery catalog (gate pattern).
//
// The Packs page is a directory of pointers, not a curated index. For every
// pack under the repo's packs/ tree the build loads the manifest and file set
// through the repo's own pack package, recomputes ContentHash over the exact
// bytes, and fails the build on any mismatch. The verified catalog drives
// three surfaces from one data structure: packs.html (human cards), packs.json
// (machine inventory), and packs.md (raw markdown table). No trust is
// conferred by listing: the consumer's pin is the root.

const (
	packTrustLine   = "Curator blessing: none — no curated index exists in v1. The consumer's pin is the trust root; review the bytes; no code runs at install."
	packTrustModel  = "no curated index in v1; the consumer's pin is the trust root. Every listed hash is recomputed from the pinned source bytes at site build; third-party entries carry an author-declared hash — verify at install. Review the bytes; no code runs at install."
	packSubmission  = "host your pack in your own git repository; propose an entry by PR to this site's catalog data — a human approves the merge"
	packThirdLabel  = "author-declared hash — verify at install"
	packInstallNote = "clone the upstream repo first; v1 installs from a local directory only"
	packForeignNote = "declaration present; the executable never travels with the pack"
)

// packSummaries holds the grounded one-line "what it's for" copy for each
// pack, read from the repo's pack READMEs (packs/belay/auth and
// packs/belay/net README.md; acme/auth is the worked example described in the
// repository README's AUTH-1 status section).
var packSummaries = map[string]string{
	"belay/auth": "The auth template half: login and freshness-gated routes, credential-change and lineage revocation flows, and the remember-device exchange — cookie transport config documented at the serve seam.",
	"belay/net":  "The net pack's two integration patterns: a JSON-API read with exact-Decimal capture and an OAuth2 code exchange, both declaring host allow-lists and keeping credentials Tainted.",
	"acme/auth":  "The worked third-party-style example: a flagship student-data law, vocabulary verbs, OAuth orchestration fns, and the go.google_oauth foreign declaration.",
}

// kindOrder is the stable display/JSON order for content kinds. It matches
// the manifest's admitted kinds; derived-from-source counts map `body` to
// `type`.
var kindOrder = []string{"fn", "verb", "law", "type", "route", "enum", "foreign"}

// declOrder is the stable order for per-file declaration counts in the
// derived contents summary.
var declOrder = []string{"fn", "verb", "law", "type", "route", "enum", "foreign", "capability", "world", "role"}

type packCatalog struct {
	TrustModel string         `json:"trust_model"`
	Submission string         `json:"submission"`
	ThirdParty packThirdParty `json:"third_party"`
	Packs      []packEntry    `json:"packs"`
}

type packThirdParty struct {
	Label      string `json:"label"`
	Submission string `json:"submission"`
	Entries    []any  `json:"entries"`
}

type packEntry struct {
	Name             string              `json:"name"`
	Version          string              `json:"version"`
	ContentHash      string              `json:"content_hash"`
	ContentHashShort string              `json:"content_hash_short"`
	TrustState       string              `json:"trust_state"`
	Upstream         string              `json:"upstream"`
	Kinds            map[string]int      `json:"kinds"`
	KindSummary      string              `json:"kind_summary"`
	Contents         []packContentItem   `json:"contents"`
	Sources          []packSourceListing `json:"sources,omitempty"`
	Foreigns         []packForeign       `json:"foreigns"`
	Install          packInstall         `json:"install"`
	Summary          string              `json:"summary"`

	// Display-only fields (not part of the JSON inventory).
	Anchor          string   `json:"-"`
	TrustStateLabel string   `json:"-"`
	UpstreamLabel   string   `json:"-"`
	ContentsLines   []string `json:"-"`
}

type packContentItem struct {
	Kind string `json:"kind"`
	Name string `json:"name"`
}

type packSourceListing struct {
	Name         string `json:"name"`
	Declarations string `json:"declarations"`
}

type packForeign struct {
	Name          string   `json:"name"`
	AcceptedRisks []string `json:"accepted_risks"`
	Audit         string   `json:"audit"`
}

type packInstall struct {
	Note     string   `json:"note"`
	Commands []string `json:"commands"`
}

// loadPackCatalog runs the pack gate over the repo's packs/ tree and returns
// the verified catalog. Any manifest error, trust-file refusal, name mismatch,
// or content-hash mismatch fails the build before public/ is rewritten.
func loadPackCatalog(root string) (*packCatalog, error) {
	return loadPackCatalogFrom(
		filepath.Join(root, "packs"),
		repoURL+"/tree/main/packs/",
	)
}

func loadPackCatalogFrom(packsRoot, upstreamBase string) (*packCatalog, error) {
	ownerEntries, err := os.ReadDir(packsRoot)
	if err != nil {
		return nil, fmt.Errorf("pack gate: read %s: %w", packsRoot, err)
	}
	var packEntries []packEntry
	for _, ownerEntry := range ownerEntries {
		if !ownerEntry.IsDir() {
			continue
		}
		owner := ownerEntry.Name()
		identEntries, err := os.ReadDir(filepath.Join(packsRoot, owner))
		if err != nil {
			return nil, fmt.Errorf("pack gate: read %s: %w", filepath.Join(packsRoot, owner), err)
		}
		for _, identEntry := range identEntries {
			if !identEntry.IsDir() {
				continue
			}
			ident := identEntry.Name()
			name := owner + "/" + ident
			dir := filepath.Join(packsRoot, owner, ident)
			if _, statErr := os.Stat(filepath.Join(dir, pack.ManifestFile)); statErr != nil {
				return nil, fmt.Errorf("pack gate: %s: missing %s: %w", name, pack.ManifestFile, statErr)
			}
			e, err := loadPack(dir, name, upstreamBase)
			if err != nil {
				return nil, err
			}
			packEntries = append(packEntries, e)
		}
	}
	if len(packEntries) == 0 {
		return nil, fmt.Errorf("pack gate: no packs found under %s", packsRoot)
	}
	sort.Slice(packEntries, func(i, j int) bool { return packEntries[i].Name < packEntries[j].Name })
	return &packCatalog{
		TrustModel: packTrustModel,
		Submission: packSubmission,
		ThirdParty: packThirdParty{
			Label:      packThirdLabel,
			Submission: packSubmission,
			Entries:    []any{},
		},
		Packs: packEntries,
	}, nil
}

// loadPack loads one pack directory through the repo's own pack package,
// recomputes the content hash over the admitted files plus the selected world,
// and refuses a manifest whose declared hash differs. This is the same
// comparison the compiler's own admission and install doors make.
func loadPack(dir, wantName, upstreamBase string) (packEntry, error) {
	m, files, err := pack.LoadDir(dir)
	if err != nil {
		return packEntry{}, fmt.Errorf("pack gate: %s: %w", wantName, err)
	}
	if m.Name != wantName {
		return packEntry{}, fmt.Errorf("pack gate: %s: manifest names %q, directory names %q", wantName, m.Name, wantName)
	}
	computed := pack.ContentHash(files, m.World)
	if computed != m.ContentHash {
		return packEntry{}, fmt.Errorf("pack gate: %s: content hash mismatch: manifest declares %s, recomputed %s from the repo bytes", wantName, m.ContentHash, computed)
	}

	entry := packEntry{
		Name:             m.Name,
		Version:          m.Version,
		ContentHash:      m.ContentHash,
		ContentHashShort: shortContentHash(m.ContentHash),
		TrustState:       "hash verified at site build",
		TrustStateLabel:  "Hash verified at site build",
		Upstream:         upstreamBase + m.Name,
		UpstreamLabel:    "packs/" + m.Name,
		Foreigns:         parsePackForeigns(files),
		Install:          installFor(m.Name),
		Anchor:           "pack-" + strings.ReplaceAll(m.Name, "/", "-"),
	}
	if summary, ok := packSummaries[m.Name]; ok {
		entry.Summary = summary
	} else {
		entry.Summary = "A pack pinned in the Belay repository."
	}

	if len(m.Contents) > 0 {
		counts := make(map[string]int)
		items := make([]packContentItem, 0, len(m.Contents))
		for _, c := range m.Contents {
			counts[c.Kind]++
			items = append(items, packContentItem{Kind: c.Kind, Name: c.Name})
		}
		entry.Kinds = filterKinds(counts)
		entry.Contents = items
		entry.ContentsLines = contentsLinesFromManifest(m.Contents)
	} else {
		sources, counts, lines := deriveSources(files)
		entry.Kinds = filterKinds(counts)
		entry.Contents = []packContentItem{}
		entry.Sources = sources
		entry.ContentsLines = lines
	}
	entry.KindSummary = kindSummary(entry.Kinds)
	return entry, nil
}

func shortContentHash(h string) string {
	body := strings.TrimPrefix(h, pack.ContentHashPrefix)
	if len(body) > 12 {
		body = body[:12]
	}
	return pack.ContentHashPrefix + body + "…"
}

func installFor(name string) packInstall {
	_, ident, _ := strings.Cut(name, "/")
	local := "belay-lang/packs/" + name
	return packInstall{
		Note: packInstallNote,
		Commands: []string{
			"# " + packInstallNote,
			"git clone " + repoURL + ".git belay-lang",
			"belay packs install " + name + " --from " + local,
			"belay packs lock src/main.belay",
			"use pack " + name + " as " + ident,
		},
	}
}

func filterKinds(counts map[string]int) map[string]int {
	out := make(map[string]int)
	for _, k := range kindOrder {
		if n := counts[k]; n > 0 {
			out[k] = n
		}
	}
	return out
}

func kindSummary(counts map[string]int) string {
	var parts []string
	for _, k := range kindOrder {
		if n := counts[k]; n > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", n, pluralKind(k, n)))
		}
	}
	return strings.Join(parts, " · ")
}

func pluralKind(kind string, n int) string {
	if n == 1 {
		return kind
	}
	switch kind {
	case "fn":
		return "fns"
	case "type":
		return "types"
	case "capability":
		return "capabilities"
	default:
		return kind + "s"
	}
}

// contentsLinesFromManifest groups a manifest's human-readable contents
// listing by kind in stable order (for example "fns: bind_claims, ...").
func contentsLinesFromManifest(items []pack.Content) []string {
	byKind := make(map[string][]string)
	for _, c := range items {
		byKind[c.Kind] = append(byKind[c.Kind], c.Name)
	}
	var lines []string
	seen := make(map[string]bool)
	for _, k := range kindOrder {
		names := byKind[k]
		if len(names) == 0 {
			continue
		}
		seen[k] = true
		lines = append(lines, pluralKind(k, len(names))+": "+strings.Join(names, ", "))
	}
	var extras []string
	for k := range byKind {
		if !seen[k] {
			extras = append(extras, k)
		}
	}
	sort.Strings(extras)
	for _, k := range extras {
		names := byKind[k]
		lines = append(lines, pluralKind(k, len(names))+": "+strings.Join(names, ", "))
	}
	return lines
}

// deriveSources is the fallback contents summary for manifests with an empty
// `contents` listing: list the pack's .belay source files with per-file
// declaration counts, and return the aggregate counts for the kinds map.
func deriveSources(files []pack.File) ([]packSourceListing, map[string]int, []string) {
	total := make(map[string]int)
	sources := make([]packSourceListing, 0)
	lines := make([]string, 0)
	for _, f := range files {
		if !strings.HasSuffix(f.Name, ".belay") {
			continue
		}
		fileCounts := countTopLevelDecls(f.Bytes)
		for k, n := range fileCounts {
			total[k] += n
		}
		decl := formatDeclCounts(fileCounts)
		if decl == "" {
			decl = "no declarations"
		}
		sources = append(sources, packSourceListing{Name: f.Name, Declarations: decl})
		lines = append(lines, f.Name+" — "+decl)
	}
	return sources, total, lines
}

func countTopLevelDecls(src []byte) map[string]int {
	counts := make(map[string]int)
	for _, line := range strings.Split(string(src), "\n") {
		if kind, ok := classifyTopLevelDecl(line); ok {
			counts[kind]++
		}
	}
	return counts
}

func classifyTopLevelDecl(line string) (string, bool) {
	if line == "" || line[0] == ' ' || line[0] == '\t' || line[0] == '#' {
		return "", false
	}
	fields := strings.Fields(line)
	if len(fields) == 0 {
		return "", false
	}
	switch fields[0] {
	case "fn", "verb", "law", "type", "route", "enum", "foreign", "capability", "world", "role":
		return fields[0], true
	case "body":
		return "type", true
	}
	return "", false
}

func formatDeclCounts(counts map[string]int) string {
	var parts []string
	for _, k := range declOrder {
		if n := counts[k]; n > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", n, pluralKind(k, n)))
		}
	}
	return strings.Join(parts, ", ")
}

// parsePackForeigns scans the pack's .belay sources for `foreign trusted`
// declarations and collects each declaration's accepted_risk list. The pack
// ships the declaration only; the executable never travels with the pack.
func parsePackForeigns(files []pack.File) []packForeign {
	out := make([]packForeign, 0)
	for _, f := range files {
		if !strings.HasSuffix(f.Name, ".belay") {
			continue
		}
		lines := strings.Split(string(f.Bytes), "\n")
		for i := 0; i < len(lines); i++ {
			line := lines[i]
			if line == "" || line[0] == ' ' || line[0] == '\t' {
				continue
			}
			fields := strings.Fields(line)
			if len(fields) < 3 || fields[0] != "foreign" || fields[1] != "trusted" {
				continue
			}
			pf := packForeign{
				Name:          fields[2],
				AcceptedRisks: []string{},
				Audit:         packForeignNote,
			}
			for j := i + 1; j < len(lines); j++ {
				l := lines[j]
				if l == "" {
					continue
				}
				if l[0] != ' ' && l[0] != '\t' {
					break
				}
				trimmed := strings.TrimSpace(l)
				if !strings.HasPrefix(trimmed, "accepted_risk:") {
					continue
				}
				rest := strings.TrimSpace(strings.TrimPrefix(trimmed, "accepted_risk:"))
				for _, r := range strings.Split(rest, ",") {
					r = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(r), ";"))
					if r != "" {
						pf.AcceptedRisks = append(pf.AcceptedRisks, r)
					}
				}
			}
			out = append(out, pf)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// JSON returns the machine inventory (public/packs.json).
func (c *packCatalog) JSON() ([]byte, error) {
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("marshal packs.json: %w", err)
	}
	return append(data, '\n'), nil
}

// Markdown returns the raw markdown table form of the same inventory
// (public/packs.md).
func (c *packCatalog) Markdown() []byte {
	var b strings.Builder
	b.WriteString("# Belay packs\n\n")
	b.WriteString("> Trust model: " + c.TrustModel + "\n\n")
	b.WriteString("| Pack | Version | Content hash | Kinds | Foreigns | Trust state | Upstream |\n")
	b.WriteString("| --- | --- | --- | --- | --- | --- | --- |\n")
	for _, p := range c.Packs {
		foreigns := "none"
		if len(p.Foreigns) > 0 {
			var parts []string
			for _, f := range p.Foreigns {
				risks := "none declared"
				if len(f.AcceptedRisks) > 0 {
					risks = strings.Join(f.AcceptedRisks, ", ")
				}
				parts = append(parts, fmt.Sprintf("`%s` (accepted risks: %s; %s)", f.Name, risks, f.Audit))
			}
			foreigns = strings.Join(parts, "; ")
		}
		fmt.Fprintf(&b, "| `%s` | `%s` | `%s` | %s | %s | %s | [%s](%s) |\n",
			p.Name, p.Version, p.ContentHash, p.KindSummary, foreigns, p.TrustState, p.UpstreamLabel, p.Upstream)
	}
	b.WriteString("\n## Install\n\n")
	b.WriteString("Each pack: " + packInstallNote + ".\n")
	for _, p := range c.Packs {
		b.WriteString("\n### " + p.Name + "\n\n```sh\n")
		b.WriteString(strings.Join(p.Install.Commands, "\n"))
		b.WriteString("\n```\n")
	}
	b.WriteString("\n## Third-party entries\n\n")
	b.WriteString("None in v1. To list your own pack: " + c.ThirdParty.Submission + ". Third-party entries carry the label: " + c.ThirdParty.Label + ".\n")
	return []byte(b.String())
}

func packsPage(catalog *packCatalog) page {
	return page{
		Path:        "packs.html",
		Template:    "packs.html",
		Title:       "Packs",
		Description: "The Belay pack shelf: a discovery catalog of pinned pack pointers with content hashes, foreign declarations, and install commands. No curated index in v1; the consumer's pin is the trust root.",
		Content:     catalog,
	}
}
