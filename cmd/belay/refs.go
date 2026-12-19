// Citation index generation (Pattern C: generated, never hand-edited).
//
// Belay source comments cite rules, milestones, and design-arc positions by
// short tokens. Those tokens are useful only if a reader can resolve them, so
// this file derives docs/REFERENCES.md from the repository itself: every token
// found in Go comment text and docs/*.md becomes an entry, with the files and
// lines that cite it and, where one exists, a link to the in-repo section that
// names it.
//
// The index is deliberately mechanical. It does not decide whether a citation
// is correct; it only makes the citation navigable. Tokens whose definitions
// live in the private design record are listed once under "defined outside the
// repository by design" so that a reference is never silently dangling.
package main

import (
	"flag"
	"fmt"
	"go/scanner"
	"go/token"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// refFamily is one citation family: a token pattern and the label used in the
// generated document. Order is significant: it is the order families are
// listed in, and it breaks ties when a token could match more than one
// pattern (it cannot in practice, because the scan advances past a match).
type refFamily struct {
	key   string
	label string
	re    *regexp.Regexp
}

// refFamilies covers the documented families plus the formats discovered while
// building the index. The discovered families are kept explicit rather than
// folded into a catch-all so that a new format is a deliberate edit here.
var refFamilies = []refFamily{
	{"P", "Pillars and passes (P)", regexp.MustCompile(`P\d+`)},
	{"S", "Safety rules and sessions (S)", regexp.MustCompile(`S\d+`)},
	{"A", "Agent-first rules (A)", regexp.MustCompile(`A\d+`)},
	{"M", "Milestones (M)", regexp.MustCompile(`M\d+(?:\.\d+)?[a-z]?`)},
	{"TF", "Typed foreign seam (TF)", regexp.MustCompile(`TF-\d+`)},
	{"NET", "Net capability (NET)", regexp.MustCompile(`NET-\d+`)},
	{"AP", "Auth pack (AP)", regexp.MustCompile(`AP-\d+`)},
	{"SC", "Scaffolder (SC)", regexp.MustCompile(`SC-\d+`)},
	{"RK", "Map record keys (RK)", regexp.MustCompile(`RK-\d+`)},
	{"IT", "Iteration arc (IT)", regexp.MustCompile(`IT-\d+`)},
	{"MF", "Multi-file project (MF)", regexp.MustCompile(`MF-\d+`)},
	{"RUN", "Deployment transport (RUN)", regexp.MustCompile(`RUN-\d+`)},
	{"GH", "GitHub integration (GH)", regexp.MustCompile(`GH-\d+`)},
	{"TP", "Trace pins (TP)", regexp.MustCompile(`TP-\d+`)},
	{"TR", "Trust arc (TR)", regexp.MustCompile(`TR-\d+`)},
	{"C", "C backend and memory (C)", regexp.MustCompile(`C-\d+`)},
	{"F", "Auth findings (F)", regexp.MustCompile(`F-[A-L]`)},
	{"D", "Design decisions (D)", regexp.MustCompile(`D-[A-Za-z0-9]+(?:-[A-Za-z0-9]+)*`)},
}

// refToken is one citation token and every place it is cited.
type refToken struct {
	family      string
	occurrences int
	locations   map[string]map[int]struct{}
}

// refHeading is one Markdown heading in docs/*.md.
type refHeading struct {
	file  string
	line  int
	level int
	text  string
	slug  string
}

// refDefinition is the location this generator offers as a token's in-repo
// home. A definition is a section, never an assertion about correctness.
type refDefinition struct {
	file string
	line int
	text string
	slug string
}

// refDocFile is one parsed docs/*.md file, retained so the bold-definition
// pass does not have to read the tree twice.
type refDocFile struct {
	rel   string
	lines []string
}

// refIndex is the whole scan: tokens, headings, and the resolved definitions.
type refIndex struct {
	root     string
	tokens   map[string]*refToken
	docFiles []refDocFile
	headings []refHeading
	byFile   map[string][]refHeading
	bold     map[string]*refDefinition
	design   *refHeading
}

var (
	refHeadingRE   = regexp.MustCompile(`^(#{1,6})\s+(.*?)\s*$`)
	refBoldSpanRE  = regexp.MustCompile(`\*\*(.+?)\*\*`)
	refMileNumRE   = regexp.MustCompile(`^M(\d+)`)
	refDesignRules = regexp.MustCompile(`^(?:P[1-4]|S[1-3]|A[1-2])$`)
)

// runRefs implements `belay refs`: generate docs/REFERENCES.md.
func runRefs(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("refs", flag.ContinueOnError)
	fs.SetOutput(stderr)
	asStdout := fs.Bool("stdout", false, "print docs/REFERENCES.md to stdout instead of writing it")
	check := fs.Bool("check", false, "exit 1 if docs/REFERENCES.md is stale; do not write")
	root := fs.String("root", "", "repository root (default: nearest parent containing go.mod)")
	fs.Usage = func() {
		fmt.Fprint(fs.Output(), "usage: belay refs [--stdout | --check] [--root DIR]\n")
	}
	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	if fs.NArg() != 0 {
		fmt.Fprintf(stderr, "belay refs: unexpected argument %q\n", fs.Arg(0))
		return 2
	}
	if *asStdout && *check {
		fmt.Fprintln(stderr, "belay refs: --stdout and --check are mutually exclusive")
		return 2
	}

	start := *root
	if start == "" {
		start = "."
	}
	dir, err := findRepoRoot(start)
	if err != nil {
		fmt.Fprintf(stderr, "belay refs: %v\n", err)
		return 1
	}
	md, tokens, err := referencesMarkdown(dir)
	if err != nil {
		fmt.Fprintf(stderr, "belay refs: %v\n", err)
		return 1
	}
	target := filepath.Join(dir, "docs", "REFERENCES.md")

	if *check {
		data, err := os.ReadFile(target)
		if err != nil {
			fmt.Fprintf(stderr, "belay refs: read %s: %v\n", target, err)
			return 1
		}
		if string(data) != md {
			fmt.Fprintf(stderr, "%s is stale; regenerate it with:\n  go run ./cmd/belay refs\n", target)
			return 1
		}
		return 0
	}
	if *asStdout {
		if _, err := io.WriteString(stdout, md); err != nil {
			fmt.Fprintf(stderr, "belay refs: write stdout: %v\n", err)
			return 1
		}
		return 0
	}
	if err := writeFile(target, []byte(md)); err != nil {
		fmt.Fprintf(stderr, "belay refs: write %s: %v\n", target, err)
		return 1
	}
	fmt.Fprintf(stderr, "belay refs: wrote %s (%d tokens)\n", target, tokens)
	return 0
}

// findRepoRoot walks up from start until it finds a directory containing
// go.mod. The generator is a repository tool, so the module root is the scan
// boundary even when the command is invoked from a package directory.
func findRepoRoot(start string) (string, error) {
	dir, err := filepath.Abs(start)
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", fmt.Errorf("no go.mod found above %s", start)
		}
		dir = parent
	}
}

