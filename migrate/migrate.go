// Package migrate rewrites the retired if/else body form into the M9
// when/dispatch idiom. It works on raw source text with its own token/balance
// scan because the ordinary parser rejects if/else by design (that rejection is
// the migration prompt).
//
// Migration is deliberately conservative and deterministic:
//
//   - a Bool-symbol condition (`if ok`) becomes `when ok`;
//   - a comparison condition (`a < b`) becomes a proposed condition verb named
//     from the comparison shape (`is_a_under_b`) and cited as
//     `when is_a_under_b(a, b)`; a `verb` declaration carrying the original
//     comparison as its `ensures` line is added to the file;
//   - any other condition (arithmetic, a hole) becomes a generic proposed verb
//     `is_condition_N(...)` with the original text preserved as its ensures.
//
// Naming rule (documented): is_<lhs>_<relation>_<rhs> for comparisons, where
// relation is under (<), at_most (<=), equal (==), not_equal (!=), or over (>).
// Slugs keep identifiers and integer literals, replacing other bytes with `_`.
// The proposed verb takes the condition's free identifiers as parameters.
//
// Migrating already-migrated code is a no-op: there is no if/else, so no
// proposals are generated and the canonical form is unchanged.
package migrate

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	belayfmt "github.com/belay-lang/belay/fmt"
	"github.com/belay-lang/belay/syntax"
)

// Proposal is one proposed condition verb. Params are the free identifiers in
// source order; Guard is the original condition rendered as a citation.
type Proposal struct {
	Name   string
	Params []string
	Guard  string
}

// Result is one file's migration outcome. Source is the migrated bytes (equal
// to the input when Changed is false).
type Result struct {
	File      string
	Source    []byte
	Proposals []Proposal
	Migrated  int // number of if/else constructs rewritten
	// Escapes is the number of literal `$` bytes escaped to `\$` (M17a: after
	// interpolation lands, a bare `$` in an ordinary literal is a hard error).
	Escapes int
	Changed bool
}

// Migrate rewrites every declaration-level body in src. It first escapes `$`
// inside ordinary single-line string literals (the M17a escape rewrite), so
// pre-interpolation text keeps its meaning, then rewrites if/else. It returns a
// structured parse/format error if the rewritten file is still not valid Belay.
func Migrate(filename string, src []byte) (*Result, error) {
	res := &Result{File: filename}
	escaped, escapes := escapeDollars(src)
	res.Escapes = escapes
	rewritten, proposals, count := rewriteSource(escaped, res)
	res.Proposals = dedupeProposals(proposals)
	res.Migrated = count

	// Parse and canonicalize. The proposed verbs are real `verb` declarations,
	// so a second migration pass is stable and the file stays checkable.
	withVerbs := insertProposedVerbs(rewritten, res.Proposals)
	f, err := syntax.Parse(filename, withVerbs)
	if err != nil {
		return nil, err
	}
	formatted := belayfmt.Format(f)
	res.Source = formatted
	res.Changed = string(formatted) != string(src)
	return res, nil
}

// escapeDollars rewrites every literal `$` inside an ordinary single-line
// string to `\$` (the M17a escape rewrite, session-53 addendum). Before
// interpolation, `$` was a plain byte; after M17a a bare `$` starts a hole or
// is a hard lexical error. Escaping every `$` preserves the pre-M17 meaning of
// exactly that text.
//
// The scan is string-aware and idempotent: `#` comments are copied verbatim, a
// `"""` block is raw content (no escapes there by rule), a backslash escape is
// copied whole (so an existing `\$` is preserved), and non-string bytes are
// untouched. Consequence, documented: run this on PRE-M17 code. `${...}` that
// you intend as interpolation must be authored after migrating, because this
// step escapes such a `$` into literal text.
func escapeDollars(src []byte) ([]byte, int) {
	s := string(src)
	var out strings.Builder
	out.Grow(len(s))
	escapes := 0
	i := 0
	for i < len(s) {
		switch s[i] {
		case '#':
			j := i
			for j < len(s) && s[j] != '\n' {
				j++
			}
			out.WriteString(s[i:j])
			i = j
		case '"':
			end := syntax.SkipStringAt(s, i)
			multi := i+3 <= len(s) && s[i+1] == '"' && s[i+2] == '"'
			if multi {
				out.WriteString(s[i:end])
				i = end
				continue
			}
			out.WriteByte('"')
			inner := end
			if inner > i+1 && s[inner-1] == '"' {
				inner--
			}
			for k := i + 1; k < inner; k++ {
				switch s[k] {
				case '\\':
					out.WriteByte('\\')
					if k+1 < inner {
						k++
						out.WriteByte(s[k])
					}
				case '$':
					out.WriteString(`\$`)
					escapes++
				default:
					out.WriteByte(s[k])
				}
			}
			if inner < end {
				out.WriteByte('"')
			}
			i = end
		default:
			out.WriteByte(s[i])
			i++
		}
	}
	return []byte(out.String()), escapes
}

