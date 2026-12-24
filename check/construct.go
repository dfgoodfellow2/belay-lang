package check

import (
	"fmt"
	"strings"

	belayerr "github.com/belay-lang/belay/errors"
	"github.com/belay-lang/belay/syntax"
)

// pushAssume extends the current path with one branch condition (or its
// negation). The field-claim prover reads this stack at every construction.
func (c *checker) pushAssume(cond syntax.VerbInstance, line, col int, negated bool) {
	c.assumes = append(c.assumes, branchAssume{Cond: cond, Negated: negated, Line: line, Col: col})
}

func (c *checker) popAssume() {
	if len(c.assumes) > 0 {
		c.assumes = c.assumes[:len(c.assumes)-1]
	}
}

// reportTypeCollisions reports duplicate top-level type-like names inside one
// file for a standalone check: structs, enums, interfaces, and capabilities
// share one reserved namespace (M18a). A project check reports collisions once,
// in checkNames, where cross-file duplicates are visible too.
func (c *checker) reportTypeCollisions(src []byte, f *syntax.File) {
	if f == nil {
		return
	}
	sites := syntax.DeclSites(src)
	type first struct {
		kind string
		site syntax.DeclSite
	}
	seen := make(map[string]first)
	di := 0
	for _, d := range f.Decls {
		var site syntax.DeclSite
		if di < len(sites) {
			site = sites[di]
		}
		di++
		var name, kind string
		switch x := d.(type) {
		case *syntax.TypeDecl:
			name, kind = x.Name, "type"
		case *syntax.EnumDecl:
			name, kind = x.Name, "enum"
		case *syntax.InterfaceDecl:
			name, kind = x.Name, "interface"
		case *syntax.CapabilityDecl:
			name, kind = x.Name, "capability"
		default:
			continue
		}
		if syntax.IsBaseName(name) {
			c.add(belayerr.ReservedName(site.Line, site.Col, name, kind))
			continue
		}
		if prev, ok := seen[name]; ok {
			c.add(belayerr.NameCollision(site.Line, site.Col, name, kind, prev.kind, "", "", prev.site.Line, prev.site.Col))
			continue
		}
		seen[name] = first{kind: kind, site: site}
	}
}

// checkConstruction type-checks a memberwise struct construction:
// `Account(owner: "ada", balance: n)`. Every field must be named exactly once;
// each value is checked against the declared field type; and each `where`
// claim is decided against the current context.
func (c *checker) checkConstruction(fs *FunctionSummary, scope *Scope, x *syntax.CallBodyExpr, td *TypeDeclInfo) Type {
	values := make(map[string]syntax.BodyExpr, len(x.Args))
	positions := make(map[string]int, len(x.Args))
	for _, a := range x.Args {
		na, ok := a.(*syntax.NamedArgExpr)
		if !ok {
			c.add(belayerr.Construction(x.Line, x.Col, td.Name,
				"positional argument in a struct construction",
				"name each field: `"+td.Name+"("+strings.Join(td.FieldNames(), ": ..., ")+": ...)`"))
			continue
		}
		if td.Field(na.Name) == nil {
			c.add(belayerr.Construction(na.Line, na.Col, td.Name,
				"unknown field `"+na.Name+"`",
				"declared fields: "+strings.Join(td.FieldNames(), ", ")))
			continue
		}
		if _, dup := values[na.Name]; dup {
			c.add(belayerr.Construction(na.Line, na.Col, td.Name,
				"field `"+na.Name+"` is given more than once"))
			continue
		}
		values[na.Name] = na.Value
		positions[na.Name] = na.Line
	}

	// Field values are checked in declaration order so diagnostics are stable.
	for i := range td.Fields {
		f := &td.Fields[i]
		v, ok := values[f.Name]
		if !ok {
			c.add(belayerr.Construction(x.Line, x.Col, td.Name,
				"missing field `"+f.Name+"`",
				"every field is required: "+strings.Join(td.FieldNames(), ", ")))
			continue
		}
		where := "field `" + f.Name + "` of `" + td.Name + "`"
		got := c.checkExpr(fs, scope, v, f.Type, where)
		// M-arc②: a GC record must never retain region bytes; a field is a
		// sink. A flat record copied whole by `a.copy(Row(...))` is legal: its
		// fields are GC at construction time and the copy is region-owned.
		c.regionSink(scope, v, where, "escape")
		if !c.checkFlowAt(scope, v, got, f.Type, x.Line, x.Col, where) {
			continue
		}
		c.applyFieldClaim(fs, scope, td, f, values, v)
	}
	return Type{Text: td.Name}
}