// referencesMarkdown builds the document for the repository at root and
// returns it with the number of distinct citation tokens.
func referencesMarkdown(root string) (string, int, error) {
	idx := &refIndex{
		root:   root,
		tokens: map[string]*refToken{},
		byFile: map[string][]refHeading{},
		bold:   map[string]*refDefinition{},
	}
	if err := idx.scanGo(); err != nil {
		return "", 0, fmt.Errorf("scan Go comments: %v", err)
	}
	if err := idx.scanDocs(); err != nil {
		return "", 0, fmt.Errorf("scan docs: %v", err)
	}
	return idx.render(), len(idx.tokens), nil
}

// add records one citation occurrence and its file:line location.
func (idx *refIndex) add(tok, file string, line int) {
	rec := idx.tokens[tok]
	if rec == nil {
		rec = &refToken{
			family:    familyKey(tok),
			locations: map[string]map[int]struct{}{},
		}
		idx.tokens[tok] = rec
	}
	rec.occurrences++
	if rec.locations[file] == nil {
		rec.locations[file] = map[int]struct{}{}
	}
	rec.locations[file][line] = struct{}{}
}

// scanGo reads only comment tokens from every .go file under the root. Using
// go/scanner rather than a line heuristic keeps string literals and
// identifiers out of the index.
func (idx *refIndex) scanGo() error {
	var paths []string
	err := filepath.WalkDir(idx.root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			switch d.Name() {
			case ".git", "vendor", "node_modules":
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasSuffix(d.Name(), ".go") {
			paths = append(paths, path)
		}
		return nil
	})
	if err != nil {
		return err
	}
	sort.Strings(paths)
	for _, path := range paths {
		rel, err := filepath.Rel(idx.root, path)
		if err != nil {
			return err
		}
		if err := idx.scanGoFile(path, filepath.ToSlash(rel)); err != nil {
			return err
		}
	}
	return nil
}