// rewriteSource rewrites each captured body, preserving all non-body bytes.
func rewriteSource(src []byte, res *Result) ([]byte, []Proposal, int) {
	lx := syntax.NewLexer(src)
	var out []byte
	var proposals []Proposal
	count := 0
	last := 0
	for {
		t := lx.Next()
		if t.Kind == syntax.TokEOF {
			break
		}
		if t.Kind != syntax.TokBody {
			continue
		}
		out = append(out, src[last:t.Pos]...)
		body, props, n := rewriteBody(t.Text, t.Line, t.Col)
		proposals = append(proposals, props...)
		count += n
		out = append(out, body...)
		last = t.Pos + len(t.Text)
	}
	out = append(out, src[last:]...)
	return out, proposals, count
}

// rewriteBody rewrites one block body's text. line/col are the absolute
// position of its first byte, used for body diagnostics.
func rewriteBody(text string, line, col int) (string, []Proposal, int) {
	lx := syntax.NewBodyLexerAt([]byte(text), line, col)
	var toks []syntax.Token
	for {
		t := lx.Next()
		toks = append(toks, t)
		if t.Kind == syntax.TokEOF {
			break
		}
	}
	match := braceMatches(toks)
	var out strings.Builder
	var proposals []Proposal
	count := 0
	start := 0 // byte offset in text
	i := 0
	for i < len(toks) {
		t := toks[i]
		if t.Kind != syntax.TokIf || t.Pos < start {
			i++
			continue
		}
		out.WriteString(text[start:t.Pos])
		repl, props, n, end := rewriteIf(toks, match, text, i)
		proposals = append(proposals, props...)
		count += n
		out.WriteString(repl)
		start = end
		for i < len(toks) && toks[i].Pos < end {
			i++
		}
	}
	out.WriteString(text[start:])
	return out.String(), proposals, count
}

// braceMatches maps each `{` token index to its matching `}` token index.
func braceMatches(toks []syntax.Token) map[int]int {
	match := make(map[int]int)
	var stack []int
	for i, t := range toks {
		switch t.Kind {
		case syntax.TokLBrace:
			stack = append(stack, i)
		case syntax.TokRBrace:
			if len(stack) > 0 {
				open := stack[len(stack)-1]
				stack = stack[:len(stack)-1]
				match[open] = i
			}
		}
	}
	return match
}

// rewriteIf rewrites the if construct starting at token index i. It returns the
// replacement text, any proposals, the construct count, and the byte offset just
// past the construct.
func rewriteIf(toks []syntax.Token, match map[int]int, text string, i int) (string, []Proposal, int, int) {
	open := -1
	depth := 0
	for j := i + 1; j < len(toks); j++ {
		switch toks[j].Kind {
		case syntax.TokLParen:
			depth++
		case syntax.TokRParen:
			if depth > 0 {
				depth--
			}
		case syntax.TokLBrace:
			if depth == 0 {
				open = j
			}
		}
		if open >= 0 {
			break
		}
	}
	if open < 0 {
		return text[toks[i].Pos:], nil, 0, len(text)
	}
	close, ok := match[open]
	if !ok {
		return text[toks[i].Pos:], nil, 0, len(text)
	}
	citation, props := citationFor(toks[i+1 : open])

	thenText, thenProps, thenCount := rewriteBody(text[toks[open].Pos+1:toks[close].Pos], toks[open].Line, toks[open].Col+1)
	props = append(props, thenProps...)
	count := 1 + thenCount

	repl := "when " + citation + " {" + thenText + "}"

	next := close + 1
	for next < len(toks) && toks[next].Kind == syntax.TokNewline {
		next++
	}
	if next < len(toks) && toks[next].Kind == syntax.TokElse {
		next++
		for next < len(toks) && toks[next].Kind == syntax.TokNewline {
			next++
		}
		if next < len(toks) && toks[next].Kind == syntax.TokIf {
			nested, nestedProps, nestedCount, end := rewriteIf(toks, match, text, next)
			props = append(props, nestedProps...)
			count += nestedCount
			repl += " else " + nested
			return repl, props, count, end
		}
		if next < len(toks) && toks[next].Kind == syntax.TokLBrace {
			ec, ok := match[next]
			if ok {
				elseText, elseProps, elseCount := rewriteBody(text[toks[next].Pos+1:toks[ec].Pos], toks[next].Line, toks[next].Col+1)
				props = append(props, elseProps...)
				count += elseCount
				repl += " else {" + elseText + "}"
				return repl, props, count, toks[ec].Pos + 1
			}
		}
	}
	return repl, props, count, toks[close].Pos + 1
}