// applyFieldClaim decides one field claim for a construction or update and
// records the outcome: silent when proven, E_CLAIM when refuted, and a
// FieldCheck (the runtime fallback) when unprovable.
func (c *checker) applyFieldClaim(fs *FunctionSummary, scope *Scope, td *TypeDeclInfo, f *FieldInfo, bind map[string]syntax.BodyExpr, value syntax.BodyExpr) {
	if f.Claim == nil {
		return
	}
	line, col := exprPos(value)
	line, col = claimPos(value, line, col)
	c.applyFieldClaimAt(fs, scope, td, f, bind, line, col)
}

// applyFieldClaimAt is the position-explicit form used by sibling-dependent
// update checks, where the obligation is keyed at the update expression rather
// than at a field value.
func (c *checker) applyFieldClaimAt(fs *FunctionSummary, scope *Scope, td *TypeDeclInfo, f *FieldInfo, bind map[string]syntax.BodyExpr, line, col int) {
	if f.Claim == nil {
		return
	}
	tri := c.decideFieldClaim(scope, f, bind)
	switch tri {
	case claimTrue:
		// Statically verified: the value's type is trusted downstream and no
		// runtime check is inserted.
	case claimFalse:
		c.add(belayerr.ClaimViolated(line, col, td.Name, f.Name, f.ClaimText()))
	default:
		// Not provable here: the runtime check is the dynamic fallback. M14b
		// inserts it identically in the interpreter and the C backend.
		//
		// M31: the INFO record teaches the proving context at the moment of
		// need. This is not a rewrite suggestion — it names the two static
		// doors the same claim already has.
		fs.FieldChecks = append(fs.FieldChecks, FieldCheck{
			Function:     fs.Name,
			Construction: td.Name,
			Field:        f.Name,
			Claim:        f.ClaimText(),
			Line:         line,
			Col:          col,
			Hint:         "this claim is a runtime guard; it is provable inside a `when` branch that establishes it (and by the caller's `requires`)",
		})
	}
}

// claimPos falls back to the enclosing construction when an expression has no
// position of its own.
func claimPos(e syntax.BodyExpr, line, col int) (int, int) {
	if line > 0 && col > 0 {
		return line, col
	}
	return exprPos(e)
}

// checkUpdate type-checks `{ recv | field = value, ... }`: the receiver must be
// a declared struct value, each named field must exist and take a value of its
// declared type, and only the CHANGED fields' claims are re-checked (unchanged
// fields are copied and already satisfied their invariants).
func (c *checker) checkUpdate(fs *FunctionSummary, scope *Scope, x *syntax.UpdateExpr) Type {
	recvT := c.checkExpr(fs, scope, x.Recv, UnknownType(), "record update base")
	var td *TypeDeclInfo
	if !recvT.IsUnknown() {
		td = c.types[typeHead(recvT.Text)]
	}
	if recvT.IsUnknown() || td == nil || td.Kind != "struct" {
		line, col := exprPos(x.Recv)
		c.add(operatorTypeError(line, col, recvT, "a declared struct type",
			"a record update needs a record value: `{ recv | field = value }`"))
		for _, ch := range x.Fields {
			c.checkExpr(fs, scope, ch.Value, UnknownType(), "record update field `"+ch.Name+"`")
		}
		return UnknownType()
	}

	// Bind every field: changed fields to their new values, unchanged fields to
	// their access path when the receiver is a plain symbol chain.
	bind := make(map[string]syntax.BodyExpr, len(td.Fields))
	if path, ok := accessPath(x.Recv); ok {
		for _, f := range td.Fields {
			bind[f.Name] = &syntax.SymExpr{Name: path + "." + f.Name, Line: x.Line, Col: x.Col}
		}
	}
	changed := make(map[string]bool, len(x.Fields))
	var order []string
	for _, ch := range x.Fields {
		f := td.Field(ch.Name)
		if f == nil {
			c.add(belayerr.Construction(ch.Line, ch.Col, td.Name,
				"unknown field `"+ch.Name+"`",
				"declared fields: "+strings.Join(td.FieldNames(), ", ")))
			continue
		}
		if changed[ch.Name] {
			c.add(belayerr.Construction(ch.Line, ch.Col, td.Name,
				"field `"+ch.Name+"` is updated more than once"))
			continue
		}
		where := "updated field `" + f.Name + "` of `" + td.Name + "`"
		got := c.checkExpr(fs, scope, ch.Value, f.Type, where)
		c.checkFlowAt(scope, ch.Value, got, f.Type, x.Line, x.Col, where)
		changed[ch.Name] = true
		bind[ch.Name] = ch.Value
		order = append(order, ch.Name)
	}

	// Claims are decided after every new value is bound, so a claim may
	// mention another changed field.
	for _, name := range order {
		f := td.Field(name)
		if f == nil || !changed[name] {
			continue
		}
		var value syntax.BodyExpr
		for _, ch := range x.Fields {
			if ch.Name == name {
				value = ch.Value
				break
			}
		}
		c.applyFieldClaim(fs, scope, td, f, bind, value)
	}

	// M26: an unchanged field's claim may mention a changed sibling
	// (`high: Int where high >= low` when only `low` changes). Such a claim is
	// re-decided with the new bindings; if unprovable it records a runtime
	// guard keyed at the update expression, which the interpreter and C backend
	// reproduce. Claims whose fields do not intersect the changed set keep
	// their construction-time decision.
	for i := range td.Fields {
		f := &td.Fields[i]
		if f.Claim == nil || changed[f.Name] {
			continue
		}
		if !claimReferencesAny(f.Claim, changed) {
			continue
		}
		c.applyFieldClaimAt(fs, scope, td, f, bind, x.Line, x.Col)
	}
	return Type{Text: td.Name}
}