// scanGoFile scans one Go file's comments.
func (idx *refIndex) scanGoFile(path, rel string) error {
	src, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	fset := token.NewFileSet()
	file := fset.AddFile(path, fset.Base(), len(src))
	var s scanner.Scanner
	s.Init(file, src, func(token.Position, string) {}, scanner.ScanComments)
	for {
		pos, tok, lit := s.Scan()
		if tok == token.EOF {
			break
		}
		if tok != token.COMMENT {
			continue
		}
		line := fset.Position(pos).Line
		scanCitationText(lit, line, func(t string, l int) {
			idx.add(t, rel, l)
		})
	}
	return nil
}

// scanDocs reads docs/*.md, indexing citations and collecting headings.
// docs/REFERENCES.md is skipped: it is the output, so including it would make
// regeneration depend on the previous generation.
func (idx *refIndex) scanDocs() error {
	paths, err := filepath.Glob(filepath.Join(idx.root, "docs", "*.md"))
	if err != nil {
		return err
	}
	sort.Strings(paths)
	for _, path := range paths {
		rel, err := filepath.Rel(idx.root, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if rel == "docs/REFERENCES.md" {
			continue
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		lines := strings.Split(string(data), "\n")
		idx.docFiles = append(idx.docFiles, refDocFile{rel: rel, lines: lines})
		seenSlug := map[string]int{}
		for i, line := range lines {
			ln := i + 1
			scanCitationText(line, ln, func(t string, l int) {
				idx.add(t, rel, l)
			})
			m := refHeadingRE.FindStringSubmatch(line)
			if m == nil {
				continue
			}
			text := strings.TrimSpace(strings.TrimRight(strings.TrimSpace(m[2]), "#"))
			base := headingSlug(text)
			slug := base
			if n := seenSlug[base]; n > 0 {
				slug = base + "-" + strconv.Itoa(n)
			}
			seenSlug[base]++
			idx.headings = append(idx.headings, refHeading{
				file:  rel,
				line:  ln,
				level: len(m[1]),
				text:  text,
				slug:  slug,
			})
			if idx.design == nil && rel == "docs/GRAMMAR.md" && strings.HasPrefix(text, "Design rules") {
				copy := idx.headings[len(idx.headings)-1]
				idx.design = &copy
			}
		}
	}
	for _, h := range idx.headings {
		idx.byFile[h.file] = append(idx.byFile[h.file], h)
	}
	idx.buildBoldDefs()
	return nil
}

// buildBoldDefs records bold spans that introduce a token, such as
// "**TF-1 — the seam contract.**". The enclosing section is the link target,
// because Markdown anchors address headings rather than arbitrary lines.
func (idx *refIndex) buildBoldDefs() {
	for _, df := range idx.docFiles {
		for i, line := range df.lines {
			ln := i + 1
			trimmed := strings.TrimSpace(line)
			if strings.HasPrefix(trimmed, "|") || strings.HasPrefix(trimmed, ">") {
				continue
			}
			for _, loc := range refBoldSpanRE.FindAllStringSubmatchIndex(line, -1) {
				if loc[0] > 80 {
					continue
				}
				span := line[loc[2]:loc[3]]
				if len(span) > 220 {
					continue
				}
				for _, tm := range scanTokenPositions(span) {
					if tm.start > 70 {
						continue
					}
					if _, ok := idx.bold[tm.tok]; ok {
						continue
					}
					h := idx.enclosing(df.rel, ln)
					if h == nil {
						continue
					}
					idx.bold[tm.tok] = &refDefinition{
						file: h.file,
						line: h.line,
						text: h.text,
						slug: h.slug,
					}
				}
			}
		}
	}
}

// enclosing returns the nearest heading at or above line in file.
func (idx *refIndex) enclosing(file string, line int) *refHeading {
	list := idx.byFile[file]
	var best *refHeading
	for i := range list {
		if list[i].line <= line {
			best = &list[i]
		} else {
			break
		}
	}
	return best
}

// resolve returns the in-repo location for tok, or nil when the token is
// defined outside the repository by design. Resolution order:
//
//  1. the distilled design rules section for the pillar tokens;
//  2. a heading that begins with the token;
//  3. a heading that contains the token as a whole word;
//  4. a bold definition, linked to its enclosing section;
//  5. for milestone sub-tokens, the parent milestone's section.
//
// Pass/session tokens and design-decision tokens stop after step 3: their
// canonical record is the private design log, not a repository section, so a
// bold mention is not promoted into a definition.
func (idx *refIndex) resolve(tok string) *refDefinition {
	fam := familyKey(tok)
	if refDesignRules.MatchString(tok) && idx.design != nil {
		return &refDefinition{
			file: idx.design.file,
			line: idx.design.line,
			text: idx.design.text,
			slug: idx.design.slug,
		}
	}
	for i := range idx.headings {
		if headingStartsWith(idx.headings[i].text, tok) {
			return &refDefinition{
				file: idx.headings[i].file,
				line: idx.headings[i].line,
				text: idx.headings[i].text,
				slug: idx.headings[i].slug,
			}
		}
	}
	for i := range idx.headings {
		if containsToken(idx.headings[i].text, tok) {
			return &refDefinition{
				file: idx.headings[i].file,
				line: idx.headings[i].line,
				text: idx.headings[i].text,
				slug: idx.headings[i].slug,
			}
		}
	}
	if fam == "D" || ((fam == "P" || fam == "S" || fam == "A") && !refDesignRules.MatchString(tok)) {
		return nil
	}
	if d := idx.bold[tok]; d != nil {
		return d
	}
	if fam == "M" {
		if d := idx.parentMilestone(tok); d != nil {
			return d
		}
	}
	return nil
}

// parentMilestone maps a sub-token such as a milestone letter or decimal
// revision to the section that carries its base milestone number.
func (idx *refIndex) parentMilestone(tok string) *refDefinition {
	m := refMileNumRE.FindStringSubmatch(tok)
	if m == nil {
		return nil
	}
	prefix := "M" + m[1]
	for i := range idx.headings {
		text := stripStatus(idx.headings[i].text)
		if !strings.HasPrefix(text, prefix) {
			continue
		}
		rest := text[len(prefix):]
		if rest == "" || rest[0] < '0' || rest[0] > '9' {
			return &refDefinition{
				file: idx.headings[i].file,
				line: idx.headings[i].line,
				text: idx.headings[i].text,
				slug: idx.headings[i].slug,
			}
		}
	}
	return nil
}

// render writes the document. Every ordering is explicit so two runs on the
// same tree produce identical bytes.
func (idx *refIndex) render() string {
	defs := map[string]*refDefinition{}
	for tok := range idx.tokens {
		defs[tok] = idx.resolve(tok)
	}

	var b strings.Builder
	b.WriteString("<!-- generated — run `go run ./cmd/belay refs` to regenerate. Do not edit by hand. -->\n\n")
	b.WriteString("# Citation references\n\n")
	b.WriteString("This file is generated. It indexes every rule, milestone, and design-arc\n")
	b.WriteString("citation found in Go comment text and `docs/*.md`, so that a token in a\n")
	b.WriteString("comment resolves to a location a reader can open. It is not a\n")
	b.WriteString("specification, and it is never hand-edited: change the source and run\n")
	b.WriteString("`go run ./cmd/belay refs`.\n\n")

	totalOccurrences := 0
	inRepo := 0
	for tok, rec := range idx.tokens {
		totalOccurrences += rec.occurrences
		if defs[tok] != nil {
			inRepo++
		}
	}
	byFamily := idx.tokensByFamily()
	fmt.Fprintf(&b, "- Distinct citation tokens: **%d**\n", len(idx.tokens))
	fmt.Fprintf(&b, "- Citations: **%d** occurrences (Go comments and docs)\n", totalOccurrences)
	fmt.Fprintf(&b, "- Resolved in-repo: **%d** tokens\n", inRepo)
	fmt.Fprintf(&b, "- Defined outside the repository by design: **%d** tokens\n\n", len(idx.tokens)-inRepo)

	b.WriteString("## Summary by family\n\n")
	b.WriteString("| Family | Tokens | Citations | In-repo |\n")
	b.WriteString("| --- | ---: | ---: | ---: |\n")
	for _, f := range refFamilies {
		toks := byFamily[f.key]
		if len(toks) == 0 {
			continue
		}
		occ, resolved := 0, 0
		for _, tok := range toks {
			occ += idx.tokens[tok].occurrences
			if defs[tok] != nil {
				resolved++
			}
		}
		fmt.Fprintf(&b, "| %s | %d | %d | %d |\n", f.label, len(toks), occ, resolved)
	}
	fmt.Fprintf(&b, "| **Total** | **%d** | **%d** | **%d** |\n\n", len(idx.tokens), totalOccurrences, inRepo)

	b.WriteString("## Index\n\n")
	b.WriteString("Citations are grouped by family and sorted naturally. A line range is\n")
	b.WriteString("collapsed only when the cited lines are consecutive.\n\n")
	for _, f := range refFamilies {
		toks := byFamily[f.key]
		if len(toks) == 0 {
			continue
		}
		fmt.Fprintf(&b, "### %s\n\n", f.label)
		for _, tok := range toks {
			fmt.Fprintf(&b, "#### `%s`\n\n", tok)
			if d := defs[tok]; d != nil {
				fmt.Fprintf(&b, "In-repo: %s\n\n", renderDefinition(d))
			} else {
				b.WriteString("In-repo: none; defined outside the repository by design (see below).\n\n")
			}
			b.WriteString("Cited at:\n\n")
			for _, file := range refSortedKeys(idx.tokens[tok].locations) {
				fmt.Fprintf(&b, "- `%s`: %s\n", file, compressLines(idx.tokens[tok].locations[file]))
			}
			b.WriteString("\n")
		}
	}

	b.WriteString("## Defined outside the repository by design\n\n")
	b.WriteString("These tokens cite material in the private design record — the distilled\n")
	b.WriteString("rules, pass and session findings, and design decisions — and have no\n")
	b.WriteString("in-repository definition by design. They are listed here so a reader knows\n")
	b.WriteString("the reference is intentional rather than dangling. No private path is\n")
	b.WriteString("reproduced in this file.\n\n")
	wroteOutside := false
	for _, f := range refFamilies {
		var outside []string
		for _, tok := range byFamily[f.key] {
			if defs[tok] == nil {
				outside = append(outside, tok)
			}
		}
		if len(outside) == 0 {
			continue
		}
		wroteOutside = true
		fmt.Fprintf(&b, "- **%s:** %s\n", f.label, joinBackticked(outside))
	}
	if !wroteOutside {
		b.WriteString("Every citation token resolves to an in-repository section.\n")
	}
	b.WriteString("\n")
	return b.String()
}

// tokensByFamily groups token names by family, sorted naturally within each.
func (idx *refIndex) tokensByFamily() map[string][]string {
	out := map[string][]string{}
	for tok := range idx.tokens {
		fam := familyKey(tok)
		out[fam] = append(out[fam], tok)
	}
	for fam := range out {
		sort.Slice(out[fam], func(i, j int) bool {
			return lessToken(out[fam][i], out[fam][j])
		})
	}
	return out
}

// scanCitationText finds citation tokens in text. startLine is the line number
// of text's first byte; block comments and multi-line values therefore report
// accurate locations.
func scanCitationText(text string, startLine int, emit func(token string, line int)) {
	for i := 0; i < len(text); {
		if !isASCIIAlnum(text[i]) || !leftBoundaryOK(text, i) {
			i++
			continue
		}
		_, tok, end, ok := matchFamily(text, i)
		if !ok {
			i++
			continue
		}
		line := startLine + strings.Count(text[:i], "\n")
		emit(tok, line)
		i = end
	}
}

// scanTokenPosition is a token and its byte offset within a short span.
type scanTokenPosition struct {
	tok   string
	start int
}

// scanTokenPositions returns the tokens inside a short span with offsets, used
// to decide whether a bold span introduces a token near its start.
func scanTokenPositions(text string) []scanTokenPosition {
	var out []scanTokenPosition
	for i := 0; i < len(text); {
		if !isASCIIAlnum(text[i]) || !leftBoundaryOK(text, i) {
			i++
			continue
		}
		_, tok, end, ok := matchFamily(text, i)
		if !ok {
			i++
			continue
		}
		out = append(out, scanTokenPosition{tok: tok, start: i})
		i = end
	}
	return out
}

// matchFamily returns the first family whose pattern matches at i.
func matchFamily(text string, i int) (refFamily, string, int, bool) {
	for _, f := range refFamilies {
		loc := f.re.FindStringIndex(text[i:])
		if loc == nil || loc[0] != 0 {
			continue
		}
		end := i + loc[1]
		if !rightBoundaryOK(text, end) {
			continue
		}
		return f, text[i:end], end, true
	}
	return refFamily{}, "", i, false
}

// leftBoundaryOK rejects a token that is the tail of a longer hyphenated or
// identifier-like word, so that a prefix inside another token does not become
// a citation in its own right.
func leftBoundaryOK(text string, i int) bool {
	if i == 0 {
		return true
	}
	c := text[i-1]
	return !isASCIIAlnum(c) && c != '_' && c != '-'
}

// rightBoundaryOK allows a letter suffix (a pass or sub-finding identifier)
// but not a longer number or an identifier continuation.
func rightBoundaryOK(text string, end int) bool {
	if end >= len(text) {
		return true
	}
	c := text[end]
	return c != '_' && !(c >= '0' && c <= '9')
}

func isASCIIAlnum(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')
}

// familyKey returns the family whose pattern matches tok exactly.
func familyKey(tok string) string {
	for _, f := range refFamilies {
		if f.re.FindString(tok) == tok {
			return f.key
		}
	}
	return ""
}

// headingStartsWith reports whether text names tok at its start. A digit after
// the match is rejected so that a base milestone does not claim a longer one;
// a letter is allowed so that a parent milestone can hold a lettered child.
func headingStartsWith(text, tok string) bool {
	text = stripStatus(text)
	if !strings.HasPrefix(text, tok) {
		return false
	}
	rest := text[len(tok):]
	return rest == "" || !(rest[0] >= '0' && rest[0] <= '9')
}

// stripStatus removes the optional "Status:" prefix used by some sections.
func stripStatus(text string) string {
	return strings.TrimSpace(strings.TrimPrefix(text, "Status:"))
}

// containsToken reports a whole-word occurrence of tok in text.
func containsToken(text, tok string) bool {
	for i := 0; i+len(tok) <= len(text); i++ {
		if text[i:i+len(tok)] != tok {
			continue
		}
		if i > 0 && (isASCIIAlnum(text[i-1]) || text[i-1] == '_') {
			continue
		}
		end := i + len(tok)
		if end < len(text) && (isASCIIAlnum(text[end]) || text[end] == '_') {
			continue
		}
		return true
	}
	return false
}

// headingSlug reproduces GitHub's ATX heading anchor: lower-case, drop
// punctuation other than hyphens and underscores, and turn spaces into
// hyphens. Duplicate handling is applied by the caller.
func headingSlug(text string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(text) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '-', r == '_', r == ' ':
			b.WriteRune(r)
		}
	}
	return strings.ReplaceAll(strings.TrimSpace(b.String()), " ", "-")
}

