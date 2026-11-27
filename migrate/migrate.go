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
//     `is_condition_N(...)` with a REVIEW placeholder ensures line. The
//     placeholder does not cite the proposed verb: the contract DAG forbids
//     self-citation, so the stub is `ensures is_equal(0, 0)` plus a
//     `# REVIEW: migrate proposed this verb — verify the claim` comment.
//
// Naming rule (documented): is_<lhs>_<relation>_<rhs> for comparisons, where
// relation is under (<), at_most (<=), equal (==), not_equal (!=), or over (>).
// Slugs keep identifiers and integer literals, replacing other bytes with `_`.
// The proposed verb takes the condition's free identifiers as parameters; a
// dotted operand (`r.balance`) becomes the parameter `r_balance` while the call
// site still passes the path.
//
// Migrating already-migrated code is a no-op: there is no if/else, so no
// proposals are generated and the input bytes are returned unchanged (including
// its top-level comments).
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
	// ParamTypes is parallel to Params: the declared parameter types inferred
	// from the operands (M26: never hard-code Int). Empty entries default to
	// "Int" for legacy Int-shaped comparisons.
	ParamTypes []string
	Guard      string
	// Placeholder marks a generic proposal whose Guard is a REVIEW stub rather
	// than the original condition. The stub never cites the proposed verb: the
	// contract DAG forbids self-citation, so the verb is admitted and a human
	// replaces the claim.
	Placeholder bool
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

// Migrate rewrites every declaration-level body in src. It escapes only those
// `$` bytes that cannot start M17 interpolation, then rewrites if/else. A file
// with no if/else and nothing to escape is returned unchanged (so comments and
// authored formatting survive). It returns a structured parse error if the
// rewritten file is not valid Belay.
func Migrate(filename string, src []byte) (*Result, error) {
	res := &Result{File: filename}
	escaped, escapes := escapeDollars(src)
	res.Escapes = escapes
	rewritten, proposals, count := rewriteSource(escaped)
	res.Proposals = dedupeProposals(proposals)
	res.Migrated = count

	// Nothing to rewrite: return the input byte-for-byte. This is what makes
	// migration a true no-op on already-migrated code, including its top-level
	// comments (which the canonical formatter drops by design).
	if count == 0 && escapes == 0 {
		res.Source = src
		res.Changed = false
		return res, nil
	}

	// Canonicalize the rewritten bodies WITHOUT the proposed verbs, then splice
	// the verb block in afterwards. That keeps the block's REVIEW comment (the
	// formatter has no top-level comment model) and its position after any
	// module/use header.
	f, err := syntax.Parse(filename, rewritten)
	if err != nil {
		return nil, err
	}
	formatted := belayfmt.Format(f)
	withVerbs := insertProposedVerbs(formatted, res.Proposals)
	// The formatter drops comments outside bodies; restore the leading comment
	// block so a migrated file keeps its provenance note.
	if lead := leadingComments(src); len(lead) > 0 {
		withVerbs = append(append([]byte(nil), lead...), withVerbs...)
	}
	res.Source = withVerbs
	res.Changed = string(withVerbs) != string(src)
	return res, nil
}

// leadingComments returns the file's leading blank/comment lines (the comment
// header). The canonical formatter has no top-level comment model, so migration
// restores this prefix verbatim after formatting.
func leadingComments(src []byte) []byte {
	s := string(src)
	pos := 0
	for pos < len(s) {
		next := strings.IndexByte(s[pos:], '\n')
		var line string
		if next < 0 {
			line = s[pos:]
			next = len(s) - pos
		} else {
			line = s[pos : pos+next]
		}
		trim := strings.TrimSpace(line)
		if trim != "" && !strings.HasPrefix(trim, "#") {
			return []byte(s[:pos])
		}
		if next >= len(s)-pos {
			pos = len(s)
			break
		}
		pos += next + 1
	}
	return []byte(s[:pos])
}

// escapeDollars rewrites a literal `$` inside an ordinary single-line string to
// `\$` (the M17a escape rewrite) ONLY when that `$` cannot start interpolation.
// A `$` followed by an identifier start or `{` is valid M17 interpolated text
// and is copied verbatim, so migrating post-M17 code is a no-op. Before
// interpolation, `$` was a plain byte; the bare forms (`$5`, `$ `, a trailing
// `$`) are rewritten so pre-M17 text keeps its meaning.
//
// The scan is string-aware and idempotent: `#` comments are copied verbatim, a
// `"""` block is raw content (no escapes there by rule), a backslash escape is
// copied whole (so an existing `\$` is preserved), and non-string bytes are
// untouched.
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
					if k+1 < inner && startsInterpolation(s[k+1]) {
						// `$name` / `${...}`: valid M17 interpolation.
						out.WriteByte('$')
						continue
					}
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

