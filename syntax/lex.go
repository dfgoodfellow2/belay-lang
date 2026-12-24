package syntax

import (
	"strconv"
	"strings"

	belayerr "github.com/belay-lang/belay/errors"
)

// maxInt64 is the bound of Belay's Int: a signed 64-bit integer.
const maxInt64 = 1<<63 - 1

// Lexer turns Belay source into tokens. It is a single-pass hand-rolled
// scanner: whitespace and `#` comments are skipped, and a `{ ... }` body is
// captured as one opaque BODY token (with balanced braces, strings, and
// comments respected) at the declaration level.
//
// A second mode re-lexes that captured text as a body (NewBodyLexerAt). Body
// mode is where newlines become significant (TokNewline), where `{` and `}`
// are ordinary block delimiters rather than a capture, and where `+ - *` and
// `++` (String concatenation) are operators. The outer lexer is unchanged:
// out-of-grammar body text still round-trips as an opaque token.
type Lexer struct {
	src      []byte
	off      int
	line     int
	col      int
	pending  []Token
	err      *belayerr.Err
	bodyMode bool
	// termMode enables the arithmetic and concatenation operators in a law
	// claim (M12): the claim operands share the body term grammar, so `+ - *`
	// and `++` must lex outside a `{ ... }` body. It is set only while a law's
	// claims are being parsed and never relaxes declaration syntax elsewhere.
	termMode bool
	lastKind TokenKind
}

// NewLexer returns a lexer over src starting at line 1, column 1.
func NewLexer(src []byte) *Lexer {
	return &Lexer{src: src, line: 1, col: 1}
}

// NewLexerAt returns a lexer whose first byte is at the given 1-based source
// coordinate. It is used to re-lex a block body captured by the outer lexer so
// that body diagnostics carry absolute file positions. It keeps declaration
// mode; use NewBodyLexerAt for bodies.
func NewLexerAt(src []byte, line, col int) *Lexer {
	if line < 1 {
		line = 1
	}
	if col < 1 {
		col = 1
	}
	return &Lexer{src: src, line: line, col: col}
}

// NewBodyLexerAt returns a lexer in body mode: newlines are significant
// statement boundaries (subject to the continuation rule), braces delimit
// blocks instead of capturing them, and arithmetic operators are lexed.
func NewBodyLexerAt(src []byte, line, col int) *Lexer {
	l := NewLexerAt(src, line, col)
	l.bodyMode = true
	return l
}

// Err returns the first lexical error encountered, or nil.
func (l *Lexer) Err() *belayerr.Err { return l.err }

