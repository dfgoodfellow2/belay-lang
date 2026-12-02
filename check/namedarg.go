package check

import (
	belayerr "github.com/belay-lang/belay/errors"
	"github.com/belay-lang/belay/syntax"
)

// Named arguments (M24). A contract or condition citation may label an
// argument (`live(by: p)`). The label is a claim about the callee's declared
// parameter names, so a label that matches none of them is E_NAMED_ARG with
// did-you-mean candidates. Opaque core verbs and the `smt.` pack have no
// declared names, so they are exempt: their citations stay positional/opaque.

// collectVerbParams indexes composite verbs by declared parameter names.
// green — the silent skip M26 rule 3 exists to eliminate.
func (c *checker) namedParamNames(callee string) (names []string, ok, ambiguous bool) {
	if c.auth != nil {
		if names, ok, ambiguous := c.auth.MethodParamNamesExact(callee); ok || ambiguous {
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
