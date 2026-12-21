package main

import (
	"bytes"
	"fmt"
	"html/template"
	"path"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
)

// sourceBlobBase is the source repository's blob URL base. Relative links in
// rendered docs markdown resolve against it, so links keep pointing at the
// source repository rather than at the generated site.
const sourceBlobBase = "https://github.com/dfgoodfellow2/belay-lang/blob/main/"

type tocItem struct {
	Level int
	ID    string
	Text  string
}

// renderMarkdown renders one repo docs/ markdown file via goldmark. It drops
// leading comments (provenance headers where present, generated-file notes on
// generated docs), omits the leading level-1 document title (the page
// template supplies its own h1), rewrites repo-relative links to the source
// repository, and returns the rendered HTML plus a heading TOC.
func renderMarkdown(src []byte) (template.HTML, []tocItem, error) {
	return renderMarkdownOpts(src, true)
}

// renderMarkdownOpts is renderMarkdown with a link-rewrite switch. Blog posts
// pass false: their relative links are authored blog-relative on purpose (the
// rendered page and the raw markdown both live at /blog/), and the docs
// rewrite would silently retarget them into the source repository's docs/ tree.
func renderMarkdownOpts(src []byte, rewriteLinks bool) (template.HTML, []tocItem, error) {
	src = stripProvenance(src)
	src = stripLeadingComments(src)

	// Docs use angle brackets as metavariable syntax (Decimal<scale>,
	// DbScope<S>) outside code spans; escape any raw inline HTML so it renders
	// as visible text rather than being interpreted as markup. Pipe tables are
	// enabled for the generated BUILTINS.md reference (goldmark's Table
	// extension).
	md := goldmark.New(
		goldmark.WithExtensions(extension.Table),
		goldmark.WithParserOptions(parser.WithAutoHeadingID()),
	)
	doc := md.Parser().Parse(text.NewReader(src))

	if first := doc.FirstChild(); first != nil {
		if h, ok := first.(*ast.Heading); ok && h.Level == 1 {
			doc.RemoveChild(doc, h)
		}
	}

	if err := escapeRawInlineHTML(doc, src); err != nil {
		return "", nil, err
	}

	var toc []tocItem
	if err := ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch node := n.(type) {
		case *ast.Link:
			if rewriteLinks {
				node.Destination = []byte(rewriteDocLink(string(node.Destination)))
			}
		case *ast.Heading:
			if node.Level < 2 || node.Level > 3 {
				return ast.WalkContinue, nil
			}
			id := headingID(node)
			if id == "" {
				return ast.WalkContinue, nil
			}
			toc = append(toc, tocItem{
				Level: node.Level,
				ID:    id,
				Text:  string(node.Text(src)),
			})
		}
		return ast.WalkContinue, nil
	}); err != nil {
		return "", nil, fmt.Errorf("walk markdown: %w", err)
	}

	var buf bytes.Buffer
	if err := md.Renderer().Render(&buf, src, doc); err != nil {
		return "", nil, fmt.Errorf("render markdown: %w", err)
	}
	return template.HTML(buf.String()), toc, nil
}

// escapeRawInlineHTML replaces raw inline HTML nodes with plain string nodes,
// which goldmark escapes on render. Snapshots are prose and code, not HTML, so
// this keeps angle-bracket metavariables visible.
func escapeRawInlineHTML(doc ast.Node, src []byte) error {
	var raw []*ast.RawHTML
	if err := ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if entering {
			if r, ok := n.(*ast.RawHTML); ok {
				raw = append(raw, r)
			}
		}
		return ast.WalkContinue, nil
	}); err != nil {
		return fmt.Errorf("walk raw HTML: %w", err)
	}
	for _, r := range raw {
		parent := r.Parent()
		if parent == nil {
			continue
		}
		parent.ReplaceChild(parent, r, ast.NewString(r.Text(src)))
	}
	return nil
}

// stripProvenance removes a leading provenance HTML comment so it is not
// rendered as page content. The raw file keeps it.
func stripProvenance(src []byte) []byte {
	s := strings.TrimLeft(string(src), "\n")
	if strings.HasPrefix(s, "<!--") {
		if end := strings.Index(s, "-->"); end >= 0 && strings.Contains(s[:end], "provenance") {
			return []byte(strings.TrimLeft(s[end+3:], "\n"))
		}
	}
	return src
}

// stripLeadingComments removes leading HTML comment lines from a doc before
// rendering. The raw file keeps them (a provenance header where present, or a
// generated-file note such as BUILTINS.md's and DIAGNOSTICS.md's); the page
// templates carry the visible provenance/generated copy. Without this,
// goldmark's HTML-block fallback renders a literal "raw HTML omitted"
// placeholder into the page body.
func stripLeadingComments(src []byte) []byte {
	s := strings.TrimLeft(string(src), "\n")
	for strings.HasPrefix(s, "<!--") {
		end := strings.Index(s, "-->")
		if end < 0 {
			break
		}
		s = strings.TrimLeft(s[end+3:], "\n")
	}
	return []byte(s)
}

// rewriteDocLink resolves a repo-relative markdown link against its source
// file in the belay repository (all rendered docs live under docs/). Some docs
// write repo-root-relative links such as docs/GRAMMAR.md; those are kept as
// written. Anchors and absolute links pass through unchanged.
func rewriteDocLink(dest string) string {
	if dest == "" || strings.HasPrefix(dest, "#") ||
		strings.HasPrefix(dest, "http://") ||
		strings.HasPrefix(dest, "https://") ||
		strings.HasPrefix(dest, "mailto:") {
		return dest
	}
	page, frag, hasFrag := strings.Cut(dest, "#")
	page = strings.TrimPrefix(page, "./")
	var repoPath string
	if strings.HasPrefix(page, "docs/") {
		repoPath = page
	} else {
		repoPath = path.Join("docs", page)
	}
	out := sourceBlobBase + path.Clean(repoPath)
	if hasFrag {
		out += "#" + frag
	}
	return out
}

// markdownHeadingID returns the anchor goldmark auto-assigns to a single
// heading line. Templates use it so pillar headings emitted outside the
// markdown renderer still carry the same stable IDs the TOC links to.
func markdownHeadingID(line string) string {
	md := goldmark.New(goldmark.WithParserOptions(parser.WithAutoHeadingID()))
	doc := md.Parser().Parse(text.NewReader([]byte(line)))
	var id string
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		if h, ok := n.(*ast.Heading); ok {
			id = headingID(h)
		}
		return ast.WalkContinue, nil
	})
	return id
}

func headingID(n ast.Node) string {
	v, ok := n.AttributeString("id")
	if !ok {
		return ""
	}
	switch id := v.(type) {
	case []byte:
		return string(id)
	case string:
		return id
	default:
		return fmt.Sprint(id)
	}
}
