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
// The M7 body grammar is newline-sensitive:
//
//	Body   := Stmt* (Expr | IfExpr)?
//	Stmt   := LetStmt | CallStmt | IfStmt
//	LetStmt := "let" NAME (":" Type)? "=" Expr
//	CallStmt := Postfix                      # value discarded, must be a call
//	IfStmt := IfExpr                          # value discarded
//	Expr   := Binary precedence climbing over Unary/Postfix/Atom
//	IfExpr := "if" Expr "{" Body "}" ("else" ("if" ... | "{" Body "}"))?
//
// A newline ends a statement unless the line ends with a binary operator or an
// open paren, or the next line begins with a binary operator or a closing
// paren (the Python-shaped continuation rule, pinned in docs/GRAMMAR.md).
//
// A body with statements and no final expression is rejected: the last
// expression is the implicit return, so leaving it out would silently discard
// the work of the bindings. The exception is an empty body.
func ParseBody(text string, line, col int) (*Body, *belayerr.Err) {
	p := &parser{filename: "<body>", lx: NewBodyLexerAt([]byte(text), line, col)}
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
	b := p.parseStmtList(TokEOF, "body")
	if p.err != nil {
		return b
	}
	if !b.HasResult && len(b.Stmts) > 0 {
		p.fail(p.peek(), "body must end with a return expression",
			"after statements, end the body with the expression to return",
			"or delete the trailing statements")
	}
	return b
}

// parseStmtList parses statements until term (TokEOF for a top-level body,
// TokRBrace for an if/else branch). The last expression of the list becomes
// the list's value; a non-final expression must be a bare call or an if.
func (p *parser) parseStmtList(term TokenKind, what string) *Body {
	b := &Body{}
	for p.err == nil {
		p.skipNewlines()
		switch p.peek().Kind {
		case term, TokEOF:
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
			p.skipNewlines()
			if p.peek().Kind == term || p.peek().Kind == TokEOF {
				p.requireValue(e)
				b.Result = e
				b.HasResult = true
				return b
			}
			switch x := e.(type) {
			case *CallBodyExpr:
				line, col := bodyExprPos(x)
				b.Stmts = append(b.Stmts, Stmt{Kind: StmtExpr, Value: e, Line: line, Col: col})
			case *IfExpr:
				b.Stmts = append(b.Stmts, Stmt{Kind: StmtIf, If: x, Line: x.Line, Col: x.Col})
			default:
				t := p.peek()
				p.fail(t, "only a final expression can stand alone as a statement",
					"a statement is `let name = expr`, a bare call, or an `if`",
					"if you meant to return this value, move it to the end of the "+what,
					"found "+describeToken(t)+" after the expression")
				return b
			}
		}
	}
	return b
}

func (p *parser) parseLet() *Stmt {
	lt := p.next() // let
	st := &Stmt{Kind: StmtLet, Line: lt.Line, Col: lt.Col}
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
	p.requireValue(st.Value)
	return st
}

// parseBodyExpr parses one expression with the pinned precedence table.
func (p *parser) parseBodyExpr() BodyExpr { return p.parseBinary(PrecIfExpr) }

// parseBinary is precedence climbing. A left-associative operator recurses
// with prec+1 on the right; a right-associative one recurses with prec.
func (p *parser) parseBinary(minPrec int) BodyExpr {
	left := p.parseUnary()
	if left == nil || p.err != nil {
		return nil
	}
	for {
		spec, ok := binaryOpFor(p.peek().Kind)
		if !ok || spec.Prec < minPrec {
			return left
		}
		p.next()
		nextMin := spec.Prec + 1
		if spec.RightAssoc {
			nextMin = spec.Prec
		}
		right := p.parseBinary(nextMin)
		if right == nil || p.err != nil {
			return left
		}
		line, col := bodyExprPos(left)
		left = &BinExpr{Op: spec.Op, Left: left, Right: right, Line: line, Col: col}
	}
}

// binaryOpFor maps a token kind to its pinned operator spec.
func binaryOpFor(k TokenKind) (OpSpec, bool) {
	var op string
	switch k {
	case TokImplies:
		op = "implies"
	case TokOr:
		op = "or"
	case TokAnd:
		op = "and"
	case TokEQ:
		op = "=="
	case TokNEQ:
		op = "!="
	case TokLT:
		op = "<"
	case TokLE:
		op = "<="
	case TokPlus:
		op = "+"
	case TokMinus:
		op = "-"
	case TokStar:
		op = "*"
	default:
		return OpSpec{}, false
	}
	return LookupBinaryOp(op)
}

func (p *parser) parseUnary() BodyExpr {
	if p.peek().Kind == TokMinus {
		t := p.next()
		operand := p.parseUnary()
		if operand == nil || p.err != nil {
			return nil
		}
		return &UnaryExpr{Op: "-", Operand: operand, Line: t.Line, Col: t.Col}
	}
	return p.parsePostfix()
}

