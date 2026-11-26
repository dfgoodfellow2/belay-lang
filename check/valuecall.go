package check

import (
	"fmt"
	"strconv"
	"strings"

	belayerr "github.com/belay-lang/belay/errors"
	"github.com/belay-lang/belay/syntax"
)

// Base condition verbs in value position (M25).
//
// A Base condition verb is a citation in `when` and contract lines, but the
// same verb is also a Bool-valued operation: `let ok = is_positive(n)`. M9a
// recorded that value-position use as an unknown call; M25 closes it by typing
// the call through the one Base table (syntax.BaseConditionVerbs) and letting
// the interpreter and C backend evaluate it with the citation semantics.
//
// The value form takes full body expressions (not citation arguments), so its
// arguments are checked like any other call. The conversion is deliberately
// narrow: Base verbs only. A project verb has no runtime definition, so it
// stays citation-only and an unqualified value call to it remains the M4
// external-call seam. A local, declared function, foreign, or type of the same
// spelling wins, so existing programs keep their meaning.

// checkBaseConditionValueCall types a Base condition verb used as an
// expression. It enforces fixed arity, the declared argument sorts, and the
// M24 named-argument labels, then returns Bool.
func (c *checker) checkBaseConditionValueCall(fs *FunctionSummary, scope *Scope, x *syntax.CallBodyExpr, base syntax.ConditionVerb) Type {
	if len(x.Args) != len(base.Args) {
		e := belayerr.TypeMismatch(x.Line, x.Col,
			fmt.Sprintf("%d argument(s)", len(x.Args)),
			fmt.Sprintf("%d argument(s)", len(base.Args)), x.Line, x.Col)
		e.Hints = append(e.Hints,
			"`"+base.Name+"` is a Base condition verb with fixed arity",
			"signature: `"+base.Name+"("+strings.Join(base.ArgName, ", ")+") -> Bool`")
		c.add(e)
	}

	for i, arg := range x.Args {
		value := arg
		if na, ok := arg.(*syntax.NamedArgExpr); ok {
			value = na.Value
			if i < len(base.ArgName) && na.Name != "" && na.Name != base.ArgName[i] {
				c.add(belayerr.NamedArg(na.Line, na.Col, na.Name, base.Name, base.ArgName))
			}
		}
		want := UnknownType()
		if i < len(base.Args) {
			switch base.Args[i] {
			case syntax.CondInt:
				want = IntType()
			case syntax.CondString:
				want = Type{Text: "String"}
			}
		}
		where := "argument " + strconv.Itoa(i+1) + " to `" + base.Name + "`"
		got := c.checkExpr(fs, scope, value, want, where)
		if !want.IsUnknown() {
			c.checkFlowAt(scope, value, got, want, x.Line, x.Col, where)
		}
	}
	return BoolType()
}

// baseConditionValueCall reports whether callee is an unqualified Base
// condition verb that may be resolved as a value. It is called only after a
// local, declared function, foreign, and type of the same name have been ruled
// out, so the caller's existing declarations keep priority.
func baseConditionValueCall(scope *Scope, callee syntax.BodyExpr) (syntax.ConditionVerb, bool) {
	sym, ok := callee.(*syntax.SymExpr)
	if !ok || strings.Contains(sym.Name, ".") {
		return syntax.ConditionVerb{}, false
	}
	if _, local := scope.Lookup(sym.Name); local {
		return syntax.ConditionVerb{}, false
	}
	return syntax.LookupBaseConditionVerb(sym.Name)
}
