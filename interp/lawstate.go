package interp

import (
	"fmt"

	"github.com/belay-lang/belay/syntax"
)

// EvaluateLawOnState evaluates a declared law concretely over one replayed
// state (TP-2's ensures row). The replay is concrete, so this is an exact
// instance check, not a symbolic proof: the law's single quantifier is bound to
// the final state and each claim is decided by the same z3-free evaluator that
// decides closed claims for `belay test` and the runtime field guards.
//
// The fragment is deliberately honest. A law with no quantifiers is evaluated
// as a closed claim. A law with exactly one quantifier of the loop's state type
// binds that quantifier; record fields are exposed as dotted Int terms so a
// claim such as `d.open >= 0` evaluates. A call, a non-Int field, or a
// quantifier that does not name the state is outside the concrete fragment and
// returns a reason; the caller fails closed with E_PIN_ENSURES rather than
// reporting a green it did not earn.
func EvaluateLawOnState(law *syntax.LawDecl, stateType string, state Value) (bool, string) {
	if law == nil {
		return false, "the ensures law did not resolve"
	}
	env := make(map[string]Value, 1)
	switch len(law.For) {
	case 0:
		// A closed law: each claim is evaluated with no bound variables.
	case 1:
		q := law.For[0]
		qt := "an absent type"
		if q.Type != nil {
			qt = q.Type.String()
		}
		if qt != stateType {
			return false, fmt.Sprintf("quantifier `%s: %s` does not bind the loop state `%s`", q.Name, qt, stateType)
		}
		bindLawState(env, q.Name, state)
	default:
		return false, fmt.Sprintf("the law has %d quantifiers; ensures evaluates one loop state", len(law.For))
	}
	for _, claim := range law.Claims {
		ok, supported := evalClaimBool(claim, env)
		if !supported {
			return false, "claim `" + syntax.RenderClaim(claim) +
				"` is outside the concrete evaluator (closed Int comparisons and record Int fields are supported)"
		}
		if !ok {
			return false, "claim `" + syntax.RenderClaim(claim) + "` is false at the final state"
		}
	}
	return true, ""
}

// bindLawState exposes a record state's Int fields as dotted terms (`d.open`),
// which is the shape evalClaimInt resolves. The whole value is also bound under
// the quantifier name so a future evaluator can inspect containers without a
// second binding convention.
func bindLawState(env map[string]Value, name string, state Value) {
	env[name] = state
	rv, ok := state.(*RecordValue)
	if !ok || rv == nil {
		return
	}
	for field, v := range rv.Fields {
		env[name+"."+field] = v
	}
}