// startsInterpolation reports whether c can begin an M17 interpolation hole:
// `$name` or `${expr}`.
func startsInterpolation(c byte) bool {
	return c == '{' || c == '_' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}

// rewriteSource rewrites each captured body, preserving all non-body bytes.
func rewriteSource(src []byte) ([]byte, []Proposal, int) {
	sorts := declaredSorts(src)
	lx := syntax.NewLexer(src)
	var out []byte
	var proposals []Proposal
	count := 0
	last := 0
	namer := newNamer()
	for {
		t := lx.Next()
		if t.Kind == syntax.TokEOF {
			break
		}
		if t.Kind != syntax.TokBody {
			continue
		}
		out = append(out, src[last:t.Pos]...)
		body, props, n := rewriteBody(t.Text, t.Line, t.Col, namer, sorts)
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
func rewriteBody(text string, line, col int, namer *namer, sorts map[string]string) (string, []Proposal, int) {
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
		repl, props, n, end := rewriteIf(toks, match, text, i, namer, sorts)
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
func rewriteIf(toks []syntax.Token, match map[int]int, text string, i int, namer *namer, sorts map[string]string) (string, []Proposal, int, int) {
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
	citation, props := citationFor(toks[i+1:open], namer, sorts)

	thenText, thenProps, thenCount := rewriteBody(text[toks[open].Pos+1:toks[close].Pos], toks[open].Line, toks[open].Col+1, namer, sorts)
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
			nested, nestedProps, nestedCount, end := rewriteIf(toks, match, text, next, namer, sorts)
			props = append(props, nestedProps...)
			count += nestedCount
			repl += " else " + nested
			return repl, props, count, end
		}
		if next < len(toks) && toks[next].Kind == syntax.TokLBrace {
			ec, ok := match[next]
			if ok {
				elseText, elseProps, elseCount := rewriteBody(text[toks[next].Pos+1:toks[ec].Pos], toks[next].Line, toks[next].Col+1, namer, sorts)
				props = append(props, elseProps...)
				count += elseCount
				repl += " else {" + elseText + "}"
				return repl, props, count, toks[ec].Pos + 1
			}
		}
	}
	return repl, props, count, toks[close].Pos + 1
}

// operand is one free identifier/path in a condition. Param is the sanitized
// identifier a proposed verb can declare (`r.balance` -> `r_balance`); Expr is
// the original text used at the call site (`r.balance` keeps its path).
type operand struct {
	Param string
	Expr  string
}

// operandsFor returns the unique condition operands in source order. A dotted
// path is a legal call argument but not a legal parameter name, so the two
// spellings are carried separately.
func operandsFor(toks []syntax.Token) []operand {
	seenExpr := make(map[string]bool)
	usedParam := make(map[string]bool)
	var out []operand
	for _, t := range toks {
		var expr string
		switch {
		case t.Kind == syntax.TokIdent:
			expr = t.Text
		case t.Kind == syntax.TokPath && !strings.HasPrefix(t.Text, ".") && !strings.HasPrefix(t.Text, "/"):
			expr = t.Text
		default:
			continue
		}
		if seenExpr[expr] {
			continue
		}
		seenExpr[expr] = true
		base := slug(expr)
		param := base
		for n := 2; usedParam[param]; n++ {
			param = fmt.Sprintf("%s_%d", base, n)
		}
		usedParam[param] = true
		out = append(out, operand{Param: param, Expr: expr})
	}
	return out
}

func operandExprs(ops []operand) []string {
	out := make([]string, len(ops))
	for i, o := range ops {
		out[i] = o.Expr
	}
	return out
}

func operandParams(ops []operand) []string {
	out := make([]string, len(ops))
	for i, o := range ops {
		out[i] = o.Param
	}
	return out
}

// namer keeps proposed verb names unique when two distinct conditions would
// otherwise produce the same slug (for example `rec.b < c` and `rec_b < c`).
// It keys on (name, guard): the same name with an identical guard is one verb;
// the same name with a different guard gets a deterministic numeric suffix, so
// neither guard is silently dropped.
type namer struct {
	guardByName map[string]string
}

func newNamer() *namer {
	return &namer{guardByName: make(map[string]string)}
}

func (n *namer) unique(base, guard string) string {
	if g, ok := n.guardByName[base]; !ok {
		n.guardByName[base] = guard
		return base
	} else if g == guard {
		return base
	}
	for i := 2; ; i++ {
		cand := fmt.Sprintf("%s_%d", base, i)
		if g, ok := n.guardByName[cand]; !ok {
			n.guardByName[cand] = guard
			return cand
		} else if g == guard {
			return cand
		}
	}
}

// citationFor builds the when citation and any proposal from condition tokens.
//
// M26: a simple comparison over Int operands is cited with the executable Base
// verb (`when is_less_than(a, b)`), not the proposed composite. A project
// composite has no runtime definition, so citing one in a `when` is now a
// check-time error; the named proposal is still emitted as the documented
// record of what was migrated. A comparison whose operands are not Int (for
// example two Strings) has no executable Base comparison verb, so it becomes
// the generic REVIEW stub with honest parameter types — never an Int-typed
// verb guarding String operands (GLM #2).
func citationFor(cond []syntax.Token, namer *namer, sorts map[string]string) (string, []Proposal) {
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
		if base, baseName, ok := comparisonVerb(cond[1].Kind, cond[0].Text, cond[2].Text); ok {
			ops := operandsFor(cond)
			types := operandTypes(ops, sorts)
			// M30: the proposed verb's ensures cites the DECLARED parameter
			// spellings, so a dotted operand is `r_balance` there even though
			// the call site keeps `r.balance`. Before M30 the guard reused the
			// source path and cited an unbound `r`.
			guard := base + "(" + guardOperand(cond[0].Text, ops) + ", " + guardOperand(cond[2].Text, ops) + ")"
			if intComparison(cond, sorts) {
				name := namer.unique(baseName, guard)
				// The Base citation takes both original operands, including a
				// literal the proposal list intentionally omits as a parameter.
				return base + "(" + cond[0].Text + ", " + cond[2].Text + ")",
					[]Proposal{{Name: name, Params: operandParams(ops), ParamTypes: types, Guard: guard}}
			}
			return reviewStub(ops, types, namer)
		}
	}
	// Arithmetic or any other expression: propose a deterministic generic verb.
	// The original condition text is not representable as a verb constituent,
	// so the ensures line is a REVIEW placeholder. It deliberately does NOT
	// cite the proposed verb (the contract DAG forbids self-citation); a human
	// replaces it with the real definition.
	ops := operandsFor(cond)
	return reviewStub(ops, operandTypes(ops, sorts), namer)
}

