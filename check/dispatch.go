package check

import (
	"sort"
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

// checkEnumDispatch checks `dispatch x on <label> { when case ... }` for an
// enum-typed subject. The label must name the declared enum (M14b; this keeps
// runtime dispatch keyed by the type declaration). Exhaustiveness is the enum's
// case set: the case set must equal it exactly. A payload case names a binding
// in its `when` citation (`when authed(p) { ... }`) and that binding is in
// scope with the declared payload type in the case body.
func (c *checker) checkEnumDispatch(fs *FunctionSummary, scope *Scope, d *syntax.DispatchStmt, td *TypeDeclInfo, subjectType Type) {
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
			payloadType := td.PayloadType(name, subjectType)
			if !cs.Cond.HasArgs || len(cs.Cond.Args) != 1 || cs.Cond.Args[0].Kind != syntax.ArgSym {
				c.add(belayerr.Dispatch(cs.CondLine, cs.CondCol,
					"payload case `"+name+"` must bind its payload",
					"write `when "+name+"(p) { ... }`; `p` has type `"+payloadType.String()+"`"))
			} else {
				child.Define(Symbol{
					Name: cs.Cond.Args[0].Value,
					Type: payloadType,
					Kind: SymLocal,
					Line: cs.CondLine,
					Col:  cs.CondCol,
				})
			}
		} else if cs.Cond.HasArgs && len(cs.Cond.Args) > 0 {
			c.add(belayerr.Dispatch(cs.CondLine, cs.CondCol,
				"nullary case `"+name+"` takes no payload",
				"write `when "+name+" { ... }`"))
		}
		c.checkBranchIn(fs, child, cs.Body, "dispatch case")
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
}

// checkDispatch checks a dispatch against its partition law: the law must
// exist, each case must cite a verb of the partition over the dispatched
// symbol, every partition verb must be cited exactly once, and no extra verb
// may appear. Set equality is the M9b exhaustiveness check; the law's own
// proof gate proves the claim itself.
func (c *checker) checkDispatch(fs *FunctionSummary, scope *Scope, d *syntax.DispatchStmt) {
	if d == nil {
		return
	}
	subjectType := c.checkSym(scope, &syntax.SymExpr{Name: d.Subject, Line: d.Line, Col: d.Col})

	// M14a: an enum-typed subject takes exhaustiveness from the declaration.
	// No partition law is required; the case set must equal the enum's case
	// set, and a payload case binds its payload in the case body.
	if td := c.types[typeHead(subjectType.Text)]; td != nil && td.Kind == "enum" {
		c.checkEnumDispatch(fs, scope, d, td, subjectType)
		return
	}

	part, ok := c.partitions[d.Partition]
	if !ok {
		e := belayerr.Dispatch(d.PartitionLine, d.PartitionCol,
			"partition law `"+d.Partition+"` not found",
			"declare the partition law first",
			"a partition is a law with one claim: `law "+d.Partition+": for x: T` then `v1(x) or v2(x) or ...`",
			"the law's verb set is the dispatch's case set")
		c.add(e)
		return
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
		return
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
		c.checkBranch(fs, scope, cs.Body, "dispatch case")
		c.popAssume()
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
}
