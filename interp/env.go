package interp

import "sort"

// Env is a lexical environment: a name-to-value table with a parent. Bodies
// have no block expressions, so a call uses two levels (parameters, then body
// locals); nesting is implemented anyway so blocks can arrive without changing
// the interface. `let` may rebind a name in the same scope; the later binding
// shadows the earlier one, matching the checker.
type Env struct {
	parent *Env
	vars   map[string]Value
}

// NewEnv returns an empty environment nested in parent (which may be nil).
func NewEnv(parent *Env) *Env {
	return &Env{parent: parent, vars: make(map[string]Value)}
}

// Define adds or shadows a binding in this scope.
func (e *Env) Define(name string, v Value) {
	e.vars[name] = v
}

// Lookup resolves name in this scope or any enclosing scope.
func (e *Env) Lookup(name string) (Value, bool) {
	for env := e; env != nil; env = env.parent {
		if v, ok := env.vars[name]; ok {
			return v, true
		}
	}
	return nil, false
}

// Names returns every visible name, sorted, with inner bindings shadowing
// outer ones. It powers did-you-mean candidates for runtime symbol errors.
func (e *Env) Names() []string {
	seen := make(map[string]bool)
	var out []string
	for env := e; env != nil; env = env.parent {
		for name := range env.vars {
			if seen[name] {
				continue
			}
			seen[name] = true
			out = append(out, name)
		}
	}
	sort.Strings(out)
	return out
}