// reviewStub builds the generic `is_condition_*` proposal and its citation. The
// stub is honest by construction: its guard is `is_equal(0, 0)`, it never
// cites itself, and its parameters carry the operand types. The migration gate
// reports the stub as unexecutable at check time, telling the human to supply a
// real Base verb or a law.
func reviewStub(ops []operand, types []string, namer *namer) (string, []Proposal) {
	params := operandParams(ops)
	baseName := "is_condition"
	if len(params) > 0 {
		baseName = "is_condition_" + slug(strings.Join(params, "_"))
	}
	guard := "is_equal(0, 0)"
	name := namer.unique(baseName, guard)
	return name + "(" + strings.Join(operandExprs(ops), ", ") + ")",
		[]Proposal{{Name: name, Params: params, ParamTypes: types, Guard: guard, Placeholder: true}}
}

// guardOperand rewrites one condition operand to the spelling the proposed verb
// declares: a free identifier/path becomes its sanitized parameter name, while a
// literal stays exactly as written. The guard must cite what the verb declares.
func guardOperand(expr string, ops []operand) string {
	for _, o := range ops {
		if o.Expr == expr {
			return o.Param
		}
	}
	return expr
}

// comparisonVerb maps a comparison token to the executable Base verb and the
// proposed verb name. The naming rule is is_<lhs>_<relation>_<rhs>; the guard is
// assembled by the caller from the sanitized parameter spellings.
func comparisonVerb(kind syntax.TokenKind, lhs, rhs string) (base, name string, ok bool) {
	var rel string
	switch kind {
	case syntax.TokLT:
		rel, base = "under", "is_less_than"
	case syntax.TokLE:
		rel, base = "at_most", "is_at_most"
	case syntax.TokEQ:
		rel, base = "equal", "is_equal"
	case syntax.TokNEQ:
		rel, base = "not_equal", "is_not_equal"
	// No TokGT case: `>` is not a body operator (M14a admits it only in field
	// claims), so the migrator never sees a `>` comparison. The old `over`
	// relation was dead and advertised a capability the language does not have.
	default:
		return "", "", false
	}
	name = "is_" + slug(lhs) + "_" + rel + "_" + slug(rhs)
	return base, name, true
}

// intComparison reports whether both operands of a simple comparison are
// Int-shaped: an integer literal, an identifier declared Int, or an operand
// whose declared type is unknown (dotted paths; legacy Int comparisons are the
// common case). A known non-Int operand (String, Bool, ...) makes the
// comparison non-Int, so migration must not emit an Int-typed verb.
func intComparison(cond []syntax.Token, sorts map[string]string) bool {
	return intOperand(cond[0], sorts) && intOperand(cond[2], sorts)
}

