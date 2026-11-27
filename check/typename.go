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
// M26: an unapplied `*Capability` head is NOT exempt. The old M2/M18a legacy
// boundary let an undeclared head (`FileCapability`, `AuditLogCapability`)
// bypass declared-signature flow checks while the gym still bound it to a real
// family by name — executable taint laundering and audit forgery (Kimi #3,
// Grok t10/t11). An undeclared capability head is now a typo-style
// E_UNKNOWN_TYPE with did-you-mean; declare it (`capability ...`) or use a Base
// capability.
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
	if t.Name == "Principal" {
		c.checkPrincipalType(t, site, where)
		return
	}
	// Session and DbScope are sealed heads too (M36b). They are reserved so
	// user code cannot shadow them, but their argument semantics (the session
	// typestate and the scope map) land with M36b: for M36a the arguments are
	// accepted as part of the sealed type, not resolved as ordinary types.
	if t.Name == "Session" || t.Name == "DbScope" {
		return
	}
	resolved := known[t.Name]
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

// checkPrincipalType validates the sealed `Principal<R>` head (M36a).
//
// Principal is no longer an opaque scheme: it is a known head with checked
// arguments. The rule is deliberately narrow because it is the identity
// token's whole review surface:
//
//   - a bare `Principal` is E_TYPE: the role argument is the WHO half of the
//     three-layer model, so an unknown role is not a weaker claim, it is an
//     unanswerable one;
//   - each alternative of `R` must name a declared `role`;
//   - `Guest` is the Base pre-login marker and is never a Principal;
//   - M36a is read authority only: the second argument (the CSRF write bit)
//     lands in M36b, so it is reported with that exact next move rather than
//     silently accepted.
//
// The role names are NOT added to the ordinary type namespace: a bare role is
// not a value type, and accepting `fn f(x: Student)` would invent a second
// meaning for the same name.
func (c *checker) checkPrincipalType(t *syntax.Type, site syntax.DeclSite, where string) {
	if len(t.Args) == 0 {
		c.add(belayerr.IdentityType(site.Line, site.Col,
			"`Principal` requires a role — e.g. `Principal<Student>`",
			"the role argument names WHO the identity is: declare `role Student` and write `Principal<Student>`",
			"a bare `Principal` is not a weaker identity, it is an unanswerable one"))
		return
	}
	if len(t.Args) > 1 {
		c.add(belayerr.IdentityType(site.Line, site.Col,
			"`"+t.String()+"` carries a second argument; M36a is read authority only",
			"the CSRF write bit (`Principal<R, Write>`) lands in M36b with `verify_csrf`",
			"write `Principal<"+t.Args[0].String()+">` for a read principal today"))
		return
	}
	role := t.Args[0]
	if role.Kind == syntax.TypeUnion {
		for _, alt := range role.Union {
			c.checkPrincipalRole(alt, site, where)
		}
		return
	}
	c.checkPrincipalRole(role, site, where)
}

// checkPrincipalRole validates one role argument of a Principal.
func (c *checker) checkPrincipalRole(role *syntax.Type, site syntax.DeclSite, where string) {
	if role == nil || role.Kind != syntax.TypeName || len(role.Args) > 0 {
		shown := "the role argument"
		if role != nil {
			shown = "`" + role.String() + "`"
		}
		c.add(belayerr.IdentityType(site.Line, site.Col,
			"`Principal` takes a declared role, got "+shown+" in "+where,
			"a role is a nominal name: `role Student`",
			"write `Principal<Student>`, or a union `Principal<Student | Teacher>`"))
		return
	}
	if role.Name == "Guest" {
		c.add(belayerr.IdentityType(site.Line, site.Col,
			"`Guest` is the pre-login session state, not an identity",
			"a guest is not a Principal: log in and use the resolved role instead",
			"`Session<Guest>` is the login route's input; `Principal<Student>` is the result"))
		return
	}
	if c.roles != nil && c.roles[role.Name] {
		return
	}
	known := make([]string, 0, len(c.roles))
	for name := range c.roles {
		known = append(known, name)
	}
	sort.Strings(known)
	hints := make([]string, 0, len(known)+2)
	for _, cand := range belayerr.DidYouMean(role.Name, known) {
		hints = append(hints, "did you mean `"+cand+"`?")
	}
	if len(known) > 0 {
		hints = append(hints, "declared roles: "+strings.Join(known, ", "))
	}
	hints = append(hints, "declare it first: `role "+role.Name+"`")
	c.add(belayerr.IdentityType(site.Line, site.Col,
		"`"+role.Name+"` is not a declared role in "+where, hints...))
}
