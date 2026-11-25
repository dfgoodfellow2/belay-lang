package syntax

import (
	"strconv"
	"strings"

	belayerr "github.com/belay-lang/belay/errors"
)

// ParseBody parses the bytes between a body's braces into statements plus one
// final expression. line and col are the 1-based coordinates of the first byte
// of text in the enclosing file, so every body diagnostic points at the real
// source position even though the body was captured as one opaque token.
//
// The grammar is deliberately small and operator-free:
//
//	Body  := Stmt* Expr?
//	Stmt  := "let" NAME (":" Type)? "=" Expr
//	Expr  := Sym | Literal | Atom | "(" Expr ")" | Expr "(" Args ")" | Expr "." NAME | "..."
//
// A body with statements and no final expression is rejected: the last
// expression is the implicit return, so leaving it out would silently discard
// the work of the bindings.
func ParseBody(text string, line, col int) (*Body, *belayerr.Err) {
	p := &parser{filename: "<body>", lx: NewLexerAt([]byte(text), line, col)}
	b := p.parseBodyText()
	if p.err == nil {
		if lexErr := p.lx.Err(); lexErr != nil {
			p.err = lexErr
		}
	}
	if p.err != nil {
		return nil, p.err
	}
	return b, nil
}

func (p *parser) parseBodyText() *Body {
	b := &Body{}
	for p.err == nil {
		switch p.peek().Kind {
		case TokEOF:
			if len(b.Stmts) > 0 {
				p.fail(p.peek(), "body must end with a return expression",
					"after `let` bindings, end the body with the expression to return",
					"or delete the trailing `let` bindings")
			}
			return b
		case TokLet:
			if st := p.parseLet(); st != nil {
				b.Stmts = append(b.Stmts, *st)
			}
		default:
			e := p.parseBodyExpr()
			if e == nil || p.err != nil {
				return b
			}
			b.Result = e
			b.HasResult = true
			if p.peek().Kind != TokEOF {
				t := p.peek()
				p.fail(t, "unexpected "+describeToken(t)+" after the return expression",
					"a body is `let` bindings followed by exactly one final expression")
			}
			return b
		}
	}
	return b
}

func (p *parser) parseLet() *Stmt {
	lt := p.next() // let
	st := &Stmt{Line: lt.Line, Col: lt.Col}
	if p.peek().Kind != TokIdent {
		p.fail(p.peek(), "expected a binding name after `let`", "found "+describeToken(p.peek()))
		return nil
	}
	st.Name = p.next().Text
	if p.accept(TokColon) {
		t := p.peek()
		st.AnnLine, st.AnnCol = t.Line, t.Col
		st.Ann = p.parseType()
		if p.err != nil {
			return nil
		}
	}
	if !p.want(TokAssign, "`=` after the binding name",
		"a statement is `let name = expression` or `let name: Type = expression`") {
		return nil
	}
	st.Value = p.parseBodyExpr()
	if p.err != nil {
		return nil
	}
	return st
}

// parseBodyExpr parses a postfix expression: one atom followed by any number of
// call and field applications.
func (p *parser) parseBodyExpr() BodyExpr {
	e := p.parseBodyAtom()
	if e == nil || p.err != nil {
		return nil
	}
	for {
		switch {
		case p.peek().Kind == TokLParen:
			p.next()
			args := p.parseBodyArgs()
			if p.err != nil {
				return nil
			}
			line, col := bodyExprPos(e)
			e = &CallBodyExpr{Callee: e, Args: args, Line: line, Col: col}
		case p.peek().Kind == TokPath && strings.HasPrefix(p.peek().Text, "."):
			t := p.next()
			e = &FieldBodyExpr{
				Recv: e,
				Name: strings.TrimPrefix(t.Text, "."),
				Line: t.Line,
				Col:  t.Col,
			}
		default:
			return e
		}
	}
}

