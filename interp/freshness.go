package interp

// AP-3: the freshness window (Better-Auth's `fresh_age` operationalized). A
// privileged route declares `requires fresh(p, window)`: the request's
// authenticated session must be recent — i.e. its full authentication (the
// record's CreatedAt) is within `window` milliseconds of the logical clock.
//
// THE GRAMMAR DECISION (recorded): freshness is a boundary CLAIM, not a Base
// condition verb. The condition-verb machinery is a pure value evaluator
// (conditionValue / evalBaseCondition carry no session or clock context);
// freshness reads the request's session record and the byte clock, so it is
// enforced at the route preflight exactly like the T-3 `requires at_most` guard.
// `fresh` is in syntax.CoreContractVerbs (opaque to the prover), and this file
// is its enforcement.
//
// THE ENFORCED SHAPE: a plain `requires fresh(<principal-param>, <Int literal>)`
// citation. `window` is in MILLISECONDS (the session record's clock unit). Any
// other spelling (a compound claim, a non-Principal first argument, or a
// non-literal window) is a proof-only assumption this guard leaves unenforced —
// the same stated boundary as at_most. A stale session yields the VALUE
// `Result.err(AuthError.stale)` (rule 10: auth failures are values), which the
// adapter maps to 403 exactly as a body returning that error would.

import (
	"strconv"

	"github.com/belay-lang/belay/syntax"
)

// RouteFreshWindow returns the freshness window (milliseconds) declared by the
// route's first recognized `requires fresh(<principal>, <Int literal>)` claim.
// ok is false when the route declares no enforced freshness claim.
func RouteFreshWindow(rt *Route) (int64, bool) {
	if rt == nil {
		return 0, false
	}
	for _, c := range rt.Contracts {
		if c.Kind != syntax.ContractRequires || c.Claim != nil {
			continue
		}
		if c.Verb.Name != "fresh" || !c.Verb.HasArgs || len(c.Verb.Args) != 2 {
			continue
		}
		// First argument names a Principal parameter (a symbol); the guard cares
		// only that the route HAS a Principal, since the request carries one
		// session. A non-symbol first argument is outside the enforced shape.
		if c.Verb.Args[0].Kind != syntax.ArgSym {
			continue
		}
		// Second argument is the window: an Int literal in milliseconds.
		w := c.Verb.Args[1]
		if w.Kind != syntax.ArgLiteral || w.Lit != syntax.LitInt {
			continue
		}
		n, err := strconv.ParseInt(w.Value, 10, 64)
		if err != nil || n < 0 {
			continue
		}
		return n, true
	}
	return 0, false
}

// enforceRouteFreshness applies the route's declared freshness window as a
// fail-closed preflight guard. It returns (value, true) with the stale error
// VALUE when the session is too old (or absent), and (nil, false) when the
// route declares no window or the session is fresh.
func (in *Interp) enforceRouteFreshness(rt *Route, auth *RouteAuth) (Value, bool) {
	window, ok := RouteFreshWindow(rt)
	if !ok {
		return nil, false
	}
	// No live session -> there is no authentication instant to be fresh about.
	// Fail closed: a freshness-required route cannot run unauthenticated.
	if auth == nil || auth.Session == nil || in.gym == nil {
		return resultErrAuth("stale"), true
	}
	now := in.gym.nowMillis()
	if now-auth.Session.CreatedAt > window {
		return resultErrAuth("stale"), true
	}
	return nil, false
}
