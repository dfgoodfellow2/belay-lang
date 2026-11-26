package syntax

// This file is the single source of truth for expression precedence. The
// parser, the canonical renderer, and docs/GRAMMAR.md all consume the table
// below; changing binding power means changing this table, not the grammar
// (session-41 decision, M7.1).
//
// The table is ordered lowest to highest. Everything is left-associative
// except `implies`, which is right-associative so `a implies b implies c`
// reads as `a implies (b implies c)` (matching the claims language).

// Precedence levels. PrecIfExpr is the lowest sentinel, below every infix
// operator. It no longer names a construct: `if` was retired at M9a, and the
// constant survives because it is the natural "no minimum precedence" argument
// for parseBodyExpr/renderExprPrec and the fallback for unknown operators.
// PrecPostfix covers calls and field selection.
const (
	PrecIfExpr  = 0
	PrecImplies = 1
	PrecOr      = 2
	PrecAnd     = 3
	PrecCompare = 4
	PrecAdd     = 5
	PrecMul     = 6
	PrecUnary   = 7
	PrecPostfix = 8
)

// OpSpec pins one infix operator: its spelling, binding power, and
// associativity.
type OpSpec struct {
	Op         string
	Prec       int
	RightAssoc bool
}

// BinaryOperators is the pinned v1 precedence table, lowest binding power
// first. Comparisons share one level and are left-associative; chained
// comparisons are therefore `(a < b) < c`, which M7.2's checker will reject
// on type grounds rather than by making the grammar non-associative.
//
// `++` is String concatenation and sits at the additive tier, so
// `a ++ b ++ c` groups left like `a + b + c` (M10, session 44). It is a
// distinct operator from `+`: `+` stays Int-only, which keeps operator
// diagnostics sharp.
//
// `/` and `%` share the multiplicative tier (M13, session 48). Their runtime
// semantics are Go truncation everywhere: Go `/` and `%` in the interpreter,
// C99 truncating division in the C backend, and BV64 `bvsdiv`/`bvsrem` in the
// bitblast tier. The Int-path SMT translator records a skip instead of
// guessing SMT-LIB's Euclidean division.
var BinaryOperators = []OpSpec{
	{Op: "implies", Prec: PrecImplies, RightAssoc: true},
	{Op: "or", Prec: PrecOr},
	{Op: "and", Prec: PrecAnd},
	{Op: "==", Prec: PrecCompare},
	{Op: "!=", Prec: PrecCompare},
	{Op: "<", Prec: PrecCompare},
	{Op: "<=", Prec: PrecCompare},
	{Op: "+", Prec: PrecAdd},
	{Op: "++", Prec: PrecAdd},
	{Op: "-", Prec: PrecAdd},
	{Op: "*", Prec: PrecMul},
	{Op: "/", Prec: PrecMul},
	{Op: "%", Prec: PrecMul},
}

// LookupBinaryOp returns the pinned spec for op.
func LookupBinaryOp(op string) (OpSpec, bool) {
	for _, spec := range BinaryOperators {
		if spec.Op == op {
			return spec, true
		}
	}
	return OpSpec{}, false
}

// BinaryPrecedence returns the binding power of op, or PrecIfExpr when op is
// not a v1 binary operator.
func BinaryPrecedence(op string) int {
	if spec, ok := LookupBinaryOp(op); ok {
		return spec.Prec
	}
	return PrecIfExpr
}

// RightAssociative reports whether op associates to the right.
func RightAssociative(op string) bool {
	spec, ok := LookupBinaryOp(op)
	return ok && spec.RightAssoc
}
