package syntax

import (
	"strings"

	belayerr "github.com/belay-lang/belay/errors"
)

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
		start := l.off
		for isDigit(l.cur()) {
			l.advance()
		}
		return l.token(TokInt, string(l.src[start:l.off]), startLine, startCol, startPos)
	case c == '"':
		return l.lexString(startLine, startCol, startPos)
	case c == '/' && !l.bodyMode && !l.termMode:
		return l.lexRoutePath(startLine, startCol, startPos)
	case c == '.' && l.at(1) == '.' && l.at(2) == '.':
		l.advance()
		l.advance()
		l.advance()
		return l.token(TokEllipsis, "...", startLine, startCol, startPos)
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
		return l.invalid(startLine, startCol, startPos, "unexpected `!` (did you mean `!=`?)")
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

// lexString scans a double-quoted string with backslash escapes.
func (l *Lexer) lexString(line, col, pos int) Token {
	l.advance() // opening quote
	var b strings.Builder
	for l.off < len(l.src) {
		c := l.cur()
		switch c {
		case '"':
			l.advance()
			return l.token(TokString, b.String(), line, col, pos)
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
				b.WriteByte('\n')
			case 't':
				b.WriteByte('\t')
			case 'r':
				b.WriteByte('\r')
			case '"':
				b.WriteByte('"')
			case '\\':
				b.WriteByte('\\')
			default:
				b.WriteByte(e)
			}
			l.advance()
		default:
			b.WriteByte(c)
			l.advance()
		}
	}
	l.setErr(line, col, "unterminated string literal", "close the string with `\"`")
	return l.token(TokInvalid, "", line, col, pos)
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
// count. The closing brace is consumed; on EOF a synthetic brace is returned
// so the parser can finish structurally, while the lexer error is reported.
func (l *Lexer) scanBody() (string, Token) {
	start := l.off
	depth := 1
	for l.off < len(l.src) {
		switch l.cur() {
		case '"':
			l.skipRawString()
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

// skipRawString advances past a string inside an opaque body without decoding.
func (l *Lexer) skipRawString() {
	l.advance() // opening quote
	for l.off < len(l.src) {
		c := l.cur()
		if c == '\\' {
			l.advance()
			if l.off < len(l.src) {
				l.advance()
			}
			continue
		}
		l.advance()
		if c == '"' {
			return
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