// renderDefinition renders the link shown for an in-repo location.
func renderDefinition(d *refDefinition) string {
	text := strings.ReplaceAll(d.text, "`", "")
	// The href is relative to docs/ (where this generated file lives), not to
	// the repository root: a root-relative `docs/X.md` href resolves to
	// `docs/docs/X.md` under GitHub rendering from inside docs/. The display
	// text keeps the repo-root path so a citation stays greppable from anywhere.
	return fmt.Sprintf("[%s § %s](%s#%s)", d.file, text, filepath.Base(d.file), d.slug)
}

// refSortedKeys returns the keys of a map in sorted order.
func refSortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// compressLines renders sorted line numbers, collapsing runs of three or more.
func compressLines(set map[int]struct{}) string {
	lines := make([]int, 0, len(set))
	for ln := range set {
		lines = append(lines, ln)
	}
	sort.Ints(lines)
	var parts []string
	for i := 0; i < len(lines); {
		j := i
		for j+1 < len(lines) && lines[j+1] == lines[j]+1 {
			j++
		}
		if j-i >= 2 {
			parts = append(parts, strconv.Itoa(lines[i])+"-"+strconv.Itoa(lines[j]))
		} else {
			for k := i; k <= j; k++ {
				parts = append(parts, strconv.Itoa(lines[k]))
			}
		}
		i = j + 1
	}
	return strings.Join(parts, ", ")
}