// Next returns the next token. At end of input it returns a TokEOF token
// repeatedly. In body mode, statement-separating newlines are returned as
// TokNewline tokens; continuations are swallowed per the pinned rule.
func (l *Lexer) Next() (tok Token) {
	defer func() {
		if tok.Kind != TokNewline && tok.Kind != TokBody {
			l.lastKind = tok.Kind
		}
	}()

	if len(l.pending) > 0 {
		t := l.pending[0]
		l.pending = l.pending[1:]
		return t
	}

	for {
		if l.off >= len(l.src) {
			return l.token(TokEOF, "", l.line, l.col, l.off)
		}
		c := l.cur()
		if c == '\n' && l.bodyMode {
			if l.continuesLine() {
				l.advance()
				continue
			}
			nl := l.token(TokNewline, "\n", l.line, l.col, l.off)
			l.advance()
			l.skipBlankLines()
			return nl
		}
		if isSpace(c) {
			l.advance()
			continue
		}
		if c == '#' {
			for l.off < len(l.src) && l.cur() != '\n' {
				l.advance()
			}
			continue
		}
		break
	}

	startLine, startCol, startPos := l.line, l.col, l.off
	c := l.cur()

	switch {
	case isIdentStart(c):
		return l.lexWord(startLine, startCol, startPos)
	case isDigit(c):
		return l.lexNumber(startLine, startCol, startPos)
	case c == '"':
		return l.lexString(startLine, startCol, startPos)
	case c == '/' && !l.bodyMode && !l.termMode:
		return l.lexRoutePath(startLine, startCol, startPos)
	case c == '.' && l.at(1) == '.' && l.at(2) == '.':
		l.advance()
		l.advance()
		l.advance()
		return l.token(TokEllipsis, "...", startLine, startCol, startPos)
	case c == '.' && l.at(1) == '.':
		// `..` is the counted-loop range separator. The three-dot ellipsis is
		// matched first, so `...` is never split into `..` + `.`.
		l.advance()
		l.advance()
		return l.token(TokDotDot, "..", startLine, startCol, startPos)
	case c == '.' && isIdentStart(l.at(1)):
		return l.lexAtom(startLine, startCol, startPos)
	case c == '{':
		l.advance()
		if l.bodyMode {
			// Inside a body a brace delimits a nested block (if/else);
			// the body parser consumes it directly.
			return l.token(TokLBrace, "{", startLine, startCol, startPos)
		}
		bodyLine, bodyCol, bodyPos := l.line, l.col, l.off
		inner, closeTok := l.scanBody()
		l.pending = append(l.pending,
			l.token(TokBody, inner, bodyLine, bodyCol, bodyPos),
			closeTok,
		)
		return l.token(TokLBrace, "{", startLine, startCol, startPos)
	}

	l.advance()
	switch c {
	case '}':
		return l.token(TokRBrace, "}", startLine, startCol, startPos)
	case '(':
		return l.token(TokLParen, "(", startLine, startCol, startPos)
	case ')':
		return l.token(TokRParen, ")", startLine, startCol, startPos)
	case '[':
		return l.token(TokLBracket, "[", startLine, startCol, startPos)
	case ']':
		return l.token(TokRBracket, "]", startLine, startCol, startPos)
	case ',':
		return l.token(TokComma, ",", startLine, startCol, startPos)
	case ':':
		return l.token(TokColon, ":", startLine, startCol, startPos)
	case '@':
		return l.token(TokAt, "@", startLine, startCol, startPos)
	case '|':
		return l.token(TokPipe, "|", startLine, startCol, startPos)
	case '>':
		if l.cur() == '=' {
			l.advance()
			return l.token(TokGE, ">=", startLine, startCol, startPos)
		}
		return l.token(TokGT, ">", startLine, startCol, startPos)
	case '-':
		if l.cur() == '>' {
			l.advance()
			return l.token(TokArrow, "->", startLine, startCol, startPos)
		}
		if l.bodyMode || l.termMode {
			return l.token(TokMinus, "-", startLine, startCol, startPos)
		}
		return l.invalid(startLine, startCol, startPos, "unexpected `-` (did you mean `->`?)")
	case '+':
		if l.bodyMode || l.termMode {
			if l.cur() == '+' {
				l.advance()
				return l.token(TokConcat, "++", startLine, startCol, startPos)
			}
			return l.token(TokPlus, "+", startLine, startCol, startPos)
		}
		if l.cur() == '+' {
			l.advance()
			return l.invalid(startLine, startCol, startPos, "unexpected `++`")
		}
		return l.invalid(startLine, startCol, startPos, "unexpected `+`")
	case '*':
		if l.bodyMode || l.termMode {
			return l.token(TokStar, "*", startLine, startCol, startPos)
		}
		return l.invalid(startLine, startCol, startPos, "unexpected `*`")
	case '/':
		if l.bodyMode || l.termMode {
			return l.token(TokSlash, "/", startLine, startCol, startPos)
		}
		return l.invalid(startLine, startCol, startPos, "unexpected `/`")
	case '%':
		if l.bodyMode || l.termMode {
			return l.token(TokPercent, "%", startLine, startCol, startPos)
		}
		return l.invalid(startLine, startCol, startPos, "unexpected `%`")
	case '?':
		// The nullable-field marker (record-surface arc I4): `title: String?`
		// on a rows-schema field. Outside a field type it is invalid, so the
		// marker never becomes an accidental operator elsewhere.
		return l.token(TokQuestion, "?", startLine, startCol, startPos)
	case '=':
		if l.cur() == '=' {
			l.advance()
			return l.token(TokEQ, "==", startLine, startCol, startPos)
		}
		return l.token(TokAssign, "=", startLine, startCol, startPos)
	case '<':
		if l.cur() == '=' {
			l.advance()
			return l.token(TokLE, "<=", startLine, startCol, startPos)
		}
		return l.token(TokLT, "<", startLine, startCol, startPos)
	case '!':
		if l.cur() == '=' {
			l.advance()
			return l.token(TokNEQ, "!=", startLine, startCol, startPos)
		}
		// M20: `!` is claim-tier logical negation (an interface law such as
		// `ensures !less(a, a)`). The body tier still spells inequality `!=`.
		return l.token(TokBang, "!", startLine, startCol, startPos)
	}

	return l.invalid(startLine, startCol, startPos, "unexpected character "+quoteByte(c))
}

