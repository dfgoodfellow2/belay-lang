package check

import (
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

// reportTypeCollisions reports duplicate type names inside one file for a
// standalone check. A project check reports collisions once, in checkNames,
// where cross-file duplicates are visible too.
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
		default:
			continue
		}
		if prev, ok := seen[name]; ok {
			c.add(belayerr.NameCollision(site.Line, site.Col, name, kind, "", prev.kind, prev.site.Line, prev.site.Col))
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
		if !c.checkFlowAt(scope, v, got, f.Type, x.Line, x.Col, where) {
			continue
		}
		if f.Claim == nil {
			continue
		}
		tri := c.decideFieldClaim(scope, f, values)
		line, col := exprPos(v)
		if line == 0 && col == 0 {
			line, col = x.Line, x.Col
		}
		switch tri {
		case claimTrue:
			// Statically verified: the value's type is trusted downstream and
			// no runtime check is needed.
		case claimFalse:
			c.add(belayerr.ClaimViolated(line, col, td.Name, f.Name, f.ClaimText()))
		default:
			// Not provable here: record the required runtime check. M14b
			// inserts the guard in the interpreter and the C backend; M14a
			// reports it as an INFO item.
			fs.FieldChecks = append(fs.FieldChecks, FieldCheck{
				Function:     fs.Name,
				Construction: td.Name,
				Field:        f.Name,
				Claim:        f.ClaimText(),
				Line:         line,
				Col:          col,
			})
		}
	}
	return Type{Text: td.Name}
}

// decideFieldClaim runs the claim prover with the current branch assumptions
// and the construction bindings (field name -> argument expression).
func (c *checker) decideFieldClaim(scope *Scope, f *FieldInfo, values map[string]syntax.BodyExpr) claimTri {
	if f.Claim == nil {
		return claimTrue
	}
	p := newClaimant(c, scope)
	for _, a := range c.assumes {
		p.addAssume(a)
	}
	return p.decide(f.Claim, values)
}

// checkEnumConstruction type-checks `SessionState.authed(p)`: the case must
// exist, a payload case takes exactly one positional argument of the declared
// payload type, and a nullary case takes none.
func (c *checker) checkEnumConstruction(fs *FunctionSummary, scope *Scope, x *syntax.CallBodyExpr, td *TypeDeclInfo, caseName string) Type {
	cs := td.Case(caseName)
	if cs == nil {
		c.add(belayerr.Construction(x.Line, x.Col, td.Name,
			"unknown case `"+caseName+"`",
			"declared cases: "+strings.Join(td.CaseNames(), ", ")))
		return Type{Text: td.Name}
	}
	if !cs.HasPayload {
		if len(x.Args) != 0 {
			c.add(belayerr.Construction(x.Line, x.Col, td.Name,
				"case `"+caseName+"` takes no payload"))
		}
		return Type{Text: td.Name}
	}
	if len(x.Args) != 1 {
		c.add(belayerr.Construction(x.Line, x.Col, td.Name,
			"case `"+caseName+"` takes exactly one payload value"))
		return Type{Text: td.Name}
	}
	where := "payload of case `" + td.Name + "." + caseName + "`"
	got := c.checkExpr(fs, scope, x.Args[0], cs.PayloadType, where)
	c.checkFlowAt(scope, x.Args[0], got, cs.PayloadType, x.Line, x.Col, where)
	return Type{Text: td.Name}
}

// fieldAccessType resolves a dotted access chain against declared types.
// `acct.balance` on an `Account` yields the field's declared type; a `taint`
// field yields `Tainted<T>`, which the M8 flow rule treats as a source. A
// receiver whose declared shape is not a struct keeps the M2 opaque answer, so
// capability and foreign field access is unchanged.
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
	for i := 1; i < len(parts); i++ {
		td := c.types[typeHead(typ.Text)]
		if td == nil || td.Kind != "struct" {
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
	}
	return typ
}
