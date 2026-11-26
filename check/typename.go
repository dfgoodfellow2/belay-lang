package check

import (
	"sort"
	"strings"

	belayerr "github.com/belay-lang/belay/errors"
	"github.com/belay-lang/belay/syntax"
)

// This file resolves the type names a signature mentions (M24). Before M24 an
// unknown annotation stayed opaque text: `fn f(x: Ghost) -> Ghost` checked
// clean and only failed (or silently unified) later. A signature is the one
// place a human reviews a claim, so a type name that resolves to nothing is a
// declaration-time error with did-you-mean candidates.

// signatureTypeNames returns the names a signature type may legally use:
// language primitives and wrappers, Base types, collection heads, the
// signature's own type parameters, declared structs/enums, and the project's
// interfaces and capability heads (those are parameter types too).
func (c *checker) signatureTypeNames(typeParams []syntax.TypeParam) []string {
	set := make(map[string]bool)
	add := func(names ...string) {
		for _, n := range names {
			if n != "" {
				set[n] = true
			}
		}
	}
	add("Int", "String", "Bool", "Atom", "Unit", "List", "Map",
		"Tainted", "Validated")
	add(syntax.BaseTypeNames()...)
	for _, tp := range typeParams {
		add(tp.Name)
	}
	for name := range c.types {
		add(name)
	}
	if c.auth != nil {
		for name := range c.auth.Ifaces {
			add(name)
		}
		for name := range c.auth.Caps {
			add(name)
		}
	}
	out := make([]string, 0, len(set))
	for name := range set {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

// checkSignatureTypes walks every type annotation in one signature and reports
// an unknown head as E_UNKNOWN_TYPE. where names the declaration for the
// diagnostic ("fn `load` parameter `id`"). It is called for fn, route, foreign,
// verb, and impl-method signatures; the generic type parameters in scope are
// supplied explicitly so a stale checker environment cannot leak between
// declarations.
func (c *checker) checkSignatureTypes(params []syntax.Param, ret *syntax.Type, typeParams []syntax.TypeParam, site syntax.DeclSite, where string) {
	known := c.signatureTypeNames(typeParams)
	set := make(map[string]bool, len(known))
	for _, n := range known {
		set[n] = true
	}
	for _, tp := range typeParams {
		for _, bound := range tp.Bounds {
			if c.auth != nil && c.auth.IsInterface(bound) {
				continue
			}
			// A bound names an interface, not an arbitrary type. An unknown
			// bound used to defer to the first call site (or never surface for
			// an uncalled generic); it is a declaration-time error here (M24).
			e := belayerr.UnknownTypeName(site.Line, site.Col, bound, c.boundCandidates())
			e.Msg += " in the bound of type parameter `" + tp.Name + "`"
			e.Hints = append([]string{"declare it first: `interface " + bound + " { ... }`"}, e.Hints...)
			c.add(e)
		}
	}
	for _, p := range params {
		c.checkTypeName(p.Type, set, known, site, where+" parameter `"+p.Name+"`")
	}
	if ret != nil {
		if ret.Kind == syntax.TypeName && ret.Name == "Result" && len(ret.Args) == 2 {
			// The error half is owned by checkResultSignature (E_RESULT): it
			// must name a declared error ENUM, a stronger rule than a known
			// type. Checking it here would double-report the same name.
			c.checkTypeName(ret.Args[0], set, known, site, where+" return")
		} else {
			c.checkTypeName(ret, set, known, site, where+" return")
		}
	}
}

// boundCandidates returns the declared interface names for a bound
// diagnostic's did-you-mean list.
func (c *checker) boundCandidates() []string {
	if c.auth == nil {
		return nil
	}
	names := c.auth.InterfaceNames()
	sort.Strings(names)
	return names
}

// checkTypeName resolves a type annotation. The rule is deliberately
// two-tier:
//
//   - An UNAPPLIED unknown head is an error. `Ghost` names nothing, so a typo
//     cannot hide as an unconstrained type.
//   - An APPLIED unknown head is an opaque type scheme. The design's worked
//     surface uses illustrative constructors (`Principal<Student>`,
//     `Report<Private>`, `School("apsis")`) that have no declaration and are
//     meant to stay opaque; its arguments are part of the opaque type, so the
//     walk does not descend into them. A KNOWN head (`List`, `Map`,
//     `Tainted`, `Validated`, a declared enum) still has its arguments
//     resolved, so `List<Ghost>` is an error.
//
// An unapplied `*Capability` head is also accepted: an undeclared head is the
// documented M18a/M18b legacy boundary, not a typo.
func (c *checker) checkTypeName(t *syntax.Type, known map[string]bool, candidates []string, site syntax.DeclSite, where string) {
	if t == nil {
		return
	}
	switch t.Kind {
	case syntax.TypeLiteral:
		return
	case syntax.TypeUnion:
		for _, alt := range t.Union {
			c.checkTypeName(alt, known, candidates, site, where)
		}
		return
	}
	if t.Name == "" {
		return
	}
	resolved := known[t.Name] || isLegacyCapabilityHead(t.Name)
	if !resolved && len(t.Args) == 0 {
		e := belayerr.UnknownTypeName(site.Line, site.Col, t.Name, candidates)
		e.Msg += " in " + where
		c.add(e)
		return
	}
	if !resolved {
		// Opaque applied type scheme: its arguments are not independently
		// resolved (they are part of the opaque type).
		return
	}
	for _, arg := range t.Args {
		c.checkTypeName(arg, known, candidates, site, where)
	}
}

// isLegacyCapabilityHead reports whether name is an undeclared capability head
// (`AuthCapability`). Worlds and precise typing explicitly relax for these, so
// they are parameter types even with no declaration.
func isLegacyCapabilityHead(name string) bool {
	return strings.HasSuffix(name, "Capability")
}
