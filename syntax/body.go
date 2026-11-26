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
// The M9 body grammar is newline-sensitive:
//
//	Body     := Stmt* (Expr | WhenExpr)?
//	Stmt      := LetStmt | CallStmt | WhenStmt
//	LetStmt   := "let" NAME (":" Type)? "=" Expr
//	CallStmt  := Postfix                      # value discarded, must be a call
//	WhenStmt  := WhenExpr                     # value discarded
//	Expr      := Binary precedence climbing over Unary/Postfix/Atom
//	WhenExpr  := "when" Citation "{" Body "}" ("else" (WhenExpr | "{" Body "}"))?
//	Citation  := NAME ("(" ConditionArgs ")")?  # Bool verb or Bool symbol
//
// `if`/`else` are retired. The lexer still emits TokIf/TokElse so this parser
// can reject them with the migration diagnostic instead of treating the old
// keywords as ordinary identifiers.
//
// A newline ends a statement unless the line ends with a binary operator or an
// open paren, or the next line begins with a binary operator or a closing
// paren (the Python-shaped continuation rule, pinned in docs/GRAMMAR.md).//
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
		case TokIf, TokElse:
			p.legacyIfElse(p.peek())
			return b
		case TokDispatch:
			if d := p.parseDispatchStmt(); d != nil {
				b.Stmts = append(b.Stmts, Stmt{Kind: StmtDispatch, Dispatch: d, Line: d.Line, Col: d.Col})
			} else {
				return b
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
			case *WhenExpr:
				b.Stmts = append(b.Stmts, Stmt{Kind: StmtWhen, When: x, Line: x.Line, Col: x.Col})
			case *IfExpr:
				// Retired node: the parser never builds one.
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
		opTok := p.peek()
		spec, ok := binaryOpFor(opTok.Kind)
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
		if (spec.Op == "/" || spec.Op == "%") && isZeroBodyExpr(right) {
			p.fail(Token{Kind: opTok.Kind, Text: spec.Op, Line: opTok.Line, Col: opTok.Col},
				"division by zero",
				"the divisor is the literal 0; division by a literal zero is never defined",
				"use a non-zero literal, or compute the divisor from a value",
				"a symbolic divisor is a runtime E_RUNTIME when it evaluates to 0 and a bitblast-tier VC assumption otherwise")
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
	case TokConcat:
		op = "++"
	case TokMinus:
		op = "-"
	case TokStar:
		op = "*"
	case TokSlash:
		op = "/"
	case TokPercent:
		op = "%"
	default:
		return OpSpec{}, false
	}
	return LookupBinaryOp(op)
}

// isZeroBodyExpr reports whether a body term is the literal integer zero,
// including a negated literal (`-0`). It is used for the parse-time
// division-by-literal-zero diagnostic; a computed expression is not folded.
func isZeroBodyExpr(e BodyExpr) bool {
	switch x := e.(type) {
	case *LitBodyExpr:
		return x.Kind == LitInt && x.Text == "0"
	case *UnaryExpr:
		return x.Op == "-" && isZeroBodyExpr(x.Operand)
	}
	return false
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
	case TokWhen:
		return p.parseWhen()
	case TokLBrace:
		return p.parseUpdate()
	case TokLBracket:
		return p.parseBracketLiteral()
	case TokIf, TokElse:
		p.legacyIfElse(t)
		return nil
	case TokDispatch:
		p.fail(t, "`dispatch` is a statement, not an expression",
			"a dispatch covers a partition with `when` cases and discards branch values",
			"put it before the body's final expression")
		return nil
	case TokLet:
		p.fail(t, "expected an expression",
			"`let` starts a binding; a return expression cannot be a binding")
		return nil
	default:
		p.fail(t, "expected an expression",
			"expressions are symbols, literals, atoms, calls, operators, `when`, or `...` holes",
			"found "+describeToken(t))
		return nil
	}
}