func (p *parser) parseBodyAtom() BodyExpr {
	t := p.peek()
	switch t.Kind {
	case TokEllipsis:
		p.next()
		return &HoleExpr{Line: t.Line, Col: t.Col}
	case TokString:
		p.next()
		return &LitBodyExpr{Kind: LitString, Text: t.Text, Line: t.Line, Col: t.Col}
	case TokInt:
		p.next()
		return &LitBodyExpr{Kind: LitInt, Text: t.Text, Line: t.Line, Col: t.Col}
	case TokIdent:
		p.next()
		return &SymExpr{Name: t.Text, Line: t.Line, Col: t.Col}
	case TokPath:
		p.next()
		if strings.HasPrefix(t.Text, ".") {
			return &AtomExpr{Name: t.Text, Line: t.Line, Col: t.Col}
		}
		return &SymExpr{Name: t.Text, Line: t.Line, Col: t.Col}
	case TokLParen:
		p.next()
		inner := p.parseBodyExpr()
		if p.err != nil {
			return nil
		}
		if !p.want(TokRParen, "`)` closing the parenthesized expression") {
			return nil
		}
		return &ParenBodyExpr{Inner: inner}
	case TokLet:
		p.fail(t, "expected an expression",
			"`let` starts a binding; a return expression cannot be a binding")
		return nil
	default:
		p.fail(t, "expected an expression",
			"expressions are symbols, literals, atoms, calls, or `...` holes",
			"found "+describeToken(t))
		return nil
	}
}

func (p *parser) parseBodyArgs() []BodyExpr {
	if p.peek().Kind == TokRParen {
		p.next()
		return nil
	}
	var args []BodyExpr
	for {
		arg := p.parseBodyExpr()
		if p.err != nil {
			return args
		}
		args = append(args, arg)
		if p.accept(TokComma) {
			if p.peek().Kind == TokRParen {
				p.next()
				return args
			}
			continue
		}
		p.expect(TokRParen, "`,` or `)` after the call argument")
		return args
	}
}

func bodyExprPos(e BodyExpr) (int, int) {
	switch x := e.(type) {
	case *SymExpr:
		return x.Line, x.Col
	case *AtomExpr:
		return x.Line, x.Col
	case *LitBodyExpr:
		return x.Line, x.Col
	case *CallBodyExpr:
		return x.Line, x.Col
	case *FieldBodyExpr:
		return x.Line, x.Col
	case *HoleExpr:
		return x.Line, x.Col
	case *ParenBodyExpr:
		return bodyExprPos(x.Inner)
	}
	return 1, 1
}

// RenderBody renders a parsed body in canonical form: one `let` per line, then
// the final expression. Indentation is added by the formatter.
func RenderBody(b *Body) string {
	if b == nil {
		return ""
	}
	lines := make([]string, 0, len(b.Stmts)+1)
	for _, st := range b.Stmts {
		s := "let " + st.Name
		if st.Ann != nil {
			s += ": " + st.Ann.String()
		}
		s += " = " + RenderBodyExpr(st.Value)
		lines = append(lines, s)
	}
	if b.HasResult {
		lines = append(lines, RenderBodyExpr(b.Result))
	}
	return strings.Join(lines, "\n")
}

// RenderBodyExpr renders one body expression.
func RenderBodyExpr(e BodyExpr) string {
	switch x := e.(type) {
	case *SymExpr:
		return x.Name
	case *AtomExpr:
		return x.Name
	case *LitBodyExpr:
		return renderBodyLit(x)
	case *CallBodyExpr:
		args := make([]string, len(x.Args))
		for i, a := range x.Args {
			args[i] = RenderBodyExpr(a)
		}
		return RenderBodyExpr(x.Callee) + "(" + strings.Join(args, ", ") + ")"
	case *FieldBodyExpr:
		return RenderBodyExpr(x.Recv) + "." + x.Name
	case *HoleExpr:
		return "..."
	case *ParenBodyExpr:
		return "(" + RenderBodyExpr(x.Inner) + ")"
	}
	return ""
}