// continuesLine reports whether the newline at the current offset is a
// continuation (and must not become a statement boundary). The pinned rule:
// a newline continues when the previous token is a binary operator or an open
// paren, or the next significant token begins with a binary operator or a
// closing paren.
func (l *Lexer) continuesLine() bool {
	switch l.lastKind {
	case TokPlus, TokConcat, TokMinus, TokStar, TokSlash, TokPercent, TokEQ, TokNEQ, TokLT, TokLE, TokGT, TokGE, TokAnd, TokOr, TokImplies, TokLParen:
		return true
	}
	return l.nextLineContinues()
}

// nextLineContinues looks ahead past whitespace and comments to the first
// significant byte and reports whether it leads a continuation token.
func (l *Lexer) nextLineContinues() bool {
	i := l.off
	for i < len(l.src) {
		c := l.src[i]
		if c == ' ' || c == '\t' || c == '\r' || c == '\n' {
			i++
			continue
		}
		if c == '#' {
			for i < len(l.src) && l.src[i] != '\n' {
				i++
			}
			continue
		}
		break
	}
	if i >= len(l.src) {
		return false
	}
	c := l.src[i]
	switch c {
	case '+', '*', '/', '%', '<', '>', ')':
		return true
	case '-':
		// `->` is an arrow, not an operator.
		return i+1 >= len(l.src) || l.src[i+1] != '>'
	case '=':
		return i+1 < len(l.src) && l.src[i+1] == '='
	case '!':
		return i+1 < len(l.src) && l.src[i+1] == '='
	}
	if isIdentStart(c) {
		j := i
		for j < len(l.src) && isIdentPart(l.src[j]) {
			j++
		}
		switch string(l.src[i:j]) {
		case "and", "or", "implies":
			return true
		}
	}
	return false
}

// skipBlankLines consumes indentation and blank lines after an emitted
// statement boundary, so a run of blank lines produces one TokNewline.
func (l *Lexer) skipBlankLines() {
	for l.off < len(l.src) {
		c := l.cur()
		if c == ' ' || c == '\t' || c == '\r' || c == '\n' {
			l.advance()
			continue
		}
		if c == '#' {
			for l.off < len(l.src) && l.cur() != '\n' {
				l.advance()
			}
			continue
		}
		return
	}
}

// lexWord scans an identifier, a dotted name, a registry-style name, or a
// keyword. Dotted segments may start with digits so versions like v0.4.1 stay
// one token; `/` continuation keeps registry names like acme/auth together.
func (l *Lexer) lexWord(line, col, pos int) Token {
	start := l.off
	for isIdentPart(l.cur()) {
		l.advance()
	}
	for {
		if l.cur() == '.' && isIdentPart(l.at(1)) {
			l.advance()
			for isIdentPart(l.cur()) {
				l.advance()
			}
			continue
		}
		// A `/`-joined segment is a registry-style name only in declaration
		// mode. In a body or a law term `/` is the division operator, so
		// `a/b` must lex as three tokens (`a`, `/`, `b`).
		if l.cur() == '/' && isIdentStart(l.at(1)) && !l.bodyMode && !l.termMode {
			l.advance()
			for isIdentPart(l.cur()) {
				l.advance()
			}
			continue
		}
		break
	}
	text := string(l.src[start:l.off])
	if k, ok := keywords[text]; ok {
		return l.token(k, text, line, col, pos)
	}
	if strings.ContainsAny(text, "./") {
		return l.token(TokPath, text, line, col, pos)
	}
	return l.token(TokIdent, text, line, col, pos)
}