// parseBracketLiteral parses the whole bracket family in expression position:
// `[a, b]` (list), `[k: v, ...]` (map), `[:]` (empty map), `[]` (empty list),
// and `[body for x in source where cond]` (comprehension). Braces remain blocks
// and record updates only; the bracket is the collection shape. The
// disambiguator is a colon per pair: a first expression followed by `:` is a
// map, a first expression followed by `for` is a comprehension, anything else
// is a list.
func (p *parser) parseBracketLiteral() BodyExpr {
	open := p.next() // [
	p.skipNewlines()

	if p.peek().Kind == TokColon {
		// `[:]` is the empty map.
		p.next()
		p.skipNewlines()
		if !p.want(TokRBracket, "`]` closing the empty map `[:]`",
			"the empty map literal is written `[:]`; the empty list is `[]`") {
			return nil
		}
		return &MapExpr{Line: open.Line, Col: open.Col}
	}
	if p.peek().Kind == TokRBracket {
		p.next()
		return &ListExpr{Line: open.Line, Col: open.Col}
	}

	first := p.parseBodyExpr()
	if p.err != nil {
		return nil
	}
	p.skipNewlines()

	if p.peek().Kind == TokFor {
		return p.parseComprehension(open, first)
	}
	if p.peek().Kind == TokColon {
		return p.parseMapEntries(open, first)
	}
	return p.parseListElems(open, first)
}

// parseListElems continues a list literal after its first element.
func (p *parser) parseListElems(open Token, first BodyExpr) BodyExpr {
	elems := []BodyExpr{first}
	for {
		p.skipNewlines()
		if p.accept(TokRBracket) {
			return &ListExpr{Elems: elems, Line: open.Line, Col: open.Col}
		}
		if !p.want(TokComma, "`,` or `]` after a list element",
			"a list literal is `[expr, ...]`; a map literal pairs each key with `: value`") {
			return nil
		}
		p.skipNewlines()
		if p.accept(TokRBracket) {
			return &ListExpr{Elems: elems, Line: open.Line, Col: open.Col}
		}
		e := p.parseBodyExpr()
		if p.err != nil {
			return nil
		}
		elems = append(elems, e)
	}
}

// parseMapEntries continues a map literal after its first key expression, which
// is followed by `:`. Keys and values are full body expressions.
func (p *parser) parseMapEntries(open Token, firstKey BodyExpr) BodyExpr {
	m := &MapExpr{Line: open.Line, Col: open.Col}
	key := firstKey
	for {
		if !p.want(TokColon, "`:` after a map key",
			"a map literal is `[key: value, ...]`; a list literal has no colons") {
			return nil
		}
		p.skipNewlines()
		value := p.parseBodyExpr()
		if p.err != nil {
			return nil
		}
		line, col := bodyExprPos(key)
		m.Entries = append(m.Entries, MapEntry{Key: key, Value: value, Line: line, Col: col})
		p.skipNewlines()
		if p.accept(TokRBracket) {
			return m
		}
		if !p.want(TokComma, "`,` or `]` after a map entry",
			"a map literal is `[key: value, ...]`") {
			return nil
		}
		p.skipNewlines()
		if p.accept(TokRBracket) {
			return m
		}
		key = p.parseBodyExpr()
		if p.err != nil {
			return nil
		}
		p.skipNewlines()
	}
}

// parseComprehension parses `[body for x in source where cond]` after the body
// expression and the `for` keyword. The filter is optional; when present it is
// a Bool body expression (data filtering, not control flow).
func (p *parser) parseComprehension(open Token, body BodyExpr) BodyExpr {
	p.next() // for
	name := p.expectIdent("comprehension variable name")
	if p.err != nil {
		return nil
	}
	if !p.want(TokIn, "`in` and a list expression after the comprehension variable",
		"a comprehension is `[expr for x in xs where cond]`") {
		return nil
	}
	p.skipNewlines()
	source := p.parseBodyExpr()
	if p.err != nil {
		return nil
	}
	c := &ComprehensionExpr{
		Body:   body,
		Var:    name,
		Source: source,
		Line:   open.Line,
		Col:    open.Col,
	}
	p.skipNewlines()
	if p.accept(TokWhere) {
		p.skipNewlines()
		c.Where = p.parseBodyExpr()
		if p.err != nil {
			return nil
		}
		p.skipNewlines()
	}
	if !p.want(TokRBracket, "`]` closing the comprehension",
		"a comprehension is `[expr for x in xs where cond]`") {
		return nil
	}
	return c
}