// claimReferencesAny reports whether the claim mentions any name in set.
func claimReferencesAny(e syntax.Expr, set map[string]bool) bool {
	switch x := e.(type) {
	case *syntax.NameExpr:
		return set[x.Name]
	case *syntax.CallExpr:
		for _, a := range x.Args {
			if claimReferencesAny(a, set) {
				return true
			}
		}
	case *syntax.BinaryExpr:
		return claimReferencesAny(x.Left, set) || claimReferencesAny(x.Right, set)
	case *syntax.NotExpr:
		return claimReferencesAny(x.Operand, set)
	case *syntax.NegExpr:
		return claimReferencesAny(x.Operand, set)
	}
	return false
}

// decideFieldClaim runs the claim prover with the caller's proof context and
// the construction bindings (field name -> argument expression).
//
// M33 (the Dafny well-formedness model): the enclosing declaration's `requires`
// are in scope at every construction site. A precondition the caller must
// establish is an assumption the callee may use, so `requires smt.ge(deposit,
// 0)` discharges `Account(balance: deposit)`'s `balance >= 0` at check — no
// runtime guard. Branch conditions from `when`/`dispatch` stack on top, exactly
// as before. Dropping a fact can only weaken a proof, so unpromising context
// keeps the runtime guard unchanged.
//
// M34: assuming a precondition is sound only if every caller establishes it.
// When the claim is true WITH the requires but not without them, the callee has
// traded a runtime guard for a caller obligation; record that fact so the gate
// can refuse an undecided call site instead of trusting an unproven promise.
func (c *checker) decideFieldClaim(scope *Scope, f *FieldInfo, values map[string]syntax.BodyExpr) claimTri {
	if f.Claim == nil {
		return claimTrue
	}
	p := newClaimant(c, scope)
	for _, a := range c.assumes {
		p.addAssume(a)
	}
	// Decide once against the branch/let context alone, then again with the
	// enclosing declaration's preconditions. A claim that flips from
	// not-true to true is a `requires`-dependent discharge (M34).
	without := p.decide(f.Claim, values)
	for _, ct := range c.requires {
		p.addContractAssume(ct)
	}
	with := p.decide(f.Claim, values)
	if with == claimTrue && without != claimTrue && len(c.requires) > 0 {
		c.requiresDischarged = true
	}
	return with
}