// joinBackticked renders tokens as a comma-separated code list.
func joinBackticked(toks []string) string {
	parts := make([]string, len(toks))
	for i, tok := range toks {
		parts[i] = "`" + tok + "`"
	}
	return strings.Join(parts, ", ")
}

// lessToken orders tokens by family, then naturally by their leading number,
// then by the remaining suffix.
func lessToken(a, b string) bool {
	fa, na, sa := tokenSortKey(a)
	fb, nb, sb := tokenSortKey(b)
	if fa != fb {
		return fa < fb
	}
	if na != nb {
		return na < nb
	}
	if sa != sb {
		return sa < sb
	}
	return a < b
}

// tokenSortKey splits a token into family rank, leading number, and suffix.
func tokenSortKey(tok string) (int, int, string) {
	rank := 0
	for i, f := range refFamilies {
		if f.key == familyKey(tok) {
			rank = i
			break
		}
	}
	idx := strings.IndexFunc(tok, func(r rune) bool { return r >= '0' && r <= '9' })
	if idx < 0 {
		return rank, 0, tok
	}
	j := idx
	for j < len(tok) && tok[j] >= '0' && tok[j] <= '9' {
		j++
	}
	n, _ := strconv.Atoi(tok[idx:j])
	return rank, n, tok[j:]
}