// parseUpdate parses `{ recv | field = value, ... }` in expression position.
// The braces are unambiguous: a block brace follows a when/fn/route head and is
// consumed by that parser, while an atom brace starts a record update.
func (p *parser) parseUpdate() BodyExpr {
	t := p.next() // {
	recv := p.parseBodyExpr()
	if p.err != nil {
		return nil
	}
	p.skipNewlines()
	if !p.want(TokPipe, "`|` after the record value in an update",
		"a record update is `{ recv | field = value, ... }`") {
		return nil
	}
	up := &UpdateExpr{Recv: recv, Line: t.Line, Col: t.Col}
	for p.err == nil {
		p.skipNewlines()
		if p.accept(TokRBrace) {
			return up
		}
		nameTok := p.peek()
		name := p.expectIdent("field name in the record update")
		if p.err != nil {
			return nil
		}
		if !p.want(TokAssign, "`=` after the updated field name") {
			return nil
		}
		value := p.parseBodyExpr()
		if p.err != nil {
			return nil
		}
		up.Fields = append(up.Fields, UpdateField{Name: name, Value: value, Line: nameTok.Line, Col: nameTok.Col})
		if p.accept(TokComma) {
			continue
		}
		p.skipNewlines()
		if p.peek().Kind == TokRBrace {
			p.next()
			return up
		}
		p.fail(p.peek(), "`,` or `}` after the updated field",
			"a record update lists `field = value` pairs")
		return nil
	}
	return nil
}

// parseWhen parses `when <citation> { ... } else { ... }`. The condition is a
// citation, so the body expression parser is used only to collect the maximal
// tokens and is then validated down to a VerbInstance.
func (p *parser) parseWhen() BodyExpr {
	t := p.next() // when
	cond, condLine, condCol, ok := p.parseCitation()
	if !ok || p.err != nil {
		return nil
	}
	if !p.want(TokLBrace, "`{` after the when condition",
		"a when is `when <citation> { ... } else { ... }`") {
		return nil
	}
	then := p.parseStmtList(TokRBrace, "when branch")
	if p.err != nil {
		return nil
	}
	if !p.want(TokRBrace, "`}` closing the when block") {
		return nil
	}
	we := &WhenExpr{Cond: cond, CondLine: condLine, CondCol: condCol, Then: then, Line: t.Line, Col: t.Col}

	// `else` may sit on the line after the closing brace.
	p.skipNewlines()
	if !p.accept(TokElse) {
		return we
	}
	p.skipNewlines()
	if p.peek().Kind == TokWhen {
		inner := p.parseWhen()
		if inner == nil || p.err != nil {
			return nil
		}
		we.Else = &Body{Result: inner, HasResult: true}
		return we
	}
	if p.peek().Kind == TokIf {
		p.legacyIfElse(p.peek())
		return nil
	}
	if !p.want(TokLBrace, "`{` after `else`",
		"write `else { ... }` or `else when <citation> { ... }`") {
		return nil
	}
	els := p.parseStmtList(TokRBrace, "else branch")
	if p.err != nil {
		return nil
	}
	if !p.want(TokRBrace, "`}` closing the else block") {
		return nil
	}
	we.Else = els
	return we
}

