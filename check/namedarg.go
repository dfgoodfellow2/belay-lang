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
// vocabulary declares any: a Base condition verb, a composite verb, or an
// interface method. The bool is false for opaque citations (core verbs,
// `smt.*`, interface names), which are exempt.
func (c *checker) namedParamNames(callee string) ([]string, bool) {
	if base, ok := syntax.LookupBaseConditionVerb(callee); ok {
		return base.ArgName, true
	}
	if names, ok := c.verbParams[callee]; ok {
		return names, true
	}
	if c.auth != nil {
		if names, ok := c.auth.MethodParamNames(callee); ok {
			return names, true
		}
	}
	return nil, false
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
	names, ok := c.namedParamNames(v.Name)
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
func (t *AuthorityTable) MethodParamNames(method string) ([]string, bool) {
	if t == nil {
		return nil, false
	}
	names := make([]string, 0, len(t.Ifaces))
	for name := range t.Ifaces {
		names = append(names, name)
	}
	sort.Strings(names)
	var found []string
	seen := false
	for _, iface := range names {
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
			if !seen {
				found, seen = params, true
				continue
			}
			if !sameStrings(found, params) {
				return nil, false
			}
		}
	}
	return found, seen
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
