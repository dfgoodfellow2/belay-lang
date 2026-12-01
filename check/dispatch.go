package check

import (
	"sort"
	"strconv"
	"strings"

	belayerr "github.com/belay-lang/belay/errors"
	"github.com/belay-lang/belay/syntax"
)

// Partition is a law-declared exhaustive verb set, the shape a `dispatch`
// covers. A partition law is one claim: a flat `or` chain of Bool verb
// applications over the law's single quantified variable, e.g.
//
//	law account: for u: Account
//	  is_active(u) or is_locked(u) or is_closed(u)
//
// The law does double duty: it is the totality claim (proved by the normal
// proof gate) and the dispatch declaration (its verb set is the case set).
type Partition struct {
	Name string
	Var  string
	// Type is the quantifier's declared type (canonical text). A dispatch's
	// subject type must match it (M26): a String partition dispatched on an
	// Int has no valid target and is not a total partition of the Int domain.
	Type  string
	Verbs []string
}

// PartitionOf extracts a Partition from a law, or reports false when the law is
// not a partition (not exactly one quantifier, not exactly one disjunction
// claim, or a disjunct that is not a verb application over the quantifier).
func PartitionOf(law *syntax.LawDecl) (*Partition, bool) {
	if law == nil || len(law.For) != 1 || len(law.Claims) != 1 {
		return nil, false
	}
	variable := law.For[0].Name
	var verbs []string
	var walk func(e syntax.Expr) bool
	walk = func(e syntax.Expr) bool {
		switch x := e.(type) {
		case *syntax.BinaryExpr:
			if x.Op != "or" {
				return false
			}
			return walk(x.Left) && walk(x.Right)
		case *syntax.CallExpr:
			if x.Callee == "" || len(x.Args) != 1 {
				return false
			}
			n, ok := x.Args[0].(*syntax.NameExpr)
			if !ok || n.Name != variable {
				return false
			}
			verbs = append(verbs, x.Callee)
			return true
		default:
			return false
		}
	}
	if !walk(law.Claims[0]) || len(verbs) == 0 {
		return nil, false
	}
	seen := make(map[string]bool, len(verbs))
	for _, v := range verbs {
		if seen[v] {
			return nil, false
		}
		seen[v] = true
	}
	quantType := ""
	if law.For[0].Type != nil {
		quantType = law.For[0].Type.String()
	}
	return &Partition{Name: law.Name, Var: variable, Type: quantType, Verbs: verbs}, true
}

// collectPartitions indexes the partition laws declared in a file.
func collectPartitions(decls []syntax.Decl) map[string]*Partition {
	out := make(map[string]*Partition)
	for _, d := range decls {
		law, ok := d.(*syntax.LawDecl)
		if !ok {
			continue
		}
		if p, ok := PartitionOf(law); ok {
			if _, exists := out[p.Name]; !exists {
				out[p.Name] = p
			}
		}
	}
	return out
}

// dispatchBranch is one checked case body: its inferred value type and the
// position to name when branch types disagree (M31 value-mode dispatch).
type dispatchBranch struct {
	Type      Type
	Line, Col int
	What      string
}