// parseCitation parses the condition of a when: a Bool verb instance or a
// Bool-typed symbol citation. It reuses the expression parser to consume the
// tokens, then rejects anything whose root is an operator.
func (p *parser) parseCitation() (VerbInstance, int, int, bool) {
	start := p.peek()
	e := p.parseBodyExpr()
	if e == nil || p.err != nil {
		return VerbInstance{}, start.Line, start.Col, false
	}
	line, col := bodyExprPos(e)
	switch x := e.(type) {
	case *SymExpr:
		return VerbInstance{Name: x.Name}, line, col, true
	case *CallBodyExpr:
		sym, ok := x.Callee.(*SymExpr)
		if !ok {
			p.conditionNotCitation(line, col)
			return VerbInstance{}, line, col, false
		}
		args, ok := p.citationArgs(x.Args)
		if !ok {
			return VerbInstance{}, line, col, false
		}
		return VerbInstance{Name: sym.Name, Args: args, HasArgs: true}, line, col, true
	case *HoleExpr:
		p.fail(Token{Kind: TokWhen, Text: "when", Line: line, Col: col},
			"a when condition must be a Bool citation, not a hole",
			"bind the hole first: `let c = ...`, then `when c { ... }`",
			"conditions are citations only; computation belongs in a `let`")
		return VerbInstance{}, line, col, false
	default:
		p.conditionNotCitation(line, col)
		return VerbInstance{}, line, col, false
	}
}

// citationArgs converts condition arguments. Argument positions are symbols,
// atoms, or literals, mirroring contract arguments; there is no nested
// expression sub-language in a citation.
func (p *parser) citationArgs(exprs []BodyExpr) ([]Arg, bool) {
	args := make([]Arg, 0, len(exprs))
	for _, e := range exprs {
		switch x := e.(type) {
		case *SymExpr:
			args = append(args, Arg{Kind: ArgSym, Value: x.Name})
		case *AtomExpr:
			args = append(args, Arg{Kind: ArgAtom, Value: x.Name})
		case *LitBodyExpr:
			if x.Kind == LitString {
				args = append(args, Arg{Kind: ArgLiteral, Lit: LitString, Value: x.Text})
			} else {
				args = append(args, Arg{Kind: ArgLiteral, Lit: LitInt, Value: x.Text})
			}
		default:
			line, col := bodyExprPos(e)
			p.fail(Token{Kind: TokWhen, Text: "when", Line: line, Col: col},
				"condition arguments are symbols, atoms, or literals",
				"move the computation into a `let` before the when",
				"or define a condition verb that names the computation",
				"conditions are citations only")
			return nil, false
		}
	}
	return args, true
}

// conditionNotCitation rejects an operator-rooted when condition and points at
// the migration path.
func (p *parser) conditionNotCitation(line, col int) {
	p.fail(Token{Kind: TokWhen, Text: "when", Line: line, Col: col},
		"a when condition must be a Bool citation, not an expression",
		"if/else was replaced by when/dispatch; run `belay migrate` to rewrite it",
		"move the computation to a `let` or a condition verb",
		"cite a Bool verb, e.g. `when is_positive(n) { ... }`, or a Bool symbol")
}

// legacyIfElse rejects the retired if/else keywords with a migration hint. The
// lexer still recognizes them so they never become accidental identifiers.
func (p *parser) legacyIfElse(t Token) {
	p.fail(t, "`if`/`else` was replaced by `when`/`dispatch`",
		"run `belay migrate` to rewrite if/else into the when form",
		"write `when <citation> { ... } else { ... }`; conditions are citations",
		"cite a Bool verb (e.g. `is_positive(n)`) or a Bool symbol")
}