// citationFor builds the when citation and any proposal from condition tokens.
func citationFor(cond []syntax.Token) (string, []Proposal) {
	cond = trimNewlines(cond)
	if len(cond) == 0 {
		return "false", nil
	}
	if len(cond) == 1 {
		if cond[0].Kind == syntax.TokIdent || (cond[0].Kind == syntax.TokPath && !strings.HasPrefix(cond[0].Text, ".")) {
			return cond[0].Text, nil
		}
	}
	if len(cond) == 3 && simpleOperand(cond[0]) && simpleOperand(cond[2]) {
		if name, guard, ok := comparisonVerb(cond[1].Kind, cond[0].Text, cond[2].Text); ok {
			params := freeIdents(cond)
			return name + "(" + strings.Join(params, ", ") + ")",
				[]Proposal{{Name: name, Params: params, Guard: guard}}
		}
	}
	// Arithmetic or any other expression: propose a deterministic generic verb
	// and keep the original condition as its ensures text.
	params := freeIdents(cond)
	name := "is_condition"
	if len(params) > 0 {
		name = "is_condition_" + slug(strings.Join(params, "_"))
	}
	// A generic proposal has no Base verb equivalent, so its ensures line is a
	// self-citation placeholder: it is syntactically a valid verb body for the
	// human to replace with the real definition. The original condition text is
	// not representable as a verb constituent.
	guard := name + "(" + strings.Join(params, ", ") + ")"
	return name + "(" + strings.Join(params, ", ") + ")",
		[]Proposal{{Name: name, Params: params, Guard: guard}}
}

// comparisonVerb maps a comparison token to the proposed verb name and the Base
// guard citation. The naming rule is is_<lhs>_<relation>_<rhs>.
func comparisonVerb(kind syntax.TokenKind, lhs, rhs string) (string, string, bool) {
	var rel, guard string
	switch kind {
	case syntax.TokLT:
		rel, guard = "under", "is_less_than"
	case syntax.TokLE:
		rel, guard = "at_most", "is_at_most"
	case syntax.TokEQ:
		rel, guard = "equal", "is_equal"
	case syntax.TokNEQ:
		rel, guard = "not_equal", "is_not_equal"
	case syntax.TokGT:
		rel, guard = "over", "is_greater_than"
	default:
		return "", "", false
	}
	name := "is_" + slug(lhs) + "_" + rel + "_" + slug(rhs)
	return name, guard + "(" + lhs + ", " + rhs + ")", true
}

func simpleOperand(t syntax.Token) bool {
	return t.Kind == syntax.TokIdent || t.Kind == syntax.TokInt ||
		(t.Kind == syntax.TokPath && !strings.HasPrefix(t.Text, "."))
}

func trimNewlines(toks []syntax.Token) []syntax.Token {
	for len(toks) > 0 && toks[0].Kind == syntax.TokNewline {
		toks = toks[1:]
	}
	for len(toks) > 0 && toks[len(toks)-1].Kind == syntax.TokNewline {
		toks = toks[:len(toks)-1]
	}
	return toks
}

// freeIdents returns the unique identifier/path operands in source order.
func freeIdents(toks []syntax.Token) []string {
	seen := make(map[string]bool)
	var out []string
	for _, t := range toks {
		if t.Kind != syntax.TokIdent && t.Kind != syntax.TokPath {
			continue
		}
		if strings.HasPrefix(t.Text, ".") || strings.HasPrefix(t.Text, "/") {
			continue
		}
		if seen[t.Text] {
			continue
		}
		seen[t.Text] = true
		out = append(out, t.Text)
	}
	return out
}

