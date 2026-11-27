package check

import (
	"sort"

	belayerr "github.com/belay-lang/belay/errors"
	"github.com/belay-lang/belay/syntax"
)

// Named arguments (M24). A contract or condition citation may label an
// argument (`live(by: p)`). The label is a claim about the callee's declared
// parameter names, so a label that matches none of them is E_NAMED_ARG with
// did-you-mean candidates. Opaque core verbs and the `smt.` pack have no
// declared names, so they are exempt: their citations stay positional/opaque.

// collectVerbParams indexes composite verbs by declared parameter names.
func collectVerbParams(decls []syntax.Decl) map[string][]string {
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
// green — the silent skip M26 rule 3 exists to eliminate.
func (c *checker) namedParamNames(callee string) (names []string, ok, ambiguous bool) {
	if c.auth != nil {
		if names, ok, ambiguous := c.auth.methodParamNames(callee); ok || ambiguous {
			return names, ok, ambiguous
		}
	}
	if names, ok := c.verbParams[callee]; ok {
		return names, true, false
	}
	if base, ok := syntax.LookupBaseConditionVerb(callee); ok {
		return base.ArgName, true, false
	}
	return nil, false, false
}

// checkNamedArgs enforces every named argument in v against the callee's
// declared parameter names. It is a no-op for positional arguments and for
// opaque callees, so existing canonical source is unchanged.
func (c *checker) checkNamedArgs(v syntax.VerbInstance, line, col int) {
	named := false
	for _, a := range v.Args {
		if a.Name != "" {
			named = true
			break
		}
	}
	if !named {
		return
	}
	names, ok, ambiguous := c.namedParamNames(v.Name)
	if ambiguous {
		// M26: a genuinely ambiguous method (two interfaces, different
		// parameter names) is a diagnostic, not a silent escape. An unrelated
		// interface must never disable named-argument checking project-wide.
		c.add(belayerr.NamedArgAmbiguous(line, col, v.Name))
		return
	}
	if !ok {
		return
	}
	set := make(map[string]bool, len(names))
	for _, n := range names {
		set[n] = true
	}
	for _, a := range v.Args {
		if a.Name == "" || set[a.Name] {
			continue
		}
		c.add(belayerr.NamedArg(line, col, a.Name, v.Name, names))
	}
}

// MethodParamNames returns the parameter names a declared interface method
// uses. When several interfaces declare a method with conflicting parameter
// names the lookup is ambiguous, so it declines (false) rather than guessing.
// Use methodParamNames when the ambiguity itself must be diagnosed.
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