// parsePostfix parses an atom followed by any number of calls and field
// selections. Postfix binds tighter than every infix operator.
func (p *parser) parsePostfix() BodyExpr {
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
		// Grouping is encoded in the tree shape; canonical rendering
		// re-inserts only the parentheses precedence requires.
		return inner
	case TokIf:
		return p.parseIf()
	case TokLet:
		p.fail(t, "expected an expression",
			"`let` starts a binding; a return expression cannot be a binding")
		return nil
	default:
		p.fail(t, "expected an expression",
			"expressions are symbols, literals, atoms, calls, operators, `if`, or `...` holes",
			"found "+describeToken(t))
		return nil
	}
}

// parseIf parses `if COND { ... } else ...`. The condition uses the body
// expression language, which already includes arithmetic and comparisons.
func (p *parser) parseIf() BodyExpr {
	t := p.next() // if
	cond := p.parseBodyExpr()
	if cond == nil || p.err != nil {
		return nil
	}
	p.requireValue(cond)
	if !p.want(TokLBrace, "`{` after the if condition",
		"an if is `if cond { ... } else { ... }`") {
		return nil
	}
	then := p.parseStmtList(TokRBrace, "if branch")
	if p.err != nil {
		return nil
	}
	if !p.want(TokRBrace, "`}` closing the if block") {
		return nil
	}
	ie := &IfExpr{Cond: cond, Then: then, Line: t.Line, Col: t.Col}

	// `else` may sit on the line after the closing brace.
	p.skipNewlines()
	if !p.accept(TokElse) {
		return ie
	}
	p.skipNewlines()
	if p.peek().Kind == TokIf {
		inner := p.parseIf()
		if inner == nil || p.err != nil {
			return nil
		}
		ie.Else = &Body{Result: inner, HasResult: true}
		return ie
	}
	if !p.want(TokLBrace, "`{` after `else`",
		"write `else { ... }` or `else if ...`") {
		return nil
	}
	els := p.parseStmtList(TokRBrace, "else branch")
	if p.err != nil {
		return nil
	}
	if !p.want(TokRBrace, "`}` closing the else block") {
		return nil
	}
	ie.Else = els
	return ie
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

// requireValue rejects constructs that only make sense in statement position
// when they are used where a value is expected. In v1 the only such construct
// is an `if` with no `else`: an expression must cover every branch.
func (p *parser) requireValue(e BodyExpr) {
	if e == nil || p.err != nil {
		return
	}
	switch x := e.(type) {
	case *IfExpr:
		if x.Else == nil {
			p.fail(Token{Kind: TokIf, Text: "if", Line: x.Line, Col: x.Col},
				"`if` used as an expression needs an `else` branch",
				"add `else { ... }`, or use the `if` as a statement before the final expression")
			return
		}
		p.requireValue(x.Cond)
		p.requireBranchValue(x.Then, x)
		p.requireBranchValue(x.Else, x)
	case *BinExpr:
		p.requireValue(x.Left)
		p.requireValue(x.Right)
	case *UnaryExpr:
		p.requireValue(x.Operand)
	case *CallBodyExpr:
		p.requireValue(x.Callee)
		for _, a := range x.Args {
			p.requireValue(a)
		}
	case *FieldBodyExpr:
		p.requireValue(x.Recv)
	case *ParenBodyExpr:
		p.requireValue(x.Inner)
	}
}

func (p *parser) requireBranchValue(b *Body, at *IfExpr) {
	if b == nil {
		return
	}
	if !b.HasResult {
		p.fail(Token{Kind: TokIf, Text: "if", Line: at.Line, Col: at.Col},
			"`if` used as an expression needs a value in every branch",
			"end each branch with an expression")
		return
	}
	p.requireValue(b.Result)
}

func (p *parser) skipNewlines() {
	for p.peek().Kind == TokNewline {
		p.next()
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
	case *BinExpr:
		return x.Line, x.Col
	case *UnaryExpr:
		return x.Line, x.Col
	case *IfExpr:
		return x.Line, x.Col
	case *HoleExpr:
		return x.Line, x.Col
	case *ParenBodyExpr:
		return bodyExprPos(x.Inner)
	}
	return 1, 1
}

// RenderBody renders a parsed body in canonical form: one statement per line,
// then the final expression. Indentation is relative to column zero; the
// formatter adds the enclosing indentation. Nested blocks are indented two
// spaces per level.
func RenderBody(b *Body) string { return renderBodyAt(b, 0) }

func renderBodyAt(b *Body, indent int) string {
	if b == nil {
		return ""
	}
	pad := strings.Repeat(" ", indent)
	lines := make([]string, 0, len(b.Stmts)+1)
	for _, st := range b.Stmts {
		switch st.Kind {
		case StmtExpr:
			lines = append(lines, pad+RenderBodyExpr(st.Value))
		case StmtIf:
			lines = append(lines, renderIfAt(st.If, indent))
		default:
			s := pad + "let " + st.Name
			if st.Ann != nil {
				s += ": " + st.Ann.String()
			}
			s += " = " + RenderBodyExpr(st.Value)
			lines = append(lines, s)
		}
	}
	if b.HasResult {
		if ie, ok := b.Result.(*IfExpr); ok {
			lines = append(lines, renderIfAt(ie, indent))
		} else {
			lines = append(lines, pad+RenderBodyExpr(b.Result))
		}
	}
	return strings.Join(lines, "\n")
}

// renderIfAt renders an if/else at the given indentation. `else if` chains
// stay on one line, matching the canonical form.
func renderIfAt(ie *IfExpr, indent int) string {
	if ie == nil {
		return ""
	}
	pad := strings.Repeat(" ", indent)
	s := pad + "if " + RenderBodyExpr(ie.Cond) + " " + blockText(ie.Then, indent)
	if ie.Else != nil {
		if nested, ok := elseIf(ie.Else); ok {
			s += " else " + strings.TrimPrefix(renderIfAt(nested, indent), pad)
		} else {
			s += " else " + blockText(ie.Else, indent)
		}
	}
	return s
}

// elseIf reports whether an else body is exactly one nested if expression, the
// encoding used for `else if` chains.
func elseIf(b *Body) (*IfExpr, bool) {
	if b == nil || len(b.Stmts) != 0 || !b.HasResult {
		return nil, false
	}
	ie, ok := b.Result.(*IfExpr)
	return ie, ok
}

// blockText renders a branch block: `{}` when empty, otherwise braces around
// a body indented one level deeper.
func blockText(b *Body, indent int) string {
	inner := renderBodyAt(b, indent+2)
	if inner == "" {
		return "{}"
	}
	return "{\n" + inner + "\n" + strings.Repeat(" ", indent) + "}"
}

// RenderBodyExpr renders one body expression with the minimal parentheses the
// pinned precedence table requires.
func RenderBodyExpr(e BodyExpr) string { return renderExprPrec(e, PrecIfExpr) }

func renderExprPrec(e BodyExpr, minPrec int) string {
	switch x := e.(type) {
	case *SymExpr:
		return x.Name
	case *AtomExpr:
		return x.Name
	case *LitBodyExpr:
		return renderBodyLit(x)
	case *HoleExpr:
		return "..."
	case *ParenBodyExpr:
		return renderExprPrec(x.Inner, minPrec)
	case *UnaryExpr:
		s := x.Op + renderExprPrec(x.Operand, PrecUnary)
		if PrecUnary < minPrec {
			return "(" + s + ")"
		}
		return s
	case *BinExpr:
		spec, ok := LookupBinaryOp(x.Op)
		if !ok {
			spec = OpSpec{Op: x.Op, Prec: PrecCompare}
		}
		leftMin := spec.Prec
		rightMin := spec.Prec + 1
		if spec.RightAssoc {
			// A right-associative operator groups to the right, so a
			// same-precedence LEFT operand needs parentheses and a
			// same-precedence right operand does not.
			leftMin = spec.Prec + 1
			rightMin = spec.Prec
		}
		left := renderExprPrec(x.Left, leftMin)
		right := renderExprPrec(x.Right, rightMin)
		s := left + " " + x.Op + " " + right
		if spec.Prec < minPrec {
			return "(" + s + ")"
		}
		return s
	case *IfExpr:
		s := renderIfAt(x, 0)
		if minPrec > PrecIfExpr {
			return "(" + s + ")"
		}
		return s
	case *CallBodyExpr:
		callee := renderExprPrec(x.Callee, PrecPostfix)
		args := make([]string, len(x.Args))
		for i, a := range x.Args {
			args[i] = renderExprPrec(a, PrecIfExpr)
		}
		s := callee + "(" + strings.Join(args, ", ") + ")"
		if PrecPostfix < minPrec {
			return "(" + s + ")"
		}
		return s
	case *FieldBodyExpr:
		s := renderExprPrec(x.Recv, PrecPostfix) + "." + x.Name
		if PrecPostfix < minPrec {
			return "(" + s + ")"
		}
		return s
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
				Kind:  st.Kind,
				Name:  st.Name,
				Ann:   st.Ann,
				Value: stripBodyExpr(st.Value),
				If:    stripIf(st.If),
			}
		}
	}
	if b.Result != nil {
		out.Result = stripBodyExpr(b.Result)
	}
	return out
}

func stripIf(x *IfExpr) *IfExpr {
	if x == nil {
		return nil
	}
	return &IfExpr{
		Cond: stripBodyExpr(x.Cond),
		Then: stripBody(x.Then),
		Else: stripBody(x.Else),
	}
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
	case *BinExpr:
		return &BinExpr{Op: x.Op, Left: stripBodyExpr(x.Left), Right: stripBodyExpr(x.Right)}
	case *UnaryExpr:
		return &UnaryExpr{Op: x.Op, Operand: stripBodyExpr(x.Operand)}
	case *IfExpr:
		return stripIf(x)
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

// HasBodyComment reports whether raw contains a `#` comment outside a string
// literal. Comments are not represented in the parsed AST, so a body with one
// keeps its raw text for formatting.
func HasBodyComment(raw string) bool {
	inString := false
	for i := 0; i < len(raw); i++ {
		c := raw[i]
		if inString {
			if c == '\\' {
				i++
				continue
			}
			if c == '"' {
				inString = false
			}
			continue
		}
		switch c {
		case '"':
			inString = true
		case '#':
			return true
		}
	}
	return false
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