// parseDispatchStmt parses `dispatch <subject> on <partition> { case* }`.
// Each case is `when <citation> { body }`; a case has no else, because the
// partition law is the totality claim.
func (p *parser) parseDispatchStmt() *DispatchStmt {
	t := p.next() // dispatch
	subject := p.expectQualified("dispatch subject")
	if p.err != nil {
		return nil
	}
	if !p.want(TokOn, "`on` and a partition name after the dispatch subject",
		"a dispatch is `dispatch x on <partition> { when v(x) { ... } ... }`") {
		return nil
	}
	pt := p.peek()
	partition := p.expectQualified("partition name")
	if p.err != nil {
		return nil
	}
	if !p.want(TokLBrace, "`{` opening the dispatch cases",
		"write `dispatch x on <partition> { when v(x) { ... } }`") {
		return nil
	}
	d := &DispatchStmt{
		Subject:       subject,
		Partition:     partition,
		PartitionLine: pt.Line,
		PartitionCol:  pt.Col,
		Line:          t.Line,
		Col:           t.Col,
	}
	for p.err == nil {
		p.skipNewlines()
		if p.accept(TokRBrace) {
			if len(d.Cases) == 0 {
				p.fail(t, "a dispatch needs at least one `when` case",
					"cite each verb of the partition law once")
				return nil
			}
			return d
		}
		if p.peek().Kind != TokWhen {
			p.fail(p.peek(), "expected a `when` case in the dispatch",
				"each case is `when <partition-verb>(subject) { ... }`",
				"found "+describeToken(p.peek()))
			return nil
		}
		wt := p.next() // when
		cond, condLine, condCol, ok := p.parseCitation()
		if !ok || p.err != nil {
			return nil
		}
		if !p.want(TokLBrace, "`{` after the dispatch case condition") {
			return nil
		}
		body := p.parseStmtList(TokRBrace, "dispatch case")
		if p.err != nil {
			return nil
		}
		if !p.want(TokRBrace, "`}` closing the dispatch case") {
			return nil
		}
		d.Cases = append(d.Cases, DispatchCase{
			Cond: cond, CondLine: condLine, CondCol: condCol,
			Body: body, Line: wt.Line, Col: wt.Col,
		})
	}
	return nil
}

