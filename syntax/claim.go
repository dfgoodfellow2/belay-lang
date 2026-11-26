package syntax

import (
	"strings"
)

// RenderClaim renders a law or field claim with the minimal parentheses the
// shared operator table requires. Field claims reuse this renderer so their
// canonical text (recorded in diagnostics and INFO items) is exactly the text
// the formatter emits. `in` is a claim-only comparison; `>` and `>=` exist only
// in field claims, so both fall back to the comparison tier.
func RenderClaim(e Expr) string { return renderClaimPrec(e, 0) }

func renderClaimPrec(e Expr, minPrec int) string {
	switch x := e.(type) {
	case *BinaryExpr:
		spec, ok := LookupBinaryOp(x.Op)
		if !ok {
			spec = OpSpec{Op: x.Op, Prec: PrecCompare}
		}
		leftMin := spec.Prec
		rightMin := spec.Prec + 1
		if spec.RightAssoc {
			leftMin = spec.Prec + 1
			rightMin = spec.Prec
		}
		s := renderClaimPrec(x.Left, leftMin) + " " + x.Op + " " + renderClaimPrec(x.Right, rightMin)
		if spec.Prec < minPrec {
			return "(" + s + ")"
		}
		return s
	case *NegExpr:
		s := "-" + renderClaimPrec(x.Operand, PrecUnary)
		if PrecUnary < minPrec {
			return "(" + s + ")"
		}
		return s
	case *NotExpr:
		s := "!" + renderClaimPrec(x.Operand, PrecUnary)
		if PrecUnary < minPrec {
			return "(" + s + ")"
		}
		return s
	case *NameExpr:
		return x.Name
	case *LitExpr:
		if x.Kind == LitString {
			return QuoteString(x.Text)
		}
		return x.Text
	case *CallExpr:
		args := make([]string, len(x.Args))
		for i, a := range x.Args {
			args[i] = RenderClaim(a)
		}
		return x.Callee + "(" + strings.Join(args, ", ") + ")"
	default:
		return ""
	}
}