// lexNumber scans a decimal integer. A digit run immediately followed — with
// no whitespace between — by exactly one duration suffix (s/m/h/d/w) is a
// duration literal: the suffix is absorbed and the token is the canonical Int
// millisecond count (s=1000, m=60000, h=3600000, d=86400000, w=604800000) at
// the literal's ORIGINAL position. The suffix is pure sugar, so downstream
// sees an ordinary TokInt: `3d + 4h` and `1d * 365` are plain Int arithmetic.
//
// A digit run immediately followed by any other letter run is refused here,
// not silently split into TokInt + TokIdent. `3mo`, `2q`, `1y`, and `3dx` are
// mistakes: calendar units have no fixed length and a duration suffix is one
// letter, so the whole contiguous letter run must be one of the five. The
// diagnostic names the offending unit and the accepted set. Whitespace still
// separates: `3 d` is TokInt + TokIdent, exactly as before (a parse error).
func (l *Lexer) lexNumber(line, col, pos int) Token {
	start := l.off
	for isDigit(l.cur()) {
		l.advance()
	}
	digits := string(l.src[start:l.off])
	// NT-1: a decimal literal is `digits '.' digits`. The parser infers the
	// smallest fitting scale from the text; a trailing dot is not a literal.
	if l.cur() == '.' && isDigit(l.at(1)) {
		l.advance()
		fracStart := l.off
		for isDigit(l.cur()) {
			l.advance()
		}
		return l.token(TokDecimal, digits+"."+string(l.src[fracStart:l.off]), line, col, pos)
	}
	if !isIdentStart(l.cur()) {
		return l.token(TokInt, digits, line, col, pos)
	}
	unitStart := l.off
	for isIdentPart(l.cur()) {
		l.advance()
	}
	unit := string(l.src[unitStart:l.off])
	factor, ok := durationUnitMillis(unit)
	if !ok {
		hints := []string{
			"duration suffixes are exactly `s`, `m`, `h`, `d`, `w` (s/m/h/d/w)",
		}
		// Only the three calendar units get calendar guidance. Any other run
		// (`3and`, `3dx`) is a plain typo or a mis-split, and naming the
		// calendar there would send the author looking for a conversion the
		// language deliberately does not have.
		if unit == "mo" || unit == "q" || unit == "y" {
			hints = append(hints,
				"calendar units such as `mo`, `q`, and `y` have no fixed length: compose exact durations, e.g. `1d * 365`, or pass the span as configuration")
		}
		hints = append(hints,
			"a duration suffix binds only with no whitespace: `3d`, never `3 d`")
		l.setErr(line, col, "`"+unit+"` is not a duration unit", hints...)
		return l.token(TokInvalid, "", line, col, pos)
	}
	n, err := strconv.ParseUint(digits, 10, 64)
	if err != nil || n > maxInt64/factor {
		l.setErr(line, col,
			"duration literal `"+digits+unit+"` overflows Int",
			"`Int` is a signed 64-bit integer",
			"the largest `"+unit+"` duration is `"+
				strconv.FormatUint(maxInt64/factor, 10)+unit+"`")
		return l.token(TokInvalid, "", line, col, pos)
	}
	return l.token(TokInt, strconv.FormatInt(int64(n*factor), 10), line, col, pos)
}