func renderBodyLit(l *LitBodyExpr) string {
	if l.Kind == LitString {
		return strconv.Quote(l.Text)
	}
	return l.Text
}

// stripBody returns a copy of b with every source position zeroed. The parser
// stores this copy in the declaration so two parses of the same canonical body
// compare equal, while the checker re-parses the original text separately to
// recover real file positions.
func stripBody(b *Body) *Body {
	if b == nil {
		return nil
	}
	out := &Body{HasResult: b.HasResult}
	if len(b.Stmts) > 0 {
		out.Stmts = make([]Stmt, len(b.Stmts))
		for i, st := range b.Stmts {
			out.Stmts[i] = Stmt{
				Name:  st.Name,
				Ann:   st.Ann,
				Value: stripBodyExpr(st.Value),
			}
		}
	}
	if b.Result != nil {
		out.Result = stripBodyExpr(b.Result)
	}
	return out
}

func stripBodyExpr(e BodyExpr) BodyExpr {
	switch x := e.(type) {
	case *SymExpr:
		return &SymExpr{Name: x.Name}
	case *AtomExpr:
		return &AtomExpr{Name: x.Name}
	case *LitBodyExpr:
		return &LitBodyExpr{Kind: x.Kind, Text: x.Text}
	case *CallBodyExpr:
		args := make([]BodyExpr, len(x.Args))
		for i, a := range x.Args {
			args[i] = stripBodyExpr(a)
		}
		return &CallBodyExpr{Callee: stripBodyExpr(x.Callee), Args: args}
	case *FieldBodyExpr:
		return &FieldBodyExpr{Recv: stripBodyExpr(x.Recv), Name: x.Name}
	case *HoleExpr:
		return &HoleExpr{}
	case *ParenBodyExpr:
		return &ParenBodyExpr{Inner: stripBodyExpr(x.Inner)}
	}
	return e
}

// quoteString renders a string literal with Go's escaping rules, matching the
// formatter's rendering of literals and type literals.
func quoteString(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"':
			b.WriteString(`\"`)
		case '\\':
			b.WriteString(`\\`)
		case '\n':
			b.WriteString(`\n`)
		case '\t':
			b.WriteString(`\t`)
		case '\r':
			b.WriteString(`\r`)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}

// BlockSite is one captured block body together with the absolute position of
// its first byte. The checker re-lexes Text at Line/Col so diagnostics from
// inside a body point at the enclosing file, not at a detached snippet.
type BlockSite struct {
	Text string
	Line int
	Col  int
}

// BlockSites returns the block bodies of src in source order. Because the
// lexer captures each `{ ... }` as one token, a TokBody can only occur at a
// declaration body; nested braces live inside its Text.
func BlockSites(src []byte) []BlockSite {
	lx := NewLexer(src)
	var sites []BlockSite
	for {
		t := lx.Next()
		if t.Kind == TokEOF {
			return sites
		}
		if t.Kind == TokBody {
			sites = append(sites, BlockSite{Text: t.Text, Line: t.Line, Col: t.Col})
		}
	}
}

// DeclSite is the position of one top-level declaration keyword.
type DeclSite struct {
	Kind TokenKind
	Line int
	Col  int
}

// DeclSites returns the keyword position of every declaration in src, in source
// order. The registry pragma is not a declaration and is excluded.
func DeclSites(src []byte) []DeclSite {
	lx := NewLexer(src)
	var sites []DeclSite
	for {
		t := lx.Next()
		if t.Kind == TokEOF {
			return sites
		}
		switch t.Kind {
		case TokFn, TokRoute, TokForeign, TokVerb, TokLaw, TokScope:
			sites = append(sites, DeclSite{Kind: t.Kind, Line: t.Line, Col: t.Col})
		}
	}
}