// checkEnumConstruction type-checks `SessionState.authed(p)`: the case must
// exist, a payload case takes exactly one positional argument of the declared
// payload type, and a nullary case takes none.
//
// M16: an enum with type parameters (the Base `Result<T, E>`) is checked
// expected-type-directed, exactly like a collection literal. The expected type
// supplies the arguments (`-> Result<Report, AuthError>`), the case's payload
// is checked against the substituted parameter, and the construction's type is
// the expected type. There is no inference: a bare `Result.ok(x)` with no
// expected `Result<...>` is E_TYPE with the annotate hint.
func (c *checker) checkEnumConstruction(fs *FunctionSummary, scope *Scope, x *syntax.CallBodyExpr, td *TypeDeclInfo, caseName string, expected Type) Type {
	cs := td.Case(caseName)
	if cs == nil {
		c.add(belayerr.Construction(x.Line, x.Col, td.Name,
			"unknown case `"+caseName+"`",
			"declared cases: "+strings.Join(td.CaseNames(), ", ")))
		return Type{Text: td.Name}
	}

	resultType := Type{Text: td.Name}
	var payloadTypes []Type
	if len(td.TypeParams) > 0 {
		if expected.Unknown || typeHead(expected.Text) != td.Name || len(expected.TypeArgs()) != len(td.TypeParams) {
			c.add(enumNeedsType(x.Line, x.Col, td.Name, caseName))
			for _, a := range x.Args {
				c.checkExpr(fs, scope, a, UnknownType(), "payload of `"+td.Name+"."+caseName+"`")
			}
			return UnknownType()
		}
		resultType = expected
		payloadTypes = td.PayloadTypesFor(caseName, expected)
	} else if cs.HasPayload {
		payloadTypes = cs.PayloadTypes
	}

	payloadNames := cs.PayloadNames
	if len(payloadNames) == 0 && cs.HasPayload {
		payloadNames = []string{cs.PayloadName}
	}

	if len(payloadTypes) == 0 {
		if len(x.Args) != 0 {
			c.add(belayerr.Construction(x.Line, x.Col, td.Name,
				"case `"+caseName+"` takes no payload"))
		}
		return resultType
	}
	if len(x.Args) != len(payloadTypes) {
		c.add(belayerr.Construction(x.Line, x.Col, td.Name,
			fmt.Sprintf("case `%s.%s` takes exactly %d payload value(s), got %d",
				td.Name, caseName, len(payloadTypes), len(x.Args))))
		for _, a := range x.Args {
			c.checkExpr(fs, scope, a, UnknownType(), "payload of `"+td.Name+"."+caseName+"`")
		}
		return resultType
	}

	// Named payloads are matched by declared name; positional payloads bind in
	// declaration order. Mixing the two forms is refused so an argument's
	// target is always unambiguous.
	named := false
	for _, a := range x.Args {
		if _, ok := a.(*syntax.NamedArgExpr); ok {
			named = true
			break
		}
	}
	checkOne := func(arg syntax.BodyExpr, i int) {
		where := "payload `" + payloadNames[i] + "` of case `" + td.Name + "." + caseName + "`"
		got := c.checkExpr(fs, scope, arg, payloadTypes[i], where)
		if c.checkHxPayloadSink(scope, td, caseName, i, payloadNames[i], arg, got) {
			return
		}
		c.checkFlowAt(scope, arg, got, payloadTypes[i], x.Line, x.Col, where)
	}
	if named {
		index := make(map[string]int, len(payloadNames))
		for i, n := range payloadNames {
			index[n] = i
		}
		seen := make([]bool, len(payloadTypes))
		for _, a := range x.Args {
			na, ok := a.(*syntax.NamedArgExpr)
			if !ok {
				c.add(belayerr.Construction(x.Line, x.Col, td.Name,
					"mixes positional and named payload arguments",
					"name every payload, or write them positionally"))
				continue
			}
			i, ok := index[na.Name]
			if !ok {
				c.add(belayerr.Construction(na.Line, na.Col, td.Name,
					"unknown payload `"+na.Name+"` for case `"+caseName+"`",
					"declared payloads: "+strings.Join(payloadNames, ", ")))
				continue
			}
			if seen[i] {
				c.add(belayerr.Construction(na.Line, na.Col, td.Name,
					"payload `"+na.Name+"` is given more than once"))
				continue
			}
			seen[i] = true
			checkOne(na.Value, i)
		}
		for i, ok := range seen {
			if !ok {
				c.add(belayerr.Construction(x.Line, x.Col, td.Name,
					"missing payload `"+payloadNames[i]+"`",
					"every payload is required: "+strings.Join(payloadNames, ", ")))
			}
		}
		return resultType
	}
	for i, a := range x.Args {
		checkOne(a, i)
	}
	return resultType
}