// checkEnumDispatch checks `dispatch x on <label> { when case ... }` for an
// enum-typed subject. The label must name the declared enum (M14b; this keeps
// runtime dispatch keyed by the type declaration). Exhaustiveness is the enum's
// case set: the case set must equal it exactly. A payload case names a binding
// in its `when` citation (`when authed(p) { ... }`) and that binding is in
// scope with the declared payload type in the case body.
//
// It returns every case's checked body value so value-mode dispatch (M31) can
// agree the branch types. Statement mode ignores the result.
func (c *checker) checkEnumDispatch(fs *FunctionSummary, scope *Scope, d *syntax.DispatchStmt, td *TypeDeclInfo, subjectType Type, expected Type) []dispatchBranch {
	var branches []dispatchBranch
	if d.Partition != td.Name {
		c.add(belayerr.Dispatch(d.PartitionLine, d.PartitionCol,
			"dispatch on an enum requires the enum name as the label",
			"enum `"+td.Name+"` is dispatched as `dispatch "+d.Subject+" on "+td.Name+" { ... }`",
			"the label names the type, not a partition law; exhaustiveness comes from the declaration"))
	}
	seen := make(map[string]bool, len(td.Cases))
	var extras, duplicates []string
	for _, cs := range d.Cases {
		name := cs.Cond.Name
		ci := td.Case(name)
		if ci == nil {
			extras = append(extras, name)
			continue
		}
		if seen[name] {
			duplicates = append(duplicates, name)
		}
		seen[name] = true

		child := NewScope(scope)
		if ci.HasPayload {
			payloadTypes := td.PayloadTypesFor(name, subjectType)
			if len(payloadTypes) == 0 && ci.HasPayload {
				payloadTypes = []Type{td.PayloadType(name, subjectType)}
			}
			if !cs.Cond.HasArgs || len(cs.Cond.Args) != len(payloadTypes) {
				want := make([]string, len(payloadTypes))
				for i := range payloadTypes {
					want[i] = "p" + strconv.Itoa(i+1)
				}
				c.add(belayerr.Dispatch(cs.CondLine, cs.CondCol,
					"payload case `"+name+"` must bind "+strconv.Itoa(len(payloadTypes))+" payload(s)",
					"write `when "+name+"("+strings.Join(want, ", ")+") { ... }`; "+
						"`"+strings.Join(want, "`, `")+"` bind the declared payload types"))
			} else {
				for i, arg := range cs.Cond.Args {
					if arg.Kind != syntax.ArgSym {
						c.add(belayerr.Dispatch(cs.CondLine, cs.CondCol,
							"payload binding `"+arg.Value+"` is not a name",
							"bind each payload with a plain symbol"))
						continue
					}
					child.Define(Symbol{
						Name: arg.Value,
						Type: payloadTypes[i],
						Kind: SymLocal,
						Line: cs.CondLine,
						Col:  cs.CondCol,
					})
				}
			}
		} else if cs.Cond.HasArgs && len(cs.Cond.Args) > 0 {
			c.add(belayerr.Dispatch(cs.CondLine, cs.CondCol,
				"nullary case `"+name+"` takes no payload",
				"write `when "+name+" { ... }`"))
		}
		t := c.checkBranchInAs(fs, child, cs.Body, "dispatch case", expected)
		bline, bcol := branchPos(cs.Body, cs.Line, cs.Col)
		branches = append(branches, dispatchBranch{Type: t, Line: bline, Col: bcol, What: "case `" + name + "`"})
	}

	var missing []string
	for _, ci := range td.Cases {
		if !seen[ci.Name] {
			missing = append(missing, ci.Name)
		}
	}
	if len(missing) > 0 || len(extras) > 0 {
		hints := []string{
			"the dispatch case set must equal the enum's case set",
			"enum `" + td.Name + "`: " + strings.Join(td.CaseNames(), ", "),
		}
		if len(missing) > 0 {
			hints = append(hints, "missing case(s): "+strings.Join(missing, ", "))
		}
		if len(extras) > 0 {
			hints = append(hints, "not a case of `"+td.Name+"`: "+strings.Join(extras, ", "))
		}
		c.add(belayerr.Dispatch(d.PartitionLine, d.PartitionCol,
			"dispatch on enum `"+td.Name+"` does not cover every case", hints...))
	}
	if len(duplicates) > 0 {
		sort.Strings(duplicates)
		c.add(belayerr.Dispatch(d.PartitionLine, d.PartitionCol,
			"dispatch cites an enum case more than once",
			"duplicated: "+strings.Join(duplicates, ", "),
			"cite each case exactly once"))
	}
	return branches
}

// checkDispatch is the statement form: it runs the same exhaustiveness check
// as value mode (M31) and discards the branch value types.
func (c *checker) checkDispatch(fs *FunctionSummary, scope *Scope, d *syntax.DispatchStmt) {
	c.checkDispatchMode(fs, scope, d, UnknownType(), false)
}