// durationUnitMillis reports the canonical millisecond count of a duration
// suffix. Only the five fixed-length units are durations; `mo`, `q`, and `y`
// are calendar units and are refused rather than approximated.
func durationUnitMillis(unit string) (uint64, bool) {
	switch unit {
	case "s":
		return 1000, true
	case "m":
		return 60000, true
	case "h":
		return 3600000, true
	case "d":
		return 86400000, true
	case "w":
		return 604800000, true
	}
	return 0, false
}

// lexString scans a double-quoted string. Three forms are distinguished
// (M17a):
//
//   - `"..."` with no `$` is an ordinary literal: escapes are decoded and the
//     token carries no segments (the pre-M17 shape, unchanged).
//   - `"..."` with `$name` or `${expr}` is an interpolated literal: the token
//     carries segments, and Text holds only the concatenated literal text.
//   - `"""` opens a multi-line literal (see lexMultiString).
//
// Escapes are `\n \t \r \" \\` and `\$`; any other escaped byte stands for
// itself. A bare `$` — one followed by neither an identifier start nor `{` —
// is a hard error: after M17a a literal dollar must be written `\$`, so `$$`
// is a typo rather than an escape.
func (l *Lexer) lexString(line, col, pos int) Token {
	if l.at(1) == '"' && l.at(2) == '"' {
		return l.lexMultiString(line, col, pos)
	}
	l.advance() // opening quote
	var lit strings.Builder
	var segs []StringSeg
	sawInterp := false
	// flush ends the current literal run. An empty run is not a segment: a
	// literal `"$name"` has exactly one segment, not an empty one first.
	flush := func() {
		if lit.Len() == 0 {
			return
		}
		segs = append(segs, StringSeg{Kind: SegLit, Text: lit.String()})
		lit.Reset()
	}
	for l.off < len(l.src) {
		c := l.cur()
		switch c {
		case '"':
			l.advance()
			if !sawInterp {
				return l.token(TokString, lit.String(), line, col, pos)
			}
			flush()
			tok := l.token(TokString, literalText(segs), line, col, pos)
			tok.Segs = segs
			return tok
		case '\n':
			l.setErr(line, col, "unterminated string literal", "close the string with `\"`")
			return l.token(TokInvalid, "", line, col, pos)
		case '\\':
			l.advance()
			if l.off >= len(l.src) {
				l.setErr(line, col, "unterminated string literal", "close the string with `\"`")
				return l.token(TokInvalid, "", line, col, pos)
			}
			switch e := l.cur(); e {
			case 'n':
				lit.WriteByte('\n')
			case 't':
				lit.WriteByte('\t')
			case 'r':
				lit.WriteByte('\r')
			case '"':
				lit.WriteByte('"')
			case '\\':
				lit.WriteByte('\\')
			case '$':
				// `\$` is the one way to write a literal dollar.
				lit.WriteByte('$')
			default:
				lit.WriteByte(e)
			}
			l.advance()
		case '$':
			l.advance() // the dollar
			sawInterp = true
			flush()
			if l.cur() == '{' {
				l.advance()
				text, ok := l.scanInterpExpr(line, col)
				if !ok {
					return l.token(TokInvalid, "", line, col, pos)
				}
				segs = append(segs, StringSeg{Kind: SegExpr, Text: text})
				continue
			}
			if isIdentStart(l.cur()) {
				start := l.off
				for isIdentPart(l.cur()) {
					l.advance()
				}
				segs = append(segs, StringSeg{Kind: SegSym, Text: string(l.src[start:l.off])})
				continue
			}
			l.setErr(line, col,
				"a `$` in a string starts interpolation, but nothing follows it",
				"write `\\$` for a literal dollar",
				"`$name` interpolates a symbol; `${expr}` interpolates an expression",
				"`$$` is not an escape: a literal dollar is always `\\$`")
			return l.token(TokInvalid, "", line, col, pos)
		default:
			lit.WriteByte(c)
			l.advance()
		}
	}
	l.setErr(line, col, "unterminated string literal", "close the string with `\"`")
	return l.token(TokInvalid, "", line, col, pos)
}

