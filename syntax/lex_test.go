package syntax

import (
	"strings"
	"testing"

	belayerr "github.com/belay-lang/belay/errors"
)

func lexAll(t *testing.T, src string) []Token {
	t.Helper()
	l := NewLexer([]byte(src))
	var toks []Token
	for i := 0; i < 10000; i++ {
		tok := l.Next()
		toks = append(toks, tok)
		if tok.Kind == TokEOF {
			return toks
		}
	}
	t.Fatalf("lexer did not terminate on %q", src)
	return nil
}

func kinds(toks []Token) []TokenKind {
	out := make([]TokenKind, len(toks))
	for i, tok := range toks {
		out[i] = tok.Kind
	}
	return out
}

func TestLexKeywords(t *testing.T) {
	src := "fn route foreign verb law scope requires ensures bounds accepted_risk " +
		"for all in and or implies as GET POST PUT DELETE registry"
	want := []TokenKind{
		TokFn, TokRoute, TokForeign, TokVerb, TokLaw, TokScope,
		TokRequires, TokEnsures, TokBounds, TokAcceptedRisk,
		TokFor, TokAll, TokIn, TokAnd, TokOr, TokImplies, TokAs,
		TokGet, TokPost, TokPut, TokDelete, TokRegistry,
		TokEOF,
	}
	got := kinds(lexAll(t, src))
	if len(got) != len(want) {
		t.Fatalf("got %d tokens, want %d: %v", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("token %d: got %v, want %v", i, got[i], want[i])
		}
	}
}

func TestLexNamesAndLiterals(t *testing.T) {
	src := `ident pack.ident .report_read /student/:id/report "apsis" 42 acme/auth v0.4.1`
	want := []TokenKind{
		TokIdent, TokPath, TokPath, TokPath, TokString, TokInt, TokPath, TokPath, TokEOF,
	}
	toks := lexAll(t, src)
	got := kinds(toks)
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("token %d: got %v (%q), want %v", i, got[i], toks[i].Text, want[i])
		}
	}
	if toks[4].Text != "apsis" {
		t.Errorf("string literal text = %q, want apsis", toks[4].Text)
	}
	if toks[5].Text != "42" {
		t.Errorf("integer text = %q, want 42", toks[5].Text)
	}
	if !strings.HasPrefix(toks[2].Text, ".") {
		t.Errorf("atom should retain leading dot, got %q", toks[2].Text)
	}
}

func TestLexPunctuation(t *testing.T) {
	src := `( ) [ ] , : -> @ | < > == != <= =`
	want := []TokenKind{
		TokLParen, TokRParen, TokLBracket, TokRBracket, TokComma, TokColon,
		TokArrow, TokAt, TokPipe, TokLT, TokGT, TokEQ, TokNEQ, TokLE, TokAssign, TokEOF,
	}
	got := kinds(lexAll(t, src))
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("token %d: got %v, want %v", i, got[i], want[i])
		}
	}
}

func TestLexSkipsCommentsAndBlankLines(t *testing.T) {
	toks := lexAll(t, "# a comment\n\n  # another\n\tfn")
	if len(toks) != 2 || toks[0].Kind != TokFn || toks[1].Kind != TokEOF {
		t.Fatalf("got %v, want [fn EOF]", kinds(toks))
	}
	if toks[0].Line != 4 || toks[0].Col != 2 {
		t.Errorf("fn at %d:%d, want 4:2", toks[0].Line, toks[0].Col)
	}
}

func TestLexStringEscapes(t *testing.T) {
	toks := lexAll(t, `"a\"b\nc"`)
	if len(toks) != 2 || toks[0].Kind != TokString {
		t.Fatalf("got %v", kinds(toks))
	}
	if toks[0].Text != "a\"b\nc" {
		t.Errorf("decoded string = %q", toks[0].Text)
	}
}

func TestLexBodyIsOpaque(t *testing.T) {
	src := "{\n  let x = 1 { nested }\n  s := \"}\"  # } inside comment\n}\nfn"
	toks := lexAll(t, src)
	got := kinds(toks)
	want := []TokenKind{TokLBrace, TokBody, TokRBrace, TokFn, TokEOF}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("token %d: got %v, want %v", i, got[i], want[i])
		}
	}
	body := toks[1].Text
	for _, wantSub := range []string{"let x = 1", "nested", `"}"`, "# } inside comment"} {
		if !strings.Contains(body, wantSub) {
			t.Errorf("body %q missing %q", body, wantSub)
		}
	}
}