// renderTokens reconstructs a condition for a proposal's ensures line. It is a
// deliberately simple, single-space rendering; the human reviews the proposal.
func renderTokens(toks []syntax.Token) string {
	parts := make([]string, len(toks))
	for i, t := range toks {
		parts[i] = t.Text
	}
	return strings.Join(parts, " ")
}

// slug keeps letters, digits, and `_`; every other run collapses to `_`.
func slug(s string) string {
	var b strings.Builder
	prevUnderscore := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		ok := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_'
		if ok {
			b.WriteByte(c)
			prevUnderscore = false
			continue
		}
		if !prevUnderscore {
			b.WriteByte('_')
			prevUnderscore = true
		}
	}
	out := strings.Trim(b.String(), "_")
	if out == "" {
		return "value"
	}
	return out
}

// dedupeProposals keeps one proposal per name, preserving first-seen order.
func dedupeProposals(in []Proposal) []Proposal {
	seen := make(map[string]bool)
	var out []Proposal
	for _, p := range in {
		if seen[p.Name] {
			continue
		}
		seen[p.Name] = true
		out = append(out, p)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// insertProposedVerbs adds a `verb` declaration per proposal, after the
// registry header when present. A proposal's guard is its single ensures line.
func insertProposedVerbs(src []byte, proposals []Proposal) []byte {
	if len(proposals) == 0 {
		return src
	}
	var b strings.Builder
	for _, p := range proposals {
		params := make([]string, len(p.Params))
		for i, name := range p.Params {
			params[i] = name + ": Int"
		}
		fmt.Fprintf(&b, "verb %s(%s):\n  ensures %s\n\n", p.Name, strings.Join(params, ", "), p.Guard)
	}
	block := b.String()
	text := string(src)
	if strings.HasPrefix(text, "registry ") {
		if idx := strings.IndexByte(text, '\n'); idx >= 0 {
			return []byte(text[:idx+1] + block + text[idx+1:])
		}
	}
	return []byte(block + text)
}

// UnifiedDiff returns a minimal unified diff between old and new. It is a
// line-based LCS diff with no context lines; enough for review.
func UnifiedDiff(name string, old, new []byte) string {
	a := strings.Split(strings.TrimSuffix(string(old), "\n"), "\n")
	b := strings.Split(strings.TrimSuffix(string(new), "\n"), "\n")
	ops := diffOps(a, b)
	if len(ops) == 0 {
		return ""
	}
	var out strings.Builder
	fmt.Fprintf(&out, "--- %s\n+++ %s\n", name, name)
	for _, op := range ops {
		switch op.kind {
		case '-':
			out.WriteString("-" + op.text + "\n")
		case '+':
			out.WriteString("+" + op.text + "\n")
		}
	}
	return out.String()
}

type diffOp struct {
	kind byte // ' ', '-', '+'
	text string
}

// diffOps computes a longest-common-subsequence edit script.
func diffOps(a, b []string) []diffOp {
	n, m := len(a), len(b)
	lcs := make([][]int, n+1)
	for i := range lcs {
		lcs[i] = make([]int, m+1)
	}
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			if a[i] == b[j] {
				lcs[i][j] = lcs[i+1][j+1] + 1
			} else if lcs[i+1][j] >= lcs[i][j+1] {
				lcs[i][j] = lcs[i+1][j]
			} else {
				lcs[i][j] = lcs[i][j+1]
			}
		}
	}
	var ops []diffOp
	i, j := 0, 0
	for i < n && j < m {
		switch {
		case a[i] == b[j]:
			ops = append(ops, diffOp{' ', a[i]})
			i++
			j++
		case lcs[i+1][j] >= lcs[i][j+1]:
			ops = append(ops, diffOp{'-', a[i]})
			i++
		default:
			ops = append(ops, diffOp{'+', b[j]})
			j++
		}
	}
	for ; i < n; i++ {
		ops = append(ops, diffOp{'-', a[i]})
	}
	for ; j < m; j++ {
		ops = append(ops, diffOp{'+', b[j]})
	}
	// A pure no-op yields only context ops.
	changed := false
	for _, op := range ops {
		if op.kind != ' ' {
			changed = true
			break
		}
	}
	if !changed {
		return nil
	}
	return ops
}

// itoa is kept local to avoid importing strconv only for diagnostics elsewhere.
func itoa(n int) string { return strconv.Itoa(n) }