// checkDispatchValue is the M31 expression form. It runs the identical
// exhaustiveness check first (a returned dispatch must never skip it), then
// agrees the case body types; the agreed type is the dispatch expression's
// type. A disagreement is E_TYPE naming the two branches, never a silent pick.
func (c *checker) checkDispatchValue(fs *FunctionSummary, scope *Scope, d *syntax.DispatchStmt, expected Type) Type {
	return c.checkDispatchMode(fs, scope, d, expected, true)
}

// checkDispatchMode is one dispatch checked in either position. `value` only
// changes what happens after the shared exhaustiveness check: statement mode
// discards the branch types, value mode agrees them.
func (c *checker) checkDispatchMode(fs *FunctionSummary, scope *Scope, d *syntax.DispatchStmt, expected Type, value bool) Type {
	if d == nil {
		return UnitType()
	}
	subjectType := c.checkSym(scope, &syntax.SymExpr{Name: d.Subject, Line: d.Line, Col: d.Col}, UnknownType())

	var branches []dispatchBranch
	// M14a: an enum-typed subject takes exhaustiveness from the declaration.
	// No partition law is required; the case set must equal the enum's case
	// set, and a payload case binds its payload in the case body.
	if td := c.types[typeHead(subjectType.Text)]; td != nil && td.Kind == "enum" {
		branches = c.checkEnumDispatch(fs, scope, d, td, subjectType, expected)
		if !value {
			return UnitType()
		}
		return c.joinDispatchBranches(d, branches)
	}

	part, ok := c.partitions[d.Partition]
	if !ok {
		e := belayerr.Dispatch(d.PartitionLine, d.PartitionCol,
			"partition law `"+d.Partition+"` not found",
			"declare the partition law first",
			"a partition is a law with one claim: `law "+d.Partition+": for x: T` then `v1(x) or v2(x) or ...`",
			"the law's verb set is the dispatch's case set")
		c.add(e)
		return UnknownType()
	}
	// M26: the subject's type must equal the law's quantifier type. Before
	// M26 only the verb-name sets were compared, so a String partition
	// dispatched on an Int was accepted, proved VACUOUS, and fell through at
	// run time (Kimi #2). A mismatched subject cannot be a total partition.
	if part.Type != "" && !subjectType.Unknown && subjectType.Text != part.Type {
		c.add(belayerr.Dispatch(d.PartitionLine, d.PartitionCol,
			"dispatch subject `"+d.Subject+"` has type `"+subjectType.String()+"`, but partition `"+d.Partition+"` quantifies over `"+part.Type+"`",
			"the subject's type must equal the partition law's quantifier type",
			"declare the law over the subject's type, or dispatch a value of the quantified type"))
		return UnknownType()
	}
	// A partition verb is a predicate over the quantified value. When it is a
	// Base condition verb with a declared argument sort, that sort must accept
	// the quantifier type; otherwise the law is not a partition of its own
	// domain.
	if part.Type != "" {
		for _, v := range part.Verbs {
			base, ok := syntax.LookupBaseConditionVerb(v)
			if !ok || len(base.Args) == 0 {
				continue
			}
			want := ""
			switch base.Args[0] {
			case syntax.CondInt:
				want = "Int"
			case syntax.CondString:
				want = "String"
			}
			if want != "" && want != part.Type {
				c.add(belayerr.Dispatch(d.PartitionLine, d.PartitionCol,
					"partition verb `"+v+"` applies to `"+want+"`, but law `"+d.Partition+"` quantifies over `"+part.Type+"`",
					"a partition's verbs must be predicates over the quantified type"))
			}
		}
	}

	seen := make(map[string]bool, len(part.Verbs))
	inPartition := make(map[string]bool, len(part.Verbs))
	for _, v := range part.Verbs {
		inPartition[v] = true
	}
	var extras, duplicates []string
	for _, cs := range d.Cases {
		if !cs.Cond.HasArgs {
			c.add(belayerr.Dispatch(cs.CondLine, cs.CondCol,
				"dispatch case must cite a partition verb, not a Bool symbol",
				"cite `"+cs.Cond.Name+"("+d.Subject+")` if it is a partition verb"))
			continue
		}
		if len(cs.Cond.Args) != 1 || cs.Cond.Args[0].Kind != syntax.ArgSym || cs.Cond.Args[0].Value != d.Subject {
			c.add(belayerr.Dispatch(cs.CondLine, cs.CondCol,
				"dispatch case must cite the dispatched symbol `"+d.Subject+"`",
				"each case is `when <partition-verb>("+d.Subject+") { ... }`",
				"the partition law quantifies over exactly this symbol"))
		}
		name := cs.Cond.Name
		if !inPartition[name] {
			extras = append(extras, name)
		} else if seen[name] {
			duplicates = append(duplicates, name)
		}
		seen[name] = true
		c.checkCondition(scope, cs.Cond, cs.CondLine, cs.CondCol)
		c.pushAssume(cs.Cond, cs.CondLine, cs.CondCol, false)
		t := c.checkBranchAs(fs, scope, cs.Body, "dispatch case", expected)
		c.popAssume()
		bline, bcol := branchPos(cs.Body, cs.Line, cs.Col)
		branches = append(branches, dispatchBranch{
			Type: t, Line: bline, Col: bcol,
			What: "case `" + name + "(" + d.Subject + ")`",
		})
	}

	var missing []string
	for _, v := range part.Verbs {
		if !seen[v] {
			missing = append(missing, v)
		}
	}
	if len(missing) > 0 || len(extras) > 0 {
		hints := []string{
			"the dispatch case set must equal the partition's verb set",
			"partition `" + d.Partition + "`: " + strings.Join(part.Verbs, ", "),
		}
		if len(missing) > 0 {
			hints = append(hints, "missing verb(s): "+strings.Join(missing, ", "))
		}
		if len(extras) > 0 {
			hints = append(hints, "not in the partition: "+strings.Join(extras, ", "))
		}
		c.add(belayerr.Dispatch(d.PartitionLine, d.PartitionCol,
			"dispatch on `"+d.Partition+"` does not cover the partition", hints...))
	}
	if len(duplicates) > 0 {
		sort.Strings(duplicates)
		c.add(belayerr.Dispatch(d.PartitionLine, d.PartitionCol,
			"dispatch cites a partition verb more than once",
			"duplicated: "+strings.Join(duplicates, ", "),
			"cite each partition verb exactly once"))
	}
	if !value {
		return UnitType()
	}
	return c.joinDispatchBranches(d, branches)
}