func TestLexTrustedIsContextualIdent(t *testing.T) {
	toks := lexAll(t, "foreign trusted go.kin_auth")
	want := []TokenKind{TokForeign, TokIdent, TokPath, TokEOF}
	got := kinds(toks)
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
	if toks[1].Text != "trusted" {
		t.Errorf("trusted token = %q", toks[1].Text)
	}
}

func TestLexErrors(t *testing.T) {
	tests := []struct {
		name string
		src  string
	}{
		{"unterminated string", `"oops`},
		{"unexpected character", "fn %"},
		{"unterminated block", "{"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			l := NewLexer([]byte(tt.src))
			for i := 0; i < 100; i++ {
				if tok := l.Next(); tok.Kind == TokEOF {
					break
				}
			}
			err := l.Err()
			if err == nil {
				t.Fatal("expected a lexical error")
			}
			if err.Code != belayerr.EParse {
				t.Errorf("code = %s, want %s", err.Code, belayerr.EParse)
			}
			if err.Line < 1 || err.Col < 1 {
				t.Errorf("bad position %d:%d", err.Line, err.Col)
			}
		})
	}
}

func TestLexEllipsis(t *testing.T) {
	// At the top level `...` is lexed directly. Inside a body the outer lexer
	// captures the block opaquely; the body parser re-lexes it with
	// NewLexerAt, so both paths are checked here.
	l := NewLexer([]byte("... a ..."))
	var found []Token
	for i := 0; i < 100; i++ {
		tok := l.Next()
		if tok.Kind == TokEOF {
			break
		}
		if tok.Kind == TokEllipsis {
			found = append(found, tok)
		}
	}
	if len(found) != 2 {
		t.Fatalf("ellipsis tokens = %d, want 2", len(found))
	}
	if found[0].Text != "..." || found[1].Text != "..." {
		t.Errorf("ellipsis text = %q, %q", found[0].Text, found[1].Text)
	}
	if found[0].Line != 1 || found[0].Col != 1 {
		t.Errorf("first ellipsis position = %d:%d, want 1:1", found[0].Line, found[0].Col)
	}
	if found[1].Line != 1 || found[1].Col != 7 {
		t.Errorf("second ellipsis position = %d:%d, want 1:7", found[1].Line, found[1].Col)
	}
	if err := l.Err(); err != nil {
		t.Errorf("unexpected lexer error: %v", err)
	}

	bl := NewLexerAt([]byte("let x = ...\n..."), 3, 7)
	var body []Token
	for i := 0; i < 100; i++ {
		tok := bl.Next()
		if tok.Kind == TokEOF {
			break
		}
		if tok.Kind == TokEllipsis {
			body = append(body, tok)
		}
	}
	if len(body) != 2 {
		t.Fatalf("body ellipsis tokens = %d, want 2", len(body))
	}
	if body[0].Line != 3 || body[0].Col != 15 {
		t.Errorf("body ellipsis 0 = %d:%d, want 3:15", body[0].Line, body[0].Col)
	}
	if body[1].Line != 4 || body[1].Col != 1 {
		t.Errorf("body ellipsis 1 = %d:%d, want 4:1", body[1].Line, body[1].Col)
	}
}

func lexBodyAll(t *testing.T, src string) []Token {
	t.Helper()
	l := NewBodyLexerAt([]byte(src), 1, 1)
	var toks []Token
	for i := 0; i < 10000; i++ {
		tok := l.Next()
		toks = append(toks, tok)
		if tok.Kind == TokEOF {
			return toks
		}
	}
	t.Fatalf("body lexer did not terminate on %q", src)
	return nil
}

func TestBodyLexerEmitsNewlines(t *testing.T) {
	toks := lexBodyAll(t, "let x = 1\nlet y = 2\n")
	got := kinds(toks)
	want := []TokenKind{
		TokLet, TokIdent, TokAssign, TokInt, TokNewline,
		TokLet, TokIdent, TokAssign, TokInt, TokNewline,
		TokEOF,
	}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("token %d = %v, want %v", i, got[i], want[i])
		}
	}
}

func TestBodyLexerTrailingContinuation(t *testing.T) {
	cases := []string{
		"let x = 1 +\n2\n",
		"let x = 1 *\n2\n",
		"let x = f(\n2)\n",
		"let x = a and\nb\n",
	}
	for _, src := range cases {
		toks := lexBodyAll(t, src)
		for _, tok := range toks {
			if tok.Kind == TokNewline && tok.Line == 1 {
				t.Errorf("%q: unexpected statement boundary at end of line 1", src)
			}
		}
	}
}

