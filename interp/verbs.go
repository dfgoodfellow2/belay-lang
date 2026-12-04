package interp

import (
	"sort"
	"strings"

	"github.com/belay-lang/belay/builtins"
	"github.com/belay-lang/belay/syntax"
)

// BuiltinVerb is one row of the machine-derived verb reference. It is derived
// from the compiler's dispatch tables and Base registries, never restated by
// hand:
//
//   - capability verbs come from capabilityMethods + methodSignature (the same
//     tables call dispatch reads);
//   - Base condition verbs come from syntax.BaseConditionVerbs;
//   - primitive methods come from builtins.Methods (the shared type-directed
//     method table).
//
// Source names the authority that owns the verb: a capability family (fs, db,
// clock, ...), "base-condition", or "primitive". Family is the grouping used
// for deterministic ordering and the generated documentation: the receiver type
// for a primitive, "base-condition" for a condition verb, and the capability
// family for a capability verb. Ensures carries any contract lines declared on
// the matching Base interface method, rendered canonically; it is empty when the
// verb has no declared contract.
type BuiltinVerb struct {
	Name      string   `json:"name"`
	Signature string   `json:"signature"`
	Source    string   `json:"source"`
	Family    string   `json:"family"`
	Ensures   []string `json:"ensures,omitempty"`
}

// BuiltinVerbs returns every built-in verb and primitive known to the
// compiler, in deterministic order: primitives first (grouped by receiver),
// then Base condition verbs, then capability verbs by family and name.
func BuiltinVerbs() []BuiltinVerb {
	var out []BuiltinVerb
	out = append(out, primitiveVerbs()...)
	out = append(out, conditionVerbs()...)
	out = append(out, capabilityVerbs()...)
	sort.SliceStable(out, func(i, j int) bool {
		ri, rj := verbGroupRank(out[i]), verbGroupRank(out[j])
		if ri != rj {
			return ri < rj
		}
		if out[i].Family != out[j].Family {
			return out[i].Family < out[j].Family
		}
		return out[i].Name < out[j].Name
	})
	return out
}

// verbGroupRank orders the three reference sections: primitives, Base
// conditions, and capability verbs.
func verbGroupRank(v BuiltinVerb) int {
	switch v.Source {
	case "primitive":
		return 0
	case "base-condition":
		return 1
	default:
		return 2
	}
}

// primitiveVerbs derives the type-directed methods on built-in values from the
// shared builtins table. The receiver is the family so the reference groups
// String, Int, List, and Map methods together.
func primitiveVerbs() []BuiltinVerb {
	methods := append([]builtins.Method(nil), builtins.Methods...)
	out := make([]BuiltinVerb, 0, len(methods)+len(builtins.Functions))
	for _, m := range methods {
		out = append(out, BuiltinVerb{
			Name:      m.Recv + "." + m.Name,
			Signature: primitiveSignature(m),
			Source:    "primitive",
			Family:    m.Recv,
			Ensures:   append([]string(nil), m.Ensures...),
		})
	}
	for _, f := range builtins.Functions {
		out = append(out, BuiltinVerb{
			Name:      f.Name,
			Signature: f.Signature,
			Source:    "primitive",
			Family:    "scalar",
			Ensures:   append([]string(nil), f.Ensures...),
		})
	}
	return out
}

// primitiveSignature renders a builtins.Method as a call signature. The table
// stores parameter types (not names), so the positional spelling is honest:
// `contains(String) -> Bool`.
func primitiveSignature(m builtins.Method) string {
	return m.Name + "(" + strings.Join(m.Params, ", ") + ") -> " + m.Return
}

// conditionVerbs derives the Base condition verbs from the one table the
// checker, interpreter, and C backend read. Each signature carries the declared
// parameter names, which are also the named-argument enforcement set.
func conditionVerbs() []BuiltinVerb {
	names := syntax.BaseConditionVerbNames()
	out := make([]BuiltinVerb, 0, len(names))
	for _, name := range names {
		v, ok := syntax.LookupBaseConditionVerb(name)
		if !ok {
			continue
		}
		out = append(out, BuiltinVerb{
			Name:      v.Name,
			Signature: conditionSignature(v),
			Source:    "base-condition",
			Family:    "base-condition",
		})
	}
	return out
}

// conditionSignature renders a ConditionVerb with its declared argument names
// and sorts.
func conditionSignature(v syntax.ConditionVerb) string {
	params := make([]string, len(v.Args))
	for i, arg := range v.Args {
		name := ""
		if i < len(v.ArgName) {
			name = v.ArgName[i]
		}
		sortName := "Any"
		switch arg {
		case syntax.CondInt:
			sortName = "Int"
		case syntax.CondString:
			sortName = "String"
		}
		if name == "" {
			params[i] = sortName
			continue
		}
		params[i] = name + ": " + sortName
	}
	return v.Name + "(" + strings.Join(params, ", ") + ") -> Bool"
}

// capabilityVerbs derives the gym capability surface from the dispatch tables.
// capabilityMethods is the callable surface (the same list dispatch validates
// against); methodSignature is the help-string map. A signature missing from
// the map is rendered honestly with the method name rather than invented.
func capabilityVerbs() []BuiltinVerb {
	kinds := capabilityFamilies()
	var out []BuiltinVerb
	for _, kind := range kinds {
		methods := capabilityMethods(kind)
		sorted := append([]string(nil), methods...)
		sort.Strings(sorted)
		for _, method := range sorted {
			sig := methodSignature(kind, method)
			if sig == "" {
				sig = method + "(...)"
			}
			out = append(out, BuiltinVerb{
				Name:      kind + "." + method,
				Signature: sig,
				Source:    kind,
				Family:    kind,
				Ensures:   capabilityContracts(kind, method),
			})
		}
	}
	return out
}

// capabilityFamilies is the closed set of gym families with a dispatch table.
// It is derived from the family switch in capabilityMethods so a new family
// cannot be silently omitted from the reference without touching this list.
func capabilityFamilies() []string {
	// capabilityMethods recognizes exactly these families. Keep the list here
	// rather than inferring from a method map because "net" deliberately has no
	// methods in v1 (there is no network in the gym).
	kinds := []string{"arena", "audit", "chan", "clock", "db", "fs", "identity", "print", "random", "spawn", "time"}
	sort.Strings(kinds)
	return kinds
}

// capabilityContracts returns the declared contract lines for a family method.
// The authority tables (syntax.BaseInterfaces + interfaceKinds) are the source:
// a method's contracts are the union of the lines declared on every Base
// interface in the same family that names it. Today the capability interfaces
// declare no contracts, so this returns nil; the derivation is what keeps a
// future declared contract automatically visible in `belay verbs`.
func capabilityContracts(kind, method string) []string {
	var out []string
	for _, iface := range syntax.BaseInterfaces() {
		if interfaceKinds[iface.Name] != kind {
			continue
		}
		for _, m := range iface.Methods {
			if m.Name != method {
				continue
			}
			for _, c := range m.Contracts {
				out = append(out, c.Kind.String()+" "+c.Canonical())
			}
		}
	}
	sort.Strings(out)
	return dedupeStrings(out)
}

// dedupeStrings removes adjacent duplicates from a sorted slice.
func dedupeStrings(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	out := in[:1]
	for _, s := range in[1:] {
		if s != out[len(out)-1] {
			out = append(out, s)
		}
	}
	return out
}