// checkHxPayloadSink applies the Hx fragment enum's sink rules at construction
// (htmx-door chain, increment 1). The `html` payload (position 0 of both
// cases) is a render sink: a Tainted value reaching it is E_TAINT with a hint
// naming the coming `html` escape verb, and this hook is the ONLY taint
// emitter for that position (the generic checkFlowAt is suppressed). The
// `headers` case's header payloads (positions 1-4) refuse CR/LF/control bytes
// in a literal value — the header-injection rule, mirroring the 201 Location
// validation's spirit (validLocation) but enforced at check time. A
// non-literal header value skips this increment (the dynamic-value rule lands
// with the escape verb in increment 3); the runtime mapping re-validates as
// defense in depth (increment 2).
//
// It returns true when it reported, and the caller skips the generic flow
// check (the specialized diagnostic wins).
func (c *checker) checkHxPayloadSink(scope *Scope, td *TypeDeclInfo, caseName string, i int, payloadName string, arg syntax.BodyExpr, got Type) bool {
	if td.Name != "Hx" {
		return false
	}
	line, col := exprPos(arg)
	if i == 0 {
		// The html payload is a render sink. A taint carrier that is a declared
		// record (rather than a Tainted wrapper) is a type mismatch, not this
		// sink: the payload is declared String, so checkFlowAt reports E_TYPE
		// for it and the generic path stays intact.
		if !got.IsTainted() {
			return false
		}
		srcLine, srcCol := c.taintSource(scope, arg)
		e := belayerr.TaintedFlow(line, col, got.String(), "String", srcLine, srcCol)
		e.Hints = append(e.Hints,
			"an Hx fragment is a render sink: a tainted value spliced into the html body is the injection path",
			"escape it first (the `html` verb lands in a later increment), then pass the clean value")
		c.add(e)
		return true
	}
	// Header payloads 1-4 (`trigger`, `redirect`, `push_url`, `retarget`):
	// refuse CR/LF/control bytes in the literal text only.
	if caseName == "headers" {
		if bad, ok := hxHeaderControlByte(arg); ok {
			c.add(belayerr.HxHeaderInjection(line, col, payloadName, bad))
			return true
		}
	}
	return false
}

// hxHeaderControlByte returns the first CR/LF/control byte in a statically
// known string argument: a plain string literal, or an interpolated string's
// literal segments. ok is false when the argument is not statically known (a
// variable or call result) or carries no control byte. A dynamic header value
// is not checkable here; the runtime mapping re-validates it as defense in
// depth (increment 2).
func hxHeaderControlByte(arg syntax.BodyExpr) (byte, bool) {
	scan := func(s string) (byte, bool) {
		for i := 0; i < len(s); i++ {
			b := s[i]
			if b == '\r' || b == '\n' || b < 0x20 || b == 0x7f {
				return b, true
			}
		}
		return 0, false
	}
	switch x := arg.(type) {
	case *syntax.LitBodyExpr:
		if x.Kind == syntax.LitString {
			return scan(x.Text)
		}
	case *syntax.InterpStringExpr:
		for _, seg := range x.Segs {
			if seg.Kind == syntax.InterpLit {
				if b, ok := scan(seg.Lit); ok {
					return b, true
				}
			}
		}
	}
	return 0, false
}

// enumNeedsType is E_TYPE for a parameterized enum construction with no
// expected type. The rule mirrors M15's collection literal: the definition
// supplies the type arguments, and the hint is the fixed repair an agent keys
// off.
func enumNeedsType(line, col int, typ, caseName string) *belayerr.Err {
	e := belayerr.TypeMismatch(line, col,
		typ+"."+caseName+"(...)", "an expected `"+typ+"<...>`", line, col)
	e.Hints = []string{
		"parameterized enum construction requires a type — annotate the binding",
		"e.g. `let r: Result<Report, AuthError> = Result.ok(report)`",
		"or return it from a function whose signature declares `-> Result<T, E>`",
	}
	return e
}

