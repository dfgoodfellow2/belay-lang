package check

import (
	"sort"

	"github.com/belay-lang/belay/syntax"
)

// SymbolKind classifies an environment binding.
type SymbolKind int

const (
	// SymParam is a function or route parameter.
	SymParam SymbolKind = iota
	// SymLocal is a `let`-bound local.
	SymLocal
	// SymCapability is a parameter whose type head is a capability. It is
	// still an ordinary symbol; the kind marks that method calls on it are
	// effect invocations.
	SymCapability
)

// Symbol is one environment binding. Line and Col locate where the binding
// entered scope: the declaration for a parameter, the statement for a `let`.
// Taint diagnostics use them as the source half of a flow path.
type Symbol struct {
	Name string
	Type Type
	Kind SymbolKind
	Line int
	Col  int
	// Value is the `let` binding's initializer, when it has one. It stays nil
	// for parameters and for synthesized bindings. The field-claim prover
	// inlines it so a claim over a computed value is decided on the terms.
	Value syntax.BodyExpr
	// Region is the M-arc② region membership tag: the arena local that owns
	// this binding's value, or "" for a GC value. It is flow-tracked (no type
	// syntax), exactly as a DbScope derivation is. A region-tagged symbol may
	// not escape the body that owns its arena.
	Region string
	// ArenaRef is the check-time region key when this binding is an ALIAS of
	// an `arena.new` handle (`a2 = a`), or "" otherwise. It is deliberately
	// distinct from Region: Region marks a value OWNED by a region (a copy or
	// a container), while ArenaRef marks the handle that NAMES the region.
	// Treating a handle as a region-owned value would wrongly refuse returning
	// it at a sink; the resolver follows ArenaRef only for Arena verbs.
	ArenaRef string
}

// Scope is a lexical environment. Scopes nest; a lookup that misses the
// innermost scope continues outward. There are no blocks inside M2 bodies, so
// bodies currently use exactly two levels (parameters, then body locals), but
// nesting is implemented so block expressions can arrive without changing the
// interface.
type Scope struct {
	parent *Scope
	syms   map[string]Symbol
}

// NewScope returns an empty scope nested in parent (which may be nil).
func NewScope(parent *Scope) *Scope {
	return &Scope{parent: parent, syms: make(map[string]Symbol)}
}

// Define adds or shadows a binding in this scope.
func (s *Scope) Define(sym Symbol) {
	s.syms[sym.Name] = sym
}

// Lookup resolves name in this scope or any enclosing scope.
func (s *Scope) Lookup(name string) (Symbol, bool) {
	for sc := s; sc != nil; sc = sc.parent {
		if sym, ok := sc.syms[name]; ok {
			return sym, true
		}
	}
	return Symbol{}, false
}

// Symbols returns every visible symbol, sorted by name, with inner bindings
// shadowing outer ones.
func (s *Scope) Symbols() []Symbol {
	seen := make(map[string]bool)
	var out []Symbol
	for sc := s; sc != nil; sc = sc.parent {
		for name, sym := range sc.syms {
			if seen[name] {
				continue
			}
			seen[name] = true
			out = append(out, sym)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// Names returns the visible symbol names sorted, for did-you-mean candidates.
func (s *Scope) Names() []string {
	syms := s.Symbols()
	names := make([]string, len(syms))
	for i, sym := range syms {
		names[i] = sym.Name
	}
	return names
}