// joinDispatchBranches agrees every case's value type (M31). Two branches agree
// exactly when the ordinary branch join does (the same mechanism `when` uses);
// anything else is an honest E_TYPE naming both disagreeing branches. An
// effect-only branch is Unit, so a dispatch whose cases all end in effects is a
// legal Unit value.
func (c *checker) joinDispatchBranches(d *syntax.DispatchStmt, branches []dispatchBranch) Type {
	if len(branches) == 0 {
		return UnknownType()
	}
	out := branches[0]
	for _, b := range branches[1:] {
		if joined, ok := joinIfBranches(out.Type, b.Type); ok {
			out = dispatchBranch{Type: joined, Line: b.Line, Col: b.Col, What: out.What + " and " + b.What}
			continue
		}
		e := belayerr.TypeMismatch(b.Line, b.Col, b.Type.String(), out.Type.String(), out.Line, out.Col)
		e.Hints = append([]string{
			"a dispatch expression's branches must produce the same type",
			"branches disagree: " + out.What + " yields `" + out.Type.String() + "`, " + b.What + " yields `" + b.Type.String() + "`",
			"an effect-only branch yields Unit; return a value of the dispatch's type in every branch",
			"or keep the dispatch as a statement before the body's final expression",
		}, e.Hints...)
		c.add(e)
		out = dispatchBranch{Type: UnknownType(), Line: b.Line, Col: b.Col, What: out.What + " and " + b.What}
	}
	return out.Type
}
