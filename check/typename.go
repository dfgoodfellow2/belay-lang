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
	add("Int", "String", "Bool", "Atom", "Unit", "List", "Map", "Set",
		"Tainted", "Validated", "Secret", "Decimal", "Interval")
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
		if sealed := chanOfSealed(p.Type); sealed != "" {
			c.add(belayerr.Scope(site.Line, site.Col,
				"a `chan<"+sealed+">` is a storage position ("+where+" parameter `"+p.Name+"`)",
				"a "+sealed+" is request-scoped: it cannot be stored in a channel",
				"derive it inside the handler; pass the result, not the authority"))
		}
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
		if sealed := chanOfSealed(ret); sealed != "" {
			c.add(belayerr.Scope(site.Line, site.Col,
				"a `chan<"+sealed+">` is a storage position ("+where+" return)",
				"a "+sealed+" is request-scoped: it cannot be stored in a channel",
				"derive it inside the handler; pass the result, not the authority"))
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
//     `Report<Private>`, `Org("apsis")`) that have no declaration and are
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
	// IT5-3a-iii: `LoopHandle<M>` is the program's enqueue-only authority into
	// one declared runloop. It is not a user-declarable type, so the checker
	// special-cases the head exactly like the sealed identity heads. The single
	// argument must name a declared ENUM that is ALSO a declared runloop inbox:
	// the handle's message type IS the loop's inbox, so enqueue authority names
	// a real loop. E_RUNLOOP_INBOX is reused deliberately (the sanctioned
	// choice): both failures are inbox-shape mismatches rather than typos, and
	// the runloop rows already carry this code for exactly that meaning.
	if t.Name == "LoopHandle" {
		c.checkLoopHandleTypeName(t, site, where)
		return
	}
	if t.Name == "Principal" {
		c.checkPrincipalType(t, site, where)
		return
	}
	// Session and DbScope are sealed heads with checked arguments (M36b).
	if t.Name == "Session" {
		c.checkSessionType(t, site, where)
		return
	}
	if t.Name == "DbScope" {
		c.checkDbScopeType(t, site, where)
		return
	}
	// DbTable is the table-scoped handle (storage-generalization I2): the
	// same sealed-argument discipline as DbScope, with the first argument
	// naming a declared rows schema instead of a scope.
	if t.Name == "DbTable" {
		c.checkDbTableType(t, site, where)
		return
	}
	// Read and Write are sealed Base markers: they are legal only as the
	// second argument of Principal, DbScope, and Session, or as the third
	// argument of DbTable.
	if t.Name == "Read" || t.Name == "Write" {
		c.add(belayerr.IdentityType(site.Line, site.Col,
			"`"+t.Name+"` is a sealed marker, not a value type",
			"`Read` and `Write` are legal only as the second argument of `Principal`, `DbScope`, or `Session`, or the third argument of `DbTable`",
			"write `Principal<Student, "+t.Name+">`, `DbScope<Student, "+t.Name+">`, or `DbTable<Notes, Student, "+t.Name+">`"))
		return
	}
	// RK-1: a Map key must be a scalar or a flat record of scalars.
	if t.Name == "Map" && len(t.Args) >= 1 {
		c.checkMapKeyType(c.typeFromSyntax(t.Args[0]), site.Line, site.Col)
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

// checkLoopHandleTypeName validates the applied `LoopHandle<M>` head
// (IT5-3a-iii). The row is deliberately narrow:
//
//   - exactly one type argument: a handle without a message type names no loop;
//   - M's head must be a declared enum (an inbox is an enum of events);
//   - M must be a declared runloop inbox, and the report is E_RUNLOOP_INBOX.
//
// The handle grants no ambient authority: it can only offer one value of M to
// the loop that consumes M. `send` is typed structurally at the call site
// (checkLoopHandleMethod), exactly like the channel and spawn verb families,
// because the interface grammar has no type parameters.
func (c *checker) checkLoopHandleTypeName(t *syntax.Type, site syntax.DeclSite, where string) {
	if len(t.Args) != 1 {
		c.add(belayerr.RunloopInbox(site.Line, site.Col,
			"`LoopHandle` takes exactly one message type",
			"write `LoopHandle<MessageEnum>` naming the runloop's declared inbox",
			"the handle's message type is the loop it may enqueue into"))
		return
	}
	msgT := c.typeFromSyntax(t.Args[0])
	msgText := renderType(msgT)
	msg := typeHead(msgText)
	ti, ok := c.types[msg]
	if !ok || ti.Kind != "enum" {
		c.add(belayerr.RunloopInbox(site.Line, site.Col,
			"`LoopHandle<"+msgText+">`: `"+msg+"` is not a declared enum",
			"a runloop inbox is a declared enum: declare `enum "+msg+" { ... }`",
			"the handle carries one message value of the loop's inbox type"))
		return
	}
	if c.loopInboxes == nil || !c.loopInboxes[msg] {
		c.add(belayerr.RunloopInbox(site.Line, site.Col,
			"`LoopHandle<"+msgText+">`: no runloop consumes `"+msg+"`",
			"declare a runloop `on inbox("+msg+")`, or name the message type it consumes",
			"the handle's message type IS the loop's inbox: enqueue authority names one declared loop"))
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
	if len(t.Args) > 2 {
		c.add(belayerr.IdentityType(site.Line, site.Col,
			"`"+t.String()+"` carries more than two arguments",
			"`Principal<Role>` is read authority; `Principal<Role, Write>` adds the CSRF write bit",
			"no other argument is meaningful"))
		return
	}
	if len(t.Args) == 2 && !isMarker(t.Args[1], "Read") && !isMarker(t.Args[1], "Write") {
		c.add(belayerr.IdentityType(site.Line, site.Col,
			"`Principal` second argument must be `Read` or `Write`, got `"+t.Args[1].String()+"`",
			"`Principal<Student, Write>` is the state-changing authority",
			"`Principal<Student, Read>` is the explicit read synonym"))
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

// checkSessionType validates the sealed `Session<State[, Mode]>` typestate
// (M36b). State is `Guest`, a declared role, or the documentation placeholder
// `R` used by the Identity interface; Mode is the optional write bit.
func (c *checker) checkSessionType(t *syntax.Type, site syntax.DeclSite, where string) {
	if len(t.Args) == 0 {
		c.add(belayerr.IdentityType(site.Line, site.Col,
			"`Session` requires a state — e.g. `Session<Guest>` or `Session<Student>`",
			"`Session<Guest>` is the pre-login state; `Session<Role>` is authenticated",
			"`Session<Role, Write>` is authenticated and CSRF-verified"))
		return
	}
	if len(t.Args) > 2 {
		c.add(belayerr.IdentityType(site.Line, site.Col,
			"`"+t.String()+"` carries more than two arguments",
			"`Session<State>` or `Session<State, Write>`"))
		return
	}
	if len(t.Args) == 2 && !isMarker(t.Args[1], "Read") && !isMarker(t.Args[1], "Write") {
		c.add(belayerr.IdentityType(site.Line, site.Col,
			"`Session` second argument must be `Read` or `Write`, got `"+t.Args[1].String()+"`",
			"the write bit is minted only by `identity.verify_csrf`"))
		return
	}
	state := t.Args[0]
	alts := []*syntax.Type{state}
	if state.Kind == syntax.TypeUnion {
		alts = state.Union
	}
	for _, alt := range alts {
		if alt == nil || alt.Kind != syntax.TypeName || len(alt.Args) > 0 {
			c.add(belayerr.IdentityType(site.Line, site.Col,
				"`Session` state must be `Guest`, a declared role, or a union of roles",
				"e.g. `Session<Guest>` or `Session<Student> | Session<Teacher>`"))
			continue
		}
		if alt.Name == "Guest" || alt.Name == "R" {
			continue
		}
		if c.roles == nil || !c.roles[alt.Name] {
			c.add(belayerr.IdentityType(site.Line, site.Col,
				"`"+alt.Name+"` is not a declared session state or role in "+where,
				"declare `role "+alt.Name+"` first",
				"`Guest` is the pre-login state"))
		}
	}
}

// checkDbScopeType validates the sealed `DbScope<S[, Mode]>` capability
// (M36b). S must be a declared scope; Mode is the optional write bit.
func (c *checker) checkDbScopeType(t *syntax.Type, site syntax.DeclSite, where string) {
	if len(t.Args) == 0 {
		c.add(belayerr.IdentityType(site.Line, site.Col,
			"`DbScope` requires a scope — e.g. `DbScope<Student>`",
			"the scope comes from a declared `scope ... for Role` declaration",
			"the only producer is `db.scoped(p)`"))
		return
	}
	if len(t.Args) > 2 {
		c.add(belayerr.IdentityType(site.Line, site.Col,
			"`"+t.String()+"` carries more than two arguments",
			"`DbScope<Scope>` is read authority; `DbScope<Scope, Write>` adds the write bit"))
		return
	}
	if len(t.Args) == 2 && !isMarker(t.Args[1], "Read") && !isMarker(t.Args[1], "Write") {
		c.add(belayerr.IdentityType(site.Line, site.Col,
			"`DbScope` second argument must be `Read` or `Write`, got `"+t.Args[1].String()+"`",
			"`DbScope<Student, Write>` is the write view"))
		return
	}
	scopeArg := t.Args[0]
	c.checkScopeTypeArg(scopeArg, "DbScope", site, where)
}

// checkScopeTypeArg validates one scope-union argument of a sealed db head:
// every alternative must be the plain name of a declared scope. head names the
// sealed head for the diagnostics ("DbScope" or "DbTable").
func (c *checker) checkScopeTypeArg(arg *syntax.Type, head string, site syntax.DeclSite, where string) {
	alts := []*syntax.Type{arg}
	if arg.Kind == syntax.TypeUnion {
		alts = arg.Union
	}
	for _, alt := range alts {
		if alt == nil || alt.Kind != syntax.TypeName || len(alt.Args) > 0 {
			c.add(belayerr.IdentityType(site.Line, site.Col,
				"`"+head+"` takes a declared scope, got `"+alt.String()+"` in "+where,
				"declare `scope Name(id: Int) for Role` first",
				"a scope is nominal: it names the data view, not a row type"))
			continue
		}
		if alt.Name == "R" {
			// The Identity interface's documentation placeholder resolves at
			// the call site; it is not a concrete scope.
			continue
		}
		if _, ok := c.scopes[alt.Name]; !ok {
			known := c.scopeNames()
			hints := make([]string, 0, len(known)+2)
			for _, cand := range belayerr.DidYouMean(alt.Name, known) {
				hints = append(hints, "did you mean `"+cand+"`?")
			}
			if len(known) > 0 {
				hints = append(hints, "declared scopes: "+strings.Join(known, ", "))
			}
			hints = append(hints, "declare it first: `scope "+alt.Name+"(id: Int) for Role`")
			c.add(belayerr.IdentityType(site.Line, site.Col,
				"`"+alt.Name+"` is not a declared scope in "+where, hints...))
		}
	}
}

// checkDbTableType validates the sealed `DbTable<T, S[, Write]>` handle
// (storage-generalization I2). T must name a declared rows schema — the table
// the handle carries; S is a declared scope (or union of scopes), exactly like
// DbScope's; Write is the optional write bit. The only producer is
// `T.scoped(p)`; a hand-written annotation appears in a signature only when it
// names a real table and a real scope.
func (c *checker) checkDbTableType(t *syntax.Type, site syntax.DeclSite, where string) {
	if len(t.Args) < 2 {
		c.add(belayerr.IdentityType(site.Line, site.Col,
			"`DbTable` requires a table and a scope — e.g. `DbTable<Notes, Student>`",
			"the table names a declared `rows Notes { ... }` declaration; the scope comes from a declared `scope ... for Role`",
			"the only producer is `Notes.scoped(p)`"))
		return
	}
	if len(t.Args) > 3 {
		c.add(belayerr.IdentityType(site.Line, site.Col,
			"`"+t.String()+"` carries more than three arguments",
			"`DbTable<Table, Scope>` is read authority; `DbTable<Table, Scope, Write>` adds the write bit"))
		return
	}
	if len(t.Args) == 3 && !isMarker(t.Args[2], "Read") && !isMarker(t.Args[2], "Write") {
		c.add(belayerr.IdentityType(site.Line, site.Col,
			"`DbTable` third argument must be `Read` or `Write`, got `"+t.Args[2].String()+"`",
			"`DbTable<Notes, Student, Write>` is the write view"))
		return
	}
	tableArg := t.Args[0]
	if tableArg == nil || tableArg.Kind != syntax.TypeName || len(tableArg.Args) > 0 {
		c.add(belayerr.IdentityType(site.Line, site.Col,
			"`DbTable` takes a rows-schema name, got `"+tableArg.String()+"` in "+where,
			"declare `rows Notes { ... }` first",
			"the table is the schema's name lowercased: `rows Notes` selects `notes`"))
		return
	}
	if _, ok := c.rowsSchemas[tableArg.Name]; !ok {
		known := c.rowsSchemaNames()
		hints := make([]string, 0, len(known)+2)
		for _, cand := range belayerr.DidYouMean(tableArg.Name, known) {
			hints = append(hints, "did you mean `"+cand+"`?")
		}
		if len(known) > 0 {
			hints = append(hints, "declared rows schemas: "+strings.Join(known, ", "))
		}
		hints = append(hints, "declare it first: `rows "+tableArg.Name+" { ... }`")
		c.add(belayerr.IdentityType(site.Line, site.Col,
			"`"+tableArg.Name+"` is not a declared rows schema in "+where, hints...))
		return
	}
	c.checkScopeTypeArg(t.Args[1], "DbTable", site, where)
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
