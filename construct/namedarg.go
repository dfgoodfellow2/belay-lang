package construct

import (
	"sort"

	"github.com/belay-lang/belay/syntax"
)

func CollectVerbParams(decls []syntax.Decl) map[string][]string {
	out := make(map[string][]string)
	for _, d := range decls {
		v, ok := d.(*syntax.VerbDecl)
		if !ok {
			continue
		}
		names := make([]string, 0, len(v.Params))
		for _, p := range v.Params {
			names = append(names, p.Name)
		}
		out[v.Name] = names
	}
	return out
}

// namedParamNames returns the declared parameter names for a cited verb, if the
// vocabulary declares any: a user-interface method, a composite verb, or a Base
// condition verb. ok is false for opaque citations (core verbs, `smt.*`,
// interface names), which are exempt. ambiguous is true when an interface
// method is declared with conflicting parameter names: the caller must report
// that rather than silently skipping the check (S11).
//
// M30 (F-03): a USER declaration takes precedence over a same-named Base
// condition verb. Before M30 a user interface method named `is_equal` was
// shadowed by the Base verb's argument names, so a mislabeled citation checked

func (t *AuthorityTable) MethodParamNames(method string) ([]string, bool) {
	names, ok, _ := t.methodParamNames(method)
	return names, ok
}

// methodParamNames resolves a cited method's parameter names (M26). User-
// declared interfaces take precedence over Base declarations: a project
// interface `fn count(value: Int)` must not be shadowed by the Base
// `Audit.count`/`DbRead.count` declarations, whose parameter lists are empty.
// Among the selected tier, identical parameter lists resolve; conflicting ones
// return ambiguous=true so named-argument checking can report E_NAMED_ARG
// instead of silently declining.
func (t *AuthorityTable) methodParamNames(method string) (names []string, ok, ambiguous bool) {
	if t == nil {
		return nil, false, false
	}
	ifaceNames := make([]string, 0, len(t.Ifaces))
	for name := range t.Ifaces {
		ifaceNames = append(ifaceNames, name)
	}
	sort.Strings(ifaceNames)

	var userSets, baseSets [][]string
	for _, iface := range ifaceNames {
		info := t.Ifaces[iface]
		if info == nil {
			continue
		}
		for _, m := range info.Methods {
			if m.Name != method {
				continue
			}
			params := make([]string, len(m.Params))
			for i, p := range m.Params {
				params[i] = p.Name
			}
			if info.Line > 0 {
				userSets = append(userSets, params)
			} else {
				baseSets = append(baseSets, params)
			}
		}
	}
	sets := userSets
	if len(sets) == 0 {
		sets = baseSets
	}
	if len(sets) == 0 {
		return nil, false, false
	}
	first := sets[0]
	for _, params := range sets[1:] {
		if !sameStrings(first, params) {
			return nil, false, true
		}
	}
	return first, true, false
}

// sameStrings reports whether two name lists are identical in order.
func sameStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// MethodParamNamesExact returns the declared parameter names of a method and
// reports whether the set is ambiguous across the authority closure.
func (t *AuthorityTable) MethodParamNamesExact(method string) ([]string, bool, bool) {
	return t.methodParamNames(method)
}