// fieldAccessType resolves a dotted access chain against declared types.
// `acct.balance` on an `Account` yields the field's declared type; a `taint`
// field yields `Tainted<T>`, which the M8 flow rule treats as a source.
//
// M22: a field read through a `Tainted<R>` receiver is itself tainted. The
// wrapper is unwrapped only to resolve the field's declared type, and the
// result is re-wrapped `Tainted<FieldType>` (deep taint through declared
// structs). This closes the `box.secret` laundering path: a field of a tainted
// record can never flow out as a clean value. A receiver whose declared shape
// is not a struct keeps the M2 opaque answer, so capability and foreign field
// access is unchanged.
func (c *checker) fieldAccessType(scope *Scope, path string, line, col int) Type {
	parts := strings.Split(path, ".")
	if len(parts) < 2 {
		return UnknownType()
	}
	sym, ok := scope.Lookup(parts[0])
	if !ok {
		return UnknownType()
	}
	typ := sym.Type
	tainted := typ.IsTainted()
	for i := 1; i < len(parts); i++ {
		if inner, ok := typ.TaintedInner(); ok {
			typ = inner
			tainted = true
		} else if typ.IsTainted() {
			// A union or nested tainted wrapper with no single payload: keep
			// the opaque answer but never lose the taint.
			tainted = true
		}
		td := c.types[typeHead(typ.Text)]
		if td != nil && td.Kind == "enum" && !typ.Unknown {
			c.add(belayerr.EnumFieldAccess(line, col, td.Name, parts[i], td.CaseNames()))
			return UnknownType()
		}
		if td == nil {
			// NT-2: an Interval exposes its Decimal endpoints. The component
			// type is the endpoint's scale, so `iv.lo`/`iv.hi` flow as Decimals.
			if is, ok := intervalScale(typ); ok {
				switch parts[i] {
				case "lo", "hi":
					comp := Type{Text: fmt.Sprintf("Decimal<%d>", is)}
					if tainted {
						comp = TaintOf(comp)
					}
					typ = comp
					continue
				default:
					c.add(belayerr.UnmatchedSymbol(line, col,
						"Interval."+parts[i], []string{"lo", "hi"}))
					return UnknownType()
				}
			}
			// The has-guard obligation (record-surface arc I4, design-
			// record-surface §3.5): a member read of a nullable rows field on
			// a Row receiver carries `has(field)`, proven ONLY by an enclosing
			// non-negated `recv.has(.field)` citation on the branch-assumption
			// stack (the M34 seam the taint discipline already owns). An
			// unguarded read refuses E_HAS_GUARD naming the receiver, the
			// field, and the exact guard spelling — the taint discipline
			// applied to absence: no runtime tri-state, ever. A non-Row
			// receiver (a declared struct, a body schema, a foreign value) and
			// a non-nullable field carry no obligation — serial behavior
			// preserved.
			if typeHead(typ.Text) == "Row" && !typ.Unknown && c.nullableRowsField(parts[i]) {
				recv := strings.Join(parts[:i], ".")
				if !c.hasGuardEntailed(recv, parts[i]) {
					c.add(belayerr.HasGuard(line, col, recv, parts[i]))
					if tainted {
						return TaintOf(UnknownType())
					}
					return UnknownType()
				}
			}
			// TF-2: a structured foreign result is typed by its declared body
			// schema. Field access uses the schema's types; a tainted field
			// (or a tainted whole result) stays Tainted.
			if bd := c.bodySchemas[typeHead(typ.Text)]; bd != nil {
				var field *syntax.FieldDecl
				for j := range bd.Fields {
					if bd.Fields[j].Name == parts[i] {
						field = &bd.Fields[j]
						break
					}
				}
				if field == nil {
					names := make([]string, len(bd.Fields))
					for j, f := range bd.Fields {
						names[j] = f.Name
					}
					c.add(belayerr.UnmatchedSymbol(line, col, bd.Name+"."+parts[i], names))
					return UnknownType()
				}
				typ = FromSyntax(field.Type)
				if field.Taint {
					typ = TaintOf(typ)
				}
				if tainted {
					typ = TaintOf(typ)
				}
				continue
			}
			if tainted {
				return TaintOf(UnknownType())
			}
			return UnknownType()
		}
		if td.Kind != "struct" {
			if tainted {
				return TaintOf(UnknownType())
			}
			return UnknownType()
		}
		f := td.Field(parts[i])
		if f == nil {
			c.add(belayerr.UnmatchedSymbol(line, col, td.Name+"."+parts[i], td.FieldNames()))
			return UnknownType()
		}
		typ = f.Type
		if f.Taint {
			typ = TaintOf(typ)
		}
		if tainted {
			// Deep taint: any field read through a tainted receiver carries
			// the outer taint.
			typ = TaintOf(typ)
		}
	}
	return typ
}