// literalText returns the concatenated literal segments of an interpolated
// literal. It is what Text holds for a segmented token; never the value.
func literalText(segs []StringSeg) string {
	var b strings.Builder
	for _, s := range segs {
		if s.Kind == SegLit {
			b.WriteString(s.Text)
		}
	}
	return b.String()
}

// scanInterpExpr captures the source of a `${ ... }` hole. The opening `${` has
// already been consumed; it returns the text up to the matching `}` and
// consumes that brace. Braces balance, and a nested string is skipped whole, so
// `"${f("}")}"` captures `f("}")` correctly. A newline is an error because the
// enclosing literal is single-line.
func (l *Lexer) scanInterpExpr(line, col int) (string, bool) {
	var b strings.Builder
	depth := 1
	for l.off < len(l.src) {
		switch l.cur() {
		case '{':
			depth++
			b.WriteByte('{')
			l.advance()
		case '}':
			depth--
			if depth == 0 {
				l.advance()
				return b.String(), true
			}
			b.WriteByte('}')
			l.advance()
		case '"':
			// A nested string inside the hole is written with plain quotes
			// (`"${f("}")}"`); the hole scanner consumes it whole, so the
			// enclosing literal never sees it. The captured text keeps the
			// nested source verbatim.
			start := l.off
			l.skipQuoted()
			b.WriteString(string(l.src[start:l.off]))
		case '\\':
			// A backslash escape inside the hole stands for the byte that
			// follows it in the ENCLOSED expression: `\"` is a quote and
			// `\\` a backslash, so the sub-parser receives ordinary source.
			l.advance()
			if l.off < len(l.src) {
				switch e := l.cur(); e {
				case '"', '\\':
					b.WriteByte(e)
				default:
					b.WriteByte('\\')
					b.WriteByte(e)
				}
				l.advance()
			}
		case '\n':
			l.setErr(line, col, "unterminated interpolation: `${` is not closed before the end of the line",
				"close the hole with `}` on the same line",
				"a `${...}` hole is single-line")
			return "", false
		default:
			b.WriteByte(l.cur())
			l.advance()
		}
	}
	l.setErr(line, col, "unterminated interpolation: missing `}`",
		"close the hole with `}`", "write `\\$` for a literal dollar")
	return "", false
}

// lexMultiString scans a `"""` multi-line literal (M17a). The pinned rules:
//
//   - the opening `"""` must be followed immediately by a newline;
//   - the closing `"""` must be alone on its line (only whitespace before it);
//   - that line's whitespace prefix is the baseline, stripped from every line;
//   - a whitespace-only line becomes empty;
//   - there are NO escapes and NO interpolation inside: `\` and `$` are
//     content bytes (deferred to a later milestone, documented).
//
// The value joins the stripped lines with `\n`, so a blank line before the
// closing delimiter (the Swift idiom) produces a trailing newline.
func (l *Lexer) lexMultiString(line, col, pos int) Token {
	l.advance()
	l.advance()
	l.advance()
	if l.cur() != '\n' {
		l.setErr(line, col, "a multi-line string opens with `\"\"\"` and a newline",
			"put the first content line after the opening `\"\"\"`",
			"or use one pair of quotes for a single-line string")
		return l.token(TokInvalid, "", line, col, pos)
	}
	l.advance() // the newline that opens the content
	contentStart := l.off
	for l.off < len(l.src) {
		lineStart := l.off
		i := l.off
		for i < len(l.src) && l.src[i] != '\n' {
			i++
		}
		lineText := string(l.src[lineStart:i])
		trimmed := strings.TrimLeft(lineText, " \t\r")
		if trimmed == `"""` {
			baseline := lineText[:len(lineText)-len(trimmed)]
			raw := string(l.src[contentStart:lineStart])
			// Consume the baseline and the closing quotes.
			for l.off < lineStart+len(baseline)+3 {
				l.advance()
			}
			text, ok := stripBaseline(raw, baseline)
			if !ok {
				l.setErr(line, col, "a multi-line string line is less indented than its closing `\"\"\"`",
					"indent every content line at least as far as the closing delimiter",
					"the closing delimiter's indentation is the baseline stripped from every line")
				return l.token(TokInvalid, "", line, col, pos)
			}
			tok := l.token(TokString, text, line, col, pos)
			tok.Multi = true
			return tok
		}
		for l.off < i {
			l.advance()
		}
		if l.off < len(l.src) {
			l.advance() // the newline ending this content line
		}
	}
	l.setErr(line, col, "unterminated multi-line string literal",
		"close the string with a line containing only `\"\"\"`",
		"the closing delimiter's indentation is stripped from every line")
	return l.token(TokInvalid, "", line, col, pos)
}

