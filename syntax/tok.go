// Package syntax implements the Belay lexer, AST, and recursive-descent
// parser for the M1 surface language.
//
// The language is intentionally tiny: six declaration forms, one contract
// sub-language of symbol citations, and opaque function bodies. There are no
// macros and no expression grammar outside law claims, so every production is
// hand-written and table-free (only the keyword map is a table).
package syntax

import "strconv"

// TokenKind enumerates the lexical classes of Belay.
type TokenKind int

const (
	TokInvalid TokenKind = iota
	TokEOF

	// Literals and names.
	TokIdent   // plain identifier
	TokString  // "double-quoted" string literal
	TokInt     // decimal integer literal
	TokDecimal // scaled decimal literal (1.25)
	// M31 bool literals are reserved words, so they never become accidental
	// identifiers: the runtime already had the Bool values, only the grammar
	// was missing.
	TokTrue
	TokFalse
	TokPath // dotted names, atoms (.report_read), route paths, registry names

	// Delimiters and punctuation.
	TokLBrace
	TokRBrace
	TokLParen
	TokRParen
	TokLBracket
	TokRBracket
	TokComma
	TokColon
	TokArrow // ->
	TokAt    // @ (reserved)
	TokPipe  // |
	TokLT    // <
	TokGT    // >
	TokGE    // >= (field claims only)
	TokEQ    // ==
	TokNEQ   // !=
	TokBang  // ! (claim-tier logical negation, M20)
	TokLE    // <=
	TokAssign
	TokPlus     // +
	TokConcat   // ++ (String concatenation, body mode)
	TokMinus    // - (unary and binary, body mode)
	TokStar     // *
	TokSlash    // / (division, body and term mode)
	TokPercent  // % (remainder, body and term mode)
	TokQuestion // ? (the nullable-field marker, record-surface arc I4)
	TokNewline  // significant newline (body mode only)
	TokEllipsis // ... (typed hole in a body)
	TokDotDot   // .. (range separator in a counted loop header)
	TokBody     // opaque balanced block contents (internal)

	// Keywords.
	TokFn
	TokRoute
	TokForeign
	TokVerb
	TokLaw
	TokScope
	TokRequires
	TokEnsures
	TokBounds
	TokAcceptedRisk
	TokFor
	TokAll
	TokIn
	TokAnd
	TokOr
	TokImplies
	TokAs
	TokGet
	TokPost
	TokPut
	TokDelete
	TokRegistry
	TokLet
	// TokIf and TokElse remain lexically reserved so the body parser can give
	// a migration diagnostic. The parser never produces an if/else node.
	TokIf
	TokElse
	TokWhen
	TokDispatch
	TokOn
	TokType
	TokEnum
	TokTaint
	TokWhere
	// M18a capability interfaces.
	TokInterface
	TokImpl
	TokExtends
	TokCapability
	// M18b capability worlds.
	TokWorld
	// M19 modules and visibility.
	TokModule
	TokExposing
	TokUse
)

// keywords is the language's entire reserved-word table.
var keywords = map[string]TokenKind{
	"fn":            TokFn,
	"route":         TokRoute,
	"foreign":       TokForeign,
	"verb":          TokVerb,
	"law":           TokLaw,
	"scope":         TokScope,
	"requires":      TokRequires,
	"ensures":       TokEnsures,
	"bounds":        TokBounds,
	"accepted_risk": TokAcceptedRisk,
	"for":           TokFor,
	"all":           TokAll,
	"in":            TokIn,
	"and":           TokAnd,
	"or":            TokOr,
	"implies":       TokImplies,
	"as":            TokAs,
	"GET":           TokGet,
	"POST":          TokPost,
	"PUT":           TokPut,
	"DELETE":        TokDelete,
	"registry":      TokRegistry,
	"let":           TokLet,
	"true":          TokTrue,
	"false":         TokFalse,
	"if":            TokIf,
	"else":          TokElse,
	"when":          TokWhen,
	"dispatch":      TokDispatch,
	"on":            TokOn,
	"type":          TokType,
	"enum":          TokEnum,
	"taint":         TokTaint,
	"where":         TokWhere,
	// M18a capability interfaces. `read` is deliberately NOT a keyword: it is
	// a modifier identifier (like `trusted` on a foreign), so existing
	// programs that use `read` as a name keep working.
	"interface":  TokInterface,
	"impl":       TokImpl,
	"extends":    TokExtends,
	"capability": TokCapability,
	// M18b capability worlds: a named capability profile.
	"world": TokWorld,
	// M19 modules and visibility. `use` is reserved: a module import is a
	// header, and a name that reads as the import keyword would be ambiguous.
	"module":   TokModule,
	"exposing": TokExposing,
	"use":      TokUse,
}

// isKeyword reports whether k is a reserved word.
func (k TokenKind) isKeyword() bool { return k >= TokFn && k <= TokUse }

// syntaxKind reports whether k starts a top-level declaration.
func isDeclStart(k TokenKind) bool {
	switch k {
	case TokFn, TokRoute, TokForeign, TokVerb, TokLaw, TokScope, TokRegistry, TokType, TokEnum,
		TokInterface, TokImpl, TokCapability, TokWorld, TokModule, TokUse:
		return true
	}
	return false
}