func intOperand(t syntax.Token, sorts map[string]string) bool {
	switch t.Kind {
	case syntax.TokInt:
		return true
	case syntax.TokString:
		return false
	case syntax.TokIdent:
		return sorts[t.Text] == "" || sorts[t.Text] == "Int"
	case syntax.TokPath:
		name := t.Text
		if i := strings.LastIndex(name, "."); i >= 0 {
			name = name[i+1:]
		}
		return sorts[name] == "" || sorts[name] == "Int"
	}
	return true
}

// operandTypes returns the declared type of each operand (default Int for an
// unknown or literal-only operand).
func operandTypes(ops []operand, sorts map[string]string) []string {
	out := make([]string, len(ops))
	for i, o := range ops {
		out[i] = operandType(o, sorts)
	}
	return out
}

func operandType(o operand, sorts map[string]string) string {
	name := o.Expr
	if i := strings.LastIndex(name, "."); i >= 0 {
		name = name[i+1:]
	}
	if s := sorts[o.Expr]; s != "" {
		return s
	}
	if s := sorts[name]; s != "" {
		return s
	}
	return "Int"
}

// declaredSorts scans the declaration-level source (outside bodies) for
// `name: Type` annotations and returns name -> type. It is a heuristic for
// migration only: parameter and field declarations are all it needs to tell an
// Int comparison from a String one.
func declaredSorts(src []byte) map[string]string {
	out := make(map[string]string)
	lx := syntax.NewLexer(src)
	var toks []syntax.Token
	for {
		t := lx.Next()
		if t.Kind == syntax.TokEOF {
			break
		}
		toks = append(toks, t)
	}
	for i := 0; i+2 < len(toks); i++ {
		if toks[i].Kind == syntax.TokIdent && toks[i+1].Kind == syntax.TokColon && toks[i+2].Kind == syntax.TokIdent {
			out[toks[i].Text] = toks[i+2].Text
		}
	}
	return out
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

// dedupeProposals keeps one proposal per (name, guard) pair, preserving
// first-seen order. Keying on the pair means two distinct guards sharing a slug
// are never silently collapsed; the namer upstream gives them distinct names.
func dedupeProposals(in []Proposal) []Proposal {
	seen := make(map[string]bool)
	var out []Proposal
	for _, p := range in {
		key := p.Name + "\x00" + p.Guard
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, p)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// insertProposedVerbs adds the proposed `verb` declarations at the first
// declaration position: after any leading comments and after the M19
// `module`/`use` header block (and after a `registry` line). Inserting before a
// module header or a `use` import produces a file the parser rejects.
func insertProposedVerbs(src []byte, proposals []Proposal) []byte {
	if len(proposals) == 0 {
		return src
	}
	block := renderProposals(proposals)
	text := string(src)
	at := firstDeclOffset(text)
	if at == 0 {
		return []byte(block + text)
	}
	return []byte(text[:at] + block + text[at:])
}

// renderProposals renders the proposed verb declarations. A placeholder verb
// carries a REVIEW comment telling the human what to verify; the comment must
// be spliced in after formatting because the canonical formatter does not keep
// top-level comments.
func renderProposals(proposals []Proposal) string {
	var b strings.Builder
	for _, p := range proposals {
		if p.Placeholder {
			b.WriteString("# REVIEW: migrate proposed this verb — verify the claim\n")
		}
		params := make([]string, len(p.Params))
		for i, name := range p.Params {
			typ := "Int"
			if i < len(p.ParamTypes) && p.ParamTypes[i] != "" {
				typ = p.ParamTypes[i]
			}
			params[i] = name + ": " + typ
		}
		fmt.Fprintf(&b, "verb %s(%s):\n  ensures %s\n\n", p.Name, strings.Join(params, ", "), p.Guard)
	}
	return b.String()
}

// firstDeclOffset returns the byte offset of the first line that is not blank,
// a comment, or part of the file header (`registry`, `module`, `use`). It is
// the position where a proposed verb block belongs.
func firstDeclOffset(text string) int {
	pos := 0
	for pos < len(text) {
		end := strings.IndexByte(text[pos:], '\n')
		var line string
		next := len(text)
		if end < 0 {
			line = text[pos:]
		} else {
			line = text[pos : pos+end]
			next = pos + end + 1
		}
		trim := strings.TrimSpace(line)
		header := trim == "" || strings.HasPrefix(trim, "#") ||
			strings.HasPrefix(trim, "module ") || strings.HasPrefix(trim, "use ") ||
			strings.HasPrefix(trim, "registry ")
		if !header {
			return pos
		}
		pos = next
	}
	return len(text)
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