// stripBaseline strips baseline from every line of raw and joins the result
// with `\n`. raw is the text between the opening newline and the closing
// delimiter's line, so it ends with a newline (unless the literal is empty).
// A whitespace-only line becomes empty; a non-blank line that does not start
// with baseline makes the literal invalid.
func stripBaseline(raw, baseline string) (string, bool) {
	if raw == "" {
		return "", true
	}
	lines := strings.Split(raw, "\n")
	if n := len(lines); n > 0 && lines[n-1] == "" {
		lines = lines[:n-1]
	}
	out := make([]string, len(lines))
	for i, ln := range lines {
		ln = strings.TrimSuffix(ln, "\r")
		if strings.TrimSpace(ln) == "" {
			out[i] = ""
			continue
		}
		if !strings.HasPrefix(ln, baseline) {
			return "", false
		}
		out[i] = ln[len(baseline):]
	}
	return strings.Join(out, "\n"), true
}

// lexRoutePath scans a route path such as /student/:id/report. `:` binds
// declared parameters and is part of the token.
func (l *Lexer) lexRoutePath(line, col, pos int) Token {
	start := l.off
	for l.off < len(l.src) {
		c := l.cur()
		if isSpace(c) || strings.ContainsRune("(){},;#\"[]|", rune(c)) {
			break
		}
		l.advance()
	}
	return l.token(TokPath, string(l.src[start:l.off]), line, col, pos)
}

// lexAtom scans a dotted atom literal such as .report_read. The leading dot is
// retained in the token text so the parser can classify it.
func (l *Lexer) lexAtom(line, col, pos int) Token {
	start := l.off
	l.advance() // leading dot
	for isIdentPart(l.cur()) {
		l.advance()
	}
	for l.cur() == '.' && isIdentPart(l.at(1)) {
		l.advance()
		for isIdentPart(l.cur()) {
			l.advance()
		}
	}
	return l.token(TokPath, string(l.src[start:l.off]), line, col, pos)
}

// scanBody captures a balanced `{ ... }` body verbatim. It returns the inner
// text and the closing-brace token. Braces inside strings and comments do not
// count. Because M17a strings may contain `${...}` holes (whose expression can
// itself contain braces) and multi-line `"""` bodies (whose content may contain
// braces), the scanner skips a whole string at a time via skipQuoted rather
// than testing quote bytes. The closing brace is consumed; on EOF a synthetic
// brace is returned so the parser can finish structurally, while the lexer
// error is reported.
func (l *Lexer) scanBody() (string, Token) {
	start := l.off
	depth := 1
	for l.off < len(l.src) {
		switch l.cur() {
		case '"':
			l.skipQuoted()
		case '#':
			for l.off < len(l.src) && l.cur() != '\n' {
				l.advance()
			}
		case '{':
			depth++
			l.advance()
		case '}':
			depth--
			if depth == 0 {
				end := l.off
				tok := l.token(TokRBrace, "}", l.line, l.col, l.off)
				l.advance()
				return string(l.src[start:end]), tok
			}
			l.advance()
		default:
			l.advance()
		}
	}
	l.setErr(l.line, l.col, "unterminated block: missing `}`", "add a matching `}`")
	return string(l.src[start:]), l.token(TokRBrace, "}", l.line, l.col, l.off)
}