func TestBodyLexerLeadingContinuation(t *testing.T) {
	cases := []string{
		"let x = 1\n+ 2\n",
		"let x = a\n  and b\n",
		"let x = f(a\n+ b)\n",
		"let x = (a\n)\n",
	}
	for _, src := range cases {
		toks := lexBodyAll(t, src)
		if len(toks) > 0 && toks[0].Line == 1 {
			for _, tok := range toks {
				if tok.Kind == TokNewline && tok.Line == 1 {
					t.Errorf("%q: unexpected boundary after line 1", src)
				}
			}
		}
	}
}

func TestBodyLexerCollapsesBlankLines(t *testing.T) {
	toks := lexBodyAll(t, "1\n\n\n   \n2")
	nl := 0
	for _, tok := range toks {
		if tok.Kind == TokNewline {
			nl++
		}
	}
	if nl != 1 {
		t.Fatalf("newline tokens = %d, want 1: %v", nl, kinds(toks))
	}
}

func TestBodyLexerOperators(t *testing.T) {
	toks := lexBodyAll(t, "- + * ->")
	got := kinds(toks)
	want := []TokenKind{TokMinus, TokPlus, TokStar, TokArrow, TokEOF}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
}

func TestOuterLexerKeepsBareDashError(t *testing.T) {
	l := NewLexer([]byte("-"))
	if tok := l.Next(); tok.Kind != TokInvalid {
		t.Fatalf("outer lexer token = %v, want invalid", tok.Kind)
	}
	if l.Err() == nil {
		t.Fatal("outer lexer should error on a bare `-`")
	}
}

func TestBodyLexerConcatToken(t *testing.T) {
	toks := lexBodyAll(t, "let s = a ++ b\n")
	want := []TokenKind{
		TokLet, TokIdent, TokAssign, TokIdent, TokConcat, TokIdent, TokNewline, TokEOF,
	}
	got := kinds(toks)
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("token %d = %v (%q), want %v", i, got[i], toks[i].Text, want[i])
		}
	}
	if toks[4].Text != "++" {
		t.Errorf("concat token text = %q, want ++", toks[4].Text)
	}
}

func TestBodyLexerConcatIsNotTwoPlus(t *testing.T) {
	// `+ +` is two additive tokens; `++` is one concat token; `+++` is a
	// concat followed by a plus. The lexer must not merge or split these by
	// accident.
	cases := []struct {
		src  string
		want []TokenKind
	}{
		{"a + + b", []TokenKind{TokIdent, TokPlus, TokPlus, TokIdent, TokEOF}},
		{"a ++ b", []TokenKind{TokIdent, TokConcat, TokIdent, TokEOF}},
		{"a +++ b", []TokenKind{TokIdent, TokConcat, TokPlus, TokIdent, TokEOF}},
		{"a++b", []TokenKind{TokIdent, TokConcat, TokIdent, TokEOF}},
	}
	for _, tt := range cases {
		t.Run(tt.src, func(t *testing.T) {
			got := kinds(lexBodyAll(t, tt.src))
			if len(got) != len(tt.want) {
				t.Fatalf("got %v, want %v", got, tt.want)
			}
			for i := range tt.want {
				if got[i] != tt.want[i] {
					t.Errorf("token %d = %v, want %v", i, got[i], tt.want[i])
				}
			}
		})
	}
}

func TestBodyLexerConcatContinuesLine(t *testing.T) {
	for _, src := range []string{"let s = a ++\nb\n", "let s = a\n++ b\n"} {
		toks := lexBodyAll(t, src)
		for _, tok := range toks {
			if tok.Kind == TokNewline && tok.Line == 1 {
				t.Errorf("%q: unexpected statement boundary at end of line 1", src)
			}
		}
	}
}

func TestLexConcatOutsideBodyIsRejected(t *testing.T) {
	l := NewLexer([]byte("++"))
	tok := l.Next()
	if tok.Kind != TokInvalid {
		t.Fatalf("top-level `++` = %v, want invalid", tok.Kind)
	}
	if l.Err() == nil || !strings.Contains(l.Err().Msg, "++") {
		t.Fatalf("lex error = %v, want an `unexpected ++` diagnostic", l.Err())
	}
}
