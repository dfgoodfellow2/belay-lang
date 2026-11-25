package check

// Effect is one capability method invocation recorded while checking a body.
// Method calls on capability parameters are the only M2 effects; they are
// always allowed when the capability is in scope, because in scope means the
// caller was handed the capability.
type Effect struct {
	Function   string
	Capability string // the capability symbol's name
	Method     string // the method name after the capability receiver
	Line       int
	Col        int
}

// Call is a callee that the body referenced but M2 does not resolve. It is
// recorded rather than rejected: cross-file resolution and requirement
// checking are M3, and this list is the seam they consume.
type Call struct {
	Function string
	Callee   string // dotted callee as written, e.g. `Report.render`
	Line     int
	Col      int
}

// ParamSummary is one parameter as the checker saw it.
type ParamSummary struct {
	Name       string
	Type       Type
	Capability bool
}

// FunctionSummary is the M2 record of one checked function or route.
//
// The M3 seam: Capabilities lists the effects the function was *granted* by its
// signature. Effects lists the effects it *used*. Calls lists callees it made
// but that were not local symbols. M3 will resolve each Call against another
// function's Capabilities and emit a requirement diagnostic when a caller must
// pass a capability it does not hold. Nothing cross-file is enforced in M2.
type FunctionSummary struct {
	Name         string
	Kind         string // "fn" or "route"
	Params       []ParamSummary
	Return       Type
	Capabilities []string // capability parameter names: the function's grants
	Effects      []Effect // capability method calls made in the body
	Calls        []Call   // unresolved callees, for M3 cross-file checking
	Line         int
	Col          int
}

// Summary is the per-file result of body checking.
type Summary struct {
	Functions []FunctionSummary
}

// Function returns the summary for name, if present.
func (s *Summary) Function(name string) (FunctionSummary, bool) {
	if s == nil {
		return FunctionSummary{}, false
	}
	for _, fn := range s.Functions {
		if fn.Name == name {
			return fn, true
		}
	}
	return FunctionSummary{}, false
}