// skipQuoted advances past one string literal without decoding it, so the
// opaque-body scanner never mistakes a brace inside a string for structure.
// It handles single-line literals (escapes and `${...}` holes, whose braces and
// nested strings are skipped) and `"""` multi-line literals (whose content runs
// to the closing delimiter line). It assumes l.cur() == '"'.
func (l *Lexer) skipQuoted() {
	if l.at(1) == '"' && l.at(2) == '"' {
		l.skipMultiQuoted()
		return
	}
	l.advance() // opening quote
	for l.off < len(l.src) {
		switch l.cur() {
		case '\\':
			l.advance()
			if l.off < len(l.src) {
				l.advance()
			}
		case '$':
			l.advance()
			if l.cur() == '{' {
				l.advance()
				l.skipBraces()
			}
		case '"':
			l.advance()
			return
		default:
			l.advance()
		}
	}
}

// skipBraces advances past a `${ ... }` region whose opening brace has already
// been consumed. Nested strings are skipped whole, so a brace inside a nested
// string does not close the hole.
func (l *Lexer) skipBraces() {
	depth := 1
	for l.off < len(l.src) {
		switch l.cur() {
		case '{':
			depth++
			l.advance()
		case '}':
			depth--
			l.advance()
			if depth == 0 {
				return
			}
		case '"':
			l.skipQuoted()
		case '\\':
			l.advance()
			if l.off < len(l.src) {
				l.advance()
			}
		default:
			l.advance()
		}
	}
}

// skipMultiQuoted advances past a `"""` literal: past the opening line and on
// to the end of the first line whose only non-whitespace content is `"""`.
func (l *Lexer) skipMultiQuoted() {
	l.advance()
	l.advance()
	l.advance()
	for l.off < len(l.src) && l.cur() != '\n' {
		l.advance()
	}
	if l.off < len(l.src) {
		l.advance()
	}
	for l.off < len(l.src) {
		i := l.off
		for i < len(l.src) && (l.src[i] == ' ' || l.src[i] == '\t' || l.src[i] == '\r') {
			i++
		}
		if i+3 <= len(l.src) && l.src[i] == '"' && l.src[i+1] == '"' && l.src[i+2] == '"' {
			for l.off < i+3 {
				l.advance()
			}
			return
		}
		for l.off < len(l.src) && l.cur() != '\n' {
			l.advance()
		}
		if l.off < len(l.src) {
			l.advance()
		}
	}
}

func (l *Lexer) token(k TokenKind, text string, line, col, pos int) Token {
	return Token{Kind: k, Text: text, Line: line, Col: col, Pos: pos}
}

func (l *Lexer) invalid(line, col, pos int, msg string) Token {
	l.setErr(line, col, msg, "remove or replace the character")
	return l.token(TokInvalid, "", line, col, pos)
}

func (l *Lexer) setErr(line, col int, msg string, hints ...string) {
	if l.err != nil {
		return
	}
	l.err = belayerr.Parse(line, col, msg, hints...)
}

func (l *Lexer) cur() byte {
	if l.off < len(l.src) {
		return l.src[l.off]
	}
	return 0
}

func (l *Lexer) at(n int) byte {
	if l.off+n < len(l.src) {
		return l.src[l.off+n]
	}
	return 0
}

func (l *Lexer) advance() {
	if l.off >= len(l.src) {
		return
	}
	if l.src[l.off] == '\n' {
		l.line++
		l.col = 1
	} else {
		l.col++
	}
	l.off++
}

func isIdentStart(c byte) bool {
	return c == '_' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}

func isIdentPart(c byte) bool { return isIdentStart(c) || isDigit(c) }

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

func isSpace(c byte) bool { return c == ' ' || c == '\t' || c == '\r' || c == '\n' }

func quoteByte(c byte) string {
	switch {
	case c >= 0x20 && c < 0x7f:
		return "`" + string(rune(c)) + "`"
	default:
		return "byte value"
	}
}