// String renders a token kind for diagnostics.
func (k TokenKind) String() string {
	switch k {
	case TokInvalid:
		return "invalid token"
	case TokEOF:
		return "end of file"
	case TokIdent:
		return "identifier"
	case TokString:
		return "string literal"
	case TokInt:
		return "integer literal"
	case TokTrue:
		return "`true`"
	case TokFalse:
		return "`false`"
	case TokPath:
		return "path"
	case TokLBrace:
		return "`{`"
	case TokRBrace:
		return "`}`"
	case TokLParen:
		return "`(`"
	case TokRParen:
		return "`)`"
	case TokLBracket:
		return "`[`"
	case TokRBracket:
		return "`]`"
	case TokComma:
		return "`,`"
	case TokColon:
		return "`:`"
	case TokArrow:
		return "`->`"
	case TokAt:
		return "`@`"
	case TokPipe:
		return "`|`"
	case TokLT:
		return "`<`"
	case TokGT:
		return "`>`"
	case TokGE:
		return "`>=`"
	case TokEQ:
		return "`==`"
	case TokNEQ:
		return "`!=`"
	case TokBang:
		return "`!`"
	case TokLE:
		return "`<=`"
	case TokAssign:
		return "`=`"
	case TokPlus:
		return "`+`"
	case TokConcat:
		return "`++`"
	case TokMinus:
		return "`-`"
	case TokStar:
		return "`*`"
	case TokSlash:
		return "`/`"
	case TokPercent:
		return "`%`"
	case TokQuestion:
		return "`?`"
	case TokNewline:
		return "end of line"
	case TokEllipsis:
		return "`...`"
	case TokDotDot:
		return "`..`"
	case TokBody:
		return "block body"
	case TokFn:
		return "`fn`"
	case TokRoute:
		return "`route`"
	case TokForeign:
		return "`foreign`"
	case TokVerb:
		return "`verb`"
	case TokLaw:
		return "`law`"
	case TokScope:
		return "`scope`"
	case TokRequires:
		return "`requires`"
	case TokEnsures:
		return "`ensures`"
	case TokBounds:
		return "`bounds`"
	case TokAcceptedRisk:
		return "`accepted_risk`"
	case TokFor:
		return "`for`"
	case TokAll:
		return "`all`"
	case TokIn:
		return "`in`"
	case TokAnd:
		return "`and`"
	case TokOr:
		return "`or`"
	case TokImplies:
		return "`implies`"
	case TokAs:
		return "`as`"
	case TokGet:
		return "`GET`"
	case TokPost:
		return "`POST`"
	case TokPut:
		return "`PUT`"
	case TokDelete:
		return "`DELETE`"
	case TokRegistry:
		return "`registry`"
	case TokLet:
		return "`let`"
	case TokIf:
		return "`if`"
	case TokElse:
		return "`else`"
	case TokWhen:
		return "`when`"
	case TokDispatch:
		return "`dispatch`"
	case TokOn:
		return "`on`"
	case TokType:
		return "`type`"
	case TokEnum:
		return "`enum`"
	case TokTaint:
		return "`taint`"
	case TokWhere:
		return "`where`"
	case TokInterface:
		return "`interface`"
	case TokImpl:
		return "`impl`"
	case TokExtends:
		return "`extends`"
	case TokCapability:
		return "`capability`"
	case TokWorld:
		return "`world`"
	case TokModule:
		return "`module`"
	case TokExposing:
		return "`exposing`"
	case TokUse:
		return "`use`"
	}
	return "token(" + strconv.Itoa(int(k)) + ")"
}

// StringSegKind classifies one piece of an interpolated string literal (M17a).
type StringSegKind int

const (
	// SegLit is literal text with escapes already decoded.
	SegLit StringSegKind = iota
	// SegSym is a bare `$name` reference. Text is the identifier.
	SegSym
	// SegExpr is a `${expr}` hole. Text is the raw expression source, which
	// the parser sub-parses; the lexer never needs the expression grammar.
	SegExpr
)

// StringSeg is one segment of an interpolated string token. The lexer splits a
// literal into segments and the parser turns them into expression nodes, so
// interpolation shares exactly one expression grammar with statement bodies.
type StringSeg struct {
	Kind StringSegKind
	Text string
}

// Token is a lexed token with 1-based line/column source coordinates.
type Token struct {
	Kind TokenKind
	Text string
	Line int
	Col  int
	Pos  int // byte offset of the token start

	// Segs holds the segments of an interpolated string literal (M17a). It is
	// nil for an ordinary literal. When set, Text is only the concatenation of
	// the literal segments and must not be used as the value.
	Segs []StringSeg
	// Multi records that a TokString was written with the `"""` delimiter
	// (M17a). Text is then the already stripped value.
	Multi bool
}

// describeTokenIn renders a token for "found ..." hints in parse errors. src is
// the lexer's source, used to recover a spelling the canonical token text
// loses: a duration literal's Text is its millisecond count, so `3d` would
// otherwise be reported as `integer 259200000`. A nil or short src falls back
// to the canonical Text.
func describeTokenIn(src []byte, t Token) string {
	switch t.Kind {
	case TokEOF:
		return "end of file"
	case TokIdent:
		return "identifier `" + t.Text + "`"
	case TokPath:
		return "path `" + t.Text + "`"
	case TokString:
		return "string literal " + strconv.Quote(t.Text)
	case TokInt:
		if spelling := sourceIntSpelling(src, t); spelling != "" && spelling != t.Text {
			return "integer " + spelling
		}
		return "integer " + t.Text
	default:
		return t.Kind.String()
	}
}

// sourceIntSpelling recovers the source spelling of an Int token: the digit run
// at the token's position plus an immediately adjacent letter run, which is how
// a duration literal (`3d`, `90m`) was written. It returns "" when Pos is
// outside src.
func sourceIntSpelling(src []byte, t Token) string {
	if t.Pos < 0 || t.Pos >= len(src) {
		return ""
	}
	i := t.Pos
	for i < len(src) && isDigit(src[i]) {
		i++
	}
	if i < len(src) && isIdentStart(src[i]) {
		for i < len(src) && isIdentPart(src[i]) {
			i++
		}
	}
	return string(src[t.Pos:i])
}
