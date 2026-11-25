package syntax

import (
	"strings"

	belayerr "github.com/belay-lang/belay/errors"
)

// Lexer turns Belay source into tokens. It is a single-pass hand-rolled
// scanner: whitespace and `#` comments are skipped, and a `{ ... }` body is
// captured as one opaque BODY token (with balanced braces, strings, and
// comments respected) because M1 does not parse bodies.
type Lexer struct {
	src     []byte
	off     int
	line    int
	col     int
	pending []Token
	err     *belayerr.Err
}

// NewLexer returns a lexer over src starting at line 1, column 1.
func NewLexer(src []byte) *Lexer {
	return &Lexer{src: src, line: 1, col: 1}
}

// NewLexerAt returns a lexer whose first byte is at the given 1-based source
// coordinate. It is used to re-lex a block body captured by the outer lexer so
// that body diagnostics carry absolute file positions.
func NewLexerAt(src []byte, line, col int) *Lexer {
	if line < 1 {
		line = 1
	}
	if col < 1 {
		col = 1
	}
	return &Lexer{src: src, line: line, col: col}
}

// Err returns the first lexical error encountered, or nil.
func (l *Lexer) Err() *belayerr.Err { return l.err }

// Next returns the next token. At end of input it returns a TokEOF token
// repeatedly.
func (l *Lexer) Next() Token {
	if len(l.pending) > 0 {
		t := l.pending[0]
		l.pending = l.pending[1:]
		return t
	}

	for {
		c := l.cur()
		if l.off >= len(l.src) {
			return l.token(TokEOF, "", l.line, l.col, l.off)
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
	case c == '/':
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
		return l.token(TokGT, ">", startLine, startCol, startPos)
	case '-':
		if l.cur() == '>' {
			l.advance()
			return l.token(TokArrow, "->", startLine, startCol, startPos)
		}
		return l.invalid(startLine, startCol, startPos, "unexpected `-` (did you mean `->`?)")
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
		if l.cur() == '/' && isIdentStart(l.at(1)) {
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