func (p *parser) parseBodyArgs() []BodyExpr {
	if p.peek().Kind == TokRParen {
		p.next()
		return nil
	}
	var args []BodyExpr
	for {
		var arg BodyExpr
		if p.peek().Kind == TokIdent && p.peekN(1).Kind == TokColon {
			t := p.next()
			p.next() // colon
			value := p.parseBodyExpr()
			if p.err != nil {
				return args
			}
			arg = &NamedArgExpr{Name: t.Text, Value: value, Line: t.Line, Col: t.Col}
		} else {
			arg = p.parseBodyExpr()
			if p.err != nil {
				return args
			}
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
// when they are used where a value is expected. A `when` with no `else` is
// statement-only: an expression must cover every branch.
func (p *parser) requireValue(e BodyExpr) {
	if e == nil || p.err != nil {
		return
	}
	switch x := e.(type) {
	case *WhenExpr:
		if x.Else == nil {
			p.fail(Token{Kind: TokWhen, Text: "when", Line: x.Line, Col: x.Col},
				"`when` used as an expression needs an `else` branch",
				"add `else { ... }`, or use the `when` as a statement before the final expression")
			return
		}
		p.requireBranchValueAt(x.Then, x.Line, x.Col, "when")
		p.requireBranchValueAt(x.Else, x.Line, x.Col, "when")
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
	case *NamedArgExpr:
		p.requireValue(x.Value)
	case *UpdateExpr:
		p.requireValue(x.Recv)
		for _, f := range x.Fields {
			p.requireValue(f.Value)
		}
	case *ListExpr:
		for _, e := range x.Elems {
			p.requireValue(e)
		}
	case *MapExpr:
		for _, e := range x.Entries {
			p.requireValue(e.Key)
			p.requireValue(e.Value)
		}
	case *ComprehensionExpr:
		p.requireValue(x.Body)
		p.requireValue(x.Source)
		p.requireValue(x.Where)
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

func (p *parser) requireBranchValueAt(b *Body, line, col int, what string) {
	if b == nil {
		return
	}
	if !b.HasResult {
		p.fail(Token{Kind: TokWhen, Text: what, Line: line, Col: col},
			"`"+what+"` used as an expression needs a value in every branch",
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
	case *NamedArgExpr:
		return x.Line, x.Col
	case *UpdateExpr:
		return x.Line, x.Col
	case *ListExpr:
		return x.Line, x.Col
	case *MapExpr:
		return x.Line, x.Col
	case *ComprehensionExpr:
		return x.Line, x.Col
	case *BinExpr:
		return x.Line, x.Col
	case *UnaryExpr:
		return x.Line, x.Col
	case *IfExpr:
		return x.Line, x.Col
	case *WhenExpr:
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
		case StmtWhen:
			lines = append(lines, renderWhenAt(st.When, indent))
		case StmtDispatch:
			lines = append(lines, renderDispatchAt(st.Dispatch, indent))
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
		switch x := b.Result.(type) {
		case *IfExpr:
			lines = append(lines, renderIfAt(x, indent))
		case *WhenExpr:
			lines = append(lines, renderWhenAt(x, indent))
		default:
			lines = append(lines, pad+RenderBodyExpr(b.Result))
		}
	}
	return strings.Join(lines, "\n")
}

// renderWhenAt renders a when/else at the given indentation. `else when`
// chains stay on the closing-brace line, matching the canonical form.
func renderWhenAt(we *WhenExpr, indent int) string {
	if we == nil {
		return ""
	}
	pad := strings.Repeat(" ", indent)
	s := pad + "when " + we.Cond.Canonical() + " " + blockText(we.Then, indent)
	if we.Else != nil {
		if nested, ok := elseWhen(we.Else); ok {
			s += " else " + strings.TrimPrefix(renderWhenAt(nested, indent), pad)
		} else {
			s += " else " + blockText(we.Else, indent)
		}
	}
	return s
}

// renderDispatchAt renders a dispatch at the given indentation: the header,
// one indented `when` case per line, then the closing brace.
func renderDispatchAt(d *DispatchStmt, indent int) string {
	if d == nil {
		return ""
	}
	pad := strings.Repeat(" ", indent)
	casePad := strings.Repeat(" ", indent+2)
	var b strings.Builder
	b.WriteString(pad + "dispatch " + d.Subject + " on " + d.Partition + " {")
	for _, c := range d.Cases {
		b.WriteString("\n" + casePad + "when " + c.Cond.Canonical() + " " + blockText(c.Body, indent+2))
	}
	b.WriteString("\n" + pad + "}")
	return b.String()
}

// elseWhen reports whether an else body is exactly one nested when expression,
// the encoding used for `else when` chains.
func elseWhen(b *Body) (*WhenExpr, bool) {
	if b == nil || len(b.Stmts) != 0 || !b.HasResult {
		return nil, false
	}
	we, ok := b.Result.(*WhenExpr)
	return we, ok
}

// renderIfAt renders the retired if/else node. It is unreachable from the M9
// parser but kept with the type for historical tooling.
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
	case *WhenExpr:
		s := renderWhenAt(x, 0)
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
	case *NamedArgExpr:
		return x.Name + ": " + renderExprPrec(x.Value, PrecIfExpr)
	case *UpdateExpr:
		fields := make([]string, len(x.Fields))
		for i, f := range x.Fields {
			fields[i] = f.Name + " = " + renderExprPrec(f.Value, PrecIfExpr)
		}
		return "{ " + renderExprPrec(x.Recv, PrecIfExpr) + " | " + strings.Join(fields, ", ") + " }"
	case *ListExpr:
		elems := make([]string, len(x.Elems))
		for i, e := range x.Elems {
			elems[i] = renderExprPrec(e, PrecIfExpr)
		}
		return "[" + strings.Join(elems, ", ") + "]"
	case *MapExpr:
		if len(x.Entries) == 0 {
			return "[:]"
		}
		entries := make([]string, len(x.Entries))
		for i, e := range x.Entries {
			entries[i] = renderExprPrec(e.Key, PrecIfExpr) + ": " + renderExprPrec(e.Value, PrecIfExpr)
		}
		return "[" + strings.Join(entries, ", ") + "]"
	case *ComprehensionExpr:
		s := "[" + renderExprPrec(x.Body, PrecIfExpr) + " for " + x.Var + " in " +
			renderExprPrec(x.Source, PrecIfExpr)
		if x.Where != nil {
			s += " where " + renderExprPrec(x.Where, PrecIfExpr)
		}
		return s + "]"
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
				Kind:     st.Kind,
				Name:     st.Name,
				Ann:      st.Ann,
				Value:    stripBodyExpr(st.Value),
				If:       stripIf(st.If),
				When:     stripWhen(st.When),
				Dispatch: stripDispatch(st.Dispatch),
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

func stripWhen(x *WhenExpr) *WhenExpr {
	if x == nil {
		return nil
	}
	return &WhenExpr{
		Cond: x.Cond,
		Then: stripBody(x.Then),
		Else: stripBody(x.Else),
	}
}

func stripDispatch(d *DispatchStmt) *DispatchStmt {
	if d == nil {
		return nil
	}
	out := &DispatchStmt{Subject: d.Subject, Partition: d.Partition}
	out.Cases = make([]DispatchCase, len(d.Cases))
	for i, c := range d.Cases {
		out.Cases[i] = DispatchCase{Cond: c.Cond, Body: stripBody(c.Body)}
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
	case *NamedArgExpr:
		return &NamedArgExpr{Name: x.Name, Value: stripBodyExpr(x.Value)}
	case *UpdateExpr:
		out := &UpdateExpr{Recv: stripBodyExpr(x.Recv)}
		for _, f := range x.Fields {
			out.Fields = append(out.Fields, UpdateField{Name: f.Name, Value: stripBodyExpr(f.Value)})
		}
		return out
	case *ListExpr:
		out := &ListExpr{}
		for _, e := range x.Elems {
			out.Elems = append(out.Elems, stripBodyExpr(e))
		}
		return out
	case *MapExpr:
		out := &MapExpr{}
		for _, e := range x.Entries {
			out.Entries = append(out.Entries, MapEntry{
				Key: stripBodyExpr(e.Key), Value: stripBodyExpr(e.Value),
			})
		}
		return out
	case *ComprehensionExpr:
		return &ComprehensionExpr{
			Body:   stripBodyExpr(x.Body),
			Var:    x.Var,
			Source: stripBodyExpr(x.Source),
			Where:  stripBodyExpr(x.Where),
		}
	case *BinExpr:
		return &BinExpr{Op: x.Op, Left: stripBodyExpr(x.Left), Right: stripBodyExpr(x.Right)}
	case *UnaryExpr:
		return &UnaryExpr{Op: x.Op, Operand: stripBodyExpr(x.Operand)}
	case *IfExpr:
		return stripIf(x)
	case *WhenExpr:
		return stripWhen(x)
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
// lexer captures each `{ ... }` as one token, a TokBody occurs at a
// declaration body; nested braces live inside its Text. Type and enum bodies
// are declaration bodies too, but they are not statement bodies: they are
// skipped here so callers that pair blocks with fn/route declarations stay
// aligned.
func BlockSites(src []byte) []BlockSite {
	lx := NewLexer(src)
	var sites []BlockSite
	skipNextBody := false
	for {
		t := lx.Next()
		if t.Kind == TokEOF {
			return sites
		}
		switch t.Kind {
		case TokType, TokEnum:
			skipNextBody = true
		case TokBody:
			if skipNextBody {
				skipNextBody = false
				continue
			}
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
		case TokFn, TokRoute, TokForeign, TokVerb, TokLaw, TokScope, TokType, TokEnum:
			sites = append(sites, DeclSite{Kind: t.Kind, Line: t.Line, Col: t.Col})
		}
	}
}
